package ui

import (
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"

	"nightwulf.org/alviss/jsonpath"
)

// defaultDisplayLimit is the default size of the displayed text above which
// the response view shows only its beginning, unless view all is enabled
// (RSP-023).
const defaultDisplayLimit = 10 << 20

// foldRegion is a fold region of the displayed text: its first and last line,
// counted from 0, and its fold level, 0 for the outermost region.
type foldRegion struct {
	first int32
	last  int32
	level int32
}

// responseText is the text of a response body as the response view displays
// it, with its fold regions (RSP-015 to RSP-018). It is prepared in the
// goroutine that prepares the response and read-only afterwards, so the
// bridge can read it on the UI thread while the presenter computes paths in
// goroutines.
type responseText struct {
	text string
	// lineStarts holds the byte offset at which every line starts.
	lineStarts []int
	// folds are sorted by their first line; a line starts at most one fold
	// region.
	folds []foldRegion
	// limit is the length of the beginning displayed unless view all is
	// enabled. It ends at a line break where possible.
	limit int
	// json reports whether the text is JSON, so that paths can be computed.
	json bool
}

// newResponseText prepares the decoded body of the language for display:
// JSON and XML are pretty-printed and divided into fold regions, other bodies
// and invalid JSON or XML stay unchanged (RSP-016, RSP-017). Without view
// all, the displayed text is limited to limit bytes (RSP-023). It returns nil
// for an empty body.
func newResponseText(body, language string, limit int) *responseText {
	if body == "" {
		return nil
	}
	text := &responseText{text: body}
	switch language {
	case languageJSON:
		if pretty, ok := prettyJSON(body); ok {
			text.text, text.json = pretty, true
		}
	case languageXML:
		if pretty, folds, ok := prettyXMLFolds(body); ok {
			text.text, text.folds = pretty, folds
		}
	}
	text.lineStarts = lineStarts(text.text)
	if text.json {
		text.folds = jsonFolds(text.text, text.lineStarts)
	}
	text.limit = cut(text.text, limit)
	return text
}

// Size implements bridge.ResponseSource.
func (text *responseText) Size(all bool) int64 {
	if all {
		return int64(len(text.text))
	}
	return int64(text.limit)
}

// LineCount implements bridge.ResponseSource.
func (text *responseText) LineCount(all bool) int64 {
	return int64(text.lineCount(all))
}

// Truncated reports whether the response view displays only the beginning
// of the text unless view all is enabled.
func (text *responseText) Truncated() bool {
	return text.limit < len(text.text)
}

// Read implements bridge.ResponseSource. The portion ends at a character
// boundary and holds at least one character.
func (text *responseText) Read(offset, count int64) []byte {
	if offset < 0 || offset >= int64(len(text.text)) || count <= 0 {
		return nil
	}
	end := min(offset+count, int64(len(text.text)))
	for end > offset+1 && end < int64(len(text.text)) && !utf8.RuneStart(text.text[end]) {
		end--
	}
	for end < int64(len(text.text)) && !utf8.RuneStart(text.text[end]) {
		end++
	}
	return []byte(text.text[offset:end])
}

// FoldAt implements bridge.ResponseSource. A fold region ending beyond the
// displayed text ends with it (RSP-026).
func (text *responseText) FoldAt(line int64, all bool) (int64, int, bool) {
	idx := sort.Search(len(text.folds), func(idx int) bool { return int64(text.folds[idx].first) >= line })
	if idx == len(text.folds) || int64(text.folds[idx].first) != line {
		return 0, 0, false
	}
	region, ok := text.clip(text.folds[idx], all)
	return int64(region.last), int(region.level), ok
}

// FoldsOfLevel implements bridge.ResponseSource.
func (text *responseText) FoldsOfLevel(level int, all bool) []int64 {
	var lines []int64
	for _, region := range text.folds {
		if int(region.level) != level {
			continue
		}
		if clipped, ok := text.clip(region, all); ok {
			lines = append(lines, int64(clipped.first), int64(clipped.last))
		}
	}
	return lines
}

// clip limits region to the displayed text. It reports false if the region
// does not span two displayed lines.
func (text *responseText) clip(region foldRegion, all bool) (foldRegion, bool) {
	lastLine := int32(text.lineCount(all) - 1)
	region.last = min(region.last, lastLine)
	return region, region.first < region.last
}

// lineCount returns the number of displayed lines.
func (text *responseText) lineCount(all bool) int {
	size := int(text.Size(all))
	return sort.Search(len(text.lineStarts), func(idx int) bool { return text.lineStarts[idx] >= size })
}

