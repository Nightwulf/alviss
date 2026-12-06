package jsonpath

import (
	"errors"
	"testing"
)

func TestLocate(t *testing.T) {
	text := []byte(`{
  "regions": [ { "id": "R-17", "name": "Ber\"lin" }, { "id": 18 } ],
  "count" : 2,
  "nested": {"a": {"b": [true, null, -1.5e3]}},
  "empty": [], "object": {},
  "dup": 1, "dup": "last"
}`)
	locate := func(t *testing.T, path string) (string, bool) {
		t.Helper()
		query, err := Parse(path)
		if err != nil {
			t.Fatal(err)
		}
		segments, ok := query.Segments()
		if !ok {
			t.Fatalf("%s is not singular", path)
		}
		start, end, found, err := Locate(text, segments)
		if err != nil {
			t.Fatal(err)
		}
		return string(text[start:end]), found
	}

	t.Run("CHN-006/the span of the value at a singular path is found in the text", func(t *testing.T) {
		cases := map[string]string{
			"$":                     string(text),
			"$.regions[0].id":       `"R-17"`,
			"$.regions[0].name":     `"Ber\"lin"`,
			"$.regions[-1]":         `{ "id": 18 }`,
			"$.regions[1].id":       `18`,
			"$.count":               `2`,
			"$.nested.a.b[2]":       `-1.5e3`,
			"$.nested.a.b[1]":       `null`,
			"$['nested']['a']['b']": `[true, null, -1.5e3]`,
			"$.empty":               `[]`,
			"$.object":              `{}`,
			"$.dup":                 `"last"`,
		}
		for path, want := range cases {
			if got, found := locate(t, path); !found || got != want {
				t.Errorf("Locate(%s) = %q, %v, want %q", path, got, found, want)
			}
		}
	})

	t.Run("CHN-007/missing values are not found", func(t *testing.T) {
		for _, path := range []string{"$.missing", "$.regions[2]", "$.regions[-3]", "$.count.x", "$.regions.id", "$.nested[0]", "$.empty[0]", "$.object.x"} {
			if _, found := locate(t, path); found {
				t.Errorf("Locate(%s) found a value", path)
			}
		}
	})

	t.Run("CHN-006/a text that is no JSON is refused", func(t *testing.T) {
		if _, _, _, err := Locate([]byte(`{"a": `), nil); !errors.Is(err, ErrInvalidJSON) {
			t.Errorf("Locate() error = %v", err)
		}
		if start, end, found, err := Locate([]byte(` 42 `), nil); err != nil || !found || start != 1 || end != 3 {
			t.Errorf("Locate() of a number = %d, %d, %v, %v", start, end, found, err)
		}
	})

	t.Run("CHN-004/only singular queries have segments", func(t *testing.T) {
		query, _ := Parse("$.hotels[*].code")
		if segments, ok := query.Segments(); ok || segments != nil {
			t.Errorf("Segments() = %v, %v", segments, ok)
		}
	})
}
