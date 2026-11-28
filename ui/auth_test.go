package ui

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
	"nightwulf.org/alviss/secret"
	"nightwulf.org/alviss/transport"
)

// tokenServer is a token endpoint and an API. The API accepts the tokens it
// lists as valid.
type tokenServer struct {
	*httptest.Server
	mutex      sync.Mutex
	issued     int
	forms      []url.Values
	basic      []string
	valid      map[string]bool
	apiCalls   int
	tokenError bool
	expiresIn  string
	// reject makes the API refuse every token.
	reject bool
}

// authFixture is a workspace with one API holding one request.
type authFixture struct {
	workspace *model.Workspace
	api       *model.API
	request   *model.Request
	path      string
}

func TestAuthentication(test *testing.T) {
	test.Run("AUTH-014/the editor shows which configuration applies and where it comes from", func(test *testing.T) {
		presenter, screen, _ := newOpenPresenter(test)
		requestID := addRequest(test, presenter, "list")
		api := presenter.workspace.APIs[0]
		api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthBearer, Token: "x"}})
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		if applied := screen.lastRequest().Auth.Applied; !strings.Contains(applied, "Bearer token") || !strings.Contains(applied, "API API") {
			test.Errorf("applied = %q", applied)
		}
		presenter.EditorChanged(`{"method":"GET","url":"http://example.org/","body":{"type":"none"},"auth":{"type":"none"}}`)
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		if shown := screen.lastRequest().Auth; shown.Type != model.AuthNone || !strings.Contains(shown.Applied, "No authentication, defined here") {
			test.Errorf("auth = %+v", shown)
		}
	})

	test.Run("SEC-012/Basic credentials made of secrets are masked", func(test *testing.T) {
		fixture := newAuthFixture(test)
		password, _ := fixture.workspace.AddSecret(fixture.api.ID, "password")
		fetched := &fetchedSecrets{workspace: fixture.workspace.ID, values: map[secret.Address]string{}, errs: map[secret.Address]error{}}
		fetched.values[secret.Address{Workspace: fixture.workspace.ID, API: fixture.api.ID, Environment: fixture.api.BaseEnvironment.ID, Secret: password.ID}] = "hunter2"
		refs := resolve.NewReferences(fixture.workspace, fixture.api, fixture.api.BaseEnvironment, fetched.source)
		fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "http://example.org/",
			Auth: &model.Auth{Type: model.AuthBasic, Username: "user", Password: "{{secret.password@" + string(password.ID) + "}}"}})
		prepared, err := resolve.Prepare(fixture.workspace, fixture.request, refs, fixture.path)
		if err != nil {
			test.Fatal(err)
		}
		authorization := headerValue(prepared.Request.Headers, "Authorization")
		masked := maskSecrets("Authorization: "+authorization, append(fetched.used, prepared.Sensitive...), prepared.Replacements)
		if strings.Contains(masked, strings.TrimPrefix(authorization, "Basic ")) || masked != "Authorization: Basic user:"+resolve.SecretMask {
			test.Errorf("masked = %q, want the user readable and the password masked", masked)
		}
	})
}

func TestMaskedCredentials(test *testing.T) {
	test.Run("SEC-012/API keys are masked in the effective request", func(test *testing.T) {
		server := echoServer(test)
		for _, in := range []string{"header", "query"} {
			presenter, screen, _ := newOpenPresenter(test)
			requestID := addRequest(test, presenter, "list")
			api := presenter.workspace.APIs[0]
			api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthAPIKey, Name: "api_key", Value: "k3y-v4lu3", In: in}})
			presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
			presenter.Send(editorJSON("GET", server.URL+"/x", ""))
			pump(test, screen, func() bool { return len(screen.responses) > 0 })
			if effective := screen.responses[0].EffectiveRequest; strings.Contains(effective, "k3y-v4lu3") || !strings.Contains(effective, resolve.SecretMask) {
				test.Errorf("%s: effective request:\n%s", in, effective)
			}
		}
	})

	test.Run("SEC-012/a client secret is masked in a failed token request, the client ID stays readable", func(test *testing.T) {
		server := newTokenServer(test)
		server.tokenError = true
		presenter, screen, _ := newOpenPresenter(test)
		requestID := addRequest(test, presenter, "list")
		api := presenter.workspace.APIs[0]
		clientSecret, _ := presenter.workspace.AddSecret(api.ID, "client_secret")
		address := secret.Address{Workspace: presenter.workspace.ID, API: api.ID, Environment: api.BaseEnvironment.ID, Secret: clientSecret.ID}
		presenter.store.Set(context.Background(), address, secret.Label{}, "s3cret")
		api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{
			Type: model.AuthOAuth2ClientCredentials, TokenURL: server.URL + "/token", ClientID: "client id",
			ClientSecret: "{{secret.client_secret@" + string(clientSecret.ID) + "}}", ClientAuth: "basic", ExpiryMarginS: 30,
		}})
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		presenter.Send(editorJSON("GET", server.URL+"/api", ""))
		pump(test, screen, func() bool { return len(screen.responses) > 0 })
		effective := screen.responses[0].EffectiveRequest
		sent := base64.StdEncoding.EncodeToString([]byte("client+id:s3cret"))
		if !strings.Contains(effective, "Authorization: Basic client id:"+resolve.SecretMask) || strings.Contains(effective, sent) {
			test.Errorf("effective request:\n%s", effective)
		}
	})
}

