package resolve

import (
	"testing"

	"nightwulf.org/alviss/model"
)

func TestComposedURL(test *testing.T) {
	test.Run("HTTP-002/the composed URL joins base URL and path with values resolved and secrets masked", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: "http://192.168.1.9:8080"})
		fixture.variable(test, "version", "v1")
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
				stored = fixture.stored(test, path)
			}
			fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: stored})
			if got := ComposedURL(fixture.request, refs, fixture.path); got != want {
				test.Errorf("ComposedURL(%q) = %q, want %q", path, got, want)
			}
		}
	})

	test.Run("SEC-012/an API key sent as query parameter is shown masked in the composed URL", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: "http://192.168.1.9:8080"})
		fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "/live",
			Auth: &model.Auth{Type: model.AuthAPIKey, Name: "api_key", Value: "k3y-v4lu3", In: "query"}})
		refs := NewReferences(fixture.workspace, fixture.api, fixture.api.BaseEnvironment, maskedSecrets)
		if got := ComposedURL(fixture.request, refs, fixture.path); got != "http://192.168.1.9:8080/live?api_key="+SecretMask {
			test.Errorf("ComposedURL() = %q", got)
		}
	})
}

// maskedSecrets is a secret source in which every secret has a value.
func maskedSecrets(*model.API, *model.Environment, *model.Declaration) (string, bool, error) {
	return SecretMask, true, nil
}
