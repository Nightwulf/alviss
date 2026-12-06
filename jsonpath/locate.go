package jsonpath

import (
	"encoding/json"
	"errors"
)

// ErrInvalidJSON reports a text that is no JSON document.
var ErrInvalidJSON = errors.New("the text is no valid JSON")

// Segments returns the location a singular query selects, as segments from
// the root, and whether the query is singular (CHN-004). Negative indexes
// count from the end of an array.
func (query *Query) Segments() ([]Segment, bool) {
	if !query.Singular() {
		return nil, false
	}
	segments := make([]Segment, 0, len(query.segments))
	for _, segment := range query.segments {
		selected := segment.selectors[0]
		if selected.kind == selectIndex {
			segments = append(segments, IndexSegment(selected.index))
		} else {
			segments = append(segments, NameSegment(selected.name))
		}
	}
	return segments, true
}

// Locate returns the byte offsets of the value at segments in the JSON text,
// end exclusive, and whether it exists. Of duplicate member names, the last
// one counts, as in Decode. Negative indexes count from the end of an array.
func Locate(text []byte, segments []Segment) (start, end int, found bool, err error) {
	if !json.Valid(text) {
		return 0, 0, false, ErrInvalidJSON
	}
	scan := &locator{text: text}
	start, end, found = scan.find(segments)
	return start, end, found, nil
}

// locator scans a valid JSON text.
type locator struct {
	text     []byte
	position int
}

// find returns the span of the value at segments below the value at the
// current position.
func (scan *locator) find(segments []Segment) (start, end int, found bool) {
	scan.space()
	if len(segments) == 0 {
		start = scan.position
		scan.value()
		return start, scan.position, true
	}
	segment := segments[0]
	opening := scan.text[scan.position]
	switch {
	case segment.IsIndex && opening == '[':
		var elements []int
		scan.position++
		for scan.space(); scan.text[scan.position] != ']'; scan.space() {
			elements = append(elements, scan.position)
			scan.value()
			scan.space()
			if scan.text[scan.position] == ',' {
				scan.position++
				scan.space()
			}
		}
		index := segment.Index
		if index < 0 {
			index += len(elements)
		}
		if index < 0 || index >= len(elements) {
			return 0, 0, false
		}
		scan.position = elements[index]
		return scan.find(segments[1:])
	case !segment.IsIndex && opening == '{':
		match := -1
		scan.position++
		for scan.space(); scan.text[scan.position] != '}'; scan.space() {
			keyStart := scan.position
			scan.value()
			var name string
			json.Unmarshal(scan.text[keyStart:scan.position], &name)
			scan.space()
			scan.position++ // the colon
			scan.space()
			if name == segment.Name {
				match = scan.position
			}
			scan.value()
			scan.space()
			if scan.text[scan.position] == ',' {
				scan.position++
			}
		}
		if match < 0 {
			return 0, 0, false
		}
		scan.position = match
		return scan.find(segments[1:])
	}
	return 0, 0, false
}

func (scan *locator) space() {
	for scan.position < len(scan.text) {
		switch scan.text[scan.position] {
		case ' ', '\t', '\n', '\r':
			scan.position++
		default:
			return
		}
	}
}

// value skips the value at the current position.
func (scan *locator) value() {
	switch scan.text[scan.position] {
	case '"':
		scan.position++
		for scan.text[scan.position] != '"' {
			if scan.text[scan.position] == '\\' {
				scan.position++
			}
			scan.position++
		}
		scan.position++
	case '{', '[':
		depth := 0
		for {
			switch scan.text[scan.position] {
			case '"':
				scan.value()
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
			scan.position++
			if depth == 0 {
				return
			}
		}
	default:
		for scan.position < len(scan.text) {
			switch scan.text[scan.position] {
			case ',', '}', ']', ' ', '\t', '\n', '\r':
				return
			}
			scan.position++
		}
	}
}
