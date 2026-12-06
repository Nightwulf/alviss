package store

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"nightwulf.org/alviss/model"
)

func TestSerialization(t *testing.T) {
	for _, name := range []string{"example.json", "complete.json"} {
		t.Run("WS-003/"+name+" is reproduced byte for byte", func(t *testing.T) {
			golden := readGolden(t, name)
			workspace, err := Decode(golden)
			if err != nil {
				t.Fatalf("Decode() error = %v", err)
			}
			if encoded := Encode(workspace); !bytes.Equal(encoded, golden) {
				t.Errorf("Encode() differs from %s:\n%s", name, encoded)
			}
		})
	}

	t.Run("WS-003/identical content produces identical bytes", func(t *testing.T) {
		workspace := mustDecode(t, readGolden(t, "complete.json"))
		first := Encode(workspace)
		second := Encode(mustDecode(t, first))
		if !bytes.Equal(first, second) {
			t.Error("encoding the decoded encoding changed the bytes")
		}
	})

	t.Run("WS-002/the file is UTF-8 JSON following the rules of A.2", func(t *testing.T) {
		encoded := Encode(mustDecode(t, readGolden(t, "complete.json")))
		text := string(encoded)
		if !utf8.Valid(encoded) || bytes.HasPrefix(encoded, byteOrderMark) {
			t.Error("the output is not UTF-8 without byte order mark")
		}
		if !strings.HasSuffix(text, "}\n") || strings.HasSuffix(text, "\n\n") || strings.Contains(text, "\r") {
			t.Error("the output does not end with a single LF or contains CR")
		}
		for _, kept := range []string{"ünïcödé", "<", ">", "&", "Größe"} {
			if !strings.Contains(text, kept) {
				t.Errorf("%q is escaped instead of written as is", kept)
			}
		}
		if strings.Contains(text, `\u00`) {
			t.Error("non-ASCII characters are escaped")
		}
	})

	t.Run("WS-001/the whole workspace is one document", func(t *testing.T) {
		workspace := mustDecode(t, readGolden(t, "complete.json"))
		if len(workspace.APIs) != 2 || len(workspace.APIs[0].Items) != 7 {
			t.Errorf("decoded %d APIs, %d items", len(workspace.APIs), len(workspace.APIs[0].Items))
		}
	})

	t.Run("WS-018/the schema version is recorded", func(t *testing.T) {
		workspace, err := model.NewWorkspace("New")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(Encode(workspace)), "{\n  \"schema_version\": 2,\n") {
			t.Errorf("the schema version is not the first member:\n%s", Encode(workspace))
		}
	})

	t.Run("only saved values are written", func(t *testing.T) {
		workspace := mustDecode(t, readGolden(t, "example.json"))
		request := workspace.APIs[0].Items[0].(*model.Request)
		values := request.Values.Working()
		values.URL = "/unsaved"
		request.Values.SetWorking(values)
		if encoded := Encode(workspace); !bytes.Equal(encoded, readGolden(t, "example.json")) {
			t.Error("an unsaved value was written")
		}
	})

	t.Run("defaults are applied to absent optional members", func(t *testing.T) {
		workspace := mustDecode(t, readGolden(t, "example.json"))
		api := workspace.APIs[0]
		if api.Values.Saved().Settings != model.DefaultSettings() {
			t.Errorf("settings = %+v", api.Values.Saved().Settings)
		}
		if header := api.Values.Saved().Headers[0]; !header.Enabled {
			t.Error("a header without enabled is disabled")
		}
	})
}

func TestBaseEnvironmentName(t *testing.T) {
	golden := readGolden(t, "example.json")

	t.Run("ENV-013/a base environment without name loads as Base environment and is saved without name", func(t *testing.T) {
		workspace := mustDecode(t, golden)
		api := workspace.APIs[0]
		if api.BaseEnvironment.Name != "" || api.EnvironmentName(api.BaseEnvironment) != model.DefaultBaseEnvironmentName {
			t.Errorf("base environment name = %q", api.BaseEnvironment.Name)
		}
		if !bytes.Equal(Encode(workspace), golden) {
			t.Error("the file changed although the base environment was not renamed")
		}
	})

	t.Run("ENV-013/a renamed base environment is saved with its name and loaded again", func(t *testing.T) {
		workspace := mustDecode(t, golden)
		api := workspace.APIs[0]
		if err := workspace.RenameEnvironment(api.BaseEnvironment.ID, "Defaults"); err != nil {
			t.Fatal(err)
		}
		encoded := Encode(workspace)
		if !strings.Contains(string(encoded), `"base_environment": {
        "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AF",
        "name": "Defaults",`) {
			t.Errorf("encoded:\n%s", encoded)
		}
		loaded := mustDecode(t, encoded)
		if name := loaded.APIs[0].BaseEnvironment.Name; name != "Defaults" || !bytes.Equal(Encode(loaded), encoded) {
			t.Errorf("loaded name = %q", name)
		}
	})

	t.Run("ENV-013/an empty base environment name counts as missing", func(t *testing.T) {
		text := strings.Replace(string(golden), `"id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AF",`, `"id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AF", "name": "",`, 1)
		workspace := mustDecode(t, []byte(text))
		if name := workspace.APIs[0].BaseEnvironment.Name; name != "" || !bytes.Equal(Encode(workspace), golden) {
			t.Errorf("name = %q", name)
		}
	})
}

