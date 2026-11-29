package resolve

import (
	"encoding/base64"
	"testing"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/transport"
)

func TestAuthentication(t *testing.T) {
	t.Run("AUTH-001/AUTH-002/AUTH-003/the request uses its own configuration or the nearest ancestor's", func(t *testing.T) {
		fixture := newSendFixture(t)
		fixture.api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthBearer, Token: "api-token"}})
		group, _ := fixture.workspace.AddGroup(fixture.api.ID, "group")
		request, _ := fixture.workspace.AddRequest(group.ID, "nested")
		fixture.request = request
		prepared := fixture.prepare(t, model.RequestValues{Method: "GET", URL: "http://example.org/"}, nil)
		if got := headerValue(prepared.Request.Headers, "Authorization"); got != "Bearer api-token" {
			t.Errorf("inherited from the API: %q", got)
		}
		group.Values.SetWorking(model.GroupValues{Auth: &model.Auth{Type: model.AuthBasic, Username: "user", Password: "pass"}})
		prepared = fixture.prepare(t, model.RequestValues{Method: "GET", URL: "http://example.org/"}, nil)
		if got := headerValue(prepared.Request.Headers, "Authorization"); got != "Basic "+base64.StdEncoding.EncodeToString([]byte("user:pass")) {
			t.Errorf("inherited from the group: %q", got)
		}
		prepared = fixture.prepare(t, model.RequestValues{Method: "GET", URL: "http://example.org/", Auth: &model.Auth{Type: model.AuthBearer, Token: "own"}}, nil)
		if got := headerValue(prepared.Request.Headers, "Authorization"); got != "Bearer own" {
			t.Errorf("own configuration: %q", got)
		}
	})

	t.Run("AUTH-004/no authentication stops inheritance", func(t *testing.T) {
		fixture := newSendFixture(t)
		fixture.api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthBearer, Token: "api-token"}})
		prepared := fixture.prepare(t, model.RequestValues{Method: "GET", URL: "http://example.org/", Auth: &model.Auth{Type: model.AuthNone}}, nil)
		if transport.HasHeader(prepared.Request.Headers, "Authorization") {
			t.Errorf("headers = %v", prepared.Request.Headers)
		}
	})

	t.Run("AUTH-005/credentials differ per environment through templates", func(t *testing.T) {
		fixture := newSendFixture(t)
		staging := fixture.environment(t, "staging")
		token := fixture.variable(t, "token", "base-token")
		staging.Values.SetWorking(model.EnvironmentValues{Values: []model.Value{{Variable: model.Reference{ID: token.ID}, Value: "staging-token"}}})
		fixture.api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthBearer, Token: fixture.stored(t, "{{env.token}}")}})
		for environment, want := range map[*model.Environment]string{nil: "Bearer base-token", staging: "Bearer staging-token"} {
			prepared := fixture.prepare(t, model.RequestValues{Method: "GET", URL: "http://example.org/"}, environment)
			if got := headerValue(prepared.Request.Headers, "Authorization"); got != want {
				t.Errorf("Authorization = %q, want %q", got, want)
			}
		}
	})

	t.Run("AUTH-006/an API key is sent as header or query parameter", func(t *testing.T) {
		fixture := newSendFixture(t)
		header := fixture.prepare(t, model.RequestValues{Method: "GET", URL: "http://example.org/x?a=1",
			Auth: &model.Auth{Type: model.AuthAPIKey, Name: "X-API-Key", Value: "k 1", In: "header"}}, nil)
		if got := headerValue(header.Request.Headers, "X-API-Key"); got != "k 1" || header.Request.URL != "http://example.org/x?a=1" {
			t.Errorf("header: %v %q", header.Request.Headers, header.Request.URL)
		}
		query := fixture.prepare(t, model.RequestValues{Method: "GET", URL: "http://example.org/x?a=1",
			Auth: &model.Auth{Type: model.AuthAPIKey, Name: "api_key", Value: "k 1", In: "query"}}, nil)
		if query.Request.URL != "http://example.org/x?a=1&api_key=k+1" || len(query.Request.Headers) != 0 {
			t.Errorf("query: %v %q", query.Request.Headers, query.Request.URL)
		}
	})
}
