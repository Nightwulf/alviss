package i18n

import "testing"

func TestTr(test *testing.T) {
	cases := []struct {
		name string
		text string
		args []any
		want string
	}{
		{"text without placeholders is returned unchanged", "Send request", nil, "Send request"},
		{"placeholders are replaced by position", "%1 of %2", []any{3, 7}, "3 of 7"},
		{"placeholders can appear in any order", "%2 before %1", []any{"first", "second"}, "second before first"},
		{"a placeholder can be used more than once", "%1 and %1", []any{"x"}, "x and x"},
		{"two-digit placeholders are supported", "%10", []any{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, "10"},
		{"a placeholder without argument is kept", "%1 %2", []any{"a"}, "a %2"},
		{"a placeholder number zero is kept", "%0", []any{"a"}, "%0"},
		{"a double percent sign produces a literal percent sign", "100%% of %1", []any{"x"}, "100% of x"},
		{"a single percent sign is kept", "50% off", nil, "50% off"},
		{"a trailing percent sign is kept", "100%", nil, "100%"},
		{"non-ASCII text is kept", "Größe: %1", []any{"5 MiB"}, "Größe: 5 MiB"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			got := Tr(testCase.text, testCase.args...)
			if got != testCase.want {
				test.Errorf("Tr(%q, %v) = %q, want %q", testCase.text, testCase.args, got, testCase.want)
			}
		})
	}
}
