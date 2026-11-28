package ui

import (
	"encoding/json"
	"errors"
	"regexp"
	"regexp/syntax"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/jsonpath"
)

// The search modes (SRCH-001).
const (
	searchText     = "text"
	searchRegexp   = "regexp"
	searchJSONPath = "jsonpath"
)

// searchFoldsLimit limits the number of fold regions a search expands at
// once.
const searchFoldsLimit = 1 << 16

// searchQuery is what the search bar asks for.
type searchQuery struct {
	Mode          string `json:"mode"`
	Expression    string `json:"expression"`
	CaseSensitive bool   `json:"case_sensitive"`
	All           bool   `json:"all"`
	Serial        int    `json:"serial"`
}

// searchSummary describes a search result for the search bar.
type searchSummary struct {
	Serial int `json:"serial"`
	// Count is the number of matches within the displayed text; Total is
	// the number of JSONPath results in the complete body, set only if it
	// differs (SRCH-008, SRCH-011).
	Count int `json:"count"`
	Total int `json:"total,omitempty"`
	// Error explains an invalid expression; ErrorOffset is its position in
	// UTF-16 code units of the expression (SRCH-004).
	Error       string `json:"error,omitempty"`
	ErrorOffset int    `json:"error_offset,omitempty"`
	// Folds are the first lines of the fold regions that contain a match
	// and are expanded (SRCH-009, SRCH-010).
	Folds []int64 `json:"folds,omitempty"`
}

// textPosition is a position in the displayed text: a line, counted from 0,
// and a column in UTF-16 code units.
type textPosition struct {
	line   int
	column int
}

// matchSpan is a match from its start to its end.
type matchSpan struct {
	start textPosition
	end   textPosition
}

// matchSegment is the part of a match on one line.
type matchSegment struct {
	line  int32
	start int32
	end   int32
	match int32
}

// searchResult holds the matches of a search in the displayed text. It
// implements bridge.SearchResult and is read-only once built.
type searchResult struct {
	text     *responseText
	matches  []matchSpan
	segments []matchSegment
}

// positioner converts increasing byte offsets of a text into text
// positions, in time proportional to the text.
type positioner struct {
	text   string
	starts []int
	line   int
	offset int
	column int
}

// jsonWalker finds the spans of wanted values in valid JSON text.
type jsonWalker struct {
	text  string
	spans [][2]int
}

// pathTrie holds the paths of wanted values.
type pathTrie struct {
	wanted   bool
	children map[jsonpath.Segment]*pathTrie
}

// Segments implements bridge.SearchResult.
func (result *searchResult) Segments(firstLine, lastLine int64) []int64 {
	idx := sort.Search(len(result.segments), func(idx int) bool { return int64(result.segments[idx].line) >= firstLine })
	var values []int64
	for ; idx < len(result.segments) && int64(result.segments[idx].line) <= lastLine; idx++ {
		segment := result.segments[idx]
		values = append(values, int64(segment.line), int64(segment.start), int64(segment.end), int64(segment.match))
	}
	return values
}

// Match implements bridge.SearchResult.
func (result *searchResult) Match(index int64) (int64, int64, int64, int64, bool) {
	if index < 0 || index >= int64(len(result.matches)) {
		return 0, 0, 0, 0, false
	}
	match := result.matches[index]
	return int64(match.start.line), int64(match.start.column), int64(match.end.line), int64(match.end.column), true
}

// FoldsContaining implements bridge.SearchResult.
func (result *searchResult) FoldsContaining(index int64, all bool) []int64 {
	if index < 0 || index >= int64(len(result.matches)) {
		return nil
	}
	return result.text.foldsContaining([]int{result.matches[index].start.line}, all)
}

func (walk *positioner) at(offset int) textPosition {
	for walk.line+1 < len(walk.starts) && walk.starts[walk.line+1] <= offset {
		walk.line++
		walk.offset, walk.column = walk.starts[walk.line], 0
	}
	for walk.offset < offset {
		char, size := utf8.DecodeRuneInString(walk.text[walk.offset:])
		walk.offset += size
		walk.column += utf16.RuneLen(char)
	}
	return textPosition{line: walk.line, column: walk.column}
}

func (walker *jsonWalker) value(pos int, node *pathTrie) int {
	pos = walker.space(pos)
	start := pos
	var end int
	switch walker.text[pos] {
	case '{':
		pos = walker.space(pos + 1)
		for walker.text[pos] != '}' {
			keyEnd := scalarEnd(walker.text, pos)
			var child *pathTrie
			if node != nil {
				child = node.children[jsonpath.NameSegment(decodeKey(walker.text[pos:keyEnd]))]
			}
			pos = walker.space(keyEnd)
			pos = walker.space(walker.value(pos+1, child))
			if walker.text[pos] == ',' {
				pos = walker.space(pos + 1)
			}
		}
		end = pos + 1
	case '[':
		pos = walker.space(pos + 1)
		for idx := 0; walker.text[pos] != ']'; idx++ {
			var child *pathTrie
			if node != nil {
				child = node.children[jsonpath.IndexSegment(idx)]
			}
			pos = walker.space(walker.value(pos, child))
			if walker.text[pos] == ',' {
				pos = walker.space(pos + 1)
			}
		}
		end = pos + 1
	default:
		end = scalarEnd(walker.text, pos)
	}
	if node != nil && node.wanted {
		walker.spans = append(walker.spans, [2]int{start, end})
	}
	return end
}

func (walker *jsonWalker) space(pos int) int {
	for pos < len(walker.text) && strings.IndexByte(" \t\r\n", walker.text[pos]) >= 0 {
		pos++
	}
	return pos
}

