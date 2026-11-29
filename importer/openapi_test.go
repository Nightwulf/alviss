package importer

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

func TestOpenAPI(t *testing.T) {
	data, err := os.ReadFile("testdata/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	result, err := OpenAPI(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	api := result.APIs[0]
	refs := displayForm(api)
	reported := map[string]string{}
	for _, problem := range result.Problems {
		reported[problem.Element] += problem.Reason + "|"
	}

	t.Run("XCH-013/the document becomes an API", func(t *testing.T) {
		if api.Name != "Pet Shop" {
			t.Errorf("name = %q", api.Name)
		}
		assertSavable(t, result)
	})

	t.Run("XCH-014/every server becomes an environment with its base URL, variables at their default", func(t *testing.T) {
		var environments []string
		for _, environment := range api.Environments {
			environments = append(environments, environment.Name+" "+environment.Values.Saved().BaseURL)
		}
		want := []string{"Production https://eu.shop.example.org/v1", "Server 2 http://localhost:8080"}
		if !reflect.DeepEqual(environments, want) {
			t.Errorf("environments = %v", environments)
		}
	})

	t.Run("XCH-015/one group per tag, operations in the group of their first tag or directly in the API", func(t *testing.T) {
		var top []string
		for _, item := range api.Items {
			top = append(top, item.ItemName())
		}
		want := []string{"pets", "orders", "misc", "upload", "binary", "vendor", "text", "xml", "empty", "optional", "missing",
			"aliasedGet", "aliasedGet 2", "getItem", "raw", "cyclic", "getPet 2", "POST /duplicate"}
		if !reflect.DeepEqual(top, want) {
			t.Errorf("items = %v", top)
		}
		names := func(group model.Item) []string {
			var result []string
			for _, item := range group.(*model.Group).Items {
				result = append(result, item.ItemName())
			}
			return result
		}
		if got := names(api.Items[0]); !reflect.DeepEqual(got, []string{"getPet", "updatePet", "deletePet", "GET /pets", "createPet"}) {
			t.Errorf("pets = %v", got)
		}
		if got := names(api.Items[1]); !reflect.DeepEqual(got, []string{"getOrderItem"}) {
			t.Errorf("orders = %v", got)
		}
		if got := names(api.Items[2]); !reflect.DeepEqual(got, []string{"createOrder"}) {
			t.Errorf("misc = %v", got)
		}
	})

	t.Run("XCH-016/path parameters become API variables referenced in the path", func(t *testing.T) {
		if url := refs(find(api, "getPet").Values.Saved().URL); url != "/pets/{{env.petId}}" {
			t.Errorf("url = %q", url)
		}
		if url := refs(find(api, "getOrderItem").Values.Saved().URL); url != "/orders/{{env.orderId}}/items/{{env.itemId}}" {
			t.Errorf("url = %q", url)
		}
		raw := find(api, "raw").Values.Saved()
		if raw.URL != "/raw/{undeclared}" || !reflect.DeepEqual(raw.Query, []model.Header{{Name: "filter", Value: `{"status":"open"}`}}) {
			t.Errorf("raw = %+v", raw)
		}
		if url := find(api, "getPet 2").Values.Saved().URL; url != "/duplicate" {
			t.Errorf("url = %q", url)
		}
		values := map[string]string{}
		for _, value := range api.BaseEnvironment.Values.Saved().Values {
			values[value.Variable.Name] = value.Value
		}
		if values["petId"] != "42" || values["orderId"] != "o-1" || values["itemId"] != "" {
			t.Errorf("values = %v", values)
		}
	})

	t.Run("XCH-017/query and header parameters are disabled entries with their example or default", func(t *testing.T) {
		get := find(api, "getPet").Values.Saved()
		query := []model.Header{{Name: "verbose", Value: "false"}, {Name: "fields", Value: "name,tag"}}
		headers := []model.Header{{Name: "X-Trace", Value: "overridden"}, {Name: "X-Request-Id", Value: "fake-id"}}
		if !reflect.DeepEqual(get.Query, query) || !reflect.DeepEqual(get.Headers, headers) {
			t.Errorf("query = %+v, headers = %+v", get.Query, get.Headers)
		}
		if limit := find(api, "GET /pets").Values.Saved().Query; !reflect.DeepEqual(limit, []model.Header{{Name: "limit", Value: "10"}}) {
			t.Errorf("limit = %+v", limit)
		}
	})

	t.Run("XCH-018/the example of the first media type becomes the body", func(t *testing.T) {
		cases := map[string]model.Body{
			"updatePet":   {Type: model.BodyJSON, Lines: []string{"{", `  "age": 3,`, `  "name": "Rex"`, "}"}},
			"createPet":   {Type: model.BodyJSON, Lines: []string{"{", `  "name": "Rex",`, `  "tags": [`, `    "dog"`, "  ]", "}"}},
			"createOrder": {Type: model.BodyFormURLEncoded, Fields: []model.Header{{Name: "quantity", Value: "2", Enabled: true}, {Name: "item", Value: `\{{literal}}`, Enabled: true}}},
			"upload":      {Type: model.BodyMultipart, Parts: []model.Part{{Name: "note", Kind: model.PartText, Value: "hello", Enabled: true}}},
			"binary":      {Type: model.BodyBinary},
			"vendor":      {Type: model.BodyJSON, Lines: []string{"{", `  "id": 7`, "}"}},
			"text":        {Type: model.BodyText, Lines: []string{"line 1", "line 2"}},
			"xml":         {Type: model.BodyXML},
			"empty":       {Type: model.BodyNone},
		}
		for name, want := range cases {
			if body := find(api, name).Values.Saved().Body; !reflect.DeepEqual(body, want) {
				t.Errorf("%s: body = %+v", name, body)
			}
		}
		if headers := find(api, "vendor").Values.Saved().Headers; !reflect.DeepEqual(headers, []model.Header{{Name: "Content-Type", Value: "application/vnd.shop+json", Enabled: true}}) {
			t.Errorf("vendor headers = %+v", headers)
		}
	})

	t.Run("XCH-019/the supported security schemes become authentications", func(t *testing.T) {
		if auth := api.Values.Saved().Auth; auth == nil || auth.Type != model.AuthBearer || refs(auth.Token) != "{{env.bearerAuth_token}}" {
			t.Errorf("API auth = %+v", auth)
		}
		update := find(api, "updatePet").Values.Saved().Auth
		if update == nil || update.Type != model.AuthBasic || refs(update.Username) != "{{env.basicAuth_username}}" || refs(update.Password) != "{{env.basicAuth_password}}" {
			t.Errorf("basic = %+v", update)
		}
		if none := find(api, "deletePet").Values.Saved().Auth; none == nil || none.Type != model.AuthNone {
			t.Errorf("none = %+v", none)
		}
		header := find(api, "getOrderItem").Values.Saved().Auth
		if header == nil || header.Type != model.AuthAPIKey || header.In != "header" || header.Name != "X-API-Key" || refs(header.Value) != "{{env.apiKeyHeader_key}}" {
			t.Errorf("api key header = %+v", header)
		}
		if query := find(api, "binary").Values.Saved().Auth; query == nil || query.In != "query" || query.Name != "api_key" {
			t.Errorf("api key query = %+v", query)
		}
		oauth := find(api, "createOrder").Values.Saved().Auth
		if oauth == nil || oauth.Type != model.AuthOAuth2ClientCredentials || oauth.TokenURL != "https://auth.example.org/token" ||
			oauth.Scope != "orders:write orders:read" || refs(oauth.ClientSecret) != "{{env.oauthClient_client_secret}}" {
			t.Errorf("oauth = %+v", oauth)
		}
		for _, name := range []string{"vendor", "text", "xml", "empty", "optional", "missing", "getPet"} {
			if auth := find(api, name).Values.Saved().Auth; auth != nil {
				t.Errorf("%s: auth = %+v", name, auth)
			}
		}
	})

	t.Run("XCH-008/XCH-019/every element that cannot be converted is reported", func(t *testing.T) {
		want := map[string]string{
			"getPet":       "session in the cookie",
			"createPet":    "callbacks",
			"/pets":        "Servers of paths",
			"createOrder":  "servers",
			"getOrderItem": "first security scheme",
			"vendor":       "oauth2",
			"text":         "openIdConnect",
			"xml":          "http (digest)",
			"empty":        "apiKey (cookie)",
			"missing":      "unknownScheme",
			"cyclic":       "is not supported",
		}
		for element, part := range want {
			if !strings.Contains(reported[element], part) {
				t.Errorf("%s: reasons %q lack %q", element, reported[element], part)
			}
		}
		if !strings.Contains(reported["createPet"], "first media type application/json") || !strings.Contains(reported["createOrder"], "first security scheme") {
			t.Errorf("createPet = %q, createOrder = %q", reported["createPet"], reported["createOrder"])
		}
	})

	t.Run("XCH-009/variables of credentials can become secrets", func(t *testing.T) {
		secretResult, err := OpenAPI(data, func(api int, name string) bool { return strings.HasSuffix(name, "_token") || name == "petId" })
		if err != nil {
			t.Fatal(err)
		}
		secret := secretResult.APIs[0]
		if len(secret.Secrets) != 2 || displayForm(secret)(secret.Values.Saved().Auth.Token) != "{{secret.bearerAuth_token}}" || len(secretResult.SecretValues) != 1 {
			t.Errorf("secrets = %v, values = %+v", secret.Secrets, secretResult.SecretValues)
		}
		assertSavable(t, secretResult)
	})
}

func TestOpenAPIVersions(t *testing.T) {
	t.Run("XCH-013/an OpenAPI 3.1 document in JSON is imported, webhooks reported", func(t *testing.T) {
		data, _ := os.ReadFile("testdata/openapi-3.1.json")
		result, err := OpenAPI(data, nil)
		if err != nil || result.APIs[0].Name != "Webhook Shop" || len(result.APIs[0].Items) != 1 || len(result.Problems) != 1 ||
			result.Problems[0].Element != "webhooks" || result.APIs[0].Values.Saved().Auth != nil {
			t.Errorf("OpenAPI() = %+v, %v", result, err)
		}
	})

	t.Run("XCH-020/a Swagger 2.0 document and a document referring to another one are refused with the reason", func(t *testing.T) {
		cases := map[string]string{"testdata/swagger-2.0.json": "Swagger 2.0", "testdata/openapi-external.yaml": "common.yaml#/components/parameters/Limit"}
		for path, reason := range cases {
			data, _ := os.ReadFile(path)
			if _, err := OpenAPI(data, nil); err == nil || !strings.Contains(err.Error(), reason) {
				t.Errorf("%s: error = %v", path, err)
			}
		}
	})

	t.Run("XCH-013/other versions and other files are refused", func(t *testing.T) {
		for _, text := range []string{"openapi: 4.0.0", "[1, 2]", "", "a: [b", "info: {}"} {
			if _, err := OpenAPI([]byte(text), nil); err == nil {
				t.Errorf("OpenAPI(%q) succeeded", text)
			}
		}
	})
}
