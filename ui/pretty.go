package ui

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	indent = "  "

	markupOther markupKind = iota
	markupOpen
	markupClose
)

type markupKind int

// prettyJSON indents text and shows \u escapes in strings as the characters
// they encode (RSP-016, RSP-040). Otherwise only whitespace between tokens
// changes, so the result is valid JSON with the same values. It reports
// false if text is not valid JSON.
func prettyJSON(text string) (string, bool) {
	var buffer bytes.Buffer
	if err := json.Indent(&buffer, []byte(text), "", indent); err != nil {
		return "", false
	}
	return unescapeJSON(buffer.String()), true
}

// unescapeJSON replaces the \u escapes in the strings of the valid JSON text,
// member names included, by the characters they encode, combining surrogate
// pairs (RSP-040). The quotation mark, the reverse solidus, control
// characters, the line and paragraph separators and unpaired surrogates keep
// their escaped form, so that the text stays valid JSON with the same values
// and the separators do not break the lines of the response view. In valid
// JSON a reverse solidus occurs only inside strings, so nothing outside
// strings is replaced. Other escapes stay unchanged.
func unescapeJSON(text string) string {
	if !strings.Contains(text, `\u`) {
		return text
	}
	var result strings.Builder
	result.Grow(len(text))
	for pos := 0; pos < len(text); {
		next := strings.IndexByte(text[pos:], '\\')
		if next < 0 {
			result.WriteString(text[pos:])
			break
		}
		result.WriteString(text[pos : pos+next])
		pos += next
		if text[pos+1] != 'u' {
			// An escape such as \n or \\ is kept as a whole, so that the
			// text after an escaped reverse solidus is no escape.
			result.WriteString(text[pos : pos+2])
			pos += 2
			continue
		}
		char, size := decodeEscape(text, pos)
		if keepEscaped(char) {
			result.WriteString(text[pos : pos+size])
		} else {
			result.WriteRune(char)
		}
		pos += size
	}
	return result.String()
}

// escapeLength is the length of a \uXXXX escape.
const escapeLength = len(`\u0000`)

// decodeEscape returns the character encoded by the \u escape at pos of
// valid JSON and the length of its escaped form: of two escapes for a
// surrogate pair. An unpaired surrogate is returned as such.
func decodeEscape(text string, pos int) (rune, int) {
	unit := escapeUnit(text, pos)
	if !utf16.IsSurrogate(unit) {
		return unit, escapeLength
	}
	next := pos + escapeLength
	if next+escapeLength <= len(text) && strings.HasPrefix(text[next:], `\u`) {
		// DecodeRune returns the replacement character for no valid pair.
		if char := utf16.DecodeRune(unit, escapeUnit(text, next)); char != utf8.RuneError {
			return char, 2 * escapeLength
		}
	}
	return unit, escapeLength
}

// escapeUnit returns the UTF-16 code unit of the \u escape at pos of valid
// JSON.
func escapeUnit(text string, pos int) rune {
	unit, _ := strconv.ParseUint(text[pos+2:pos+escapeLength], 16, 16)
	return rune(unit)
}

// keepEscaped reports whether char keeps its escaped form (RSP-040).
func keepEscaped(char rune) bool {
	return char == '"' || char == '\\' || char < 0x20 || (char >= 0x7f && char <= 0x9f) ||
		char == '\u2028' || char == '\u2029' || utf16.IsSurrogate(char)
}

// prettyXML puts every element on its own line, indented by its depth. Only
// text consisting entirely of whitespace between two markup constructs is
// replaced; all other text, including the text of mixed content, stays
// unchanged. It reports false if text contains no markup or an unterminated
// construct.
func prettyXML(text string) (string, bool) {
	pretty, _, ok := prettyXMLFolds(text)
	return pretty, ok
}

