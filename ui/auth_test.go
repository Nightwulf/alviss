package ui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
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

func TestAuthentication(t *testing.T) {
	t.Run("AUTH-014/the editor shows which configuration applies and where it comes from", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthBearer, Token: "x"}})
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		if applied := screen.lastRequest().Auth.Applied; !strings.Contains(applied, "Bearer token") || !strings.Contains(applied, "API API") {
			t.Errorf("applied = %q", applied)
		}
		presenter.EditorChanged(`{"method":"GET","url":"http://example.org/","body":{"type":"none"},"auth":{"type":"none"}}`)
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		if shown := screen.lastRequest().Auth; shown.Type != model.AuthNone || !strings.Contains(shown.Applied, "No authentication, defined here") {
			t.Errorf("auth = %+v", shown)
		}
	})

	t.Run("SEC-012/Basic credentials made of secrets are masked", func(t *testing.T) {
		fixture := newAuthFixture(t)
		password, _ := fixture.workspace.AddSecret(fixture.api.ID, "password")
		fetched := &fetchedSecrets{workspace: fixture.workspace.ID, values: map[secret.Address]string{}, errs: map[secret.Address]error{}}
		fetched.values[secret.Address{Workspace: fixture.workspace.ID, API: fixture.api.ID, Environment: fixture.api.BaseEnvironment.ID, Secret: password.ID}] = "hunter2"
		refs := resolve.NewReferences(fixture.workspace, fixture.api, fixture.api.BaseEnvironment, fetched.source)
		fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "http://example.org/",
			Auth: &model.Auth{Type: model.AuthBasic, Username: "user", Password: "{{secret.password@" + string(password.ID) + "}}"}})
		prepared, err := resolve.Prepare(fixture.workspace, fixture.request, refs, fixture.path)
		if err != nil {
			t.Fatal(err)
		}
		authorization := headerValue(prepared.Request.Headers, "Authorization")
		masked := maskSecrets("Authorization: "+authorization, append(fetched.used, prepared.Sensitive...), prepared.Replacements)
		if strings.Contains(masked, strings.TrimPrefix(authorization, "Basic ")) || masked != "Authorization: Basic user:"+resolve.SecretMask {
			t.Errorf("masked = %q, want the user readable and the password masked", masked)
		}
	})
}

func TestMaskedCredentials(t *testing.T) {
	t.Run("SEC-012/API keys are masked in the effective request", func(t *testing.T) {
		server := echoServer(t)
		for _, in := range []string{"header", "query"} {
			presenter, screen, _ := newOpenPresenter(t)
			requestID := addRequest(t, presenter, "list")
			api := presenter.workspace.APIs[0]
			api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthAPIKey, Name: "api_key", Value: "k3y-v4lu3", In: in}})
			presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
			presenter.Send(editorJSON("GET", server.URL+"/x", ""))
			pump(t, screen, func() bool { return len(screen.responses) > 0 })
			if effective := screen.responses[0].EffectiveRequest; strings.Contains(effective, "k3y-v4lu3") || !strings.Contains(effective, resolve.SecretMask) {
				t.Errorf("%s: effective request:\n%s", in, effective)
			}
		}
	})

	t.Run("SEC-012/a client secret is masked in a failed token request, the client ID stays readable", func(t *testing.T) {
		server := newTokenServer(t)
		server.tokenError = true
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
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
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		effective := screen.responses[0].EffectiveRequest
		sent := base64.StdEncoding.EncodeToString([]byte("client+id:s3cret"))
		if !strings.Contains(effective, "Authorization: Basic client id:"+resolve.SecretMask) || strings.Contains(effective, sent) {
			t.Errorf("effective request:\n%s", effective)
		}
	})
}

