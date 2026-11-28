package ui

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/template"
)

// Kinds of highlighted spans, see bridgeTemplateSpans in bridge.go.
const (
	spanExpression = "expression"
	spanUndefined  = "undefined"
	spanError      = "error"
)

// span is a highlighted part of a template in an editor. Start and Length
// count UTF-16 code units, as the editors do.
type span struct {
	Start   int    `json:"start"`
	Length  int    `json:"length"`
	Kind    string `json:"kind"`
	Message string `json:"message,omitempty"`
}

// completions are the completions offered at the cursor. They replace the
// text from Start to the cursor, counted in UTF-16 code units.
type completions struct {
	Start int          `json:"start"`
	Items []completion `json:"items"`
}

type completion struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

type candidate struct {
	name string
	// final reports whether the name completes the expression.
	final bool
}

// TemplateSpans returns the expressions, undefined references and syntax
// errors in text, a template in display form, as JSON array of spans
// (TPL-008, TPL-009, TPL-014). References are resolved in the API of the
// selected element.
func (presenter *Presenter) TemplateSpans(text string) string {
	parsed, errs := template.Scan(text)
	spans := []span{}
	refs := presenter.selectionReferences()
	for _, expression := range parsed.Expressions() {
		entry := span{Kind: spanExpression}
		if refs != nil {
			var unsupported *unsupportedError
			if _, err := refs.value(expression); err != nil && !errors.As(err, &unsupported) {
				entry.Kind, entry.Message = spanUndefined, err.Error()
			}
		}
		entry.Start, entry.Length = utf16Range(text, expression.Start, expression.End)
		spans = append(spans, entry)
	}
	for _, err := range errs {
		end := min(err.Offset+1, len(text))
		for end < len(text) && !utf8.RuneStart(text[end]) {
			end++
		}
		entry := span{Kind: spanError, Message: err.Message}
		entry.Start, entry.Length = utf16Range(text, err.Start, end)
		spans = append(spans, entry)
	}
	sort.Slice(spans, func(left, right int) bool { return spans[left].Start < spans[right].Start })
	encoded, _ := json.Marshal(spans)
	return string(encoded)
}

// TemplateHover describes the expression or syntax error at position, given
// in UTF-16 code units, of text: the resolved value of an expression, masked
// for secrets (TPL-015), or why it cannot be resolved. It returns an empty
// string if there is nothing at position.
func (presenter *Presenter) TemplateHover(text string, position int) string {
	offset := byteOffset(text, position)
	parsed, errs := template.Scan(text)
	for _, err := range errs {
		if offset >= err.Start && offset <= err.Offset {
			return i18n.Tr("Syntax error: %1", err.Message)
		}
	}
	refs := presenter.selectionReferences()
	if refs == nil {
		return ""
	}
	for _, expression := range parsed.Expressions() {
		if offset < expression.Start || offset >= expression.End {
			continue
		}
		value, err := refs.value(expression)
		switch {
		case err != nil:
			return err.Error()
		case value.secret:
			return i18n.Tr("%1 = %2 (from %3)", refs.label(expression), secretMask, value.source)
		default:
			return i18n.Tr("%1 = %2 (from %3)", refs.label(expression), value.value, value.source)
		}
	}
	return ""
}

