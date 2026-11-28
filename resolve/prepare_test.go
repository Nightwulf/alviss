package resolve

import (
	"encoding/json"
	"mime"
	"mime/multipart"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/template"
	"nightwulf.org/alviss/transport"
)

// sendFixture is a workspace with one API holding one request.
type sendFixture struct {
	workspace *model.Workspace
	api       *model.API
	request   *model.Request
	path      string
}

func TestPrepare(test *testing.T) {
	test.Run("HTTP-001/a custom method is kept", func(test *testing.T) {
		fixture := newSendFixture(test)
		prepared := fixture.prepare(test, model.RequestValues{Method: "PURGE", URL: "http://example.org/"}, nil)
		if prepared.Request.Method != "PURGE" {
			test.Errorf("method = %q", prepared.Request.Method)
		}
	})

	test.Run("HTTP-003/enabled query parameters are appended in their order and encoded", func(test *testing.T) {
		fixture := newSendFixture(test)
		prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/search?a=1", Query: []model.Header{
			{Name: "q", Value: "a b&c", Enabled: true},
			{Name: "off", Value: "x"},
			{Name: "", Value: "nameless", Enabled: true},
			{Name: "page", Value: "2", Enabled: true},
		}}, nil)
		if want := "http://example.org/search?a=1&q=a+b%26c&page=2"; prepared.Request.URL != want {
			test.Errorf("URL = %q, want %q", prepared.Request.URL, want)
		}
	})

	test.Run("HTTP-003/disabled headers are not sent and the order is kept", func(test *testing.T) {
		fixture := newSendFixture(test)
		prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/", Headers: []model.Header{
			{Name: "B", Value: "2", Enabled: true}, {Name: "Off", Value: "x"}, {Name: "A", Value: "1", Enabled: true},
		}}, nil)
		want := []transport.Header{{Name: "B", Value: "2"}, {Name: "A", Value: "1"}}
		if !reflect.DeepEqual(prepared.Request.Headers, want) {
			test.Errorf("headers = %v, want %v", prepared.Request.Headers, want)
		}
	})

	test.Run("HTTP-002/a relative URL is composed with the base URL of the active environment", func(test *testing.T) {
		fixture := newSendFixture(test)
		staging := fixture.environment(test, "staging")
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: "https://api.example.org/"})
		staging.Values.SetWorking(model.EnvironmentValues{BaseURL: "https://staging.example.org/v2"})
		cases := map[string]string{
			"/users":            "https://staging.example.org/v2/users",
			"users":             "https://staging.example.org/v2/users",
			"":                  "https://staging.example.org/v2",
			"?q=1":              "https://staging.example.org/v2?q=1",
			"https://other.org": "https://other.org",
		}
		for path, want := range cases {
			prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: path}, staging)
			if prepared.Request.URL != want {
				test.Errorf("URL for %q = %q, want %q", path, prepared.Request.URL, want)
			}
		}
		prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "/users"}, nil)
		if prepared.Request.URL != "https://api.example.org/users" {
			test.Errorf("URL in the base environment = %q", prepared.Request.URL)
		}
	})

	test.Run("HTTP-002/a relative URL without base URL is refused", func(test *testing.T) {
		fixture := newSendFixture(test)
		if _, err := fixture.tryPrepare(model.RequestValues{Method: "GET", URL: "/users"}, nil); err == nil || !strings.Contains(err.Error(), "no base URL") {
			test.Errorf("error = %v", err)
		}
	})

	test.Run("ENV-003/a value missing in the active environment is taken from the base environment", func(test *testing.T) {
		fixture := newSendFixture(test)
		staging := fixture.environment(test, "staging")
		fixture.variable(test, "version", "v1")
		host := fixture.variable(test, "host", "base.example.org")
		staging.Values.SetWorking(model.EnvironmentValues{Values: []model.Value{{Variable: model.Reference{ID: host.ID}, Value: "staging.example.org"}}})
		prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: fixture.stored(test, "https://{{env.host}}/{{env.version}}/items")}, staging)
		if prepared.Request.URL != "https://staging.example.org/v1/items" {
			test.Errorf("URL = %q", prepared.Request.URL)
		}
	})

	test.Run("TPL-001/templates in URL, query, headers and body are evaluated", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.variable(test, "token", "t0k3n")
		value := fixture.stored(test, "{{env.token}}")
		prepared := fixture.prepare(test, model.RequestValues{
			Method:  "POST",
			URL:     "http://example.org/" + value,
			Query:   []model.Header{{Name: "q", Value: value, Enabled: true}},
			Headers: []model.Header{{Name: "X-Token", Value: "Bearer " + value, Enabled: true}},
			Body:    model.Body{Type: model.BodyText, Lines: []string{"token " + value}},
		}, nil)
		body, _ := prepared.Body()
		if prepared.Request.URL != "http://example.org/t0k3n?q=t0k3n" || prepared.Request.Headers[0].Value != "Bearer t0k3n" || string(body) != "token t0k3n" {
			test.Errorf("request = %+v, body = %q", prepared.Request, body)
		}
	})

	test.Run("TPL-003/a value containing an expression is inserted literally", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.variable(test, "raw", "{{env.raw}}")
		prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/",
			Headers: []model.Header{{Name: "X", Value: fixture.stored(test, "{{env.raw}}"), Enabled: true}}}, nil)
		if prepared.Request.Headers[0].Value != "{{env.raw}}" {
			test.Errorf("header = %q", prepared.Request.Headers[0].Value)
		}
	})

	test.Run("TPL-004/substituted values in path and query are percent-encoded", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.variable(test, "name", "a b/c?d")
		value := fixture.stored(test, "{{env.name}}")
		prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/items/" + value + "?filter=" + value}, nil)
		if want := "http://example.org/items/a%20b%2Fc%3Fd?filter=a+b%2Fc%3Fd"; prepared.Request.URL != want {
			test.Errorf("URL = %q, want %q", prepared.Request.URL, want)
		}
	})

	test.Run("TPL-005/a value containing a quote inside a JSON string literal produces valid JSON", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.variable(test, "quote", `say "hi"`)
		fixture.variable(test, "count", "3")
		prepared := fixture.prepare(test, model.RequestValues{Method: "POST", URL: "http://example.org/", Body: model.Body{Type: model.BodyJSON, Lines: []string{
			"{", `  "text": "` + fixture.stored(test, "{{env.quote}}") + `",`, `  "count": ` + fixture.stored(test, "{{env.count}}"), "}",
		}}}, nil)
		body, _ := prepared.Body()
		var decoded map[string]any
		if err := json.Unmarshal(body, &decoded); err != nil || decoded["text"] != `say "hi"` || decoded["count"] != float64(3) {
			test.Errorf("body %q decodes to %v, %v", body, decoded, err)
		}
	})

	test.Run("TPL-006/form fields are form-encoded", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.variable(test, "value", "a b&c=d")
		prepared := fixture.prepare(test, model.RequestValues{Method: "POST", URL: "http://example.org/", Body: model.Body{Type: model.BodyFormURLEncoded, Fields: []model.Header{
			{Name: "first name", Value: fixture.stored(test, "{{env.value}}"), Enabled: true},
			{Name: "off", Value: "x"},
			{Name: "plain", Value: "1", Enabled: true},
		}}}, nil)
		body, _ := prepared.Body()
		if string(body) != "first+name=a+b%26c%3Dd&plain=1" {
			test.Errorf("body = %q", body)
		}
	})

	test.Run("TPL-007/a substituted header value with a line break is refused", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.variable(test, "evil", "x\r\nInjected: yes")
		_, err := fixture.tryPrepare(model.RequestValues{Method: "GET", URL: "http://example.org/",
			Headers: []model.Header{{Name: "X", Value: fixture.stored(test, "{{env.evil}}"), Enabled: true}}}, nil)
		if err == nil || !strings.Contains(err.Error(), "line break") {
			test.Errorf("error = %v", err)
		}
	})

	test.Run("TPL-008/a template with a syntax error is refused", func(test *testing.T) {
		fixture := newSendFixture(test)
		if _, err := fixture.tryPrepare(model.RequestValues{Method: "GET", URL: "http://example.org/{{env."}, nil); err == nil || !strings.Contains(err.Error(), "syntax error") {
			test.Errorf("error = %v", err)
		}
	})

	test.Run("TPL-009/undefined references and variables without value are refused", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.variable(test, "empty", "")
		unset, _ := fixture.workspace.AddVariable(fixture.api.ID, "unset")
		cases := map[string]string{
			"http://example.org/{{env.missing}}":                                                         "refers to nothing",
			"http://example.org/{{env.unset@" + string(unset.ID) + "}}":                                  "has no value",
			"http://example.org/{{env.gone@01JDX3K7Q4N9V8R2T6W5Y1Z0AZ}}":                                 "refers to nothing",
			"http://example.org/{{ref.nothing@01JDX3K7Q4N9V8R2T6W5Y1Z0AY.x@01JDX3K7Q4N9V8R2T6W5Y1Z0AX}}": "refers to nothing",
			"http://example.org/{{secret.none}}":                                                         "refers to nothing",
		}
		for url, want := range cases {
			if _, err := fixture.tryPrepare(model.RequestValues{Method: "GET", URL: url}, nil); err == nil || !strings.Contains(err.Error(), want) {
				test.Errorf("error for %q = %v, want %q", url, err, want)
			}
		}
		prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/x" + fixture.stored(test, "{{env.empty}}")}, nil)
		if prepared.Request.URL != "http://example.org/x" {
			test.Errorf("an empty value is a value: %q", prepared.Request.URL)
		}
	})

	test.Run("HTTP-004/HTTP-006/the Content-Type follows the body type", func(test *testing.T) {
		fixture := newSendFixture(test)
		cases := map[string]string{
			model.BodyJSON: contentTypeJSON, model.BodyXML: contentTypeXML, model.BodyText: contentTypeText,
			model.BodyFormURLEncoded: contentTypeForm, model.BodyMultipart: "multipart/form-data", model.BodyNone: "",
		}
		for bodyType, want := range cases {
			prepared := fixture.prepare(test, model.RequestValues{Method: "POST", URL: "http://example.org/", Body: model.Body{Type: bodyType, Lines: []string{"x"}}}, nil)
			got := headerValue(prepared.Request.Headers, "Content-Type")
			if !strings.HasPrefix(got, want) || (want == "" && got != "") {
				test.Errorf("Content-Type for %s = %q, want %q", bodyType, got, want)
			}
		}
	})

	test.Run("HTTP-006/an explicit Content-Type of the request is not overwritten", func(test *testing.T) {
		fixture := newSendFixture(test)
		prepared := fixture.prepare(test, model.RequestValues{Method: "POST", URL: "http://example.org/",
			Headers: []model.Header{{Name: "content-type", Value: "application/vnd.example+json", Enabled: true}},
			Body:    model.Body{Type: model.BodyJSON, Lines: []string{"{}"}}}, nil)
		if len(prepared.Request.Headers) != 1 || prepared.Request.Headers[0].Value != "application/vnd.example+json" {
			test.Errorf("headers = %v", prepared.Request.Headers)
		}
	})

	test.Run("HTTP-004/HTTP-005/multipart and binary bodies read files relative to the workspace file", func(test *testing.T) {
		fixture := newSendFixture(test)
		directory := filepath.Dir(fixture.path)
		os.MkdirAll(filepath.Join(directory, "files"), 0o755)
		os.WriteFile(filepath.Join(directory, "files", "data.bin"), []byte{0, 1, 2}, 0o644)
		prepared := fixture.prepare(test, model.RequestValues{Method: "PUT", URL: "http://example.org/", Body: model.Body{Type: model.BodyBinary, Path: "files/data.bin"}}, nil)
		if body, err := prepared.Body(); err != nil || string(body) != "\x00\x01\x02" || headerValue(prepared.Request.Headers, "Content-Type") != contentTypeBinary {
			test.Errorf("binary body = %q, %v", body, err)
		}
		fixture.variable(test, "note", "hello")
		prepared = fixture.prepare(test, model.RequestValues{Method: "POST", URL: "http://example.org/", Body: model.Body{Type: model.BodyMultipart, Parts: []model.Part{
			{Name: "note", Kind: model.PartText, Value: fixture.stored(test, "{{env.note}}"), Enabled: true},
			{Name: "upload", Kind: model.PartFile, Path: "files/data.bin", ContentType: "image/png", Enabled: true},
			{Name: "off", Kind: model.PartText, Value: "x"},
		}}}, nil)
		body, err := prepared.Body()
		if err != nil {
			test.Fatal(err)
		}
		_, parameters, _ := mime.ParseMediaType(headerValue(prepared.Request.Headers, "Content-Type"))
		reader := multipart.NewReader(strings.NewReader(string(body)), parameters["boundary"])
		form, err := reader.ReadForm(1 << 20)
		if err != nil {
			test.Fatal(err)
		}
		if form.Value["note"][0] != "hello" || len(form.Value["off"]) != 0 || form.File["upload"][0].Filename != "data.bin" ||
			form.File["upload"][0].Header.Get("Content-Type") != "image/png" {
			test.Errorf("form = %+v %+v", form.Value, form.File)
		}
	})

	test.Run("ENV-011/ENV-012/headers of the active environment are sent", func(test *testing.T) {
		fixture := newSendFixture(test)
		staging := fixture.environment(test, "staging")
		fixture.variable(test, "tenant", "acme")
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{
			Values:  fixture.api.BaseEnvironment.Values.Working().Values,
			Headers: []model.Header{{Name: "X-Tenant", Value: fixture.stored(test, "{{env.tenant}}"), Enabled: true}, {Name: "X-Stage", Value: "base", Enabled: true}},
		})
		staging.Values.SetWorking(model.EnvironmentValues{Headers: []model.Header{{Name: "X-Stage", Value: "staging", Enabled: true}}})
		prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/"}, staging)
		want := []transport.Header{{Name: "X-Tenant", Value: "acme"}, {Name: "X-Stage", Value: "staging"}}
		if !reflect.DeepEqual(prepared.Request.Headers, want) {
			test.Errorf("headers = %v, want %v", prepared.Request.Headers, want)
		}
	})

	test.Run("HTTP-022/HTTP-023/inherited headers are sent unless suppressed", func(test *testing.T) {
		fixture := newSendFixture(test)
		fixture.api.Values.SetWorking(model.APIValues{Headers: []model.Header{{Name: "Accept", Value: "application/json", Enabled: true}, {Name: "X-Trace", Value: "1", Enabled: true}}})
		prepared := fixture.prepare(test, model.RequestValues{Method: "GET", URL: "http://example.org/", SuppressHeaders: []string{"x-trace"},
			Headers: []model.Header{{Name: "accept", Value: "text/plain", Enabled: true}}}, nil)
		if want := []transport.Header{{Name: "accept", Value: "text/plain"}}; !reflect.DeepEqual(prepared.Request.Headers, want) {
			test.Errorf("headers = %v, want %v", prepared.Request.Headers, want)
		}
	})
}

