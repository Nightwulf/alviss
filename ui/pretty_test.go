package ui

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"unicode"
)

func TestPrettyJSON(t *testing.T) {
	t.Run("RSP-016/JSON is indented", func(t *testing.T) {
		got, ok := prettyJSON(`{"a":[1,2],"b":{}}`)
		want := "{\n  \"a\": [\n    1,\n    2\n  ],\n  \"b\": {}\n}"
		if !ok || got != want {
			t.Errorf("prettyJSON() = %q, %v, want %q", got, ok, want)
		}
	})

	t.Run("RSP-016/pretty-printing JSON changes only whitespace", func(t *testing.T) {
		original := `{"text":"a  b\nä","number":1.50e+3,"nested":[{"x":null,"y":true}]}`
		got, ok := prettyJSON(original)
		if !ok || removeWhitespace(got) != removeWhitespace(original) {
			t.Errorf("prettyJSON() = %q changed more than whitespace", got)
		}
		if !strings.Contains(got, `"a  b\nä"`) || !strings.Contains(got, "1.50e+3") {
			t.Errorf("prettyJSON() = %q changed a string or number literal", got)
		}
	})

	t.Run("RSP-017/invalid JSON is not pretty-printed", func(t *testing.T) {
		if _, ok := prettyJSON(`{"a":`); ok {
			t.Error("prettyJSON() reported success for invalid JSON")
		}
	})

	// Each case is a JSON string, as in the body and as displayed.
	cases := []struct {
		name, body, want string
	}{
		{"escaped HTML is shown as characters", `"\u003cp\u003eText\u003c/p\u003e \u0026"`, `"<p>Text</p> &"`},
		{"umlauts are shown as characters, in either case of hex digits", `"\u00fc\u00DC"`, `"üÜ"`},
		{"a surrogate pair is shown as one character", `"\uD83D\ude00"`, `"😀"`},
		{"unpaired surrogates keep their escaped form", `"\uD83Dx \uD83D\u0041 \uDE00 \uD83D"`, `"\uD83Dx \uD83DA \uDE00 \uD83D"`},
		{"the quotation mark and the reverse solidus keep their escaped form", `"\u0022 \u005c \u005C"`, `"\u0022 \u005c \u005C"`},
		{"control characters keep their escaped form", `"\u0000 \u0007 \u001f \u007f \u0080 \u0085 \u009f"`, `"\u0000 \u0007 \u001f \u007f \u0080 \u0085 \u009f"`},
		{"the line and paragraph separators keep their escaped form", `"\u2028 \u2029"`, `"\u2028 \u2029"`},
		{"characters next to the exceptions are shown", `"\u0020 \u007e \u00a0 \u2027 \u202a"`, "\"  ~ \u00a0 \u2027 \u202a\""},
		{"other escapes stay unchanged", `"\n \" \\ \/ \t"`, `"\n \" \\ \/ \t"`},
		{"an escaped reverse solidus followed by u is no escape", `"\\u003c \\\u003c"`, `"\\u003c \\<"`},
		{"a string without escapes stays unchanged", `"plain"`, `"plain"`},
	}
	for _, test := range cases {
		t.Run("RSP-040/"+test.name, func(t *testing.T) {
			if got, ok := prettyJSON(test.body); !ok || got != test.want {
				t.Errorf("prettyJSON(%s) = %s, %v, want %s", test.body, got, ok, test.want)
			}
		})
	}

	t.Run("RSP-040/escapes in member names are shown as characters", func(t *testing.T) {
		got, ok := prettyJSON(`{"\u00e4\u0022":{"\u003cb\u003e":1}}`)
		want := "{\n  \"ä\\u0022\": {\n    \"<b>\": 1\n  }\n}"
		if !ok || got != want {
			t.Errorf("prettyJSON() = %q, %v, want %q", got, ok, want)
		}
	})

	t.Run("RSP-040/the displayed text is valid JSON with the same values", func(t *testing.T) {
		body := `{"html":"\u003cp\u003e","pair":"\uD83D\uDE00","lone":"\uD83D","quote":"\u0022\u005c","control":"\u0007\u2028",` +
			`"escaped":"\\u003c","\u00e4":["\u00fc",1,null]}`
		got, ok := prettyJSON(body)
		var original, displayed any
		if err := json.Unmarshal([]byte(body), &original); err != nil || !ok {
			t.Fatalf("body %v, pretty-printed %v", err, ok)
		}
		if err := json.Unmarshal([]byte(got), &displayed); err != nil || !reflect.DeepEqual(displayed, original) {
			t.Errorf("displayed %s: %v, values %v, want %v", got, err, displayed, original)
		}
	})
}

func TestPrettyXML(t *testing.T) {
	t.Run("RSP-016/XML elements are indented by depth", func(t *testing.T) {
		got, ok := prettyXML(`<a><b><c/></b><d>text</d></a>`)
		want := "<a>\n  <b>\n    <c/>\n  </b>\n  <d>text</d>\n</a>"
		if !ok || got != want {
			t.Errorf("prettyXML() = %q, %v, want %q", got, ok, want)
		}
	})

	t.Run("RSP-016/existing indentation is replaced", func(t *testing.T) {
		got, ok := prettyXML("<a>\n\t\t<b/>\n</a>\n")
		want := "<a>\n  <b/>\n</a>"
		if !ok || got != want {
			t.Errorf("prettyXML() = %q, %v, want %q", got, ok, want)
		}
	})

	t.Run("RSP-016/pretty-printing XML changes only whitespace", func(t *testing.T) {
		original := `<?xml version="1.0"?><!DOCTYPE note [<!ENTITY x "y>z">]>` +
			`<note a="1>2" b='q'><!-- a > comment --><to>Tove</to>` +
			`<p>Hello <b>bold</b> world</p><![CDATA[<raw> & data]]><empty /></note>`
		got, ok := prettyXML(original)
		if !ok || removeWhitespace(got) != removeWhitespace(original) {
			t.Errorf("prettyXML() = %q changed more than whitespace", got)
		}
		for _, kept := range []string{`<note a="1>2" b='q'>`, "<!-- a > comment -->", "<p>Hello <b>bold</b> world", "<![CDATA[<raw> & data]]>"} {
			if !strings.Contains(got, kept) {
				t.Errorf("prettyXML() = %q lost %q", got, kept)
			}
		}
	})

	t.Run("RSP-017/malformed XML is not pretty-printed", func(t *testing.T) {
		for _, text := range []string{"<a><b", "<!-- open", "plain text", ""} {
			if _, ok := prettyXML(text); ok {
				t.Errorf("prettyXML(%q) reported success", text)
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

func TestPrettyXMLEdges(t *testing.T) {
	t.Run("RSP-016/text after the last markup is kept", func(t *testing.T) {
		if pretty, ok := prettyXML("<a/>tail"); !ok || pretty != "<a/>tail" {
			t.Errorf("prettyXML() = %q, %v", pretty, ok)
		}
	})

	t.Run("RSP-016/an unterminated declaration is not pretty-printed", func(t *testing.T) {
		if _, ok := prettyXML("<!DOCTYPE a [ <!ENTITY x 'y'> "); ok {
			t.Error("prettyXML() succeeded")
		}
	})
}
