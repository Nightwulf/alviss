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
	shop := result.APIs[0]
	refs := displayForm(shop)

	t.Run("XCH-010/workspaces become APIs, names made unique", func(t *testing.T) {
		var names []string
		for _, api := range result.APIs {
			names = append(names, api.Name)
		}
		if !reflect.DeepEqual(names, []string{"Shop", "Billing", "Shop 2"}) {
			t.Errorf("APIs = %v", names)
		}
	})

	t.Run("XCH-010/the base environment and its sub environments become the environments", func(t *testing.T) {
		var environments []string
		for _, environment := range shop.Environments {
			environments = append(environments, environment.Name)
		}
		if !reflect.DeepEqual(environments, []string{"Staging", "Production", "Staging 2"}) {
			t.Errorf("environments = %v", environments)
		}
		var variables []string
		for _, variable := range shop.Variables {
			variables = append(variables, variable.Name)
		}
		want := []string{"auth.pass", "auth.user", "base_url", "count", "templated", "token", "only_staging"}
		if !reflect.DeepEqual(variables, want) {
			t.Errorf("variables = %v", variables)
		}
		values := map[string]string{}
		for _, value := range shop.BaseEnvironment.Values.Saved().Values {
			values[value.Variable.Name] = value.Value
		}
		if values["base_url"] != "https://shop.example.org" || values["auth.user"] != "flat" || values["count"] != "3" {
			t.Errorf("base values = %v", values)
		}
		staging := shop.Environments[0].Values.Saved().Values
		if len(staging) != 2 || staging[0].Value != "https://staging.example.org" {
			t.Errorf("staging values = %v", staging)
		}
	})

	t.Run("XCH-010/folders become groups in their order, with their authentication", func(t *testing.T) {
		var top []string
		for _, item := range shop.Items {
			top = append(top, item.ItemName())
		}
		want := []string{"Orders", "Plain", "form", "upload", "binary", "xml", "text", "graphql", "raw text", "api key header",
			"api key query", "api key cookie", "oauth", "oauth basic", "oauth code", "token prefix", "digest", "disabled auth",
			"template tags", "settings", "duplicate 2", "Unnamed"}
		if !reflect.DeepEqual(top, want) {
			t.Errorf("items = %v", top)
		}
		orders := shop.Items[0].(*model.Group)
		var inner []string
		for _, item := range orders.Items {
			inner = append(inner, item.ItemName())
		}
		if !reflect.DeepEqual(inner, []string{"create order", "list orders", "Archive"}) {
			t.Errorf("orders = %v", inner)
		}
		auth := orders.Values.Saved().Auth
		if auth == nil || auth.Type != model.AuthBearer || refs(auth.Token) != "{{env.token}}" {
			t.Errorf("orders auth = %+v", auth)
		}
		if archive := orders.Items[2].(*model.Group).Values.Saved().Auth; archive == nil || archive.Type != model.AuthNone {
			t.Errorf("archive auth = %+v", archive)
		}
		if plain := shop.Items[1].(*model.Group).Values.Saved().Auth; plain != nil {
			t.Errorf("plain auth = %+v", plain)
		}
	})

	t.Run("XCH-008/XCH-010/requests keep URL, parameters, headers and bodies with converted expressions", func(t *testing.T) {
		list := find(shop, "list orders").Values.Saved()
		if refs(list.URL) != "{{env.base_url}}/orders" || list.Method != "GET" {
			t.Errorf("list = %+v", list)
		}
		if len(list.Query) != 2 || refs(list.Query[0].Value) != "{{env.count}}" || !list.Query[0].Enabled || list.Query[1].Enabled {
			t.Errorf("query = %+v", list.Query)
		}
		if len(list.Headers) != 2 || refs(list.Headers[1].Value) != "{{env.token}}" || list.Headers[1].Enabled {
			t.Errorf("headers = %+v", list.Headers)
		}
		create := find(shop, "create order").Values.Saved()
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
			"Orders":                      "Folder environments",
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
	})

	t.Run("XCH-010/the result can be saved as it is", func(t *testing.T) {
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
		if auth := api.Items[0].(*model.Group).Values.Saved().Auth; displayForm(api)(auth.Token) != "{{secret.token}}" {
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
		assertSavable(t, secretResult)
	})
}

func TestInsomniaRefused(t *testing.T) {
	t.Run("XCH-010/files that are no Insomnia v4 exports are refused", func(t *testing.T) {
		for _, text := range []string{"not json", `{"_type":"export","__export_format":3,"resources":[]}`, `{"_type":"other","__export_format":4}`,
			`{"_type":"export","__export_format":4,"resources":[{"_id":"req","parentId":"","_type":"request","name":"r"}]}`} {
			if _, err := Insomnia([]byte(text), nil); err == nil {
				t.Errorf("Insomnia(%s) succeeded", text)
			}
		}
	})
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