func TestRelativePath(test *testing.T) {
	test.Run("HTTP-005/file paths are stored relative to the workspace file", func(test *testing.T) {
		cases := map[string]string{
			"/work/api/files/data.bin": "files/data.bin",
			"/work/other/data.bin":     "../other/data.bin",
			"/work/api/data.bin":       "data.bin",
		}
		for path, want := range cases {
			if got := RelativePath("/work/api/workspace.json", path); got != want {
				test.Errorf("RelativePath(%q) = %q, want %q", path, got, want)
			}
		}
	})
}

func newSendFixture(test *testing.T) *sendFixture {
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
	return &sendFixture{workspace: workspace, api: api, request: request, path: filepath.Join(test.TempDir(), "workspace.json")}
}

func (fixture *sendFixture) environment(test *testing.T, name string) *model.Environment {
	test.Helper()
	environment, err := fixture.workspace.AddEnvironment(fixture.api.ID, name)
	if err != nil {
		test.Fatal(err)
	}
	return environment
}

// variable declares a variable with value in the base environment.
func (fixture *sendFixture) variable(test *testing.T, name, value string) *model.Declaration {
	test.Helper()
	declaration, err := fixture.workspace.AddVariable(fixture.api.ID, name)
	if err != nil {
		test.Fatal(err)
	}
	values := fixture.api.BaseEnvironment.Values.Working()
	values.Values = append(values.Values, model.Value{Variable: model.Reference{Name: name, ID: declaration.ID}, Value: value})
	fixture.api.BaseEnvironment.Values.SetWorking(values)
	return declaration
}

