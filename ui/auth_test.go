package ui

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/secret"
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

func TestAuthentication(test *testing.T) {
	test.Run("AUTH-001/AUTH-002/AUTH-003/the request uses its own configuration or the nearest ancestor's", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthBearer, Token: "api-token"}})
		group, _ := fixture.workspace.AddGroup(fixture.api.ID, "group")
		request, _ := fixture.workspace.AddRequest(group.ID, "nested")
		fixture.request = request
		prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/"}, nil)
		if got := headerValue(prepared.request.Headers, "Authorization"); got != "Bearer api-token" {
			test.Errorf("inherited from the API: %q", got)
		}
		group.Values.SetWorking(model.GroupValues{Auth: &model.Auth{Type: model.AuthBasic, Username: "user", Password: "pass"}})
		prepared = fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/"}, nil)
		if got := headerValue(prepared.request.Headers, "Authorization"); got != "Basic "+base64.StdEncoding.EncodeToString([]byte("user:pass")) {
			test.Errorf("inherited from the group: %q", got)
		}
		prepared = fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/", Auth: &model.Auth{Type: model.AuthBearer, Token: "own"}}, nil)
		if got := headerValue(prepared.request.Headers, "Authorization"); got != "Bearer own" {
			test.Errorf("own configuration: %q", got)
		}
	})

	test.Run("AUTH-004/no authentication stops inheritance", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthBearer, Token: "api-token"}})
		prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/", Auth: &model.Auth{Type: model.AuthNone}}, nil)
		if hasHeader(prepared.request.Headers, "Authorization") {
			test.Errorf("headers = %v", prepared.request.Headers)
		}
	})

	test.Run("AUTH-005/credentials differ per environment through templates", func(test *testing.T) {
		fixture := newSendFixture(test)
		staging := fixture.environment(test, "staging")
		token := fixture.variable(test, "token", "base-token")
		staging.Values.SetWorking(model.EnvironmentValues{Values: []model.Value{{Variable: model.Reference{ID: token.ID}, Value: "staging-token"}}})
		fixture.api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthBearer, Token: fixture.stored(test, "{{env.token}}")}})
		for environment, want := range map[*model.Environment]string{nil: "Bearer base-token", staging: "Bearer staging-token"} {
			prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/"}, environment)
			if got := headerValue(prepared.request.Headers, "Authorization"); got != want {
				test.Errorf("Authorization = %q, want %q", got, want)
			}
		}
	})

	test.Run("AUTH-006/an API key is sent as header or query parameter", func(test *testing.T) {
		fixture := newSendFixture(test)
		header := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/x?a=1",
			Auth: &model.Auth{Type: model.AuthAPIKey, Name: "X-API-Key", Value: "k 1", In: "header"}}, nil)
		if got := headerValue(header.request.Headers, "X-API-Key"); got != "k 1" || header.request.URL != "http://example.org/x?a=1" {
			test.Errorf("header: %v %q", header.request.Headers, header.request.URL)
		}
		query := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/x?a=1",
			Auth: &model.Auth{Type: model.AuthAPIKey, Name: "api_key", Value: "k 1", In: "query"}}, nil)
		if query.request.URL != "http://example.org/x?a=1&api_key=k+1" || len(query.request.Headers) != 0 {
			test.Errorf("query: %v %q", query.request.Headers, query.request.URL)
		}
	})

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
		fixture := newSendFixture(test)
		password, _ := fixture.workspace.AddSecret(fixture.api.ID, "password")
		fetched := &fetchedSecrets{workspace: fixture.workspace.ID, values: map[secret.Address]string{}, errs: map[secret.Address]error{}}
		fetched.values[secret.Address{Workspace: fixture.workspace.ID, API: fixture.api.ID, Environment: fixture.api.BaseEnvironment.ID, Secret: password.ID}] = "hunter2"
		refs := newReferences(fixture.workspace, fixture.api, fixture.api.BaseEnvironment, fetched.source)
		fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "http://example.org/",
			Auth: &model.Auth{Type: model.AuthBasic, Username: "user", Password: "{{secret.password@" + string(password.ID) + "}}"}})
		prepared, err := prepare(fixture.workspace, fixture.request, refs, fixture.path)
		if err != nil {
			test.Fatal(err)
		}
		authorization := headerValue(prepared.request.Headers, "Authorization")
		masked := maskSecrets("Authorization: "+authorization, append(fetched.used, prepared.sensitive...))
		if strings.Contains(masked, strings.TrimPrefix(authorization, "Basic ")) {
			test.Errorf("masked = %q", masked)
		}
	})
}

