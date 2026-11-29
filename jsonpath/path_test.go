package jsonpath

import "testing"

func TestDisplayPath(t *testing.T) {
	cases := []struct {
		name     string
		segments []Segment
		want     string
	}{
		{"RSP-012/the root is written as $", nil, "$"},
		{"RSP-012/the example of Appendix D.2 is reproduced",
			[]Segment{NameSegment("offers"), IndexSegment(0), NameSegment("room type"), NameSegment("price")},
			"$.offers[0]['room type'].price"},
		{"RSP-012/identifier-like names use the shorthand", []Segment{NameSegment("_id2")}, "$._id2"},
		{"RSP-012/names starting with a digit are bracketed", []Segment{NameSegment("2nd")}, "$['2nd']"},
		{"RSP-012/names with hyphens are bracketed", []Segment{NameSegment("x-rate")}, "$['x-rate']"},
		{"RSP-012/non-ASCII names are bracketed", []Segment{NameSegment("größe")}, "$['größe']"},
		{"RSP-012/the empty name is bracketed", []Segment{NameSegment("")}, "$['']"},
		{"RSP-012/quotes and backslashes are escaped", []Segment{NameSegment(`it's a\b`)}, `$['it\'s a\\b']`},
		{"RSP-012/control characters are escaped", []Segment{NameSegment("a\nb\x01")}, `$['a\nb\u0001']`},
		{"RSP-012/all short escapes are used", []Segment{NameSegment("\b\f\r\t")}, `$['\b\f\r\t']`},
		{"RSP-012/array elements use non-negative indices", []Segment{IndexSegment(12), IndexSegment(0)}, "$[12][0]"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := DisplayPath(testCase.segments); got != testCase.want {
				t.Errorf("DisplayPath() = %q, want %q", got, testCase.want)
			}
		})
	}
}
