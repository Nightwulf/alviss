package ui

import (
	"strings"
	"testing"
	"unicode"
)

func TestPrettyJSON(test *testing.T) {
	test.Run("RSP-016/JSON is indented", func(test *testing.T) {
		got, ok := prettyJSON(`{"a":[1,2],"b":{}}`)
		want := "{\n  \"a\": [\n    1,\n    2\n  ],\n  \"b\": {}\n}"
		if !ok || got != want {
			test.Errorf("prettyJSON() = %q, %v, want %q", got, ok, want)
		}
	})

	test.Run("RSP-016/pretty-printing JSON changes only whitespace", func(test *testing.T) {
		original := `{"text":"a  b\nä","number":1.50e+3,"nested":[{"x":null,"y":true}]}`
		got, ok := prettyJSON(original)
		if !ok || removeWhitespace(got) != removeWhitespace(original) {
			test.Errorf("prettyJSON() = %q changed more than whitespace", got)
		}
		if !strings.Contains(got, `"a  b\nä"`) || !strings.Contains(got, "1.50e+3") {
			test.Errorf("prettyJSON() = %q changed a string or number literal", got)
		}
	})

	test.Run("RSP-017/invalid JSON is not pretty-printed", func(test *testing.T) {
		if _, ok := prettyJSON(`{"a":`); ok {
			test.Error("prettyJSON() reported success for invalid JSON")
		}
	})
}

func TestPrettyXML(test *testing.T) {
	test.Run("RSP-016/XML elements are indented by depth", func(test *testing.T) {
		got, ok := prettyXML(`<a><b><c/></b><d>text</d></a>`)
		want := "<a>\n  <b>\n    <c/>\n  </b>\n  <d>text</d>\n</a>"
		if !ok || got != want {
			test.Errorf("prettyXML() = %q, %v, want %q", got, ok, want)
		}
	})

	test.Run("RSP-016/existing indentation is replaced", func(test *testing.T) {
		got, ok := prettyXML("<a>\n\t\t<b/>\n</a>\n")
		want := "<a>\n  <b/>\n</a>"
		if !ok || got != want {
			test.Errorf("prettyXML() = %q, %v, want %q", got, ok, want)
		}
	})

	test.Run("RSP-016/pretty-printing XML changes only whitespace", func(test *testing.T) {
		original := `<?xml version="1.0"?><!DOCTYPE note [<!ENTITY x "y>z">]>` +
			`<note a="1>2" b='q'><!-- a > comment --><to>Tove</to>` +
			`<p>Hello <b>bold</b> world</p><![CDATA[<raw> & data]]><empty /></note>`
		got, ok := prettyXML(original)
		if !ok || removeWhitespace(got) != removeWhitespace(original) {
			test.Errorf("prettyXML() = %q changed more than whitespace", got)
		}
		for _, kept := range []string{`<note a="1>2" b='q'>`, "<!-- a > comment -->", "<p>Hello <b>bold</b> world", "<![CDATA[<raw> & data]]>"} {
			if !strings.Contains(got, kept) {
				test.Errorf("prettyXML() = %q lost %q", got, kept)
			}
		}
	})

	test.Run("RSP-017/malformed XML is not pretty-printed", func(test *testing.T) {
		for _, text := range []string{"<a><b", "<!-- open", "plain text", ""} {
			if _, ok := prettyXML(text); ok {
				test.Errorf("prettyXML(%q) reported success", text)
			}
		}
	})
}

func removeWhitespace(text string) string {
	return strings.Map(func(char rune) rune {
		if unicode.IsSpace(char) {
			return -1
		}
		return char
	}, text)
}
