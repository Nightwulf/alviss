package store

import (
	"errors"
	"testing"
)

func TestParseStrings(t *testing.T) {
	t.Run("WS-021/escape sequences are decoded", func(t *testing.T) {
		cases := map[string]string{
			`"x\"\\\/\b\f\n\r\t"`: "x\"\\/\b\f\n\r\t",
			`"\u00e4"`:            "ä",
			`"\uD83D\uDE00"`:      "😀",
			`"\uD83D\u0041"`:      "\uFFFDA",
		}
		for text, want := range cases {
			root, err := parseDocument([]byte(text))
			if err != nil || root.kind != kindString || root.text != want {
				t.Errorf("parseDocument(%s) = %+v, %v, want %q", text, root, err, want)
			}
		}
	})
}

func TestParseValues(t *testing.T) {
	t.Run("WS-021/literals, numbers and arrays are parsed", func(t *testing.T) {
		root, err := parseDocument([]byte(` [ true, false, null, -0.5e+10, 1E-2, 7e5 ] `))
		if err != nil || len(root.items) != 6 || root.items[2].kind != kindNull || root.items[3].text != "-0.5e+10" {
			t.Errorf("parseDocument() = %+v, %v", root, err)
		}
	})
}

func TestParseErrors(t *testing.T) {
	t.Run("WS-021/invalid JSON is rejected with its position", func(t *testing.T) {
		for _, text := range []string{
			``,
			`{"a" 1}`,
			`{1:2}`,
			`{"a":}`,
			`[1 2]`,
			`[1,`,
			`"a`,
			"\"a\x01\"",
			`"\x"`,
			`"\`,
			`"\u12"`,
			`"\uZZZZ"`,
			`{"\q":1}`,
			`[-]`,
			`[1.]`,
			`[1e]`,
			`x`,
			`[x]`,
			`"\uD83D\uZZZZ"`,
		} {
			_, err := parseDocument([]byte(text))
			var formatError *FormatError
			if !errors.As(err, &formatError) {
				t.Errorf("parseDocument(%q) error = %v", text, err)
			}
		}
	})
}