func TestOAuth(test *testing.T) {
	newOAuthPresenter := func(test *testing.T, server *tokenServer, clientAuth string, retry bool) (*Presenter, *fakeScreen, *model.API) {
		presenter, screen, _ := newOpenPresenter(test)
		requestID := addRequest(test, presenter, "list")
		api := presenter.workspace.APIs[0]
		api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{
			Type: model.AuthOAuth2ClientCredentials, TokenURL: server.URL + "/token", ClientID: "client id", ClientSecret: "s3cret",
			Scope: "read write", ExtraParams: []model.Header{{Name: "audience", Value: "shop", Enabled: true}}, ClientAuth: clientAuth,
			ExpiryMarginS: 30, RetryOn401: retry,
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

	test.Run("AUTH-007/AUTH-008/a token is obtained with client_secret_basic and client_secret_post", func(test *testing.T) {
		for _, clientAuth := range []string{"basic", "post"} {
			server := newTokenServer(test)
			presenter, screen, _ := newOAuthPresenter(test, server, clientAuth, false)
			view := send(test, presenter, screen, server)
			form := server.forms[0]
			if view.Status != http.StatusOK || form.Get("grant_type") != "client_credentials" || form.Get("scope") != "read write" || form.Get("audience") != "shop" {
				test.Errorf("%s: status %d, form %v, error %q", clientAuth, view.Status, form, view.Error)
			}
			wantBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte("client+id:s3cret"))
			if clientAuth == "basic" && (server.basic[0] != wantBasic || form.Has("client_secret")) {
				test.Errorf("basic: authorization %q, form %v", server.basic[0], form)
			}
			if clientAuth == "post" && (server.basic[0] != "" || form.Get("client_id") != "client id" || form.Get("client_secret") != "s3cret") {
				test.Errorf("post: authorization %q, form %v", server.basic[0], form)
			}
			if strings.Contains(view.EffectiveRequest, "token-1") {
				test.Errorf("the access token is not masked:\n%s", view.EffectiveRequest)
			}
		}
	})

	test.Run("AUTH-009/tokens are cached per API and environment", func(test *testing.T) {
		server := newTokenServer(test)
		presenter, screen, api := newOAuthPresenter(test, server, "basic", false)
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

	test.Run("AUTH-010/a token is renewed before it expires according to the safety margin", func(test *testing.T) {
		server := newTokenServer(test)
		server.expiresIn = "60"
		presenter, screen, _ := newOAuthPresenter(test, server, "basic", false)
		now := time.Now()
		presenter.tokens.now = func() time.Time { return now }
		send(test, presenter, screen, server)
		now = now.Add(29 * time.Second)
		send(test, presenter, screen, server)
		if server.issued != 1 {
			test.Fatalf("issued %d tokens within the lifetime minus margin", server.issued)
		}
		now = now.Add(2 * time.Second)
		send(test, presenter, screen, server)
		if server.issued != 2 {
			test.Errorf("issued %d tokens after lifetime minus margin, want 2", server.issued)
		}
	})

	test.Run("AUTH-011/an error of the token endpoint aborts the request and is displayed", func(test *testing.T) {
		server := newTokenServer(test)
		server.tokenError = true
		presenter, screen, _ := newOAuthPresenter(test, server, "basic", false)
		view := send(test, presenter, screen, server)
		if view.State != stateError || view.Status != http.StatusBadRequest || !strings.Contains(view.Body, "invalid_client") || server.apiCalls != 0 {
			test.Errorf("view = %+v, API calls %d", view, server.apiCalls)
		}
	})

	test.Run("AUTH-012/after 401 a new token is obtained and the request repeated once", func(test *testing.T) {
		server := newTokenServer(test)
		presenter, screen, _ := newOAuthPresenter(test, server, "basic", true)
		send(test, presenter, screen, server)
		server.valid = map[string]bool{}
		view := send(test, presenter, screen, server)
		if server.issued != 2 || server.apiCalls != 3 || view.Status != http.StatusOK {
			test.Errorf("issued %d, API calls %d, status %d", server.issued, server.apiCalls, view.Status)
		}
		server.reject = true
		view = send(test, presenter, screen, server)
		if server.apiCalls != 5 || view.Status == http.StatusOK {
			test.Errorf("API calls %d, status %d: the request was repeated more than once", server.apiCalls, view.Status)
		}
	})

	test.Run("AUTH-013/a discarded token is obtained anew", func(test *testing.T) {
		server := newTokenServer(test)
		presenter, screen, api := newOAuthPresenter(test, server, "basic", false)
		send(test, presenter, screen, server)
		presenter.Command(`{"command":"discard_token","id":"` + string(api.ID) + `"}`)
		send(test, presenter, screen, server)
		if server.issued != 2 {
			test.Errorf("issued %d tokens, want 2", server.issued)
		}
	})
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
