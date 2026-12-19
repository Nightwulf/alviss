package ui

import (
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"

	"nightwulf.org/alviss/jsonpath"
)

// defaultDisplayLimit is the default display limit (RSP-023).
const defaultDisplayLimit = 10 << 20

// foldRegion is a fold region by first and last line from 0 and level from 0.
type foldRegion struct {
	first int32
	last  int32
	level int32
}

// responseText is the displayed text of a response body with its fold
// regions (RSP-015 to RSP-018). It is read-only once prepared.
type responseText struct {
	text string
	// lineStarts holds the byte offset of every line.
	lineStarts []int
	// folds are sorted by first line, at most one per line.
	folds []foldRegion
	// limit is the length shown without view all.
	limit int
	// json reports whether the text is JSON.
	json bool
}

// newResponseText prepares a decoded body for display, or returns nil if it
// is empty (RSP-016, RSP-017, RSP-023).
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

// Truncated reports whether only the beginning is shown without view all.
func (text *responseText) Truncated() bool {
	return text.limit < len(text.text)
}

// Read implements bridge.ResponseSource; the portion ends at a character
// boundary.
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

// FoldAt implements bridge.ResponseSource (RSP-026).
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

// clip limits region to the displayed text, or reports false.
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

// pathAt returns the JSONPath at a line and UTF-16 column (RSP-027).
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
	// key is the current member name; expectKey tells whether a name follows.
	key       string
	expectKey bool
}

// pathAtOffset returns the path of the innermost value at offset.
func pathAtOffset(text string, offset int) []jsonpath.Segment {
	var frames []jsonFrame
	var path []jsonpath.Segment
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

// jsonFolds returns the multi-line objects and arrays of pretty-printed JSON.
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

// cut returns the length shown up to limit bytes, ending at a line break if
// possible.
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
