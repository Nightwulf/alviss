// Package jsonpath implements the JSONPath profile of SPECS Appendix D,
// including the path display form.
package jsonpath

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var shorthandName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Segment is one step of a path: an object member name or an array index.
type Segment struct {
	Name    string
	Index   int
	IsIndex bool
}

// NameSegment returns the segment selecting the object member name.
func NameSegment(name string) Segment {
	return Segment{Name: name}
}

// IndexSegment returns the segment selecting the array element at index.
func IndexSegment(index int) Segment {
	return Segment{Index: index, IsIndex: true}
}

// DisplayPath returns the path from the root through segments in the display
// form of SPECS Appendix D.2.
func DisplayPath(segments []Segment) string {
	var path strings.Builder
	path.WriteByte('$')
	for _, segment := range segments {
		switch {
		case segment.IsIndex:
			path.WriteByte('[')
			path.WriteString(strconv.Itoa(segment.Index))
			path.WriteByte(']')
		case shorthandName.MatchString(segment.Name):
			path.WriteByte('.')
			path.WriteString(segment.Name)
		default:
			path.WriteString("['")
			path.WriteString(escapeName(segment.Name))
			path.WriteString("']")
		}
	}
	return path.String()
}

// escapeName escapes a member name for a single-quoted bracketed selector as
// in the normalized paths of RFC 9535.
func escapeName(name string) string {
	var escaped strings.Builder
	for _, char := range name {
		switch char {
		case '\'':
			escaped.WriteString(`\'`)
		case '\\':
			escaped.WriteString(`\\`)
		case '\b':
			escaped.WriteString(`\b`)
		case '\f':
			escaped.WriteString(`\f`)
		case '\n':
			escaped.WriteString(`\n`)
		case '\r':
			escaped.WriteString(`\r`)
		case '\t':
			escaped.WriteString(`\t`)
		default:
			if char < 0x20 {
				fmt.Fprintf(&escaped, `\u%04x`, char)
			} else {
				escaped.WriteRune(char)
			}
		}
	}
	return escaped.String()
}
