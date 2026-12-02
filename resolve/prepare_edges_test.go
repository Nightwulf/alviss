package resolve

import (
	"errors"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/transport"
)

func TestPrepareErrors(t *testing.T) {
	broken := "{{bad"
	undefined := "{{env.nope}}"

	t.Run("TPL-008/TPL-009/templates that cannot be evaluated refuse the request", func(t *testing.T) {
		cases := map[string]model.RequestValues{
			"query":      {Method: "GET", URL: "http://example.org/", Query: []model.Header{{Name: "q", Value: undefined, Enabled: true}}},
			"header":     {Method: "GET", URL: "http://example.org/", Headers: []model.Header{{Name: "X", Value: broken, Enabled: true}}},
			"text body":  {Method: "POST", URL: "http://example.org/", Body: model.Body{Type: model.BodyText, Lines: []string{undefined}}},
			"form field": {Method: "POST", URL: "http://example.org/", Body: model.Body{Type: model.BodyFormURLEncoded, Fields: []model.Header{{Name: "f", Value: undefined, Enabled: true}}}},
			"text part":  {Method: "POST", URL: "http://example.org/", Body: model.Body{Type: model.BodyMultipart, Parts: []model.Part{{Name: "p", Kind: model.PartText, Value: undefined, Enabled: true}}}},
			"URL":        {Method: "GET", URL: undefined},
			"auth":       {Method: "GET", URL: "http://example.org/", Auth: &model.Auth{Type: model.AuthBearer, Token: undefined}},
			"no method":  {URL: "http://example.org/"},
			"no URL":     {Method: "GET", URL: " "},
			"binary":     {Method: "PUT", URL: "http://example.org/", Body: model.Body{Type: model.BodyBinary}},
			"file part":  {Method: "POST", URL: "http://example.org/", Body: model.Body{Type: model.BodyMultipart, Parts: []model.Part{{Name: "p", Kind: model.PartFile, Enabled: true}}}},
		}
		for name, values := range cases {
			fixture := newSendFixture(t)
			if _, err := fixture.tryPrepare(values, nil); err == nil {
				t.Errorf("%s: Prepare() succeeded", name)
			}
		}
	})

	t.Run("HTTP-002/a base URL that cannot be evaluated or is not absolute refuses the request", func(t *testing.T) {
		for _, baseURL := range []string{broken, undefined, "relative/"} {
			fixture := newSendFixture(t)
			fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: baseURL})
			if _, err := fixture.tryPrepare(model.RequestValues{Method: "GET", URL: "/path"}, nil); err == nil {
				t.Errorf("%q: Prepare() succeeded", baseURL)
			}
		}
	})

	t.Run("SEC-006/a secret store failing while the URL is joined refuses the request", func(t *testing.T) {
		fixture := newSendFixture(t)
		password, err := fixture.workspace.AddSecret(fixture.api.ID, "password")
		if err != nil {
			t.Fatal(err)
		}
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: "http://example.org"})
		calls := 0
		refs := NewReferences(fixture.workspace, fixture.api, fixture.api.BaseEnvironment, func(*model.API, *model.Environment, *model.Declaration) (string, bool, error) {
			calls++
			if calls > 1 {
				return "", false, errors.New("locked")
			}
			return "value", true, nil
		})
		fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "/{{secret.password@" + string(password.ID) + "}}"})
		if _, err := Prepare(fixture.workspace, fixture.request, refs, fixture.path); err == nil || !strings.Contains(err.Error(), "locked") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("HTTP-005/a missing file of a part is reported when the body is read", func(t *testing.T) {
		fixture := newSendFixture(t)
		prepared := fixture.prepare(t, model.RequestValues{Method: "POST", URL: "http://example.org/", Body: model.Body{Type: model.BodyMultipart,
			Parts: []model.Part{{Name: "p", Kind: model.PartFile, Path: "/nonexistent/file.bin", Enabled: true}}}}, nil)
		if _, err := prepared.Body(); err == nil {
			t.Error("Body() succeeded")
		}
	})
}

func TestComposedURLError(t *testing.T) {
	t.Run("HTTP-002/a URL that cannot be composed is shown as written", func(t *testing.T) {
		fixture := newSendFixture(t)
		fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "/path"})
		if got, complete := ComposedURL(fixture.request, fixture.refs(nil), fixture.path); got != "/path" || complete {
			t.Errorf("ComposedURL() = %q, %v", got, complete)
		}
	})
}

func TestPaths(t *testing.T) {
	t.Run("HTTP-005/a path that cannot be made relative is kept", func(t *testing.T) {
		if got := RelativePath("workspace.json", "/abs/file.bin"); got != "/abs/file.bin" {
			t.Errorf("RelativePath() = %q", got)
		}
	})

	t.Run("HTTP-005/absolute paths are used as they are", func(t *testing.T) {
		work := preparation{directory: "/workspace"}
		if got := work.file("/abs/file.bin"); got != "/abs/file.bin" {
			t.Errorf("file() = %q", got)
		}
	})
}

func TestAppendQueryAfterSeparator(t *testing.T) {
	t.Run("TPL-004/parameters follow a trailing separator directly", func(t *testing.T) {
		for _, address := range []string{"http://example.org/?", "http://example.org/?a=1&"} {
			if got := appendQuery(address, []transport.Header{{Name: "b", Value: "2"}}); got != address+"b=2" {
				t.Errorf("appendQuery(%q) = %q", address, got)
			}
		}
	})
}

func TestSafeMethod(t *testing.T) {
	t.Run("ENV-009/only GET, HEAD and OPTIONS are safe in any spelling", func(t *testing.T) {
		for method, want := range map[string]bool{"get": true, "HEAD": true, "Options": true, "POST": false, "PURGE": false} {
			if got := SafeMethod(method); got != want {
				t.Errorf("SafeMethod(%q) = %v", method, got)
			}
		}
	})
}
