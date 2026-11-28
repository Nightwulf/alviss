package ui

import (
	"bytes"
	"encoding/json"
	"strings"
)

const (
	indent = "  "

	markupOther markupKind = iota
	markupOpen
	markupClose
)

type markupKind int

// prettyJSON indents text. Only whitespace between tokens changes. It reports
// false if text is not valid JSON.
func prettyJSON(text string) (string, bool) {
	var buffer bytes.Buffer
	if err := json.Indent(&buffer, []byte(text), "", indent); err != nil {
		return "", false
	}
	return buffer.String(), true
}

// prettyXML puts every element on its own line, indented by its depth. Only
// text consisting entirely of whitespace between two markup constructs is
// replaced; all other text, including the text of mixed content, stays
// unchanged. It reports false if text contains no markup or an unterminated
// construct.
func prettyXML(text string) (string, bool) {
	var result strings.Builder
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
			return "", false
		}
		if kind == markupClose && depth > 0 {
			depth--
		}
		if strings.TrimSpace(pending) == "" {
			if !first {
				result.WriteByte('\n')
			}
			result.WriteString(strings.Repeat(indent, depth))
		} else {
			result.WriteString(pending)
		}
		result.WriteString(text[pos:end])
		if kind == markupOpen {
			depth++
		}
		pending = ""
		first = false
		pos = end
	}
	if first {
		return "", false
	}
	if strings.TrimSpace(pending) != "" {
		result.WriteString(pending)
	}
	return result.String(), true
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
