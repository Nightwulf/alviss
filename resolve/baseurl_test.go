package resolve

import (
	"testing"

	"nightwulf.org/alviss/model"
)

func TestCompleteBaseURL(t *testing.T) {
	t.Run("ENV-015/a base URL without scheme is completed depending on its host", func(t *testing.T) {
		cases := map[string]string{
			"localhost":                    "http://localhost",
			"api.localhost":                "http://api.localhost",
			"nas.local":                    "http://nas.local",
			"router.lan/admin":             "http://router.lan/admin",
			"printer.home.arpa":            "http://printer.home.arpa",
			"NAS.LOCAL.":                   "http://NAS.LOCAL.",
			"127.0.0.1":                    "http://127.0.0.1",
			"192.168.1.4:8100":             "http://192.168.1.4:8100",
			"10.0.0.1":                     "http://10.0.0.1",
			"172.20.0.1":                   "http://172.20.0.1",
			"[::1]":                        "http://[::1]",
			"[fd00::1]:8080":               "http://[fd00::1]:8080",
			"[fe80::1%25eth0]":             "http://[fe80::1%25eth0]",
			"[::ffff:192.168.1.1]":         "http://[::ffff:192.168.1.1]",
			"user@nas.local:8080?x#y":      "http://user@nas.local:8080?x#y",
			"api.example.org":              "https://api.example.org",
			"localhost.example.org":        "https://localhost.example.org",
			"203.0.113.10":                 "https://203.0.113.10",
			"172.32.0.1":                   "https://172.32.0.1",
			"169.254.1.1":                  "https://169.254.1.1",
			"[2001:db8::1]":                "https://[2001:db8::1]",
			"api.example.org:8443/v2/base": "https://api.example.org:8443/v2/base",
			"  api.example.org  ":          "https://api.example.org",
		}
		for text, want := range cases {
			if got := CompleteBaseURL(text); got != want {
				t.Errorf("CompleteBaseURL(%q) = %q, want %q", text, got, want)
			}
		}
	})

	t.Run("ENV-015/empty values, values with scheme or template expression and values without valid host stay unchanged", func(t *testing.T) {
		for _, text := range []string{"", "  ", "{{env.host}}/api", "{{env.scheme}}://example.org", "ftp://host", "HTTPS://example.org", "http://localhost", ":8080/x", "/api",
			"foo", "foo.", "foo:8080/api", ".org", "api..example.org", "[fd00::1", "[zz]", "%zz"} {
			if got := CompleteBaseURL(text); got != text {
				t.Errorf("CompleteBaseURL(%q) = %q", text, got)
			}
		}
	})
}

func TestBaseURLProblem(t *testing.T) {
	t.Run("ENV-016/ENV-017/a base URL without http or https scheme has a problem", func(t *testing.T) {
		const problem = "The base URL must start with http:// or https://."
		cases := map[string]string{
			"":                    "",
			"{{env.host}}/api":    "",
			"https://example.org": "",
			"HTTP://localhost":    "",
			"ftp://host":          problem,
			"example.org":         problem,
			"localhost:8080":      problem,
			"foo":                 "The base URL needs a host such as api.example.org, localhost or an IP address.",
		}
		for text, want := range cases {
			if got := BaseURLProblem(text); got != want {
				t.Errorf("BaseURLProblem(%q) = %q, want %q", text, got, want)
			}
		}
	})
}

func TestIsHTTPURL(t *testing.T) {
	t.Run("HTTP-024/only absolute http and https URLs are accepted", func(t *testing.T) {
		cases := map[string]bool{
			"http://localhost/x":  true,
			"HTTPS://example.org": true,
			"ftp://host/x":        false,
			"example.org/x":       false,
			"http://":             false,
			"http://[::1":         false,
		}
		for address, want := range cases {
			if got := IsHTTPURL(address); got != want {
				t.Errorf("IsHTTPURL(%q) = %v", address, got)
			}
		}
	})
}

func TestInvalidBaseURLRefused(t *testing.T) {
	t.Run("HTTP-024/a composed URL that is not an absolute http or https URL refuses the request and names the environment", func(t *testing.T) {
		fixture := newSendFixture(t)
		staging := fixture.environment(t, "staging")
		fixture.variable(t, "host", "example.org")
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: "ftp://example.org", Values: fixture.api.BaseEnvironment.Values.Working().Values})
		request := model.RequestValues{Method: "GET", URL: "/orders"}
		cases := []struct {
			name, baseURL string
			environment   *model.Environment
			want          string
		}{
			{"active environment without scheme", "staging.example.org", staging,
				"The base URL staging.example.org of the environment staging is not an absolute http or https URL."},
			{"template resolving to no scheme", fixture.stored(t, "{{env.host}}/v1"), staging,
				"The base URL example.org/v1 of the environment staging is not an absolute http or https URL."},
			{"fallback to the base environment", "", staging,
				"The base URL ftp://example.org of the base environment is not an absolute http or https URL."},
		}
		for _, test := range cases {
			staging.Values.SetWorking(model.EnvironmentValues{BaseURL: test.baseURL})
			if _, err := fixture.tryPrepare(request, test.environment); err == nil || err.Error() != test.want {
				t.Errorf("%s: error = %v", test.name, err)
			}
		}
		if err := fixture.workspace.RenameEnvironment(fixture.api.BaseEnvironment.ID, "Defaults"); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.tryPrepare(request, nil); err == nil ||
			err.Error() != "The base URL ftp://example.org of the base environment Defaults is not an absolute http or https URL." {
			t.Errorf("renamed base environment: error = %v", err)
		}
	})

	t.Run("HTTP-024/an absolute request URL with another scheme is refused", func(t *testing.T) {
		fixture := newSendFixture(t)
		if _, err := fixture.tryPrepare(model.RequestValues{Method: "GET", URL: "ftp://example.org/file"}, nil); err == nil ||
			err.Error() != "The URL ftp://example.org/file must start with http:// or https://." {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("HTTP-024/a completed base URL is sent", func(t *testing.T) {
		fixture := newSendFixture(t)
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: CompleteBaseURL("192.168.1.4:8100")})
		prepared := fixture.prepare(t, model.RequestValues{Method: "GET", URL: "/orders"}, nil)
		if prepared.Request.URL != "http://192.168.1.4:8100/orders" {
			t.Errorf("URL = %q", prepared.Request.URL)
		}
	})
}
