package store

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	kindObject nodeKind = iota
	kindArray
	kindString
	kindNumber
	kindBoolean
	kindNull
)

var byteOrderMark = []byte{0xEF, 0xBB, 0xBF}

type nodeKind int

// node is a parsed JSON value together with its offset in the document.
type node struct {
	kind   nodeKind
	offset int
	// text holds the decoded string, the number literal or "true"/"false".
	text    string
	members []member
	items   []*node
}

type member struct {
	key    string
	offset int
	value  *node
}

type parser struct {
	data []byte
	pos  int
}

// parseDocument parses data as a single JSON value. Duplicate object keys are
// rejected. Errors are returned as *FormatError.
func parseDocument(data []byte) (*node, error) {
	if bytes.HasPrefix(data, byteOrderMark) {
		return nil, newFormatError(data, 0, "", "the file starts with a byte order mark")
	}
	if !utf8.Valid(data) {
		offset := 0
		for offset < len(data) {
			char, size := utf8.DecodeRune(data[offset:])
			if char == utf8.RuneError && size <= 1 {
				break
			}
			offset += size
		}
		return nil, newFormatError(data, offset, "", "the file is not valid UTF-8")
	}
	parse := &parser{data: data}
	parse.skipSpace()
	root, err := parse.value()
	if err != nil {
		return nil, err
	}
	parse.skipSpace()
	if parse.pos < len(data) {
		return nil, parse.fail("unexpected content after the end of the document")
	}
	return root, nil
}

func (parse *parser) value() (*node, error) {
	if parse.pos >= len(parse.data) {
		return nil, parse.fail("unexpected end of the document")
	}
	switch char := parse.data[parse.pos]; {
	case char == '{':
		return parse.object()
	case char == '[':
		return parse.array()
	case char == '"':
		offset := parse.pos
		text, err := parse.string()
		if err != nil {
			return nil, err
		}
		return &node{kind: kindString, offset: offset, text: text}, nil
	case char == '-' || (char >= '0' && char <= '9'):
		return parse.number()
	case parse.literal("true"):
		return &node{kind: kindBoolean, offset: parse.pos - 4, text: "true"}, nil
	case parse.literal("false"):
		return &node{kind: kindBoolean, offset: parse.pos - 5, text: "false"}, nil
	case parse.literal("null"):
		return &node{kind: kindNull, offset: parse.pos - 4}, nil
	}
	return nil, parse.fail("expected a value")
}

func (parse *parser) object() (*node, error) {
	result := &node{kind: kindObject, offset: parse.pos}
	parse.pos++
	parse.skipSpace()
	if parse.consume('}') {
		return result, nil
	}
	seen := map[string]bool{}
	for {
		parse.skipSpace()
		if parse.pos >= len(parse.data) || parse.data[parse.pos] != '"' {
			return nil, parse.fail("expected a member name in double quotes")
		}
		keyOffset := parse.pos
		key, err := parse.string()
		if err != nil {
			return nil, err
		}
		if seen[key] {
			return nil, newFormatError(parse.data, keyOffset, "", fmt.Sprintf("duplicate member %q", key))
		}
		seen[key] = true
		parse.skipSpace()
		if !parse.consume(':') {
			return nil, parse.fail("expected ':' after the member name")
		}
		parse.skipSpace()
		value, err := parse.value()
		if err != nil {
			return nil, err
		}
		result.members = append(result.members, member{key: key, offset: keyOffset, value: value})
		parse.skipSpace()
		if parse.consume('}') {
			return result, nil
		}
		if !parse.consume(',') {
			return nil, parse.fail("expected ',' or '}'")
		}
	}
}

func (parse *parser) array() (*node, error) {
	result := &node{kind: kindArray, offset: parse.pos}
	parse.pos++
	parse.skipSpace()
	if parse.consume(']') {
		return result, nil
	}
	for {
		parse.skipSpace()
		item, err := parse.value()
		if err != nil {
			return nil, err
		}
		result.items = append(result.items, item)
		parse.skipSpace()
		if parse.consume(']') {
			return result, nil
		}
		if !parse.consume(',') {
			return nil, parse.fail("expected ',' or ']'")
		}
	}
}

