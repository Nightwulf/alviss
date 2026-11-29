package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"nightwulf.org/alviss/i18n"
)

func TestSearchText(t *testing.T) {
	plain := newResponseText("Alpha beta\nALPHA gamma\nalpha", languageText, defaultDisplayLimit)

	t.Run("SRCH-002/plain text is searched case-insensitively", func(t *testing.T) {
		result, summary := plain.search(searchQuery{Mode: searchText, Expression: "alpha"})
		if summary.Count != 3 || summary.Error != "" {
			t.Fatalf("summary = %+v", summary)
		}
		want := []int64{0, 0, 5, 0, 1, 0, 5, 1, 2, 0, 5, 2}
		if got := result.Segments(0, 2); !reflect.DeepEqual(got, want) {
			t.Errorf("segments = %v, want %v", got, want)
		}
	})

	t.Run("SRCH-002/case sensitivity can be enabled", func(t *testing.T) {
		_, summary := plain.search(searchQuery{Mode: searchText, Expression: "alpha", CaseSensitive: true})
		if summary.Count != 1 {
			t.Errorf("summary = %+v", summary)
		}
	})

	t.Run("SRCH-001/plain text is not a regular expression", func(t *testing.T) {
		text := newResponseText("a.b axb (c)", languageText, defaultDisplayLimit)
		if _, summary := text.search(searchQuery{Mode: searchText, Expression: "a.b"}); summary.Count != 1 {
			t.Errorf("a.b: summary = %+v", summary)
		}
		if _, summary := text.search(searchQuery{Mode: searchText, Expression: "(c"}); summary.Count != 1 || summary.Error != "" {
			t.Errorf("(c: summary = %+v", summary)
		}
	})

	t.Run("SRCH-003/regular expressions use RE2 syntax", func(t *testing.T) {
		result, summary := plain.search(searchQuery{Mode: searchRegexp, Expression: `(?i)^alpha\b`})
		if summary.Count != 1 {
			t.Fatalf("summary = %+v", summary)
		}
		if line, column, endLine, endColumn, ok := result.Match(0); !ok || line != 0 || column != 0 || endLine != 0 || endColumn != 5 {
			t.Errorf("match = %d:%d-%d:%d", line, column, endLine, endColumn)
		}
		if _, summary := plain.search(searchQuery{Mode: searchRegexp, Expression: `(?m)^alpha`}); summary.Count != 1 {
			t.Errorf("multi-line: summary = %+v", summary)
		}
	})

	t.Run("SRCH-003/empty matches are not counted", func(t *testing.T) {
		if _, summary := plain.search(searchQuery{Mode: searchRegexp, Expression: `x*`}); summary.Count != 0 {
			t.Errorf("summary = %+v", summary)
		}
	})

	t.Run("SRCH-004/an invalid regular expression reports its error position", func(t *testing.T) {
		cases := map[string]int{`ab[c`: 2, `a(b`: 3, `ä*+`: 1, `a\`: 2, `x{2,1}`: 1}
		for expression, want := range cases {
			result, summary := plain.search(searchQuery{Mode: searchRegexp, Expression: expression})
			if result != nil || summary.Error == "" || summary.ErrorOffset != want {
				t.Errorf("%q: summary = %+v, want offset %d", expression, summary, want)
			}
		}
	})

	t.Run("SRCH-009/a match across lines is divided into segments", func(t *testing.T) {
		result, summary := plain.search(searchQuery{Mode: searchRegexp, Expression: `beta\nALPHA`})
		if summary.Count != 1 {
			t.Fatalf("summary = %+v", summary)
		}
		want := []int64{0, 6, -1, 0, 1, 0, 5, 0}
		if got := result.Segments(0, 2); !reflect.DeepEqual(got, want) {
			t.Errorf("segments = %v, want %v", got, want)
		}
	})

	t.Run("SRCH-009/columns count UTF-16 code units", func(t *testing.T) {
		text := newResponseText("ä😀 x", languageText, defaultDisplayLimit)
		result, _ := text.search(searchQuery{Mode: searchText, Expression: "x"})
		if got := result.Segments(0, 0); !reflect.DeepEqual(got, []int64{0, 4, 5, 0}) {
			t.Errorf("segments = %v", got)
		}
	})

	t.Run("SRCH-009/only the displayed text is searched", func(t *testing.T) {
		text := newResponseText(strings.Repeat("needle line\n", 100), languageText, 120)
		if _, summary := text.search(searchQuery{Mode: searchText, Expression: "needle"}); summary.Count != 10 {
			t.Errorf("shortened: summary = %+v", summary)
		}
		if _, summary := text.search(searchQuery{Mode: searchText, Expression: "needle", All: true}); summary.Count != 100 {
			t.Errorf("view all: summary = %+v", summary)
		}
	})
}

func TestSearchFolds(t *testing.T) {
	// The pretty-printed text has the lines
	//   0 {   1 "a": [   2 {   3 "b": 1   4 },   5 {   6 "c": "needle"
	//   7 }   8 ],   9 "d": {   10 "e": 3   11 }   12 }
	text := newResponseText(`{"a":[{"b":1},{"c":"needle"}],"d":{"e":3}}`, languageJSON, defaultDisplayLimit)

	t.Run("SRCH-009/every fold region containing a match is expanded", func(t *testing.T) {
		_, summary := text.search(searchQuery{Mode: searchText, Expression: "needle"})
		if summary.Count != 1 || !reflect.DeepEqual(summary.Folds, []int64{0, 1, 5}) {
			t.Errorf("summary = %+v", summary)
		}
	})

	t.Run("SRCH-009/a match on the first line of a fold region does not expand it", func(t *testing.T) {
		_, summary := text.search(searchQuery{Mode: searchText, Expression: `"d"`})
		if !reflect.DeepEqual(summary.Folds, []int64{0}) {
			t.Errorf("summary = %+v", summary)
		}
	})

	t.Run("SRCH-008/navigating expands the fold regions hiding the match", func(t *testing.T) {
		result, _ := text.search(searchQuery{Mode: searchText, Expression: "needle"})
		if got := result.FoldsContaining(0, false); !reflect.DeepEqual(got, []int64{0, 1, 5}) {
			t.Errorf("folds = %v", got)
		}
		if got := result.FoldsContaining(1, false); got != nil {
			t.Errorf("folds of a missing match = %v", got)
		}
	})
}

func TestSearchJSONPath(t *testing.T) {
	body := `{"items":[{"id":1,"name":"a"},{"id":2,"name":"b"},{"id":3,"name":"c"}],"id":0}`
	text := newResponseText(body, languageJSON, defaultDisplayLimit)

	t.Run("SRCH-010/every resulting value is highlighted", func(t *testing.T) {
		result, summary := text.search(searchQuery{Mode: searchJSONPath, Expression: `$.items[*].id`})
		if summary.Count != 3 || summary.Total != 0 || summary.Error != "" {
			t.Fatalf("summary = %+v", summary)
		}
		for idx := range 3 {
			line, column, endLine, endColumn, _ := result.Match(int64(idx))
			lineText := strings.Split(text.text, "\n")[line]
			if endLine != line || strings.TrimSpace(lineText[:column]) != `"id":` || lineText[column:endColumn] != string(rune('1'+idx)) {
				t.Errorf("match %d = %q", idx, lineText[column:endColumn])
			}
		}
	})

	t.Run("SRCH-010/results are highlighted in document order", func(t *testing.T) {
		result, summary := text.search(searchQuery{Mode: searchJSONPath, Expression: `$..id`})
		if summary.Count != 4 {
			t.Fatalf("summary = %+v", summary)
		}
		var lines []int64
		for idx := range 4 {
			line, _, _, _, _ := result.Match(int64(idx))
			lines = append(lines, line)
		}
		if !reflect.DeepEqual(lines, []int64{3, 7, 11, 15}) {
			t.Errorf("lines = %v", lines)
		}
	})

	t.Run("SRCH-010/a container is highlighted with all its lines", func(t *testing.T) {
		result, _ := text.search(searchQuery{Mode: searchJSONPath, Expression: `$.items[1]`})
		line, column, endLine, endColumn, _ := result.Match(0)
		if line != 6 || column != 4 || endLine != 9 || endColumn != 5 {
			t.Errorf("match = %d:%d-%d:%d", line, column, endLine, endColumn)
		}
	})

	t.Run("SRCH-010/member names with escapes are found", func(t *testing.T) {
		escaped := newResponseText(`{"a\"b":1,"ä":2}`, languageJSON, defaultDisplayLimit)
		if _, summary := escaped.search(searchQuery{Mode: searchJSONPath, Expression: `$['a"b','ä']`}); summary.Count != 2 {
			t.Errorf("summary = %+v", summary)
		}
	})

	t.Run("SRCH-011/with a shortened body the total is shown", func(t *testing.T) {
		long := newResponseText(`[`+strings.Repeat(`{"id":1},`, 50)+`{"id":2}]`, languageJSON, 200)
		_, summary := long.search(searchQuery{Mode: searchJSONPath, Expression: `$[*].id`})
		if summary.Count == 0 || summary.Count >= 51 || summary.Total != 51 {
			t.Errorf("summary = %+v", summary)
		}
		if _, all := long.search(searchQuery{Mode: searchJSONPath, Expression: `$[*].id`, All: true}); all.Count != 51 || all.Total != 0 {
			t.Errorf("view all: summary = %+v", all)
		}
	})

	t.Run("SRCH-004/an invalid JSONPath expression reports its error position", func(t *testing.T) {
		cases := map[string]int{`$.items[?@.id]`: 8, `äö`: 0, `$['ä'`: 5}
		for expression, want := range cases {
			result, summary := text.search(searchQuery{Mode: searchJSONPath, Expression: expression})
			if result != nil || summary.Error == "" || summary.ErrorOffset != want {
				t.Errorf("%q: summary = %+v, want offset %d", expression, summary, want)
			}
		}
	})

	t.Run("SRCH-010/JSONPath needs a JSON body", func(t *testing.T) {
		for _, other := range []*responseText{
			newResponseText("plain", languageText, defaultDisplayLimit),
			newResponseText(`{"broken"`, languageJSON, defaultDisplayLimit),
		} {
			if result, summary := other.search(searchQuery{Mode: searchJSONPath, Expression: `$`}); result != nil || summary.Error == "" {
				t.Errorf("summary = %+v", summary)
			}
		}
	})
}

func TestSearchCommand(t *testing.T) {
	t.Run("SRCH-001/the search command searches the shown response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			writer.Write([]byte(`{"a":"needle","b":["needle"]}`))
		}))
		defer server.Close()
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "search")
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		state, _ := json.Marshal(searchQuery{Mode: searchText, Expression: "NEEDLE", Serial: 7})
		presenter.Command(`{"command":"search","state":` + string(state) + `}`)
		pump(t, screen, func() bool { return len(screen.searches) > 0 })
		if summary := screen.searches[0]; summary.Serial != 7 || summary.Count != 2 || screen.results[0] == nil {
			t.Errorf("summary = %+v", summary)
		}
	})

	t.Run("SRCH-001/an empty expression or no response yields no matches", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		presenter.Command(`{"command":"search","state":{"mode":"text","expression":"x","serial":3}}`)
		if len(screen.searches) != 1 || screen.searches[0].Serial != 3 || screen.searches[0].Count != 0 || screen.results[0] != nil {
			t.Errorf("searches = %+v", screen.searches)
		}
	})
}

func TestSearchResultEdges(t *testing.T) {
	t.Run("SRCH-008/there is no match outside the matches", func(t *testing.T) {
		text := newResponseText("x", languageText, defaultDisplayLimit)
		result, _ := text.search(searchQuery{Mode: searchText, Expression: "x"})
		for _, index := range []int64{-1, 1} {
			if _, _, _, _, ok := result.Match(index); ok {
				t.Errorf("Match(%d) found a match", index)
			}
		}
	})

	t.Run("SRCH-009/the number of fold regions expanded at once is limited", func(t *testing.T) {
		text := newResponseText("["+strings.Repeat(`{"a":1},`, searchFoldsLimit+10)+`{"a":1}]`, languageJSON, defaultDisplayLimit)
		_, summary := text.search(searchQuery{Mode: searchText, Expression: `"a"`, All: true})
		if len(summary.Folds) != searchFoldsLimit {
			t.Errorf("folds = %d", len(summary.Folds))
		}
	})
}

func TestSearchInternals(t *testing.T) {
	t.Run("SRCH-010/a JSON text that cannot be decoded is not searched with JSONPath", func(t *testing.T) {
		text := newResponseText(`{"broken"`, languageText, defaultDisplayLimit)
		text.json = true
		if result, summary := text.search(searchQuery{Mode: searchJSONPath, Expression: `$`}); result != nil || summary.Error != i18n.Tr(textJSONPathNeedsJSON) {
			t.Errorf("summary = %+v", summary)
		}
	})

	t.Run("SRCH-009/unsorted lines are sorted before fold regions are looked up", func(t *testing.T) {
		text := newResponseText(`{"a":[{"b":1},{"c":"needle"}],"d":{"e":3}}`, languageJSON, defaultDisplayLimit)
		lines := []int{6, 3}
		if got := text.foldsContaining(lines, false); !reflect.DeepEqual(got, []int64{0, 1, 2, 5}) {
			t.Errorf("folds = %v", got)
		}
		if lines[0] != 6 {
			t.Errorf("the lines passed were changed to %v", lines)
		}
	})

	t.Run("SRCH-004/an error other than a syntax error is reported without position", func(t *testing.T) {
		if message, offset := regexpError("abc", errors.New("other")); message != "other" || offset != 0 {
			t.Errorf("regexpError() = %q, %d", message, offset)
		}
	})
}
