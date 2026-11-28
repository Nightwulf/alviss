package template

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

const (
	requestID    = model.ULID("01JDX3K7Q4N9V8R2T6W5Y1Z0AJ")
	extractionID = model.ULID("01JDX3K7Q4N9V8R2T6W5Y1Z0AK")
	variableID   = model.ULID("01JDX3K7Q4N9V8R2T6W5Y1Z0AD")
	apiID        = model.ULID("01JDX3K7Q4N9V8R2T6W5Y1Z0AC")
)

func TestParse(test *testing.T) {
	test.Run("TPL-002/all namespaces are parsed", func(test *testing.T) {
		cases := map[string]struct {
			namespace string
			names     []string
		}{
			"{{env.api_version}}":               {Env, []string{"api_version"}},
			"{{secret.client_secret}}":          {Secret, []string{"client_secret"}},
			"{{ref.getToken.token}}":            {Ref, []string{"getToken", "token"}},
			"{{ref.OtherAPI.getToken.token}}":   {Ref, []string{"OtherAPI", "getToken", "token"}},
			"{{ \tenv.spaced  }}":               {Env, []string{"spaced"}},
			`{{env."name with \"quotes\" \\"}}`: {Env, []string{`name with "quotes" \`}},
			"{{env.a-b_9}}":                     {Env, []string{"a-b_9"}},
			`{{env."grüße"}}`:                   {Env, []string{"grüße"}},
		}
		for text, want := range cases {
			parsed, err := Parse(text, Display)
			if err != nil {
				test.Errorf("Parse(%q) error = %v", text, err)
				continue
			}
			expressions := parsed.Expressions()
			if len(expressions) != 1 || expressions[0].Namespace != want.namespace || !sameNames(expressions[0], want.names) {
				test.Errorf("Parse(%q) = %+v, want %v %v", text, expressions, want.namespace, want.names)
			}
		}
	})

	test.Run("TPL-002/literal text and expressions alternate", func(test *testing.T) {
		parsed, err := Parse("/{{env.v}}/users/{{env.id}}?x=1", Display)
		if err != nil {
			test.Fatal(err)
		}
		var kinds []string
		for _, part := range parsed.Parts {
			if part.Expression != nil {
				kinds = append(kinds, part.Expression.Targets[0].Name)
			} else {
				kinds = append(kinds, part.Text)
			}
		}
		if got := strings.Join(kinds, "|"); got != "/|v|/users/|id|?x=1" {
			test.Errorf("parts = %s", got)
		}
	})

	test.Run("TPL-002/B.4 rule 1: an opening always starts an expression", func(test *testing.T) {
		for _, text := range []string{"{{", "a {{ b", "{{env}}", "{{env.}}", "{{other.x}}", "{{env.x", "{{env.x}", "{{ref.only}}",
			"{{ref.a.b.c.d}}", "{{env.a.b}}", "{{env.1x}}", `{{env."open}}`, "{{env.x@0123}}", "{{}}"} {
			if _, err := Parse(text, Display); err == nil {
				test.Errorf("Parse(%q) error = nil, want a syntax error", text)
			}
		}
	})

	test.Run("TPL-002/B.4 rule 2: an escaped opening is literal text", func(test *testing.T) {
		parsed, err := Parse(`a \{{env.x}} b`, Display)
		if err != nil {
			test.Fatal(err)
		}
		if len(parsed.Parts) != 1 || parsed.Parts[0].Text != "a {{env.x}} b" {
			test.Errorf("parts = %+v", parsed.Parts)
		}
	})

	test.Run("TPL-002/B.4 rule 3: a backslash not followed by an opening is literal text", func(test *testing.T) {
		parsed, err := Parse(`C:\path \{ \\{{env.x}}`, Display)
		if err != nil {
			test.Fatal(err)
		}
		if parsed.Parts[0].Text != `C:\path \{ \{{env.x}}` {
			test.Errorf("text = %q", parsed.Parts[0].Text)
		}
		if _, err := Parse(`\\{{env.x}}x`, Display); err != nil {
			test.Errorf("Parse() error = %v", err)
		}
	})

	test.Run("TPL-013/B.4 rule 4: storage form requires identifiers", func(test *testing.T) {
		if _, err := Parse("{{env.api_version}}", Storage); err == nil || !strings.Contains(err.Error(), "lacks an identifier") {
			test.Errorf("Parse() error = %v, want a missing identifier", err)
		}
		parsed, err := Parse("{{ref.getToken@"+string(requestID)+".token@"+string(extractionID)+"}}", Storage)
		if err != nil {
			test.Fatal(err)
		}
		targets := parsed.Expressions()[0].Targets
		if targets[0].ID != requestID || targets[1].ID != extractionID || targets[1].Name != "token" {
			test.Errorf("targets = %+v", targets)
		}
	})

	test.Run("TPL-002/B.4 rule 4: display form contains no identifiers", func(test *testing.T) {
		if _, err := Parse("{{env.v@"+string(variableID)+"}}", Display); err == nil {
			test.Error("Parse() error = nil, want an error")
		}
	})

	test.Run("TPL-008/the position of a syntax error is reported", func(test *testing.T) {
		cases := map[string]int{
			"abc {{env.x":        11,
			"{{oops.x}}":         2,
			"{{env.x y}}":        8,
			"ok {{env.x}} {{ }}": 16,
		}
		for text, offset := range cases {
			_, err := Parse(text, Display)
			var syntaxError *SyntaxError
			if !errors.As(err, &syntaxError) || syntaxError.Offset != offset {
				test.Errorf("Parse(%q) error = %v, want offset %d", text, err, offset)
			}
		}
	})

	test.Run("TPL-008/Scan reports every error and keeps the text", func(test *testing.T) {
		parsed, errs := Scan("{{x}} {{env.ok}} {{")
		if len(errs) != 2 || len(parsed.Expressions()) != 1 {
			test.Fatalf("errors = %v, expressions = %v", errs, parsed.Expressions())
		}
		if parsed.Parts[0].Text != "{{x}} " || parsed.Parts[2].Text != " {{" {
			test.Errorf("parts = %+v", parsed.Parts)
		}
	})
}

func TestForms(test *testing.T) {
	names := map[model.ULID]string{requestID: "getToken", extractionID: "token", variableID: "api version", apiID: "Shop"}
	nameOf := func(id model.ULID) (string, bool) {
		name, ok := names[id]
		return name, ok
	}
	lookup := func(namespace string, targets []string) ([]model.ULID, bool) {
		var ids []model.ULID
		for _, target := range targets {
			found := false
			for id, name := range names {
				if name == target {
					ids, found = append(ids, id), true
				}
			}
			if !found {
				return nil, false
			}
		}
		return ids, true
	}
	storage := "Bearer {{ref.getToken@" + string(requestID) + ".token@" + string(extractionID) + "}} " +
		`{{ env."api version"@` + string(variableID) + " }}"

	test.Run("TPL-010/storage form round-trips byte for byte", func(test *testing.T) {
		unknown := func(model.ULID) (string, bool) { return "", false }
		for _, text := range []string{storage, `\{{literal}} \x {{env."quoted"@` + string(variableID) + `}} {{broken`, "no templates"} {
			if renamed := Rename(text, unknown); renamed != text {
				test.Errorf("Rename() = %q, want %q", renamed, text)
			}
		}
		if renamed := Rename(storage, nameOf); renamed != storage {
			test.Errorf("Rename() with current names = %q, want %q", renamed, storage)
		}
	})

	test.Run("TPL-010/display form shows the current names", func(test *testing.T) {
		want := `Bearer {{ref.getToken.token}} {{ env."api version" }}`
		if display := ToDisplay(storage, nameOf); display != want {
			test.Errorf("ToDisplay() = %q, want %q", display, want)
		}
	})

	test.Run("TPL-010/display form converts to storage form", func(test *testing.T) {
		display := ToDisplay(storage, nameOf)
		if converted := ToStorage(display, lookup); converted != storage {
			test.Errorf("ToStorage() = %q, want %q", converted, storage)
		}
	})

	test.Run("TPL-011/references are resolved by identifier only", func(test *testing.T) {
		stale := "{{env.oldname@" + string(variableID) + "}}"
		if display := ToDisplay(stale, nameOf); display != `{{env."api version"}}` {
			test.Errorf("ToDisplay() = %q", display)
		}
	})

	test.Run("TPL-012/renaming updates the stored names", func(test *testing.T) {
		stale := "{{ref.oldRequest@" + string(requestID) + ".token@" + string(extractionID) + "}}"
		want := "{{ref.getToken@" + string(requestID) + ".token@" + string(extractionID) + "}}"
		if renamed := Rename(stale, nameOf); renamed != want {
			test.Errorf("Rename() = %q, want %q", renamed, want)
		}
	})

	test.Run("TPL-009/unknown names and invalid expressions stay unchanged", func(test *testing.T) {
		text := "{{env.unknown}} {{env. broken"
		if converted := ToStorage(text, lookup); converted != text {
			test.Errorf("ToStorage() = %q, want %q", converted, text)
		}
	})

	test.Run("names that are no identifiers are quoted", func(test *testing.T) {
		cases := map[string]string{"plain_name": "plain_name", "with space": `"with space"`, `a"b\c`: `"a\"b\\c"`, "9lives": `"9lives"`, "": `""`}
		for name, want := range cases {
			if formatted := FormatName(name); formatted != want {
				test.Errorf("FormatName(%q) = %q, want %q", name, formatted, want)
			}
		}
	})
}

func TestEvaluate(test *testing.T) {
	values := map[string]string{"plain": "v1", "braces": "{{env.plain}}", "quote": `say "hi"\`, "spaced": "a b/c&d=e",
		"server": "https://api.example.org", "number": "42"}
	resolve := func(expression *Expression) (string, error) {
		value, ok := values[expression.Targets[0].Name]
		if !ok {
			return "", fmt.Errorf("undefined %s", expression.Targets[0].Name)
		}
		return value, nil
	}
	evaluate := func(test *testing.T, text string, context Context) string {
		test.Helper()
		parsed, err := Parse(text, Display)
		if err != nil {
			test.Fatal(err)
		}
		result, err := parsed.Evaluate(context, resolve)
		if err != nil {
			test.Fatal(err)
		}
		return result
	}

	test.Run("TPL-003/a value containing an expression is inserted literally", func(test *testing.T) {
		if result := evaluate(test, "x {{env.braces}} y", Verbatim); result != "x {{env.plain}} y" {
			test.Errorf("result = %q", result)
		}
	})

	test.Run("TPL-004/values in path segments and query components are percent-encoded", func(test *testing.T) {
		result := evaluate(test, "{{env.server}}/v/{{env.spaced}}?q={{env.spaced}}&n={{env.number}}", URL)
		if want := "https://api.example.org/v/a%20b%2Fc&d=e?q=a+b%2Fc%26d%3De&n=42"; result != want {
			test.Errorf("result = %q, want %q", result, want)
		}
		if result := evaluate(test, "https://{{env.plain}}.example.org:8080/{{env.plain}}", URL); result != "https://v1.example.org:8080/v1" {
			test.Errorf("result = %q", result)
		}
	})

	test.Run("TPL-005/values inside JSON strings are escaped and outside inserted verbatim", func(test *testing.T) {
		result := evaluate(test, `{"text": "{{env.quote}}", "count": {{env.number}}, "esc": "\"{{env.quote}}"}`, JSON)
		var decoded map[string]any
		if err := json.Unmarshal([]byte(result), &decoded); err != nil {
			test.Fatalf("result %q is no valid JSON: %v", result, err)
		}
		if decoded["text"] != `say "hi"\` || decoded["count"] != float64(42) || decoded["esc"] != `"say "hi"\` {
			test.Errorf("decoded = %v", decoded)
		}
	})

	test.Run("TPL-005/a substituted value does not change the string state", func(test *testing.T) {
		result := evaluate(test, `[{{env.quote}}, "{{env.plain}}"]`, JSON)
		if result != `[say "hi"\, "v1"]` {
			test.Errorf("result = %q", result)
		}
	})

	test.Run("TPL-009/an undefined reference fails the evaluation", func(test *testing.T) {
		parsed, _ := Parse("{{env.missing}}", Display)
		if _, err := parsed.Evaluate(Verbatim, resolve); err == nil {
			test.Error("Evaluate() error = nil, want an error")
		}
	})

	test.Run("concatenated templates are evaluated as one", func(test *testing.T) {
		base, _ := Parse("{{env.server}}", Display)
		path, _ := Parse("/{{env.spaced}}", Display)
		result, err := Concat(base, path).Evaluate(URL, resolve)
		if err != nil || result != "https://api.example.org/a%20b%2Fc&d=e" {
			test.Errorf("result = %q, %v", result, err)
		}
	})
}

func sameNames(expression *Expression, names []string) bool {
	if len(expression.Targets) != len(names) {
		return false
	}
	for idx, target := range expression.Targets {
		if target.Name != names[idx] {
			return false
		}
	}
	return true
}
