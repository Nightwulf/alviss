package jsonpath

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// maxInteger is the largest magnitude of an integer in a query (RFC 9535,
// section 2.1).
const maxInteger = 1<<53 - 1

const (
	selectName selectorKind = iota
	selectWildcard
	selectIndex
	selectSlice
)

// Query is a parsed JSONPath query of the profile of SPECS Appendix D.1.
type Query struct {
	segments []segment
}

// Node is a value selected by a query and its location.
type Node struct {
	Value any
	Path  []Segment
}

// SyntaxError reports an invalid query and the byte offset of the error.
type SyntaxError struct {
	Offset  int
	Message string
}

type selectorKind int

type segment struct {
	descendant bool
	selectors  []selector
}

type selector struct {
	kind  selectorKind
	name  string
	index int
	// start, end and step are the bounds of a slice; nil means absent.
	start *int
	end   *int
	step  *int
}

type parser struct {
	text     string
	position int
}

// Parse parses a JSONPath query. Filter selectors and function extensions
// are not supported and make the query invalid (SPECS Appendix D.1).
func Parse(text string) (*Query, error) {
	reader := &parser{text: text}
	if !reader.accept("$") {
		return nil, reader.fail("a query starts with $")
	}
	query := &Query{}
	for reader.position < len(text) {
		start := reader.position
		reader.space()
		if reader.position == len(text) {
			return nil, &SyntaxError{Offset: start, Message: "whitespace at the end of the query"}
		}
		next, err := reader.segment()
		if err != nil {
			return nil, err
		}
		query.segments = append(query.segments, next)
	}
	return query, nil
}

// Singular reports whether the query can select at most one value: it
// consists of member names and single indexes only, without descendant
// segments, wildcards, slices or several selectors in one segment (CHN-004).
func (query *Query) Singular() bool {
	for _, segment := range query.segments {
		if segment.descendant || len(segment.selectors) != 1 {
			return false
		}
		if kind := segment.selectors[0].kind; kind != selectName && kind != selectIndex {
			return false
		}
	}
	return true
}

// Error implements error.
func (err *SyntaxError) Error() string {
	return fmt.Sprintf("position %d: %s", err.Offset+1, err.Message)
}

// Select returns the nodes the query selects from document, in the order of
// RFC 9535. document is a value as returned by Decode.
func (query *Query) Select(document any) []Node {
	nodes := []Node{{Value: document}}
	for _, current := range query.segments {
		var result []Node
		for _, node := range nodes {
			if current.descendant {
				for _, visited := range descendants(node) {
					result = append(result, apply(current.selectors, visited)...)
				}
			} else {
				result = append(result, apply(current.selectors, node)...)
			}
		}
		nodes = result
	}
	return nodes
}

func (reader *parser) segment() (segment, error) {
	switch {
	case reader.accept(".."):
		if reader.peek() == '[' {
			selectors, err := reader.bracketed()
			return segment{descendant: true, selectors: selectors}, err
		}
		selected, err := reader.dotted()
		return segment{descendant: true, selectors: []selector{selected}}, err
	case reader.accept("."):
		selected, err := reader.dotted()
		return segment{selectors: []selector{selected}}, err
	case reader.peek() == '[':
		selectors, err := reader.bracketed()
		return segment{selectors: selectors}, err
	}
	return segment{}, reader.fail("expected . or [")
}