func TestOAuthPresenter(t *testing.T) {
	newOAuthPresenter := func(t *testing.T, server *tokenServer) (*Presenter, *fakeScreen, *model.API) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{
			Type: model.AuthOAuth2ClientCredentials, TokenURL: server.URL + "/token", ClientID: "client id", ClientSecret: "s3cret",
			ClientAuth: "basic", ExpiryMarginS: 30,
		}})
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		return presenter, screen, api
	}
	send := func(t *testing.T, presenter *Presenter, screen *fakeScreen, server *tokenServer) responseView {
		t.Helper()
		before := len(screen.responses)
		presenter.Send(editorJSON("GET", server.URL+"/api", ""))
		pump(t, screen, func() bool { return len(screen.responses) > before })
		return screen.responses[len(screen.responses)-1]
	}

	t.Run("SEC-012/the access token is masked in the effective request", func(t *testing.T) {
		server := newTokenServer(t)
		presenter, screen, _ := newOAuthPresenter(t, server)
		view := send(t, presenter, screen, server)
		if view.Status != http.StatusOK || strings.Contains(view.EffectiveRequest, "token-1") {
			t.Errorf("the access token is not masked:\n%s", view.EffectiveRequest)
		}
	})

	t.Run("AUTH-009/the token of the active environment is used", func(t *testing.T) {
		server := newTokenServer(t)
		presenter, screen, api := newOAuthPresenter(t, server)
		send(t, presenter, screen, server)
		send(t, presenter, screen, server)
		if server.issued != 1 {
			t.Errorf("issued %d tokens, want 1", server.issued)
		}
		staging := addEnvironment(t, presenter, api, "staging")
		presenter.Command(`{"command":"activate_environment","id":"` + string(api.ID) + `","environment":"` + string(staging.ID) + `"}`)
		send(t, presenter, screen, server)
		if server.issued != 2 {
			t.Errorf("issued %d tokens after switching the environment, want 2", server.issued)
		}
	})

	t.Run("AUTH-011/the response of the token endpoint is displayed", func(t *testing.T) {
		server := newTokenServer(t)
		server.tokenError = true
		presenter, screen, _ := newOAuthPresenter(t, server)
		view := send(t, presenter, screen, server)
		if view.State != stateError || view.Status != http.StatusBadRequest || !strings.Contains(view.Body, "invalid_client") || server.apiCalls != 0 {
			t.Errorf("view = %+v, API calls %d", view, server.apiCalls)
		}
	})

	t.Run("AUTH-013/the discard command discards the token of the active environment", func(t *testing.T) {
		server := newTokenServer(t)
		presenter, screen, api := newOAuthPresenter(t, server)
		send(t, presenter, screen, server)
		presenter.Command(`{"command":"discard_token","id":"` + string(api.ID) + `"}`)
		send(t, presenter, screen, server)
		if server.issued != 2 {
			t.Errorf("issued %d tokens, want 2", server.issued)
		}
	})
}