// TemplateCompletions returns the completions of namespaces and names for an
// expression being typed at position, given in UTF-16 code units, of text as
// JSON (TPL-016).
func (presenter *Presenter) TemplateCompletions(text string, position int) string {
	result := completions{Items: []completion{}}
	refs := presenter.selectionReferences()
	offset := byteOffset(text, position)
	open := strings.LastIndex(text[:offset], "{{")
	if refs != nil && open >= 0 && (open == 0 || text[open-1] != '\\') && !strings.Contains(text[open:offset], "}}") {
		typed := strings.TrimLeft(text[open+2:offset], " \t")
		segments := strings.Split(typed, ".")
		if validSegments(segments) {
			partial := segments[len(segments)-1]
			closed := strings.HasPrefix(strings.TrimLeft(text[offset:], " \t"), "}}")
			for _, candidate := range refs.candidates(segments[:len(segments)-1]) {
				if !strings.HasPrefix(strings.ToLower(candidate.name), strings.ToLower(partial)) {
					continue
				}
				insert := template.FormatName(candidate.name)
				if candidate.final && !closed {
					insert += "}}"
				} else if !candidate.final {
					insert += "."
				}
				result.Items = append(result.Items, completion{Label: candidate.name, Text: insert})
			}
			result.Start, _ = utf16Range(text, offset-len(partial), offset)
		}
	}
	encoded, _ := json.Marshal(result)
	return string(encoded)
}

// selectionReferences returns the references in the context of the API
// owning the selected element, or nil.
func (presenter *Presenter) selectionReferences() *references {
	if presenter.workspace == nil {
		return nil
	}
	api := presenter.selectedAPI()
	if api == nil {
		return nil
	}
	return newReferences(presenter.workspace, api, presenter.activeEnvironment(api), presenter.secrets)
}

// candidates returns the names that may follow the given segments of an
// expression.
func (refs *references) candidates(segments []string) []candidate {
	var result []candidate
	declarations := func(declarations []*model.Declaration) {
		for _, declaration := range declarations {
			result = append(result, candidate{name: declaration.Name, final: true})
		}
	}
	extractions := func(request *model.Request) {
		if request == nil {
			return
		}
		for _, extraction := range request.Values.Working().Extractions {
			result = append(result, candidate{name: extraction.Name, final: true})
		}
	}
	switch {
	case len(segments) == 0:
		for _, namespace := range []string{template.Env, template.Secret, template.Ref} {
			result = append(result, candidate{name: namespace})
		}
	case len(segments) == 1 && segments[0] == template.Env:
		declarations(refs.api.Variables)
	case len(segments) == 1 && segments[0] == template.Secret:
		declarations(refs.api.Secrets)
	case len(segments) == 1 && segments[0] == template.Ref:
		walkRequests(refs.api.Items, func(request *model.Request) {
			result = append(result, candidate{name: request.Name})
		})
		for _, api := range refs.workspace.APIs {
			if api != refs.api {
				result = append(result, candidate{name: api.Name})
			}
		}
	case len(segments) == 2 && segments[0] == template.Ref:
		if request := requestNamed(refs.api, segments[1]); request != nil {
			extractions(request)
		} else if api := apiNamed(refs.workspace, segments[1]); api != nil {
			walkRequests(api.Items, func(request *model.Request) {
				result = append(result, candidate{name: request.Name})
			})
		}
	case len(segments) == 3 && segments[0] == template.Ref:
		if api := apiNamed(refs.workspace, segments[1]); api != nil {
			extractions(requestNamed(api, segments[2]))
		}
	}
	return result
}

func validSegments(segments []string) bool {
	for _, segment := range segments {
		for idx := 0; idx < len(segment); idx++ {
			char := segment[idx]
			if !(char == '_' || char == '-' || (char >= '0' && char <= '9') || (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z')) {
				return false
			}
		}
	}
	return true
}

// utf16Range converts the byte range from start to end of text into a start
// and a length in UTF-16 code units.
func utf16Range(text string, start, end int) (int, int) {
	first := utf16Length(text[:start])
	return first, utf16Length(text[:end]) - first
}

func utf16Length(text string) int {
	length := 0
	for _, char := range text {
		length += len(utf16.Encode([]rune{char}))
	}
	return length
}

// byteOffset converts a position in UTF-16 code units of text into a byte
// offset.
func byteOffset(text string, position int) int {
	units := 0
	for offset, char := range text {
		if units >= position {
			return offset
		}
		units += len(utf16.Encode([]rune{char}))
	}
	return len(text)
}