// prettyXMLFolds pretty-prints XML like prettyXML and also returns the fold
// regions: every element spanning more than one line, sorted by first line.
func prettyXMLFolds(text string) (string, []foldRegion, bool) {
	var result strings.Builder
	var folds []foldRegion
	var open []int32
	line := int32(0)
	write := func(part string) {
		result.WriteString(part)
		line += int32(strings.Count(part, "\n"))
	}
	depth := 0
	pending := ""
	first := true
	for pos := 0; pos < len(text); {
		if text[pos] != '<' {
			next := strings.IndexByte(text[pos:], '<')
			if next < 0 {
				pending = text[pos:]
				break
			}
			pending = text[pos : pos+next]
			pos += next
			continue
		}
		end, kind := markupEnd(text, pos)
		if end < 0 {
			return "", nil, false
		}
		if kind == markupClose && depth > 0 {
			depth--
		}
		if strings.TrimSpace(pending) == "" {
			if !first {
				write("\n")
			}
			write(strings.Repeat(indent, depth))
		} else {
			write(pending)
		}
		if kind == markupClose && len(open) > 0 {
			start := open[len(open)-1]
			open = open[:len(open)-1]
			if line > start {
				folds = append(folds, foldRegion{first: start, last: line, level: int32(len(open))})
			}
		}
		if kind == markupOpen {
			open = append(open, line)
		}
		write(text[pos:end])
		if kind == markupOpen {
			depth++
		}
		pending = ""
		first = false
		pos = end
	}
	if first {
		return "", nil, false
	}
	if strings.TrimSpace(pending) != "" {
		write(pending)
	}
	sort.Slice(folds, func(left, right int) bool { return folds[left].first < folds[right].first })
	return result.String(), folds, true
}

// markupEnd returns the end of the markup construct starting at pos and its
// kind, or -1 if the construct is not terminated.
func markupEnd(text string, pos int) (int, markupKind) {
	rest := text[pos:]
	switch {
	case strings.HasPrefix(rest, "<!--"):
		return terminatedBy(text, pos, len("<!--"), "-->"), markupOther
	case strings.HasPrefix(rest, "<![CDATA["):
		return terminatedBy(text, pos, len("<![CDATA["), "]]>"), markupOther
	case strings.HasPrefix(rest, "<?"):
		return terminatedBy(text, pos, len("<?"), "?>"), markupOther
	case strings.HasPrefix(rest, "<!"):
		return declarationEnd(text, pos), markupOther
	case strings.HasPrefix(rest, "</"):
		return tagEnd(text, pos), markupClose
	}
	end := tagEnd(text, pos)
	if end < 0 {
		return -1, markupOther
	}
	if text[end-2] == '/' {
		return end, markupOther
	}
	return end, markupOpen
}

func terminatedBy(text string, pos, skip int, terminator string) int {
	idx := strings.Index(text[pos+skip:], terminator)
	if idx < 0 {
		return -1
	}
	return pos + skip + idx + len(terminator)
}

// tagEnd returns the position after the closing > of a tag, skipping > inside
// quoted attribute values.
func tagEnd(text string, pos int) int {
	var quote byte
	for idx := pos + 1; idx < len(text); idx++ {
		char := text[idx]
		switch {
		case quote != 0:
			if char == quote {
				quote = 0
			}
		case char == '"' || char == '\'':
			quote = char
		case char == '>':
			return idx + 1
		}
	}
	return -1
}

// declarationEnd returns the position after a declaration such as DOCTYPE,
// skipping an internal subset in brackets and quoted literals.
func declarationEnd(text string, pos int) int {
	var quote byte
	brackets := 0
	for idx := pos + 2; idx < len(text); idx++ {
		char := text[idx]
		switch {
		case quote != 0:
			if char == quote {
				quote = 0
			}
		case char == '"' || char == '\'':
			quote = char
		case char == '[':
			brackets++
		case char == ']':
			brackets--
		case char == '>' && brackets <= 0:
			return idx + 1
		}
	}
	return -1
}
