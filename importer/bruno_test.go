package importer

import (
	"archive/zip"
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

func TestBruno(t *testing.T) {
	data, err := os.ReadFile("testdata/bruno.yml")
	if err != nil {
		t.Fatal(err)
	}
	result, err := Bruno(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	api := result.APIs[0]
	refs := displayForm(api)
	values := func(environment *model.Environment) map[string]string {
		found := map[string]string{}
		for _, value := range environment.Values.Saved().Values {
			found[value.Variable.Name] = value.Value
		}
		return found
	}

	t.Run("XCH-011/the collection becomes an API with its headers, authentication and variables", func(t *testing.T) {
		saved := api.Values.Saved()
		if api.Name != "Shop" || len(saved.Headers) != 1 || refs(saved.Headers[0].Value) != "{{env.shared}}" ||
			saved.Auth == nil || refs(saved.Auth.Token) != "{{env.token}}" {
			t.Errorf("API = %s, values = %+v", api.Name, saved)
		}
		if base := values(api.BaseEnvironment); !reflect.DeepEqual(base, map[string]string{"api_version": "v1"}) {
			t.Errorf("base = %v", base)
		}
	})

	t.Run("XCH-011/environments become environments, extended ones included", func(t *testing.T) {
		var names []string
		for _, environment := range api.Environments {
			names = append(names, environment.Name)
		}
		if !reflect.DeepEqual(names, []string{"base", "staging", "broken"}) {
			t.Fatalf("environments = %v", names)
		}
		want := map[string]string{"host": "https://staging.example.org", "shared": "from base", "count": "3", "choice": "second"}
		if staging := values(api.Environments[1]); !reflect.DeepEqual(staging, want) {
			t.Errorf("staging = %v", staging)
		}
	})

	t.Run("XCH-011/folders become groups with headers and authentication, items in their order", func(t *testing.T) {
		var top []string
		for _, item := range api.Items {
			top = append(top, item.ItemName())
		}
		want := []string{"Orders", "form", "upload", "binary", "no file selected", "variants", "sparql", "unknown body", "api key header",
			"api key query", "oauth", "oauth basic", "oauth password", "digest", "expressions", "form 2"}
		if !reflect.DeepEqual(top, want) {
			t.Errorf("items = %v", top)
		}
		orders := api.Items[0].(*model.Group)
		saved := orders.Values.Saved()
		if len(saved.Headers) != 1 || saved.Auth == nil || saved.Auth.Type != model.AuthBasic || refs(saved.Auth.Username) != "{{env.user}}" {
			t.Errorf("orders = %+v", saved)
		}
		if orders.Items[0].ItemName() != "create order" || orders.Items[1].ItemName() != "list orders" {
			t.Errorf("order of requests = %s, %s", orders.Items[0].ItemName(), orders.Items[1].ItemName())
		}
	})

	t.Run("XCH-008/XCH-011/requests keep URL, parameters, headers, bodies and timeout", func(t *testing.T) {
		list := find(api, "list orders").Values.Saved()
		if list.Method != "GET" || refs(list.URL) != "{{env.host}}/{{env.api_version}}/orders/open" || list.TimeoutMS != 5000 || list.Auth != nil {
			t.Errorf("list = %+v", list)
		}
		if len(list.Query) != 2 || refs(list.Query[0].Value) != "{{env.count}}" || list.Query[1].Enabled || len(list.Headers) != 2 || list.Headers[1].Enabled {
			t.Errorf("query = %+v, headers = %+v", list.Query, list.Headers)
		}
		create := find(api, "create order").Values.Saved()
		if create.Body.Type != model.BodyJSON || refs(strings.Join(create.Body.Lines, "\n")) != "{\n  \"count\": {{env.count}}\n}" ||
			create.Auth == nil || create.Auth.Type != model.AuthNone {
			t.Errorf("create = %+v", create)
		}
		form := find(api, "form").Values.Saved().Body
		if form.Type != model.BodyFormURLEncoded || len(form.Fields) != 2 || form.Fields[1].Enabled {
			t.Errorf("form = %+v", form)
		}
		upload := find(api, "upload").Values.Saved().Body
		wantParts := []model.Part{{Name: "note", Kind: model.PartText, Value: "hello", ContentType: "text/plain", Enabled: true},
			{Name: "file", Kind: model.PartFile, Path: "/tmp/fake/a.bin"}}
		if !reflect.DeepEqual(upload.Parts, wantParts) {
			t.Errorf("upload = %+v", upload.Parts)
		}
		if binary := find(api, "binary").Values.Saved().Body; binary.Type != model.BodyBinary || binary.Path != "/tmp/fake/payload.bin" {
			t.Errorf("binary = %+v", binary)
		}
		if binary := find(api, "no file selected").Values.Saved().Body; binary.Type != model.BodyBinary || binary.Path != "" {
			t.Errorf("no file = %+v", binary)
		}
		if variants := find(api, "variants").Values.Saved().Body; variants.Type != model.BodyXML || !reflect.DeepEqual(variants.Lines, []string{"<a/>"}) {
			t.Errorf("variants = %+v", variants)
		}
		if sparql := find(api, "sparql").Values.Saved().Body; sparql.Type != model.BodyText {
			t.Errorf("sparql = %+v", sparql)
		}
		if unknown := find(api, "unknown body").Values.Saved().Body; unknown.Type != model.BodyNone {
			t.Errorf("unknown = %+v", unknown)
		}
		if expressions := find(api, "expressions").Values.Saved(); expressions.Method != "GET" ||
			expressions.URL != `https://shop.example.org/\{{process.env.SECRET}}/\{{$randomInt}}` {
			t.Errorf("expressions = %+v", expressions)
		}
	})

	t.Run("XCH-011/supported authentications are converted", func(t *testing.T) {
		cases := map[string]model.Auth{
			"api key query": {Type: model.AuthAPIKey, Name: "key", Value: "fake", In: "query"},
			"oauth": {Type: model.AuthOAuth2ClientCredentials, TokenURL: "https://auth.example.org/token", ClientID: "client",
				ClientSecret: "fake-secret", Scope: "read", ClientAuth: "post", ExpiryMarginS: model.DefaultExpiryMarginS,
				ExtraParams: []model.Header{{Name: "audience", Value: "shop", Enabled: true}}},
			"oauth basic": {Type: model.AuthOAuth2ClientCredentials, TokenURL: "https://auth.example.org/token", ClientID: "client",
				ClientSecret: "fake-secret", ClientAuth: "basic", ExpiryMarginS: model.DefaultExpiryMarginS},
		}
		for name, want := range cases {
			if auth := find(api, name).Values.Saved().Auth; auth == nil || !reflect.DeepEqual(*auth, want) {
				t.Errorf("%s: auth = %+v", name, auth)
			}
		}
		if header := find(api, "api key header").Values.Saved().Auth; header == nil || header.In != "header" || refs(header.Value) != "{{env.token}}" {
			t.Errorf("api key header = %+v", header)
		}
		for _, name := range []string{"oauth password", "digest"} {
			if auth := find(api, name).Values.Saved().Auth; auth != nil {
				t.Errorf("%s: auth = %+v", name, auth)
			}
		}
	})

	t.Run("XCH-008/scripts and every other element that cannot be converted are reported", func(t *testing.T) {
		reported := map[string]string{}
		for _, problem := range result.Problems {
			reported[problem.Element] += problem.Reason + "|"
		}
		want := map[string]string{
			"Shop":           "Scripts",
			"Orders":         "Default request settings",
			"create order":   "Scripts, assertions",
			"list orders":    "followRedirects",
			"staging: token": "secret variable",
			"staging: off":   "Disabled",
			"broken":         "missing",
			"upload":         "first file",
			"unknown body":   "graphql",
			"oauth":          "Refresh tokens",
			"oauth password": "resource_owner_password_credentials",
			"digest":         "digest",
			"expressions":    "{{process.env.SECRET}}",
			"graphql query":  "graphql",
		}
		for element, part := range want {
			if !strings.Contains(reported[element], part) {
				t.Errorf("%s: reasons %q lack %q", element, reported[element], part)
			}
		}
		for _, part := range []string{"Request variables", "Examples"} {
			if !strings.Contains(reported["create order"], part) {
				t.Errorf("create order: reasons %q lack %q", reported["create order"], part)
			}
		}
		if !strings.Contains(reported["Orders"], "Folder variables") {
			t.Errorf("Orders = %q", reported["Orders"])
		}
		for _, part := range []string{"X-Extra", "query"} {
			if !strings.Contains(reported["oauth"], part) {
				t.Errorf("oauth: reasons %q lack %q", reported["oauth"], part)
			}
		}
		if !strings.Contains(reported["Shop"], "Proxy") || !strings.Contains(reported["broken"], ".env") {
			t.Errorf("Shop = %q, broken = %q", reported["Shop"], reported["broken"])
		}
	})

	t.Run("XCH-011/the result can be saved as it is", func(t *testing.T) {
		assertSavable(t, result)
	})

	t.Run("XCH-009/marked variables become secrets", func(t *testing.T) {
		secretResult, err := Bruno(data, func(api int, name string) bool { return name == "host" })
		if err != nil {
			t.Fatal(err)
		}
		secret := secretResult.APIs[0]
		if len(secret.Secrets) != 1 || len(secretResult.SecretValues) != 3 || displayForm(secret)(find(secret, "create order").Values.Saved().URL) != "{{secret.host}}/orders" {
			t.Errorf("secrets = %v, values = %+v", secret.Secrets, secretResult.SecretValues)
		}
		assertSavable(t, secretResult)
	})
}

func TestBrunoArchives(t *testing.T) {
	t.Run("XCH-011/a ZIP archive of a collection stored as a tree of files is imported", func(t *testing.T) {
		data, _ := os.ReadFile("testdata/bruno.zip")
		result, err := Bruno(data, nil)
		if err != nil {
			t.Fatal(err)
		}
		api := result.APIs[0]
		var top []string
		for _, item := range api.Items {
			top = append(top, item.ItemName())
		}
		if api.Name != "Tree Shop" || !reflect.DeepEqual(top, []string{"health", "Orders"}) {
			t.Fatalf("API %s, items = %v", api.Name, top)
		}
		orders := api.Items[1].(*model.Group)
		if len(orders.Items) != 2 || orders.Items[0].ItemName() != "archive" || orders.Items[1].ItemName() != "list orders" ||
			len(orders.Values.Saved().Headers) != 1 {
			t.Errorf("orders = %+v", orders.Items)
		}
		if archive := orders.Items[0].(*model.Group); len(archive.Items) != 1 || archive.Items[0].ItemName() != "old orders" {
			t.Errorf("archive = %+v", archive.Items)
		}
		if len(api.Environments) != 1 || api.Environments[0].Name != "staging" {
			t.Errorf("environments = %+v", api.Environments)
		}
		assertSavable(t, result)
	})

	t.Run("XCH-011/a ZIP archive with a bundled collection is imported", func(t *testing.T) {
		data, _ := os.ReadFile("testdata/bruno-bundled.zip")
		if result, err := Bruno(data, nil); err != nil || result.APIs[0].Name != "Shop" || len(result.APIs[0].Items) != 16 {
			t.Errorf("Bruno() = %+v, %v", result, err)
		}
	})

	t.Run("XCH-012/a ZIP archive of a collection in the .bru format is refused", func(t *testing.T) {
		data, _ := os.ReadFile("testdata/bruno-bru.zip")
		if _, err := Bruno(data, nil); err == nil || !strings.Contains(err.Error(), ".bru format") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("XCH-011/invalid archives and documents are refused", func(t *testing.T) {
		cases := map[string][]byte{
			"no YAML":             []byte("not: [yaml"),
			"no collection":       []byte("info:\n  name: x\n"),
			"broken ZIP":          []byte("PK\x03\x04broken"),
			"empty ZIP":           zipOf(t, map[string]string{"readme.md": "x"}),
			"invalid root":        zipOf(t, map[string]string{"opencollection.yml": "info: [x"}),
			"invalid request":     zipOf(t, map[string]string{"opencollection.yml": "opencollection: \"1.0.0\"\n", "a.yml": "info: [x"}),
			"invalid folder":      zipOf(t, map[string]string{"opencollection.yml": "opencollection: \"1.0.0\"\n", "f/folder.yml": "info: [x", "f/a.yml": "info:\n  name: a\n"}),
			"invalid nested":      zipOf(t, map[string]string{"opencollection.yml": "opencollection: \"1.0.0\"\n", "f/a.yml": "info: [x"}),
			"invalid environment": zipOf(t, map[string]string{"opencollection.yml": "opencollection: \"1.0.0\"\n", "environments/e.yml": "name: [x"}),
		}
		for name, data := range cases {
			if _, err := Bruno(data, nil); err == nil {
				t.Errorf("%s: Bruno() succeeded", name)
			}
		}
	})

	t.Run("XCH-011/the shallowest collection of an archive is its root", func(t *testing.T) {
		data := zipOf(t, map[string]string{
			"outer/inner/opencollection.yml": "opencollection: \"1.0.0\"\ninfo:\n  name: inner\n",
			"outer/opencollection.yml":       "opencollection: \"1.0.0\"\ninfo:\n  name: outer\n",
			"outer/z/opencollection.yml":     "opencollection: \"1.0.0\"\ninfo:\n  name: deeper\n",
		})
		if result, err := Bruno(data, nil); err != nil || result.APIs[0].Name != "outer" {
			t.Errorf("Bruno() = %+v, %v", result, err)
		}
	})

	t.Run("XCH-011/a collection at the top of an archive holds the files beside it", func(t *testing.T) {
		data := zipOf(t, map[string]string{"opencollection.yml": "opencollection: \"1.0.0\"\ninfo:\n  name: top\nrequest:\n  auth:\n    type: none\n",
			"a.yml": "info:\n  name: a\n  type: http\nhttp:\n  url: https://example.org/\n"})
		if result, err := Bruno(data, nil); err != nil || len(result.APIs[0].Items) != 1 || result.APIs[0].Values.Saved().Auth != nil {
			t.Errorf("Bruno() = %+v, %v", result, err)
		}
	})

	t.Run("XCH-011/archive entries that cannot be read are reported", func(t *testing.T) {
		unsupported := zipOf(t, map[string]string{"opencollection.yml": "opencollection: \"1.0.0\"\n"})
		central := bytes.Index(unsupported, []byte("PK\x01\x02"))
		unsupported[8], unsupported[central+10] = 99, 99
		corrupt := zipOf(t, map[string]string{"opencollection.yml": strings.Repeat("opencollection: \"1.0.0\"\n", 50)})
		corrupt[40] ^= 0xFF
		for name, data := range map[string][]byte{"unsupported method": unsupported, "corrupt data": corrupt} {
			if _, err := Bruno(data, nil); err == nil {
				t.Errorf("%s: Bruno() succeeded", name)
			}
		}
	})
}

func TestVariableValue(t *testing.T) {
	t.Run("XCH-011/values of every form become text", func(t *testing.T) {
		cases := map[string]any{"": nil, "text": "text", "7": 7, "first": []any{"first", "second"}, "data": map[string]any{"type": "string", "data": "data"}}
		for want, value := range cases {
			if got := variableValue(value); got != want {
				t.Errorf("variableValue(%v) = %q", value, got)
			}
		}
		if got := variableValue(map[string]any{"other": 1}); got != "map[other:1]" {
			t.Errorf("variableValue(map) = %q", got)
		}
	})
}

// zipOf returns a ZIP archive holding files.
func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for name, content := range files {
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		writer.Write([]byte(content))
	}
	archive.Close()
	return buffer.Bytes()
}