// stored converts a template in display form into storage form.
func (fixture *sendFixture) stored(test *testing.T, display string) string {
	test.Helper()
	stored := template.ToStorage(display, fixture.refs(nil).Lookup)
	if _, err := template.Parse(stored, template.Storage); err != nil {
		test.Fatalf("%q cannot be stored: %v", display, err)
	}
	return stored
}

func (fixture *sendFixture) refs(environment *model.Environment) *References {
	if environment == nil {
		environment = fixture.api.BaseEnvironment
	}
	return NewReferences(fixture.workspace, fixture.api, environment, noSecrets)
}

func (fixture *sendFixture) tryPrepare(values model.RequestValues, environment *model.Environment) (Outgoing, error) {
	fixture.request.Values.SetWorking(values)
	return Prepare(fixture.workspace, fixture.request, fixture.refs(environment), fixture.path)
}

func (fixture *sendFixture) prepare(test *testing.T, values model.RequestValues, environment *model.Environment) Outgoing {
	test.Helper()
	prepared, err := fixture.tryPrepare(values, environment)
	if err != nil {
		test.Fatalf("prepare(%+v) error = %v", values, err)
	}
	return prepared
}

func headerValue(headers []transport.Header, name string) string {
	for _, header := range headers {
		if strings.EqualFold(header.Name, name) {
			return header.Value
		}
	}
	return ""
}

// noSecrets is a secret source without values.
func noSecrets(*model.API, *model.Environment, *model.Declaration) (string, bool, error) {
	return "", false, nil
}
