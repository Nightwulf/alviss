// Package template parses and evaluates templates according to SPECS
// Appendix B: the syntax tree, the conversion between display form and
// storage form, and the evaluation with context-aware encoding.
package template

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"nightwulf.org/alviss/model"
)

// Namespaces of template expressions.
const (
	Env    = "env"
	Secret = "secret"
	Ref    = "ref"
)

// Form is the form in which the targets of references are written.
type Form int

const (
	// Display is the form used in editors: names only.
	Display Form = iota
	// Storage is the form used in the workspace file: name@identifier.
	Storage
)

const ulidLength = 26

// Template is a parsed template.
type Template struct {
	// Source is the text the template was parsed from.
	Source string
	Parts  []Part
}

// Part is either literal text or an expression.
type Part struct {
	// Text is the literal text, with escaped openings already resolved.
	Text       string
	Expression *Expression
}

// Expression is a template expression.
type Expression struct {
	Namespace string
	Targets   []Target
	// Start and End delimit the expression including its braces as byte
	// offsets into the source.
	Start int
	End   int
}

// Target is a target of a reference. ID is empty in display form.
type Target struct {
	Name string
	ID   model.ULID
	// Start and End delimit the target as byte offsets into the source.
	Start int
	End   int
}

// SyntaxError describes an error in a template (TPL-008).
type SyntaxError struct {
	// Start is the byte offset of the opening of the erroneous expression,
	// Offset the byte offset of the error itself.
	Start   int
	Offset  int
	Message string
}

// scanner parses one expression.
type scanner struct {
	text     string
	position int
}

// Error implements error.
func (err *SyntaxError) Error() string {
	return fmt.Sprintf("position %d: %s", err.Offset+1, err.Message)
}

// Expressions returns the expressions of the template in their order.
func (parsed *Template) Expressions() []*Expression {
	var result []*Expression
	for _, part := range parsed.Parts {
		if part.Expression != nil {
			result = append(result, part.Expression)
		}
	}
	return result
}

// String returns the expression in display form.
func (expression *Expression) String() string {
	names := make([]string, 0, len(expression.Targets)+1)
	names = append(names, expression.Namespace)
	for _, target := range expression.Targets {
		names = append(names, FormatName(target.Name))
	}
	return "{{" + strings.Join(names, ".") + "}}"
}

func (reader *scanner) expression() (*Expression, *SyntaxError) {
	reader.space()
	start := reader.position
	namespace := reader.ident()
	switch namespace {
	case Env, Secret, Ref:
	case "":
		return nil, reader.fail("expected env, secret or ref")
	default:
		return nil, &SyntaxError{Offset: start, Message: fmt.Sprintf("unknown namespace %q, expected env, secret or ref", namespace)}
	}
	if !reader.accept(".") {
		return nil, reader.fail("expected \".\" after %s", namespace)
	}
	expression := &Expression{Namespace: namespace}
	maximum := 1
	if namespace == Ref {
		maximum = 3
	}
	for {
		target, err := reader.target()
		if err != nil {
			return nil, err
		}
		expression.Targets = append(expression.Targets, target)
		if len(expression.Targets) == maximum || !reader.accept(".") {
			break
		}
	}
	if namespace == Ref && len(expression.Targets) < 2 {
		return nil, reader.fail("a ref expression names a request and an extraction")
	}
	reader.space()
	if !reader.accept("}}") {
		return nil, reader.fail("expected }}")
	}
	expression.End = reader.position
	return expression, nil
}

func (reader *scanner) target() (Target, *SyntaxError) {
	target := Target{Start: reader.position}
	switch {
	case reader.peek() == '"':
		name, err := reader.quoted()
		if err != nil {
			return Target{}, err
		}
		target.Name = name
	default:
		target.Name = reader.ident()
		if target.Name == "" {
			return Target{}, reader.fail("expected a name")
		}
	}
	if reader.accept("@") {
		end := reader.position + ulidLength
		if end > len(reader.text) || !isULID(reader.text[reader.position:end]) {
			return Target{}, reader.fail("expected an identifier after @")
		}
		target.ID = model.ULID(reader.text[reader.position:end])
		reader.position = end
	}
	target.End = reader.position
	return target, nil
}

func (reader *scanner) quoted() (string, *SyntaxError) {
	start := reader.position
	reader.position++
	var name strings.Builder
	for reader.position < len(reader.text) {
		char, size := utf8.DecodeRuneInString(reader.text[reader.position:])
		switch {
		case char == utf8.RuneError && size <= 1:
			return "", reader.fail("invalid UTF-8 in a quoted name")
		case char == '"':
			reader.position++
			return name.String(), nil
		case char == '\\':
			next := reader.position + 1
			if next < len(reader.text) && (reader.text[next] == '"' || reader.text[next] == '\\') {
				name.WriteByte(reader.text[next])
				reader.position += 2
				continue
			}
			return "", reader.fail(`expected \" or \\`)
		case char < 0x20:
			return "", reader.fail("control character in a quoted name")
		}
		name.WriteRune(char)
		reader.position += size
	}
	return "", &SyntaxError{Offset: start, Message: "unterminated quoted name"}
}

