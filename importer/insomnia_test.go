package importer

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/store"
	"nightwulf.org/alviss/template"
)

func TestInsomnia(t *testing.T) {
	data, err := os.ReadFile("testdata/insomnia.json")
	if err != nil {
		t.Fatal(err)
	}
	result, err := Insomnia(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	shop := apiNamed(t, result, "Shop")
	orders := apiNamed(t, result, "Orders")
	refs := displayForm(shop)

	t.Run("XCH-021/top-level folders become APIs, followed by an API for the requests outside folders, names made unique", func(t *testing.T) {
		var names []string
		for _, api := range result.APIs {
			names = append(names, api.Name)
		}
		want := []string{"Orders", "Plain", "Partners", "Hosts", "Odd", "Broken", "Glued", "Undefined", "Empty", "Shop", "Billing", "Billing 2"}
		if !reflect.DeepEqual(names, want) {
			t.Errorf("APIs = %v", names)
		}
	})

	t.Run("XCH-026/the name of the first Insomnia workspace is proposed", func(t *testing.T) {
		if result.Name != "Shop" {
			t.Errorf("Name = %q", result.Name)
		}
	})

	t.Run("XCH-022/every API receives the base environment and the sub environments", func(t *testing.T) {
		for _, api := range result.APIs {
			var environments []string
			for _, environment := range api.Environments {
				environments = append(environments, environment.Name)
			}
			if api.Name != "Billing" && api.Name != "Billing 2" && !reflect.DeepEqual(environments, []string{"Staging", "Production", "Staging 2", "Base Environment 2"}) {
				t.Errorf("%s: environments = %v", api.Name, environments)
			}
		}
		var variables []string
		for _, variable := range shop.Variables {
			variables = append(variables, variable.Name)
		}
		want := []string{"auth.pass", "auth.user", "base_url", "count", "templated", "token", "only_staging"}
		if !reflect.DeepEqual(variables, want) {
			t.Errorf("variables = %v", variables)
		}
		values := savedValues(shop.BaseEnvironment)
		if values["base_url"] != "https://shop.example.org" || values["auth.user"] != "flat" || values["count"] != "3" {
			t.Errorf("base values = %v", values)
		}
		if staging := savedValues(shop.Environments[0]); len(staging) != 2 || staging["base_url"] != "https://staging.example.org" {
			t.Errorf("staging values = %v", staging)
		}
	})

	t.Run("XCH-029/the base environment of every API takes the name of the Insomnia base environment", func(t *testing.T) {
		for _, api := range result.APIs {
			want := "Base Environment"
			if api.Name == "Billing" || api.Name == "Billing 2" {
				want = model.DefaultBaseEnvironmentName
			}
			if name := api.EnvironmentName(api.BaseEnvironment); name != want {
				t.Errorf("%s: base environment = %q, want %q", api.Name, name, want)
			}
		}
	})

	t.Run("XCH-022/folder variables go into the base environment and replace copied variables of the same name", func(t *testing.T) {
		if values := savedValues(orders.BaseEnvironment); values["folder_var"] != "x" || values["base_url"] != "https://shop.example.org" {
			t.Errorf("orders base values = %v", values)
		}
		partners := apiNamed(t, result, "Partners")
		if values := savedValues(partners.BaseEnvironment); values["base_url"] != "https://{{ _.partner_host }}" || values["partner_host"] != "partners.example.org" {
			t.Errorf("partners base values = %v", values)
		}
		if staging := savedValues(partners.Environments[0]); len(staging) != 1 || staging["only_staging"] != "yes" {
			t.Errorf("partners staging values = %v", staging)
		}
		if production := savedValues(partners.Environments[1]); len(production) != 0 {
			t.Errorf("partners production values = %v", production)
		}
	})

	t.Run("XCH-023/the values of the variable all URLs begin with become the base URLs", func(t *testing.T) {
		want := []string{"https://shop.example.org", "https://staging.example.org", "https://prod.example.org", "", ""}
		if got := baseURLs(orders); !reflect.DeepEqual(got, want) {
			t.Errorf("orders base URLs = %q", got)
		}
		if list := find(orders, "list orders").Values.Saved().URL; list != "/orders" {
			t.Errorf("list orders URL = %q", list)
		}
		partners := apiNamed(t, result, "Partners")
		if got := baseURLs(partners); displayForm(partners)(got[0]) != "https://{{env.partner_host}}" || got[1] != "" || got[2] != "" {
			t.Errorf("partners base URLs = %q", got)
		}
		if path := find(partners, "partners").Values.Saved().URL; path != "/partners" {
			t.Errorf("partners URL = %q", path)
		}
	})

	t.Run("XCH-024/literal URLs with a common scheme, host and port become base URL and paths", func(t *testing.T) {
		cases := map[string][2]string{"Shop": {"https://shop.example.org", "form"}, "Plain": {"https://shop.example.org", "duplicate"},
			"Billing 2": {"https://billing.example.org", "invoices"}}
		for name, want := range cases {
			api := apiNamed(t, result, name)
			if got := baseURLs(api); got[0] != want[0] || strings.Join(got[1:], "") != "" {
				t.Errorf("%s: base URLs = %q", name, got)
			}
			if path := find(api, want[1]).Values.Saved().URL; !strings.HasPrefix(path, "/") {
				t.Errorf("%s: URL of %s = %q", name, want[1], path)
			}
		}
		if path := find(shop, "case").Values.Saved().URL; path != "/case" {
			t.Errorf("case URL = %q", path)
		}
	})

	t.Run("XCH-025/other APIs keep the complete URLs and are reported as having no base URL", func(t *testing.T) {
		cases := map[string][2]string{"Hosts": {"host a", "https://a.example.org/x"}, "Odd": {"odd b", "{{env.token}}/b"},
			"Broken": {"broken", "http://host:abc/x"}, "Glued": {"glued", "https://api{{env.token}}.example.org"},
			"Undefined": {"undefined", "{{env.nowhere}}/x"}}
		for name, want := range cases {
			api := apiNamed(t, result, name)
			if got := baseURLs(api); strings.Join(got, "") != "" {
				t.Errorf("%s: base URLs = %q", name, got)
			}
			if path := displayForm(api)(find(api, want[0]).Values.Saved().URL); path != want[1] {
				t.Errorf("%s: URL = %q", name, path)
			}
			if !reported(result, name, "no base URL") {
				t.Errorf("%s is not reported", name)
			}
		}
		for _, name := range []string{"Empty", "Billing", "Shop", "Orders"} {
			if reported(result, name, "no base URL") {
				t.Errorf("%s is reported", name)
			}
		}
	})

	t.Run("XCH-028/the query of a URL becomes enabled query entries before the Insomnia parameter list", func(t *testing.T) {
		values := find(shop, "query").Values.Saved()
		if values.URL != "/search#frag" {
			t.Errorf("URL = %q", values.URL)
		}
		type entry struct {
			name, value string
			enabled     bool
		}
		var got []entry
		for _, row := range values.Query {
			got = append(got, entry{refs(row.Name), refs(row.Value), row.Enabled})
		}
		want := []entry{{"status", "open", true}, {"tag", "a b", true}, {"tag", "c", true}, {"debug", "", true},
			{"user", `{{env."auth.user"}}`, true}, {"{{env.token}}", "v", true}, {"", "x", true}, {"bad", "%zz", true},
			{"plus", "a b", true}, {"enc", `\{{x}}`, true}, {"q", "{{env.count}}?{{env.count}}", true},
			{"page", "{{env.count}}", true}, {"draft", "true", false}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("query = %+v", got)
		}
		if !reported(result, "query", "has no name") || !reported(result, "query", "%zz is not correctly percent-encoded") {
			t.Error("the nameless and the badly encoded parameter are not reported")
		}
		search := find(orders, "search orders").Values.Saved()
		if search.URL != "/orders" || len(search.Query) != 2 || displayForm(orders)(search.Query[0].Value) != "{{env.count}}" || search.Query[1].Value != "date:desc" {
			t.Errorf("search orders = %+v", search)
		}
	})

	t.Run("XCH-028/a question mark after the fragment or inside an expression starts no query, an empty query is removed", func(t *testing.T) {
		cases := map[string]string{"fragment first": "/p#frag?x=1", "question mark in expression": `/\{{ _.base_url | default('a?b') }}/x`, "empty query": "/empty"}
		for name, want := range cases {
			if values := find(shop, name).Values.Saved(); values.URL != want || len(values.Query) != 0 {
				t.Errorf("%s: URL = %q, query = %+v", name, values.URL, values.Query)
			}
		}
	})

	t.Run("XCH-021/the authentication of a top-level folder becomes the authentication of its API", func(t *testing.T) {
		auth := orders.Values.Saved().Auth
		if auth == nil || auth.Type != model.AuthBearer || displayForm(orders)(auth.Token) != "{{env.token}}" {
			t.Errorf("orders auth = %+v", auth)
		}
		for _, name := range []string{"Plain", "Empty"} {
			if auth := apiNamed(t, result, name).Values.Saved().Auth; auth != nil {
				t.Errorf("%s auth = %+v", name, auth)
			}
		}
	})

	t.Run("XCH-030/requests of deeper folders lie directly in the API in their order, with the authentication of their folder", func(t *testing.T) {
		var top []string
		for _, item := range orders.Items {
			if _, ok := item.(*model.Request); !ok {
				t.Errorf("%s is no request", item.ItemName())
			}
			top = append(top, item.ItemName())
		}
		if !reflect.DeepEqual(top, []string{"create order", "list orders", "search orders", "old orders"}) {
			t.Errorf("orders = %v", top)
		}
		if archive := find(orders, "old orders").Values.Saved().Auth; archive == nil || archive.Type != model.AuthNone {
			t.Errorf("auth of old orders = %+v", archive)
		}
		var items []string
		for _, item := range shop.Items {
			items = append(items, item.ItemName())
		}
		want := []string{"form", "upload", "binary", "xml", "text", "graphql", "raw text", "api key header",
			"api key query", "api key cookie", "oauth", "oauth basic", "oauth code", "token prefix", "digest", "disabled auth",
			"template tags", "settings", "duplicate", "Unnamed", "case", "duplicate 2", "query", "fragment first",
			"question mark in expression", "empty query"}
		if !reflect.DeepEqual(items, want) {
			t.Errorf("items = %v", items)
		}
	})

	t.Run("XCH-008/XCH-010/requests keep URL, parameters, headers and bodies with converted expressions", func(t *testing.T) {
		list := find(orders, "list orders").Values.Saved()
		if list.URL != "/orders" || list.Method != "GET" {
			t.Errorf("list = %+v", list)
		}
		if len(list.Query) != 2 || refs(list.Query[0].Value) != "{{env.count}}" || !list.Query[0].Enabled || list.Query[1].Enabled {
			t.Errorf("query = %+v", list.Query)
		}
		if len(list.Headers) != 2 || refs(list.Headers[1].Value) != "{{env.token}}" || list.Headers[1].Enabled {
			t.Errorf("headers = %+v", list.Headers)
		}
		create := find(orders, "create order").Values.Saved()
		if create.Method != "POST" || create.Body.Type != model.BodyJSON || refs(strings.Join(create.Body.Lines, "\n")) != "{\n  \"user\": \"{{env.\"auth.user\"}}\"\n}" {
			t.Errorf("create = %+v", create)
		}
		if create.Auth == nil || create.Auth.Type != model.AuthBasic || refs(create.Auth.Password) != `{{env."auth.pass"}}` {
			t.Errorf("create auth = %+v", create.Auth)
		}
		form := find(shop, "form").Values.Saved().Body
		if form.Type != model.BodyFormURLEncoded || len(form.Fields) != 2 || form.Fields[1].Enabled || refs(form.Fields[1].Value) != "{{env.token}}" {
			t.Errorf("form = %+v", form)
		}
		upload := find(shop, "upload").Values.Saved().Body
		want := []model.Part{{Name: "note", Kind: model.PartText, Value: "hello", Enabled: true}, {Name: "file", Kind: model.PartFile, Path: "/tmp/fake/file.bin"}}
		if upload.Type != model.BodyMultipart || !reflect.DeepEqual(upload.Parts, want) {
			t.Errorf("upload = %+v", upload)
		}
		if binary := find(shop, "binary").Values.Saved().Body; binary.Type != model.BodyBinary || binary.Path != "/tmp/fake/payload.bin" {
			t.Errorf("binary = %+v", binary)
		}
		for name, wantType := range map[string]string{"xml": model.BodyXML, "text": model.BodyText, "graphql": model.BodyJSON, "raw text": model.BodyText} {
			if body := find(shop, name).Values.Saved().Body; body.Type != wantType {
				t.Errorf("%s: body = %+v", name, body)
			}
		}
		if lines := find(shop, "text").Values.Saved().Body.Lines; !reflect.DeepEqual(lines, []string{"line 1", "line 2"}) {
			t.Errorf("text lines = %v", lines)
		}
		if unnamed := find(shop, "Unnamed").Values.Saved(); unnamed.Method != "GET" {
			t.Errorf("unnamed = %+v", unnamed)
		}
		if duplicate := find(shop, "duplicate 2"); duplicate == nil {
			t.Error("the second request named duplicate was not renamed")
		}
		if duplicate := find(apiNamed(t, result, "Plain"), "duplicate"); duplicate == nil {
			t.Error("a request of another API named duplicate was renamed")
		}
	})

	t.Run("XCH-010/supported authentications are converted", func(t *testing.T) {
		cases := map[string]model.Auth{
			"api key header": {Type: model.AuthAPIKey, Name: "X-Key", In: "header"},
			"api key query":  {Type: model.AuthAPIKey, Name: "key", Value: "fake", In: "query"},
			"oauth": {Type: model.AuthOAuth2ClientCredentials, TokenURL: "https://auth.example.org/token", ClientID: "client",
				ClientSecret: "fake-secret", Scope: "read", ClientAuth: "post", ExpiryMarginS: model.DefaultExpiryMarginS},
			"oauth basic": {Type: model.AuthOAuth2ClientCredentials, TokenURL: "https://auth.example.org/token", ClientID: "client",
				ClientSecret: "fake-secret", ClientAuth: "basic", ExpiryMarginS: model.DefaultExpiryMarginS},
			"token prefix": {Type: model.AuthBearer, Token: "fake"},
		}
		for name, want := range cases {
			auth := find(shop, name).Values.Saved().Auth
			if auth == nil {
				t.Errorf("%s: no authentication", name)
				continue
			}
			got := *auth
			if name == "api key header" {
				if refs(got.Value) != "{{env.token}}" {
					t.Errorf("api key value = %q", got.Value)
				}
				got.Value = ""
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: auth = %+v", name, got)
			}
		}
		for _, name := range []string{"api key cookie", "oauth code", "digest", "disabled auth"} {
			if auth := find(shop, name).Values.Saved().Auth; auth != nil {
				t.Errorf("%s: auth = %+v", name, auth)
			}
		}
	})

	t.Run("XCH-008/every element that cannot be converted is reported", func(t *testing.T) {
		reported := map[string][]string{}
		for _, problem := range result.Problems {
			reported[problem.Element] = append(reported[problem.Element], problem.Reason)
		}
		want := map[string]string{
			"Base Environment: templated": "Template expressions in variable values",
			"Nested":                      "below the top level",
			"Partners: base_url":          "Template expressions in variable values",
			"api key cookie":              "apikey (cookie)",
			"oauth code":                  "oauth2 (authorization_code)",
			"token prefix":                "prefix Token",
			"digest":                      "digest",
			"template tags":               "{{ _.base_url | upper }}",
			"settings":                    "Scripts",
			"Default Jar":                 "Cookies",
			"grpc call":                   "grpc_request",
			"orphan":                      "belongs to nothing",
			"Base Environment: ":          "without name",
			"Base Environment: auth.user": "more than once",
		}
		for element, part := range want {
			found := false
			for _, reason := range reported[element] {
				found = found || strings.Contains(reason, part)
			}
			if !found {
				t.Errorf("%s: reasons %v lack %q", element, reported[element], part)
			}
		}
		if reasons := strings.Join(reported["template tags"], "|"); !strings.Contains(reasons, "{% uuid %}") {
			t.Errorf("template tags: %v", reasons)
		}
		if reasons := strings.Join(reported["settings"], "|"); !strings.Contains(reasons, "settingFollowRedirects") || !strings.Contains(reasons, "settingSendCookies") {
			t.Errorf("settings: %v", reasons)
		}
		if reasons := reported[""]; len(reasons) != 1 || !strings.Contains(reasons[0], "api_spec") {
			t.Errorf("api spec: %v", reasons)
		}
		if tags := find(shop, "template tags").Values.Saved(); !strings.Contains(tags.URL, `\{{ _.base_url | upper }}`) {
			t.Errorf("url = %q", tags.URL)
		}
		if len(reported["Base Environment: templated"]) != 1 || reported["Orders"] != nil {
			t.Errorf("problems copied with the environments are repeated: %v", reported)
		}
	})

	t.Run("XCH-021/the result can be saved as it is", func(t *testing.T) {
		assertSavable(t, result)
	})

	t.Run("XCH-009/marked variables become secrets with their values kept apart", func(t *testing.T) {
		secretResult, err := Insomnia(data, func(api int, name string) bool { return api == 0 && name == "token" })
		if err != nil {
			t.Fatal(err)
		}
		api := secretResult.APIs[0]
		if len(api.Secrets) != 1 || api.Secrets[0].Name != "token" {
			t.Fatalf("secrets = %v", api.Secrets)
		}
		for _, variable := range api.Variables {
			if variable.Name == "token" {
				t.Error("token is still a variable")
			}
		}
		if auth := api.Values.Saved().Auth; displayForm(api)(auth.Token) != "{{secret.token}}" {
			t.Errorf("token = %q", auth.Token)
		}
		want := []SecretValue{{API: api.ID, Environment: api.BaseEnvironment.ID, Secret: api.Secrets[0].ID, Value: "fake-token"}}
		if !reflect.DeepEqual(secretResult.SecretValues, want) {
			t.Errorf("secret values = %+v", secretResult.SecretValues)
		}
		for _, value := range api.BaseEnvironment.Values.Saved().Values {
			if value.Value == "fake-token" {
				t.Error("the secret value is kept in the environment")
			}
		}
		if shop := apiNamed(t, secretResult, "Shop"); len(shop.Secrets) != 0 {
			t.Errorf("Shop secrets = %v", shop.Secrets)
		}
		assertSavable(t, secretResult)
	})

	t.Run("XCH-009/XCH-023/a base URL variable marked as secret is referenced by the base URL", func(t *testing.T) {
		secretResult, err := Insomnia(data, func(api int, name string) bool { return api == 0 && name == "base_url" })
		if err != nil {
			t.Fatal(err)
		}
		api := secretResult.APIs[0]
		got := baseURLs(api)
		if displayForm(api)(got[0]) != "{{secret.base_url}}" || strings.Join(got[1:], "") != "" {
			t.Errorf("base URLs = %q", got)
		}
		if len(secretResult.SecretValues) != 3 {
			t.Errorf("secret values = %+v", secretResult.SecretValues)
		}
		assertSavable(t, secretResult)
	})
}

func TestInsomniaRefused(t *testing.T) {
	t.Run("XCH-021/files that are no Insomnia v4 exports or hold nothing to import are refused", func(t *testing.T) {
		for _, text := range []string{"not json", `{"_type":"export","__export_format":3,"resources":[]}`, `{"_type":"other","__export_format":4}`,
			`{"_type":"export","__export_format":4,"resources":[{"_id":"req","parentId":"","_type":"request","name":"r"}]}`,
			`{"_type":"export","__export_format":4,"resources":[{"_id":"wrk","parentId":null,"_type":"workspace","name":"w"}]}`} {
			if _, err := Insomnia([]byte(text), nil); err == nil {
				t.Errorf("Insomnia(%s) succeeded", text)
			}
		}
	})
}

// apiNamed returns the API named name of result.
func apiNamed(t *testing.T, result *Result, name string) *model.API {
	t.Helper()
	for _, api := range result.APIs {
		if api.Name == name {
			return api
		}
	}
	t.Fatalf("no API named %s", name)
	return nil
}

// savedValues returns the saved variable values of environment by name.
func savedValues(environment *model.Environment) map[string]string {
	values := map[string]string{}
	for _, value := range environment.Values.Saved().Values {
		values[value.Variable.Name] = value.Value
	}
	return values
}

// baseURLs returns the saved base URLs of the base environment and the
// environments of api.
func baseURLs(api *model.API) []string {
	var urls []string
	for _, environment := range api.AllEnvironments() {
		urls = append(urls, environment.Values.Saved().BaseURL)
	}
	return urls
}

// reported reports whether a problem of element contains part.
func reported(result *Result, element, part string) bool {
	for _, problem := range result.Problems {
		if problem.Element == element && strings.Contains(problem.Reason, part) {
			return true
		}
	}
	return false
}

// find returns the request named name of api.
func find(api *model.API, name string) *model.Request {
	var found *model.Request
	walk(api.Items, func(request *model.Request) {
		if request.Name == name {
			found = request
		}
	})
	return found
}

// displayForm returns a function converting templates of api into display
// form.
func displayForm(api *model.API) func(string) string {
	names := map[model.ULID]string{}
	for _, declaration := range append(append([]*model.Declaration{}, api.Variables...), api.Secrets...) {
		names[declaration.ID] = declaration.Name
	}
	return func(stored string) string {
		return template.ToDisplay(stored, func(id model.ULID) (string, bool) {
			name, ok := names[id]
			return name, ok
		})
	}
}

// assertSavable checks that the APIs of result can be written and read
// again as a workspace file.
func assertSavable(t *testing.T, result *Result) {
	t.Helper()
	workspace, err := model.NewWorkspace("check")
	if err != nil {
		t.Fatal(err)
	}
	for _, api := range result.APIs {
		if err := workspace.InsertAPI(api); err != nil {
			t.Fatal(err)
		}
	}
	if workspace.Modified() {
		t.Error("the imported values are not saved values")
	}
	if _, err := store.Decode(store.Encode(workspace)); err != nil {
		t.Errorf("the imported workspace cannot be read again: %v", err)
	}
}