func TestOAuthPresenter(test *testing.T) {
	newOAuthPresenter := func(test *testing.T, server *tokenServer) (*Presenter, *fakeScreen, *model.API) {
		presenter, screen, _ := newOpenPresenter(test)
		requestID := addRequest(test, presenter, "list")
		api := presenter.workspace.APIs[0]
		api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{
			Type: model.AuthOAuth2ClientCredentials, TokenURL: server.URL + "/token", ClientID: "client id", ClientSecret: "s3cret",
			ClientAuth: "basic", ExpiryMarginS: 30,
		}})
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		return presenter, screen, api
	}
	send := func(test *testing.T, presenter *Presenter, screen *fakeScreen, server *tokenServer) responseView {
		test.Helper()
		before := len(screen.responses)
		presenter.Send(editorJSON("GET", server.URL+"/api", ""))
		pump(test, screen, func() bool { return len(screen.responses) > before })
		return screen.responses[len(screen.responses)-1]
	}

	test.Run("SEC-012/the access token is masked in the effective request", func(test *testing.T) {
		server := newTokenServer(test)
		presenter, screen, _ := newOAuthPresenter(test, server)
		view := send(test, presenter, screen, server)
		if view.Status != http.StatusOK || strings.Contains(view.EffectiveRequest, "token-1") {
			test.Errorf("the access token is not masked:\n%s", view.EffectiveRequest)
		}
	})

	test.Run("AUTH-009/the token of the active environment is used", func(test *testing.T) {
		server := newTokenServer(test)
		presenter, screen, api := newOAuthPresenter(test, server)
		send(test, presenter, screen, server)
		send(test, presenter, screen, server)
		if server.issued != 1 {
			test.Errorf("issued %d tokens, want 1", server.issued)
		}
		staging := addEnvironment(test, presenter, api, "staging")
		presenter.Command(`{"command":"activate_environment","id":"` + string(api.ID) + `","environment":"` + string(staging.ID) + `"}`)
		send(test, presenter, screen, server)
		if server.issued != 2 {
			test.Errorf("issued %d tokens after switching the environment, want 2", server.issued)
		}
	})

	test.Run("AUTH-011/the response of the token endpoint is displayed", func(test *testing.T) {
		server := newTokenServer(test)
		server.tokenError = true
		presenter, screen, _ := newOAuthPresenter(test, server)
		view := send(test, presenter, screen, server)
		if view.State != stateError || view.Status != http.StatusBadRequest || !strings.Contains(view.Body, "invalid_client") || server.apiCalls != 0 {
			test.Errorf("view = %+v, API calls %d", view, server.apiCalls)
		}
	})

	test.Run("AUTH-013/the discard command discards the token of the active environment", func(test *testing.T) {
		server := newTokenServer(test)
		presenter, screen, api := newOAuthPresenter(test, server)
		send(test, presenter, screen, server)
		presenter.Command(`{"command":"discard_token","id":"` + string(api.ID) + `"}`)
		send(test, presenter, screen, server)
		if server.issued != 2 {
			test.Errorf("issued %d tokens, want 2", server.issued)
		}
	})
}

func newAuthFixture(test *testing.T) *authFixture {
	test.Helper()
	workspace, err := model.NewWorkspace("test")
	if err != nil {
		test.Fatal(err)
	}
	api, err := workspace.AddAPI("Shop")
	if err != nil {
		test.Fatal(err)
	}
	request, err := workspace.AddRequest(api.ID, "request")
	if err != nil {
		test.Fatal(err)
	}
	return &authFixture{workspace: workspace, api: api, request: request, path: filepath.Join(test.TempDir(), "workspace.json")}
}

func headerValue(headers []transport.Header, name string) string {
	for _, header := range headers {
		if strings.EqualFold(header.Name, name) {
			return header.Value
		}
	}
	return ""
}

// newTokenServer issues tokens "token-<n>" and accepts the last issued token
// unless told otherwise. The API rejects invalid tokens with 401.
func newTokenServer(test *testing.T) *tokenServer {
	test.Helper()
	server := &tokenServer{valid: map[string]bool{}}
	server.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		server.mutex.Lock()
		defer server.mutex.Unlock()
		switch request.URL.Path {
		case "/token":
			body, _ := io.ReadAll(request.Body)
			form, _ := url.ParseQuery(string(body))
			server.forms = append(server.forms, form)
			server.basic = append(server.basic, request.Header.Get("Authorization"))
			if server.tokenError {
				writer.WriteHeader(http.StatusBadRequest)
				io.WriteString(writer, `{"error":"invalid_client"}`)
				return
			}
			server.issued++
			token := "token-" + strconv.Itoa(server.issued)
			server.valid[token] = true
			writer.Header().Set("Content-Type", "application/json")
			expires := ""
			if server.expiresIn != "" {
				expires = `,"expires_in":` + server.expiresIn
			}
			io.WriteString(writer, `{"access_token":"`+token+`","token_type":"Bearer"`+expires+`}`)
		case "/api":
			server.apiCalls++
			if server.reject || !server.valid[strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer ")] {
				writer.WriteHeader(http.StatusUnauthorized)
				return
			}
			io.WriteString(writer, "ok")
		}
	}))
	test.Cleanup(server.Close)
	return server
}
