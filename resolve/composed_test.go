package resolve

import (
	"testing"

	"nightwulf.org/alviss/model"
)

func TestComposedURL(t *testing.T) {
	t.Run("HTTP-002/the composed URL joins base URL and path with values resolved and secrets masked", func(t *testing.T) {
		fixture := newSendFixture(t)
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: "http://192.168.1.9:8080"})
		fixture.variable(t, "version", "v1")
		fixture.workspace.AddSecret(fixture.api.ID, "password")
		cases := map[string]string{
			"/live":                         "http://192.168.1.9:8080/live",
			"/live/{{env.version}}":         "http://192.168.1.9:8080/live/v1",
			"/live?key={{secret.password}}": "http://192.168.1.9:8080/live?key=" + SecretMask,
			"/live/{{env.unknown}}":         "http://192.168.1.9:8080/live/{{env.unknown}}",
			"https://other.org/x":           "https://other.org/x",
		}
		refs := NewReferences(fixture.workspace, fixture.api, fixture.api.BaseEnvironment, maskedSecrets)
		for path, want := range cases {
			stored := path
			if path != "/live/{{env.unknown}}" {
				stored = fixture.stored(t, path)
			}
			fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: stored})
			if got, complete := ComposedURL(fixture.request, refs, fixture.path); got != want || !complete {
				t.Errorf("ComposedURL(%q) = %q, %v, want %q", path, got, complete, want)
			}
		}
	})

	t.Run("SEC-012/an API key sent as query parameter is shown masked in the composed URL", func(t *testing.T) {
		fixture := newSendFixture(t)
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: "http://192.168.1.9:8080"})
		fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "/live",
			Auth: &model.Auth{Type: model.AuthAPIKey, Name: "api_key", Value: "k3y-v4lu3", In: "query"}})
		refs := NewReferences(fixture.workspace, fixture.api, fixture.api.BaseEnvironment, maskedSecrets)
		if got, _ := ComposedURL(fixture.request, refs, fixture.path); got != "http://192.168.1.9:8080/live?api_key="+SecretMask {
			t.Errorf("ComposedURL() = %q", got)
		}
	})

	t.Run("HTTP-025/a composed URL that is not an absolute http or https URL is incomplete", func(t *testing.T) {
		fixture := newSendFixture(t)
		refs := NewReferences(fixture.workspace, fixture.api, fixture.api.BaseEnvironment, maskedSecrets)
		cases := map[string]string{
			"staging.example.org": "/live",
			"ftp://example.org":   "/live",
			"{{env.unknown}}":     "/live",
			"":                    "/live",
		}
		for baseURL, want := range cases {
			fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: baseURL})
			fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "/live"})
			if got, complete := ComposedURL(fixture.request, refs, fixture.path); got != want || complete {
				t.Errorf("base URL %q: ComposedURL() = %q, %v", baseURL, got, complete)
			}
		}
		fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "ftp://example.org/x"})
		if got, complete := ComposedURL(fixture.request, refs, fixture.path); got != "ftp://example.org/x" || complete {
			t.Errorf("absolute ftp URL: ComposedURL() = %q, %v", got, complete)
		}
	})
}

// maskedSecrets is a secret source in which every secret has a value.
func maskedSecrets(*model.API, *model.Environment, *model.Declaration) (string, bool, error) {
	return SecretMask, true, nil
}
