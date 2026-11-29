package template

import (
	"testing"

	"nightwulf.org/alviss/model"
)

func TestEscapeJSONControls(t *testing.T) {
	t.Run("TPL-005/control characters are escaped", func(t *testing.T) {
		if got := EscapeJSON("\n \r \t \b \f" + string(rune(1))); got != `\n \r \t \b \f\u0001` {
			t.Errorf("EscapeJSON() = %q", got)
		}
	})
}

func TestFormEdges(t *testing.T) {
	id := model.ULID("01JDX3K7Q4N9V8R2T6W5Y1Z0AB")
	unknown := func(model.ULID) (string, bool) { return "", false }

	t.Run("TPL-010/targets without identifier and of missing elements keep their names", func(t *testing.T) {
		if got := ToDisplay("{{env.host}} {{env.old@"+string(id)+"}}", unknown); got != "{{env.host}} {{env.old}}" {
			t.Errorf("ToDisplay() = %q", got)
		}
	})

	t.Run("TPL-010/expressions already in storage form are kept", func(t *testing.T) {
		lookup := func(string, []string) ([]model.ULID, bool) { return []model.ULID{id}, true }
		text := "{{env.host@" + string(id) + "}}"
		if got := ToStorage(text, lookup); got != text {
			t.Errorf("ToStorage() = %q", got)
		}
	})

	t.Run("TPL-012/targets without identifier are not renamed", func(t *testing.T) {
		if got := Rename("{{env.host}}", unknown); got != "{{env.host}}" {
			t.Errorf("Rename() = %q", got)
		}
	})

	t.Run("TPL-014/an expression is written in display form", func(t *testing.T) {
		parsed, errs := Scan(`{{env."a b"@` + string(id) + `}}`)
		if len(errs) != 0 || parsed.Expressions()[0].String() != `{{env."a b"}}` {
			t.Errorf("String() = %q, %v", parsed.Expressions()[0].String(), errs)
		}
	})
}

func TestScanErrors(t *testing.T) {
	t.Run("TPL-008/invalid quoted names, identifiers and incomplete expressions are syntax errors", func(t *testing.T) {
		for _, text := range []string{
			"{{env." + `"a` + string([]byte{0xff}) + `"}}`,
			`{{env."a \x"}}`,
			"{{env." + `"a` + string(rune(1)) + `"}}`,
			"{{env",
			"{{env.a",
			"{{env.",
			"{{env.a@",
			"{{env.a@01JDX3K7Q4N9V8R2T6W5Y1Z0AI}}",
		} {
			if _, errs := Scan(text); len(errs) == 0 {
				t.Errorf("Scan(%q) found no error", text)
			}
		}
	})
}