func newAuthFixture(t *testing.T) *authFixture {
	t.Helper()
	workspace, err := model.NewWorkspace("test")
	if err != nil {
		t.Fatal(err)
	}
	api, err := workspace.AddAPI("Shop")
	if err != nil {
		t.Fatal(err)
	}
	request, err := workspace.AddRequest(api.ID, "request")
	if err != nil {
		t.Fatal(err)
	}
	return &authFixture{workspace: workspace, api: api, request: request, path: filepath.Join(t.TempDir(), "workspace.json")}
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
func newTokenServer(t *testing.T) *tokenServer {
	t.Helper()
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
	t.Cleanup(server.Close)
	return server
}

func TestApplyAuthState(t *testing.T) {
	workspace, err := model.NewWorkspace("auth")
	if err != nil {
		t.Fatal(err)
	}
	refs := resolve.NewReferences(workspace, nil, nil, nil)

	t.Run("AUTH-001/every authentication type is stored with its fields", func(t *testing.T) {
		cases := map[string]struct {
			state authState
			want  model.Auth
		}{
			"basic": {authState{Type: model.AuthBasic, Username: "user", Password: "secret"},
				model.Auth{Type: model.AuthBasic, Username: "user", Password: "secret"}},
			"bearer": {authState{Type: model.AuthBearer, Token: "token"},
				model.Auth{Type: model.AuthBearer, Token: "token"}},
			"API key in a header": {authState{Type: model.AuthAPIKey, Name: "X-Key", Value: "key", In: "cookie"},
				model.Auth{Type: model.AuthAPIKey, Name: "X-Key", Value: "key", In: "header"}},
			"API key in the query": {authState{Type: model.AuthAPIKey, Name: "key", Value: "key", In: "query"},
				model.Auth{Type: model.AuthAPIKey, Name: "key", Value: "key", In: "query"}},
			"OAuth 2.0 with defaults": {authState{Type: model.AuthOAuth2ClientCredentials, TokenURL: "https://token", ClientID: "id",
				ClientSecret: "secret", Scope: "read", ClientAuth: "other", RetryOn401: true},
				model.Auth{Type: model.AuthOAuth2ClientCredentials, TokenURL: "https://token", ClientID: "id", ClientSecret: "secret",
					Scope: "read", ExtraParams: []model.Header{}, ClientAuth: "basic", ExpiryMarginS: model.DefaultExpiryMarginS, RetryOn401: true}},
			"OAuth 2.0 with client credentials in the body": {authState{Type: model.AuthOAuth2ClientCredentials, ClientAuth: "post",
				ExpiryMarginS: 60, ExtraParams: []editorRow{{Name: "audience", Value: "api", Enabled: true}}},
				model.Auth{Type: model.AuthOAuth2ClientCredentials, ClientAuth: "post", ExpiryMarginS: 60,
					ExtraParams: []model.Header{{Name: "audience", Value: "api", Enabled: true}}}},
		}
		for name, entry := range cases {
			got := applyAuthState(entry.state, nil, false, refs)
			if got == nil || !reflect.DeepEqual(*got, entry.want) {
				t.Errorf("%s: applyAuthState() = %+v, want %+v", name, got, entry.want)
			}
		}
	})

	t.Run("AUTH-002/unchanged templates keep their stored form", func(t *testing.T) {
		previous := &model.Auth{Type: model.AuthBearer, Token: "stored"}
		if got := applyAuthState(authState{Type: model.AuthBearer, Token: refs.Display("stored")}, previous, false, refs); got.Token != "stored" {
			t.Errorf("token = %q", got.Token)
		}
	})

	t.Run("AUTH-001/no authentication is stored as such below the API and as nil at API level", func(t *testing.T) {
		if got := applyAuthState(authState{Type: model.AuthNone}, nil, false, refs); got == nil || got.Type != model.AuthNone {
			t.Errorf("below the API = %+v", got)
		}
		if got := applyAuthState(authState{Type: model.AuthNone}, nil, true, refs); got != nil {
			t.Errorf("at API level = %+v", got)
		}
	})

	t.Run("AUTH-001/inheriting and unknown types store nothing", func(t *testing.T) {
		for _, kind := range []string{authInherit, "digest"} {
			if got := applyAuthState(authState{Type: kind}, nil, false, refs); got != nil {
				t.Errorf("%s: applyAuthState() = %+v", kind, got)
			}
		}
	})
}

func TestDiscardTokenEdges(t *testing.T) {
	t.Run("AUTH-013/discarding needs a workspace and an element of an API", func(t *testing.T) {
		withoutWorkspace, screen := newTestPresenter(t)
		withoutWorkspace.Command(`{"command":"discard_token","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV"}`)
		presenter, openScreen, _ := newOpenPresenter(t)
		presenter.Command(`{"command":"discard_token","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV"}`)
		if len(screen.messages) != 0 || len(openScreen.messages) != 0 {
			t.Errorf("messages = %v, %v", screen.messages, openScreen.messages)
		}
	})

	t.Run("AUTH-013/the token of the API owning a request is discarded", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "request")
		presenter.Command(`{"command":"discard_token","id":"` + string(requestID) + `"}`)
		if len(screen.messages) != 1 || !strings.Contains(screen.messages[0], "API") {
			t.Errorf("messages = %v", screen.messages)
		}
	})
}

func TestExecuteBodyError(t *testing.T) {
	t.Run("BODY-007/a body file that cannot be read is reported", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "upload")
		state, _ := json.Marshal(editorState{Method: "PUT", URL: "http://127.0.0.1:1/", Body: bodyState{Type: model.BodyBinary, Path: "missing.bin"}})
		presenter.Send(string(state))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if view := screen.responses[0]; !strings.Contains(view.Error, "The body cannot be read") {
			t.Errorf("view = %+v", view)
		}
	})
}