// add adds the path of a wanted value. It reports false if it was added
// before.
func (trie *pathTrie) add(path []jsonpath.Segment) bool {
	node := trie
	for _, segment := range path {
		if node.children == nil {
			node.children = map[jsonpath.Segment]*pathTrie{}
		}
		next := node.children[segment]
		if next == nil {
			next = &pathTrie{}
			node.children[segment] = next
		}
		node = next
	}
	added := !node.wanted
	node.wanted = true
	return added
}

// search searches the displayed text for query (SRCH-001 to SRCH-011).
// Plain text and regular expressions are matched against the displayed text,
// JSONPath expressions are evaluated against the complete body.
func (text *responseText) search(query searchQuery) (*searchResult, searchSummary) {
	summary := searchSummary{Serial: query.Serial}
	limit := int(text.Size(query.All))
	var spans [][2]int
	switch query.Mode {
	case searchJSONPath:
		parsed, err := jsonpath.Parse(query.Expression)
		if err != nil {
			var syntaxError *jsonpath.SyntaxError
			errors.As(err, &syntaxError)
			summary.Error = syntaxError.Message
			summary.ErrorOffset = utf16Length(query.Expression[:syntaxError.Offset])
			return nil, summary
		}
		if !text.json {
			summary.Error = i18n.Tr("JSONPath needs a JSON body.")
			return nil, summary
		}
		document, err := jsonpath.Decode([]byte(text.text))
		if err != nil {
			summary.Error = i18n.Tr("JSONPath needs a JSON body.")
			return nil, summary
		}
		trie := &pathTrie{}
		total := 0
		for _, node := range parsed.Select(document) {
			if trie.add(node.Path) {
				total++
			}
		}
		walker := &jsonWalker{text: text.text}
		walker.value(0, trie)
		sort.Slice(walker.spans, func(left, right int) bool { return walker.spans[left][0] < walker.spans[right][0] })
		for _, span := range walker.spans {
			if span[0] < limit {
				spans = append(spans, [2]int{span[0], min(span[1], limit)})
			}
		}
		if total != len(spans) {
			summary.Total = total
		}
	default:
		pattern := query.Expression
		if query.Mode != searchRegexp {
			pattern = regexp.QuoteMeta(pattern)
			if !query.CaseSensitive {
				pattern = "(?i)" + pattern
			}
		}
		expression, err := regexp.Compile(pattern)
		if err != nil {
			summary.Error, summary.ErrorOffset = regexpError(query.Expression, err)
			return nil, summary
		}
		for _, found := range expression.FindAllStringIndex(text.text[:limit], -1) {
			if found[1] > found[0] {
				spans = append(spans, [2]int{found[0], found[1]})
			}
		}
	}
	result := text.buildResult(spans)
	summary.Count = len(result.matches)
	lines := make([]int, 0, len(result.segments))
	for _, segment := range result.segments {
		lines = append(lines, int(segment.line))
	}
	summary.Folds = text.foldsContaining(lines, query.All)
	return result, summary
}

// buildResult turns spans of byte offsets, sorted by their start, into a
// search result.
func (text *responseText) buildResult(spans [][2]int) *searchResult {
	result := &searchResult{text: text}
	starts := &positioner{text: text.text, starts: text.lineStarts}
	ends := &positioner{text: text.text, starts: text.lineStarts}
	for idx, span := range spans {
		match := matchSpan{start: starts.at(span[0]), end: ends.at(span[1])}
		result.matches = append(result.matches, match)
		for line := match.start.line; line <= match.end.line; line++ {
			segment := matchSegment{line: int32(line), start: 0, end: -1, match: int32(idx)}
			if line == match.start.line {
				segment.start = int32(match.start.column)
			}
			if line == match.end.line {
				segment.end = int32(match.end.column)
			}
			if segment.end != segment.start {
				result.segments = append(result.segments, segment)
			}
		}
	}
	sort.SliceStable(result.segments, func(left, right int) bool {
		return result.segments[left].line < result.segments[right].line
	})
	return result
}

// foldsContaining returns the first lines of the displayed fold regions
// hiding one of the lines, that is containing it after their first line,
// sorted. lines must be sorted.
func (text *responseText) foldsContaining(lines []int, all bool) []int64 {
	if !sort.IntsAreSorted(lines) {
		lines = append([]int{}, lines...)
		sort.Ints(lines)
	}
	var folds []int64
	for _, region := range text.folds {
		clipped, ok := text.clip(region, all)
		if !ok {
			continue
		}
		idx := sort.SearchInts(lines, int(clipped.first)+1)
		if idx < len(lines) && lines[idx] <= int(clipped.last) {
			folds = append(folds, int64(clipped.first))
			if len(folds) == searchFoldsLimit {
				break
			}
		}
	}
	return folds
}

// regexpError explains an invalid regular expression and returns the
// position of the error in UTF-16 code units (SRCH-004).
func regexpError(expression string, err error) (string, int) {
	var syntaxError *syntax.Error
	if !errors.As(err, &syntaxError) {
		return err.Error(), 0
	}
	offset := len(expression)
	if idx := strings.Index(expression, syntaxError.Expr); idx >= 0 && syntaxError.Expr != "" && syntaxError.Code != syntax.ErrMissingParen {
		offset = idx
	}
	return string(syntaxError.Code), utf16Length(expression[:offset])
}

// decodeKey decodes a member name of valid JSON text.
func decodeKey(quoted string) string {
	inner := quoted[1 : len(quoted)-1]
	if strings.IndexByte(inner, '\\') < 0 {
		return inner
	}
	var key string
	json.Unmarshal([]byte(quoted), &key)
	return key
}
