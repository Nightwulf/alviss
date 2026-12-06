package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/transport"
)

const (
	testMask   = "XXXX"
	testSecret = "{{secret.password@01JDX3K7Q4N9V8R2T6W5Y1Z0AH}}"
)

// evaluator evaluates templates by looking them up; a template it does not
// know fails.
type evaluator map[string]string

func TestApply(t *testing.T) {
	values := evaluator{"user": "alice", "pass": "wonder land", testSecret: "hunter2", "token": "t0ken", "X-Key": "X-Key",
		"key": "k3y", "https://auth/token": "https://auth/token", "id": "client id", "scope": "read", "shop": "shop", "": ""}

	t.Run("AUTH-015/a chain authentication is evaluated with the name of its header or query parameter", func(t *testing.T) {
		applied, err := Apply(&model.Auth{Type: model.AuthChain, Chain: "c", Source: "$.token", Apply: model.ApplyHeader, Name: "X-Key"}, values.evaluate, testMask)
		if err != nil || applied.Chain == nil || *applied.Chain != (ChainAuth{Chain: "c", Source: "$.token", Apply: model.ApplyHeader, Name: "X-Key"}) || applied.Headers != nil {
			t.Errorf("Apply() = %+v, %v", applied, err)
		}
		applied, err = Apply(&model.Auth{Type: model.AuthChain, Chain: "c", Source: "$.token", Apply: model.ApplyBearer, Name: "unknown"}, values.evaluate, testMask)
		if err != nil || applied.Chain.Name != "" {
			t.Errorf("Apply() with bearer = %+v, %v", applied, err)
		}
		for _, name := range []string{"", "unknown"} {
			if _, err := Apply(&model.Auth{Type: model.AuthChain, Apply: model.ApplyQuery, Name: name}, values.evaluate, testMask); err == nil {
				t.Errorf("Apply() with name %q succeeded", name)
			}
		}
	})

	t.Run("AUTH-001/no authentication adds nothing", func(t *testing.T) {
		applied, err := Apply(nil, values.evaluate, testMask)
		if err != nil || applied.Headers != nil || applied.Query != nil || applied.OAuth != nil || len(applied.Replacements) != 0 {
			t.Errorf("Apply() = %+v, %v", applied, err)
		}
	})

	t.Run("AUTH-001/Basic credentials are encoded in the Authorization header", func(t *testing.T) {
		applied, err := Apply(&model.Auth{Type: model.AuthBasic, Username: "user", Password: "pass"}, values.evaluate, testMask)
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:wonder land"))
		if err != nil || !reflect.DeepEqual(applied.Headers, []transport.Header{{Name: "Authorization", Value: want}}) || len(applied.Replacements) != 0 {
			t.Errorf("Apply() = %+v, %v", applied, err)
		}
	})

	t.Run("SEC-012/Basic credentials made of secrets are shown decoded with the secrets masked", func(t *testing.T) {
		cases := map[[2]string]string{
			{"user", testSecret}:     "alice:" + testMask,
			{testSecret, "pass"}:     testMask + ":wonder land",
			{testSecret, testSecret}: testMask + ":" + testMask,
		}
		for fields, want := range cases {
			applied, err := Apply(&model.Auth{Type: model.AuthBasic, Username: fields[0], Password: fields[1]}, values.evaluate, testMask)
			if err != nil || len(applied.Replacements) != 1 {
				t.Fatalf("%v: Apply() = %+v, %v", fields, applied, err)
			}
			for _, shown := range applied.Replacements {
				if shown != want {
					t.Errorf("%v: shown = %q, want %q", fields, shown, want)
				}
			}
		}
	})

	t.Run("AUTH-001/a bearer token is sent in the Authorization header", func(t *testing.T) {
		applied, err := Apply(&model.Auth{Type: model.AuthBearer, Token: "token"}, values.evaluate, testMask)
		if err != nil || !reflect.DeepEqual(applied.Headers, []transport.Header{{Name: "Authorization", Value: "Bearer t0ken"}}) {
			t.Errorf("Apply() = %+v, %v", applied, err)
		}
	})

	t.Run("AUTH-006/SEC-012/an API key is sent in a header or the query and always masked", func(t *testing.T) {
		header, err := Apply(&model.Auth{Type: model.AuthAPIKey, Name: "X-Key", Value: "key", In: "header"}, values.evaluate, testMask)
		if err != nil || !reflect.DeepEqual(header.Headers, []transport.Header{{Name: "X-Key", Value: "k3y"}}) || !reflect.DeepEqual(header.Sensitive, []string{"k3y"}) {
			t.Errorf("header: Apply() = %+v, %v", header, err)
		}
		query, err := Apply(&model.Auth{Type: model.AuthAPIKey, Name: "X-Key", Value: "key", In: "query"}, values.evaluate, testMask)
		if err != nil || !reflect.DeepEqual(query.Query, []transport.Header{{Name: "X-Key", Value: "k3y"}}) || query.Headers != nil {
			t.Errorf("query: Apply() = %+v, %v", query, err)
		}
	})

	t.Run("AUTH-006/an API key needs a name", func(t *testing.T) {
		if _, err := Apply(&model.Auth{Type: model.AuthAPIKey, Name: "", Value: "key"}, values.evaluate, testMask); err == nil {
			t.Error("Apply() succeeded")
		}
	})

	t.Run("AUTH-001/AUTH-005/OAuth 2.0 Client Credentials are evaluated for the token request", func(t *testing.T) {
		authentication := &model.Auth{Type: model.AuthOAuth2ClientCredentials, TokenURL: "https://auth/token", ClientID: "id",
			ClientSecret: testSecret, Scope: "scope", ClientAuth: "basic", ExpiryMarginS: 45, RetryOn401: true,
			ExtraParams: []model.Header{{Name: "audience", Value: "shop", Enabled: true}, {Name: "off", Value: "x"}, {Name: "", Value: "x", Enabled: true}}}
		applied, err := Apply(authentication, values.evaluate, testMask)
		want := &ClientCredentials{tokenURL: "https://auth/token", clientID: "client id", clientSecret: "hunter2", scope: "read",
			extraParams: []transport.Header{{Name: "audience", Value: "shop"}}, clientAuth: "basic", margin: 45, retryOn401: true}
		if err != nil || !reflect.DeepEqual(applied.OAuth, want) || len(applied.Replacements) != 1 {
			t.Errorf("Apply() = %+v, %+v, %v", applied, applied.OAuth, err)
		}
		authentication.ClientAuth = "post"
		if posted, err := Apply(authentication, values.evaluate, testMask); err != nil || len(posted.Replacements) != 0 {
			t.Errorf("post: Apply() = %+v, %v", posted, err)
		}
	})

	t.Run("AUTH-007/the token URL must be absolute", func(t *testing.T) {
		relative := evaluator{"/token": "/token", "": ""}
		if _, err := Apply(&model.Auth{Type: model.AuthOAuth2ClientCredentials, TokenURL: "/token"}, relative.evaluate, testMask); err == nil {
			t.Error("Apply() succeeded")
		}
	})

	t.Run("AUTH-005/a field that cannot be evaluated fails the authentication", func(t *testing.T) {
		broken := "{{broken}}"
		cases := []*model.Auth{
			{Type: model.AuthBasic, Username: broken},
			{Type: model.AuthBasic, Username: "user", Password: broken},
			{Type: model.AuthBearer, Token: broken},
			{Type: model.AuthAPIKey, Name: broken},
			{Type: model.AuthAPIKey, Name: "X-Key", Value: broken},
			{Type: model.AuthOAuth2ClientCredentials, TokenURL: broken},
			{Type: model.AuthOAuth2ClientCredentials, TokenURL: "https://auth/token", ExtraParams: []model.Header{{Name: "p", Value: broken, Enabled: true}}},
		}
		for _, authentication := range cases {
			if _, err := Apply(authentication, values.evaluate, testMask); err == nil {
				t.Errorf("%+v: Apply() succeeded", authentication)
			}
		}
	})
}