func (reader *scanner) ident() string {
	start := reader.position
	for reader.position < len(reader.text) {
		char := reader.text[reader.position]
		first := reader.position == start
		if isAlpha(char) || char == '_' || (!first && (isDigit(char) || char == '-')) {
			reader.position++
			continue
		}
		break
	}
	return reader.text[start:reader.position]
}

func (reader *scanner) space() {
	for reader.position < len(reader.text) && (reader.text[reader.position] == ' ' || reader.text[reader.position] == '\t') {
		reader.position++
	}
}

func (reader *scanner) accept(token string) bool {
	if strings.HasPrefix(reader.text[reader.position:], token) {
		reader.position += len(token)
		return true
	}
	return false
}

func (reader *scanner) peek() byte {
	if reader.position < len(reader.text) {
		return reader.text[reader.position]
	}
	return 0
}

func (reader *scanner) fail(message string, arguments ...any) *SyntaxError {
	return &SyntaxError{Offset: reader.position, Message: fmt.Sprintf(message, arguments...)}
}

// Parse parses text according to SPECS Appendix B. Every target must be
// written in form (B.4 rule 4). It returns the first error as *SyntaxError.
func Parse(text string, form Form) (*Template, error) {
	parsed, errs := Scan(text)
	if len(errs) > 0 {
		return nil, errs[0]
	}
	for _, part := range parsed.Parts {
		if part.Expression == nil {
			continue
		}
		for _, target := range part.Expression.Targets {
			switch {
			case form == Storage && target.ID == "":
				return nil, &SyntaxError{Start: part.Expression.Start, Offset: target.Start,
					Message: fmt.Sprintf("the reference to %q lacks an identifier", target.Name)}
			case form == Display && target.ID != "":
				return nil, &SyntaxError{Start: part.Expression.Start, Offset: target.Start,
					Message: fmt.Sprintf("the reference to %q contains an identifier", target.Name)}
			}
		}
	}
	return parsed, nil
}

// Scan parses text leniently: an opening that starts no valid expression is
// reported and kept as literal text, and targets may be written in either
// form. Scan is used where text is being edited.
func Scan(text string) (*Template, []*SyntaxError) {
	parsed := &Template{Source: text}
	var errs []*SyntaxError
	var literal strings.Builder
	flush := func() {
		if literal.Len() > 0 {
			parsed.Parts = append(parsed.Parts, Part{Text: literal.String()})
			literal.Reset()
		}
	}
	for idx := 0; idx < len(text); {
		switch {
		case strings.HasPrefix(text[idx:], `\{{`):
			literal.WriteString("{{")
			idx += 3
		case strings.HasPrefix(text[idx:], "{{"):
			reader := &scanner{text: text, position: idx + 2}
			expression, err := reader.expression()
			if err != nil {
				err.Start = idx
				errs = append(errs, err)
				literal.WriteString("{{")
				idx += 2
				continue
			}
			expression.Start = idx
			flush()
			parsed.Parts = append(parsed.Parts, Part{Expression: expression})
			idx = expression.End
		default:
			literal.WriteByte(text[idx])
			idx++
		}
	}
	flush()
	return parsed, errs
}

// FormatName returns name as written in a template: unchanged if it is an
// identifier, otherwise quoted.
func FormatName(name string) string {
	if isIdent(name) {
		return name
	}
	var quoted strings.Builder
	quoted.WriteByte('"')
	for _, char := range name {
		if char == '"' || char == '\\' {
			quoted.WriteByte('\\')
		}
		quoted.WriteRune(char)
	}
	quoted.WriteByte('"')
	return quoted.String()
}

func isIdent(name string) bool {
	if name == "" {
		return false
	}
	for idx := 0; idx < len(name); idx++ {
		char := name[idx]
		if !(isAlpha(char) || char == '_' || (idx > 0 && (isDigit(char) || char == '-'))) {
			return false
		}
	}
	return true
}

func isULID(text string) bool {
	for idx := 0; idx < len(text); idx++ {
		char := text[idx]
		if !isDigit(char) && !(char >= 'A' && char <= 'Z' && char != 'I' && char != 'L' && char != 'O' && char != 'U') {
			return false
		}
	}
	return len(text) == ulidLength
}

func isAlpha(char byte) bool {
	return (char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z')
}

func isDigit(char byte) bool {
	return char >= '0' && char <= '9'
}
