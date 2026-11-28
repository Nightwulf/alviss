// Package i18n provides the translation of user-visible text.
package i18n

import (
	"fmt"
	"strconv"
	"strings"
)

// Tr returns the translation of text with its placeholders replaced by args.
// Placeholders have the form %1 to %99 and refer to args by position, so that
// a translation can change the order of the arguments. The sequence %%
// produces a literal %. A placeholder without a matching argument is kept
// unchanged. No translations exist yet, so text itself is used.
func Tr(text string, args ...any) string {
	var result strings.Builder
	result.Grow(len(text))
	for idx := 0; idx < len(text); idx++ {
		if text[idx] != '%' {
			result.WriteByte(text[idx])
			continue
		}
		if idx+1 < len(text) && text[idx+1] == '%' {
			result.WriteByte('%')
			idx++
			continue
		}
		end := idx + 1
		for end < len(text) && end < idx+3 && isDigit(text[end]) {
			end++
		}
		position, err := strconv.Atoi(text[idx+1 : end])
		if err != nil || position < 1 || position > len(args) {
			result.WriteString(text[idx:end])
		} else {
			fmt.Fprint(&result, args[position-1])
		}
		idx = end - 1
	}
	return result.String()
}

func isDigit(char byte) bool {
	return char >= '0' && char <= '9'
}