// dotted parses the wildcard or member name after a dot.
func (reader *parser) dotted() (selector, error) {
	if reader.accept("*") {
		return selector{kind: selectWildcard}, nil
	}
	start := reader.position
	for reader.position < len(reader.text) {
		char, size := utf8.DecodeRuneInString(reader.text[reader.position:])
		first := reader.position == start
		if char == utf8.RuneError && size <= 1 {
			return selector{}, reader.fail("invalid UTF-8")
		}
		if !(char == '_' || (char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z') || char >= 0x80 || (!first && char >= '0' && char <= '9')) {
			break
		}
		reader.position += size
	}
	if reader.position == start {
		return selector{}, reader.fail("expected a member name or *")
	}
	return selector{kind: selectName, name: reader.text[start:reader.position]}, nil
}

func (reader *parser) bracketed() ([]selector, error) {
	reader.position++
	var selectors []selector
	for {
		reader.space()
		selected, err := reader.selector()
		if err != nil {
			return nil, err
		}
		selectors = append(selectors, selected)
		reader.space()
		if reader.accept("]") {
			return selectors, nil
		}
		if !reader.accept(",") {
			return nil, reader.fail("expected , or ]")
		}
	}
}

func (reader *parser) selector() (selector, error) {
	switch char := reader.peek(); {
	case char == '\'' || char == '"':
		name, err := reader.stringLiteral()
		return selector{kind: selectName, name: name}, err
	case char == '*':
		reader.position++
		return selector{kind: selectWildcard}, nil
	case char == '?':
		return selector{}, reader.fail("filter selectors are not supported")
	}
	start, err := reader.optionalInteger()
	if err != nil {
		return selector{}, err
	}
	reader.space()
	if !reader.accept(":") {
		if start == nil {
			return selector{}, reader.fail("expected a selector")
		}
		return selector{kind: selectIndex, index: *start}, nil
	}
	reader.space()
	end, err := reader.optionalInteger()
	if err != nil {
		return selector{}, err
	}
	reader.space()
	var step *int
	if reader.accept(":") {
		reader.space()
		if step, err = reader.optionalInteger(); err != nil {
			return selector{}, err
		}
	}
	return selector{kind: selectSlice, start: start, end: end, step: step}, nil
}

// optionalInteger parses an integer if one follows.
func (reader *parser) optionalInteger() (*int, error) {
	start := reader.position
	if reader.peek() == '-' {
		reader.position++
	}
	digits := reader.position
	for reader.position < len(reader.text) && reader.text[reader.position] >= '0' && reader.text[reader.position] <= '9' {
		reader.position++
	}
	if reader.position == digits {
		if reader.position > start {
			return nil, reader.fail("expected digits after -")
		}
		return nil, nil
	}
	text := reader.text[start:reader.position]
	if (reader.text[digits] == '0' && reader.position-digits > 1) || text == "-0" {
		return nil, &SyntaxError{Offset: start, Message: "invalid integer " + text}
	}
	value, err := strconv.Atoi(text)
	if err != nil || value > maxInteger || value < -maxInteger {
		return nil, &SyntaxError{Offset: start, Message: "integer out of range: " + text}
	}
	return &value, nil
}

// stringLiteral parses a quoted member name (RFC 9535, section 2.3.1.1).
func (reader *parser) stringLiteral() (string, error) {
	quote := reader.text[reader.position]
	reader.position++
	var name strings.Builder
	for reader.position < len(reader.text) {
		char, size := utf8.DecodeRuneInString(reader.text[reader.position:])
		switch {
		case char == utf8.RuneError && size <= 1:
			return "", reader.fail("invalid UTF-8")
		case char == rune(quote):
			reader.position++
			return name.String(), nil
		case char < 0x20:
			return "", reader.fail("control character in a string literal")
		case char == '\\':
			decoded, err := reader.escape(quote)
			if err != nil {
				return "", err
			}
			name.WriteRune(decoded)
			continue
		}
		name.WriteRune(char)
		reader.position += size
	}
	return "", reader.fail("unterminated string literal")
}

// escape parses an escape sequence at the backslash.
func (reader *parser) escape(quote byte) (rune, error) {
	if reader.position+1 >= len(reader.text) {
		return 0, reader.fail("incomplete escape sequence")
	}
	code := reader.text[reader.position+1]
	reader.position += 2
	switch code {
	case 'b':
		return '\b', nil
	case 'f':
		return '\f', nil
	case 'n':
		return '\n', nil
	case 'r':
		return '\r', nil
	case 't':
		return '\t', nil
	case '/', '\\':
		return rune(code), nil
	case 'u':
		first, err := reader.hex()
		if err != nil {
			return 0, err
		}
		switch {
		case first >= 0xDC00 && first <= 0xDFFF:
			return 0, reader.fail("unpaired low surrogate")
		case first >= 0xD800 && first <= 0xDBFF:
			if !reader.accept(`\u`) {
				return 0, reader.fail("unpaired high surrogate")
			}
			second, err := reader.hex()
			if err != nil {
				return 0, err
			}
			if second < 0xDC00 || second > 0xDFFF {
				return 0, reader.fail("unpaired high surrogate")
			}
			return utf16.DecodeRune(first, second), nil
		}
		return first, nil
	}
	if code == quote {
		return rune(code), nil
	}
	reader.position -= 2
	return 0, reader.fail("invalid escape sequence")
}

func (reader *parser) hex() (rune, error) {
	if reader.position+4 > len(reader.text) {
		return 0, reader.fail("expected four hexadecimal digits")
	}
	value, err := strconv.ParseUint(reader.text[reader.position:reader.position+4], 16, 32)
	if err != nil {
		return 0, reader.fail("expected four hexadecimal digits")
	}
	reader.position += 4
	return rune(value), nil
}

// space skips blank space (RFC 9535, section 2.1.1).
func (reader *parser) space() {
	for reader.position < len(reader.text) {
		switch reader.text[reader.position] {
		case ' ', '\t', '\n', '\r':
			reader.position++
		default:
			return
		}
	}
}

func (reader *parser) accept(token string) bool {
	if strings.HasPrefix(reader.text[reader.position:], token) {
		reader.position += len(token)
		return true
	}
	return false
}

func (reader *parser) peek() byte {
	if reader.position < len(reader.text) {
		return reader.text[reader.position]
	}
	return 0
}

func (reader *parser) fail(message string) *SyntaxError {
	return &SyntaxError{Offset: reader.position, Message: message}
}

// apply applies the selectors of a segment to node in their order.
func apply(selectors []selector, node Node) []Node {
	var result []Node
	for _, current := range selectors {
		switch value := node.Value.(type) {
		case *Object:
			switch current.kind {
			case selectName:
				if member, ok := value.Get(current.name); ok {
					result = append(result, child(node, member, NameSegment(current.name)))
				}
			case selectWildcard:
				for _, member := range value.Members {
					result = append(result, child(node, member.Value, NameSegment(member.Name)))
				}
			}
		case []any:
			switch current.kind {
			case selectWildcard:
				for idx, element := range value {
					result = append(result, child(node, element, IndexSegment(idx)))
				}
			case selectIndex:
				idx := current.index
				if idx < 0 {
					idx += len(value)
				}
				if idx >= 0 && idx < len(value) {
					result = append(result, child(node, value[idx], IndexSegment(idx)))
				}
			case selectSlice:
				for _, idx := range sliceIndices(current, len(value)) {
					result = append(result, child(node, value[idx], IndexSegment(idx)))
				}
			}
		}
	}
	return result
}

// sliceIndices returns the indices an array slice selects from an array of
// length elements (RFC 9535, section 2.3.4.2.2).
func sliceIndices(current selector, length int) []int {
	step := 1
	if current.step != nil {
		step = *current.step
	}
	if step == 0 {
		return nil
	}
	normalize := func(index int) int {
		if index < 0 {
			return length + index
		}
		return index
	}
	var start, end int
	if step > 0 {
		start, end = 0, length
	} else {
		start, end = length-1, -length-1
	}
	if current.start != nil {
		start = normalize(*current.start)
	}
	if current.end != nil {
		end = normalize(*current.end)
	}
	var indices []int
	if step > 0 {
		lower, upper := min(max(start, 0), length), min(max(end, 0), length)
		for idx := lower; idx < upper; idx += step {
			indices = append(indices, idx)
		}
		return indices
	}
	upper, lower := min(max(start, -1), length-1), min(max(end, -1), length-1)
	for idx := upper; lower < idx; idx += step {
		indices = append(indices, idx)
	}
	return indices
}

// descendants returns node and all its descendants in document order, each
// node before its children.
func descendants(node Node) []Node {
	result := []Node{node}
	switch value := node.Value.(type) {
	case *Object:
		for _, member := range value.Members {
			result = append(result, descendants(child(node, member.Value, NameSegment(member.Name)))...)
		}
	case []any:
		for idx, element := range value {
			result = append(result, descendants(child(node, element, IndexSegment(idx)))...)
		}
	}
	return result
}

func child(parent Node, value any, step Segment) Node {
	path := make([]Segment, len(parent.Path), len(parent.Path)+1)
	copy(path, parent.Path)
	return Node{Value: value, Path: append(path, step)}
}