func TestDescribe(t *testing.T) {
	workspace, err := model.NewWorkspace("auth")
	if err != nil {
		t.Fatal(err)
	}
	api, _ := workspace.AddAPI("Shop")
	request, _ := workspace.AddRequest(api.ID, "list")
	login, _ := workspace.AddChain(api.ID, "Login")

	t.Run("AUTH-014/the applied authentication and its origin are described", func(t *testing.T) {
		cases := []struct {
			authentication *model.Auth
			from           model.ULID
			want           string
		}{
			{nil, "", "Applied: No authentication"},
			{&model.Auth{Type: model.AuthBasic}, request.ID, "Applied: Basic authentication, defined here"},
			{&model.Auth{Type: model.AuthBearer}, api.ID, "Applied: Bearer token, inherited from the API Shop"},
			{&model.Auth{Type: model.AuthAPIKey}, api.ID, "Applied: API key, inherited from the API Shop"},
			{&model.Auth{Type: model.AuthOAuth2ClientCredentials}, "", "Applied: OAuth 2.0 Client Credentials"},
			{&model.Auth{Type: model.AuthChain, Chain: login.ID}, request.ID, "Applied: Value from the chain Login, defined here"},
		}
		for _, entry := range cases {
			if got := Describe(workspace, entry.authentication, entry.from, request.ID); got != entry.want {
				t.Errorf("Describe() = %q, want %q", got, entry.want)
			}
		}
	})
}

func TestTokenRequestFailures(t *testing.T) {
	client := transport.NewClient("test")
	key := TokenKey{API: testAPI, Environment: testBase}

	t.Run("AUTH-011/an unreachable token endpoint aborts the request", func(t *testing.T) {
		server := httptest.NewServer(http.NotFoundHandler())
		address := server.URL
		server.Close()
		credentials := &ClientCredentials{tokenURL: address + "/token", clientAuth: "basic"}
		_, _, err := Send(context.Background(), client, NewTokenCache(), key, transport.Request{Method: http.MethodGet, URL: address}, credentials)
		if err == nil || !strings.HasPrefix(err.Error(), "The access token cannot be obtained: ") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("AUTH-011/an answer without access token is reported with the response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Write([]byte(`{"token_type":"bearer"}`))
		}))
		defer server.Close()
		credentials := &ClientCredentials{tokenURL: server.URL + "/token", clientAuth: "basic"}
		_, _, err := Send(context.Background(), client, NewTokenCache(), key, transport.Request{Method: http.MethodGet, URL: server.URL}, credentials)
		var failed *TokenError
		if !errors.As(err, &failed) || failed.Error() != "The token endpoint returned no access token." || failed.Response.StatusCode != http.StatusOK {
			t.Errorf("error = %v", err)
		}
	})
}

func (values evaluator) evaluate(stored, what string) (string, error) {
	value, ok := values[stored]
	if !ok {
		return "", errors.New("cannot evaluate " + what)
	}
	return value, nil
}