func TestDecodeErrors(t *testing.T) {
	example := string(readGolden(t, "example.json"))
	cases := []struct {
		name  string
		text  string
		at    string
		shift int
		cause string
	}{
		{"WS-021/a syntax error is located", strings.Replace(example, `"name": "ExampleAPI",`, `"name": "ExampleAPI"`, 1), `"auth": {`, 0, "expected ',' or '}'"},
		{"WS-021/an unknown member is located", strings.Replace(example, `"name": "Example workspace",`, `"name": "Example workspace", "colour": 1,`, 1), `"colour"`, 0, `unknown member "colour"`},
		{"WS-021/a missing member is located", strings.Replace(example, "\"method\": \"POST\",\n", "", 1), `"kind": "request"`, -12, `missing member "method"`},
		{"WS-021/a wrong type is located", strings.Replace(example, `"auto_execute": true`, `"auto_execute": "yes"`, 1), `"yes"`, 0, "expected true or false"},
		{"WS-021/an invalid identifier is located", strings.Replace(example, `"01JDX3K7Q4N9V8R2T6W5Y1Z0AB"`, `"01JDX3K7Q4N9V8R2T6W5Y1Z0AI"`, 1), `"01JDX3K7Q4N9V8R2T6W5Y1Z0AI"`, 0, "invalid ULID"},
		{"WS-021/a duplicate identifier is rejected", strings.Replace(example, `"01JDX3K7Q4N9V8R2T6W5Y1Z0AH"`, `"01JDX3K7Q4N9V8R2T6W5Y1Z0AC"`, 1), "\"01JDX3K7Q4N9V8R2T6W5Y1Z0AC\",\n          \"name\": \"Authentication\"", 0, "already used at $.apis[0].id"},
		{"WS-021/a duplicate member is rejected", strings.Replace(example, `"name": "staging",`, `"name": "staging", "name": "x",`, 1), `"name": "x"`, 0, `duplicate member "name"`},
		{"WS-021/an unknown body type is rejected", strings.Replace(example, `"type": "json"`, `"type": "yaml"`, 1), `"yaml"`, 0, `"yaml" is not one of`},
		{"WS-021/a lifetime needs exactly one member", strings.Replace(example, `{ "field": "$.expires_in" }`, `{ "field": "$.x", "seconds": 5 }`, 1), `{ "field": "$.x"`, 0, "exactly one"},
		{"WS-021/a reference needs an identifier", strings.Replace(example, `"api_version@01JDX3K7Q4N9V8R2T6W5Y1Z0AD", "value"`, `"api_version", "value"`, 1), `"api_version", "value"`, 0, "name@identifier"},
		{"TPL-013/a template reference without identifier is rejected", strings.Replace(example, `{{env.api_version@01JDX3K7Q4N9V8R2T6W5Y1Z0AD}}`, `{{env.api_version}}`, 1), `"/{{env.api_version}}/auth/token"`, 0, "lacks an identifier"},
		{"TPL-013/a template in a body line is checked", strings.Replace(example, `{{secret.client_secret@01JDX3K7Q4N9V8R2T6W5Y1Z0AE}}`, `{{secret.client_secret}}`, 1), `"  \"secret\": \"{{secret.client_secret}}\""`, 0, "lacks an identifier"},
		{"WS-021/a template syntax error is rejected", strings.Replace(example, `"value": "application/json"`, `"value": "{{env.}}"`, 1), `"{{env.}}"`, 0, "invalid template"},
		{"WS-021/trailing content is rejected", example + "{}", "\n{}", 1, "unexpected content"},
		{"WS-021/a byte order mark is rejected", "\uFEFF" + example, "\uFEFF", 0, "byte order mark"},
		{"WS-021/invalid UTF-8 is rejected", strings.Replace(example, "Example workspace", "Example \xff workspace", 1), "\xff", 0, "not valid UTF-8"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := Decode([]byte(testCase.text))
			var formatError *FormatError
			if !errors.As(err, &formatError) || !errors.Is(err, ErrInvalidFormat) {
				t.Fatalf("Decode() error = %v, want a *FormatError", err)
			}
			offset := strings.Index(testCase.text, testCase.at)
			if offset < 0 {
				t.Fatalf("the test text does not contain %q", testCase.at)
			}
			want := newFormatError([]byte(testCase.text), offset+testCase.shift, "", "")
			if formatError.Line != want.Line || formatError.Column != want.Column || !strings.Contains(formatError.Cause, testCase.cause) {
				t.Errorf("Decode() error = %v, want line %d, column %d, cause containing %q", err, want.Line, want.Column, testCase.cause)
			}
		})
	}

	t.Run("WS-021/lines and columns count from 1 and count characters", func(t *testing.T) {
		formatError := newFormatError([]byte("{\n  \"größe\": x"), len("{\n  \"größe\": "), "", "")
		if formatError.Line != 2 || formatError.Column != 12 {
			t.Errorf("position = %d:%d, want 2:12", formatError.Line, formatError.Column)
		}
	})

	t.Run("WS-021/duplicate API names are rejected", func(t *testing.T) {
		text := strings.Replace(string(readGolden(t, "complete.json")), `"name": "Empty API"`, `"name": "Shop API"`, 1)
		if _, err := Decode([]byte(text)); err == nil || !strings.Contains(err.Error(), `API name "Shop API"`) {
			t.Errorf("Decode() error = %v", err)
		}
	})

	t.Run("WS-021/duplicate request names in an API are rejected", func(t *testing.T) {
		text := strings.Replace(string(readGolden(t, "complete.json")), `"name": "upload"`, `"name": "createOrder"`, 1)
		if _, err := Decode([]byte(text)); err == nil || !strings.Contains(err.Error(), `request name "createOrder"`) {
			t.Errorf("Decode() error = %v", err)
		}
	})

	t.Run("TPL-012/saving updates the names stored in references", func(t *testing.T) {
		workspace := mustDecode(t, readGolden(t, "example.json"))
		api := workspace.APIs[0]
		api.Variables[0].Name = "version"
		request := workspace.Request("01JDX3K7Q4N9V8R2T6W5Y1Z0AJ")
		request.Name = "fetchToken"
		values := request.Values.Saved()
		values.Extractions[0].Name = "access"
		request.Values = model.NewTracked(values)
		encoded := string(Encode(workspace))
		for _, want := range []string{
			`"url": "/{{env.version@01JDX3K7Q4N9V8R2T6W5Y1Z0AD}}/auth/token"`,
			`"{{ref.fetchToken@01JDX3K7Q4N9V8R2T6W5Y1Z0AJ.access@01JDX3K7Q4N9V8R2T6W5Y1Z0AK}}"`,
			`{ "variable": "version@01JDX3K7Q4N9V8R2T6W5Y1Z0AD", "value": "v1" }`,
		} {
			if !strings.Contains(encoded, want) {
				t.Errorf("the encoded workspace lacks %s:\n%s", want, encoded)
			}
		}
	})

	t.Run("TPL-012/references to deleted elements keep their stored name", func(t *testing.T) {
		workspace := mustDecode(t, readGolden(t, "example.json"))
		workspace.APIs[0].Variables = nil
		if encoded := string(Encode(workspace)); !strings.Contains(encoded, "{{env.api_version@01JDX3K7Q4N9V8R2T6W5Y1Z0AD}}") {
			t.Errorf("the dangling reference changed:\n%s", encoded)
		}
	})

	t.Run("WS-021/a newer schema version is refused", func(t *testing.T) {
		text := strings.Replace(example, `"schema_version": 2`, `"schema_version": 3`, 1)
		if _, err := Decode([]byte(text)); !errors.Is(err, ErrUnsupportedVersion) {
			t.Errorf("Decode() error = %v, want %v", err, ErrUnsupportedVersion)
		}
	})
}