func (parse *parser) string() (string, error) {
	parse.pos++
	var text strings.Builder
	for parse.pos < len(parse.data) {
		char := parse.data[parse.pos]
		switch {
		case char == '"':
			parse.pos++
			return text.String(), nil
		case char < 0x20:
			return "", parse.fail("control character in a string")
		case char == '\\':
			if err := parse.escape(&text); err != nil {
				return "", err
			}
		default:
			text.WriteByte(char)
			parse.pos++
		}
	}
	return "", parse.fail("unterminated string")
}

func (parse *parser) escape(text *strings.Builder) error {
	if parse.pos+1 >= len(parse.data) {
		return parse.fail("unterminated escape sequence")
	}
	replacements := map[byte]byte{'"': '"', '\\': '\\', '/': '/', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t'}
	if replacement, ok := replacements[parse.data[parse.pos+1]]; ok {
		text.WriteByte(replacement)
		parse.pos += 2
		return nil
	}
	if parse.data[parse.pos+1] != 'u' {
		return parse.fail("invalid escape sequence")
	}
	first, err := parse.hexUnit()
	if err != nil {
		return err
	}
	if utf16.IsSurrogate(first) && bytes.HasPrefix(parse.data[parse.pos:], []byte(`\u`)) {
		save := parse.pos
		second, err := parse.hexUnit()
		if err == nil {
			if combined := utf16.DecodeRune(first, second); combined != utf8.RuneError {
				text.WriteRune(combined)
				return nil
			}
		}
		parse.pos = save
	}
	text.WriteRune(first)
	return nil
}

// hexUnit reads an escape \uXXXX at the current position.
func (parse *parser) hexUnit() (rune, error) {
	if parse.pos+6 > len(parse.data) {
		return 0, parse.fail("incomplete \\u escape sequence")
	}
	value, err := strconv.ParseUint(string(parse.data[parse.pos+2:parse.pos+6]), 16, 16)
	if err != nil {
		return 0, parse.fail("invalid \\u escape sequence")
	}
	parse.pos += 6
	return rune(value), nil
}

func (parse *parser) number() (*node, error) {
	start := parse.pos
	parse.consume('-')
	switch {
	case parse.consume('0'):
	case parse.digits() == 0:
		return nil, parse.fail("invalid number")
	}
	if parse.consume('.') && parse.digits() == 0 {
		return nil, parse.fail("invalid number")
	}
	if parse.consume('e') || parse.consume('E') {
		if !parse.consume('+') {
			parse.consume('-')
		}
		if parse.digits() == 0 {
			return nil, parse.fail("invalid number")
		}
	}
	return &node{kind: kindNumber, offset: start, text: string(parse.data[start:parse.pos])}, nil
}

func (parse *parser) digits() int {
	count := 0
	for parse.pos < len(parse.data) && parse.data[parse.pos] >= '0' && parse.data[parse.pos] <= '9' {
		parse.pos++
		count++
	}
	return count
}

func (parse *parser) literal(word string) bool {
	if bytes.HasPrefix(parse.data[parse.pos:], []byte(word)) {
		parse.pos += len(word)
		return true
	}
	return false
}

func (parse *parser) consume(char byte) bool {
	if parse.pos < len(parse.data) && parse.data[parse.pos] == char {
		parse.pos++
		return true
	}
	return false
}

func (parse *parser) skipSpace() {
	for parse.pos < len(parse.data) {
		switch parse.data[parse.pos] {
		case ' ', '\t', '\n', '\r':
			parse.pos++
		default:
			return
		}
	}
}

func (parse *parser) fail(cause string) error {
	return newFormatError(parse.data, parse.pos, "", cause)
}
