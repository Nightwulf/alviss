package template

import (
	"net/url"
	"strings"
)

// Context determines how substituted values are encoded.
type Context int

const (
	// Verbatim inserts values unchanged, for example into headers.
	Verbatim Context = iota
	// URL percent-encodes values substituted into path segments and query
	// components and inserts values into scheme and authority unchanged
	// (TPL-004).
	URL
	// JSON escapes values substituted inside string literals and inserts
	// values outside string literals unchanged (TPL-005).
	JSON
)

// Resolve returns the value of an expression.
type Resolve func(expression *Expression) (string, error)

// jsonState follows the literal text of a JSON template to tell whether an
// expression stands inside a string literal. Substituted values do not
// change it, because values outside strings are inserted as they are.
type jsonState struct {
	inString bool
	escaped  bool
}

// Evaluate substitutes every expression by its value, encoded for context.
// Substituted values are never evaluated themselves (TPL-003). It returns the
// first error of resolve.
func (parsed *Template) Evaluate(context Context, resolve Resolve) (string, error) {
	var output strings.Builder
	json := jsonState{}
	for _, part := range parsed.Parts {
		if part.Expression == nil {
			output.WriteString(part.Text)
			json.advance(part.Text)
			continue
		}
		value, err := resolve(part.Expression)
		if err != nil {
			return "", err
		}
		switch context {
		case URL:
			value = encodeURL(output.String(), value)
		case JSON:
			if json.inString {
				value = EscapeJSON(value)
			}
		}
		output.WriteString(value)
	}
	return output.String(), nil
}

func (state *jsonState) advance(text string) {
	for idx := 0; idx < len(text); idx++ {
		char := text[idx]
		switch {
		case state.escaped:
			state.escaped = false
		case state.inString && char == '\\':
			state.escaped = true
		case char == '"':
			state.inString = !state.inString
		}
	}
}

// Concat returns a template consisting of the parts of all templates in
// order, for example a base URL followed by a request path.
func Concat(templates ...*Template) *Template {
	result := &Template{}
	for _, parsed := range templates {
		result.Source += parsed.Source
		result.Parts = append(result.Parts, parsed.Parts...)
	}
	return result
}

// EscapeJSON returns value escaped for the inside of a JSON string literal.
func EscapeJSON(value string) string {
	var escaped strings.Builder
	for _, char := range value {
		switch char {
		case '"':
			escaped.WriteString(`\"`)
		case '\\':
			escaped.WriteString(`\\`)
		case '\n':
			escaped.WriteString(`\n`)
		case '\r':
			escaped.WriteString(`\r`)
		case '\t':
			escaped.WriteString(`\t`)
		case '\b':
			escaped.WriteString(`\b`)
		case '\f':
			escaped.WriteString(`\f`)
		default:
			if char < 0x20 {
				const hex = "0123456789abcdef"
				escaped.WriteString(`\u00`)
				escaped.WriteByte(hex[char>>4])
				escaped.WriteByte(hex[char&0xF])
			} else {
				escaped.WriteRune(char)
			}
		}
	}
	return escaped.String()
}

// encodeURL encodes value for the place in a URL that follows prefix: query
// components and path segments are percent-encoded, scheme and authority
// stay unchanged.
func encodeURL(prefix, value string) string {
	if strings.ContainsAny(prefix, "?#") {
		return url.QueryEscape(value)
	}
	rest := prefix
	if _, afterScheme, found := strings.Cut(prefix, "://"); found {
		rest = afterScheme
	}
	if !strings.Contains(rest, "/") {
		return value
	}
	return url.PathEscape(value)
}