func readGolden(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustDecode(t *testing.T, data []byte) *model.Workspace {
	t.Helper()
	workspace, err := Decode(data)
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	return workspace
}

func TestChainAuthentication(t *testing.T) {
	complete := string(readGolden(t, "complete.json"))
	t.Run("AUTH-015/a chain authentication with bearer and the default path is stored without name and path", func(t *testing.T) {
		text := strings.Replace(complete, `"source": "$.token",
            "apply": "header",
            "name": "X-Token"`, `"apply": "bearer"`, 1)
		workspace := mustDecode(t, []byte(text))
		auth := workspace.Request("01JDX3K7Q4N9V8R2T6W5Y1Z008").Values.Saved().Auth
		if auth.Type != model.AuthChain || auth.Chain != "01JDX3K7Q4N9V8R2T6W5Y1Z007" || auth.Source != model.DefaultChainSource || auth.Apply != model.ApplyBearer {
			t.Errorf("auth = %+v", auth)
		}
		if encoded := string(Encode(workspace)); !strings.Contains(encoded, `"auth": { "type": "chain", "chain": "01JDX3K7Q4N9V8R2T6W5Y1Z007", "apply": "bearer" }`) {
			t.Errorf("encoded:\n%s", encoded)
		}
	})

	t.Run("WS-021/a chain authentication with an unknown application or without chain is rejected", func(t *testing.T) {
		for _, change := range [][2]string{{`"apply": "header"`, `"apply": "cookie"`}, {`"chain": "01JDX3K7Q4N9V8R2T6W5Y1Z007",`, ``}} {
			if _, err := Decode([]byte(strings.Replace(complete, change[0], change[1], 1))); err == nil {
				t.Errorf("%q was accepted", change[1])
			}
		}
	})
}