// pathAt returns the JSONPath of the innermost value at the position given
// by a line and a column in UTF-16 code units, in the display form of SPECS
// Appendix D.2 (RSP-027). It reports false for other bodies than JSON.
func (text *responseText) pathAt(line, column int) (string, bool) {
	if !text.json || line < 0 || line >= len(text.lineStarts) {
		return "", false
	}
	start := text.lineStarts[line]
	end := len(text.text)
	if line+1 < len(text.lineStarts) {
		end = text.lineStarts[line+1]
	}
	offset := start + byteOffset(text.text[start:end], column)
	return jsonpath.DisplayPath(pathAtOffset(text.text, offset)), true
}

// jsonFrame is an open object or array while scanning JSON.
type jsonFrame struct {
	array bool
	// index counts the elements of an array.
	index int
	// key is the name of the current member of an object, expectKey tells
	// whether the next string is a member name.
	key       string
	expectKey bool
}

// pathAtOffset returns the path of the innermost value of the valid JSON text
// containing offset. A member name belongs to the value of its member, and a
// cursor directly after a scalar still belongs to it.
func pathAtOffset(text string, offset int) []jsonpath.Segment {
	var frames []jsonFrame
	var path []jsonpath.Segment
	// valuePath returns the path of the value about to start in the
	// innermost frame.
	valuePath := func() []jsonpath.Segment {
		if len(frames) == 0 {
			return path
		}
		frame := frames[len(frames)-1]
		segment := jsonpath.NameSegment(frame.key)
		if frame.array {
			segment = jsonpath.IndexSegment(frame.index)
		}
		return append(append([]jsonpath.Segment{}, path...), segment)
	}
	for pos := 0; pos < len(text); {
		char := text[pos]
		switch {
		case char == ' ' || char == '\t' || char == '\n' || char == '\r' || char == ',' || char == ':':
			if pos >= offset {
				return path
			}
			if char == ',' && len(frames) > 0 {
				frame := &frames[len(frames)-1]
				if frame.array {
					frame.index++
				} else {
					frame.expectKey = true
				}
			}
			pos++
		case char == '{' || char == '[':
			if pos >= offset {
				return valuePath()
			}
			path = valuePath()
			frames = append(frames, jsonFrame{array: char == '[', expectKey: char == '{'})
			pos++
		case char == '}' || char == ']':
			if pos >= offset {
				return path
			}
			frames = frames[:len(frames)-1]
			if len(path) > 0 {
				path = path[:len(path)-1]
			}
			pos++
		default:
			end := scalarEnd(text, pos)
			if len(frames) > 0 && frames[len(frames)-1].expectKey {
				frame := &frames[len(frames)-1]
				var key string
				json.Unmarshal([]byte(text[pos:end]), &key)
				frame.key, frame.expectKey = key, false
				if offset <= end {
					return valuePath()
				}
				pos = end
				continue
			}
			if offset <= end {
				return valuePath()
			}
			pos = end
		}
	}
	return path
}

// scalarEnd returns the end of the string, number or literal at pos.
func scalarEnd(text string, pos int) int {
	if text[pos] != '"' {
		end := pos
		for end < len(text) && !strings.ContainsRune(" \t\r\n,:]}", rune(text[end])) {
			end++
		}
		return end
	}
	for idx := pos + 1; idx < len(text); idx++ {
		switch text[idx] {
		case '\\':
			idx++
		case '"':
			return idx + 1
		}
	}
	return len(text)
}

// jsonFolds returns the fold regions of pretty-printed JSON: every object or
// array spanning more than one line. Pretty-printed JSON opens a container at
// the end of a line and closes it at the start of a line, and strings never
// span lines.
func jsonFolds(text string, starts []int) []foldRegion {
	var folds []foldRegion
	var open []int32
	for line, start := range starts {
		end := len(text)
		if line+1 < len(starts) {
			end = starts[line+1] - 1
		}
		content := strings.TrimSpace(text[start:end])
		if content == "" {
			continue
		}
		if (content[0] == '}' || content[0] == ']') && len(open) > 0 {
			first := open[len(open)-1]
			open = open[:len(open)-1]
			folds = append(folds, foldRegion{first: first, last: int32(line), level: int32(len(open))})
		}
		if last := content[len(content)-1]; last == '{' || last == '[' {
			open = append(open, int32(line))
		}
	}
	sort.Slice(folds, func(left, right int) bool { return folds[left].first < folds[right].first })
	return folds
}

// lineStarts returns the byte offset of every line of text.
func lineStarts(text string) []int {
	starts := []int{0}
	for idx := 0; idx < len(text); idx++ {
		if text[idx] == '\n' {
			starts = append(starts, idx+1)
		}
	}
	return starts
}

// cut returns the length of the beginning of text displayed up to limit
// bytes: up to the last line break within the limit, or up to a character
// boundary if the first line is longer.
func cut(text string, limit int) int {
	if len(text) <= limit {
		return len(text)
	}
	if lineEnd := strings.LastIndexByte(text[:limit], '\n'); lineEnd >= 0 {
		return lineEnd + 1
	}
	end := limit
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return end
}
