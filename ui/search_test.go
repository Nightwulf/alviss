package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSearchText(test *testing.T) {
	plain := newResponseText("Alpha beta\nALPHA gamma\nalpha", languageText, defaultDisplayLimit)

	test.Run("SRCH-002/plain text is searched case-insensitively", func(test *testing.T) {
		result, summary := plain.search(searchQuery{Mode: searchText, Expression: "alpha"})
		if summary.Count != 3 || summary.Error != "" {
			test.Fatalf("summary = %+v", summary)
		}
		want := []int64{0, 0, 5, 0, 1, 0, 5, 1, 2, 0, 5, 2}
		if got := result.Segments(0, 2); !reflect.DeepEqual(got, want) {
			test.Errorf("segments = %v, want %v", got, want)
		}
	})

	test.Run("SRCH-002/case sensitivity can be enabled", func(test *testing.T) {
		_, summary := plain.search(searchQuery{Mode: searchText, Expression: "alpha", CaseSensitive: true})
		if summary.Count != 1 {
			test.Errorf("summary = %+v", summary)
		}
	})

	test.Run("SRCH-001/plain text is not a regular expression", func(test *testing.T) {
		text := newResponseText("a.b axb (c)", languageText, defaultDisplayLimit)
		if _, summary := text.search(searchQuery{Mode: searchText, Expression: "a.b"}); summary.Count != 1 {
			test.Errorf("a.b: summary = %+v", summary)
		}
		if _, summary := text.search(searchQuery{Mode: searchText, Expression: "(c"}); summary.Count != 1 || summary.Error != "" {
			test.Errorf("(c: summary = %+v", summary)
		}
	})

	test.Run("SRCH-003/regular expressions use RE2 syntax", func(test *testing.T) {
		result, summary := plain.search(searchQuery{Mode: searchRegexp, Expression: `(?i)^alpha\b`})
		if summary.Count != 1 {
			test.Fatalf("summary = %+v", summary)
		}
		if line, column, endLine, endColumn, ok := result.Match(0); !ok || line != 0 || column != 0 || endLine != 0 || endColumn != 5 {
			test.Errorf("match = %d:%d-%d:%d", line, column, endLine, endColumn)
		}
		if _, summary := plain.search(searchQuery{Mode: searchRegexp, Expression: `(?m)^alpha`}); summary.Count != 1 {
			test.Errorf("multi-line: summary = %+v", summary)
		}
	})

	test.Run("SRCH-003/empty matches are not counted", func(test *testing.T) {
		if _, summary := plain.search(searchQuery{Mode: searchRegexp, Expression: `x*`}); summary.Count != 0 {
			test.Errorf("summary = %+v", summary)
		}
	})

	test.Run("SRCH-004/an invalid regular expression reports its error position", func(test *testing.T) {
		cases := map[string]int{`ab[c`: 2, `a(b`: 3, `ä*+`: 1, `a\`: 2, `x{2,1}`: 1}
		for expression, want := range cases {
			result, summary := plain.search(searchQuery{Mode: searchRegexp, Expression: expression})
			if result != nil || summary.Error == "" || summary.ErrorOffset != want {
				test.Errorf("%q: summary = %+v, want offset %d", expression, summary, want)
			}
		}
	})

	test.Run("SRCH-009/a match across lines is divided into segments", func(test *testing.T) {
		result, summary := plain.search(searchQuery{Mode: searchRegexp, Expression: `beta\nALPHA`})
		if summary.Count != 1 {
			test.Fatalf("summary = %+v", summary)
		}
		want := []int64{0, 6, -1, 0, 1, 0, 5, 0}
		if got := result.Segments(0, 2); !reflect.DeepEqual(got, want) {
			test.Errorf("segments = %v, want %v", got, want)
		}
	})

	test.Run("SRCH-009/columns count UTF-16 code units", func(test *testing.T) {
		text := newResponseText("ä😀 x", languageText, defaultDisplayLimit)
		result, _ := text.search(searchQuery{Mode: searchText, Expression: "x"})
		if got := result.Segments(0, 0); !reflect.DeepEqual(got, []int64{0, 4, 5, 0}) {
			test.Errorf("segments = %v", got)
		}
	})

	test.Run("SRCH-009/only the displayed text is searched", func(test *testing.T) {
		text := newResponseText(strings.Repeat("needle line\n", 100), languageText, 120)
		if _, summary := text.search(searchQuery{Mode: searchText, Expression: "needle"}); summary.Count != 10 {
			test.Errorf("shortened: summary = %+v", summary)
		}
		if _, summary := text.search(searchQuery{Mode: searchText, Expression: "needle", All: true}); summary.Count != 100 {
			test.Errorf("view all: summary = %+v", summary)
		}
	})
}

func TestSearchFolds(test *testing.T) {
	// The pretty-printed text has the lines
	//   0 {   1 "a": [   2 {   3 "b": 1   4 },   5 {   6 "c": "needle"
	//   7 }   8 ],   9 "d": {   10 "e": 3   11 }   12 }
	text := newResponseText(`{"a":[{"b":1},{"c":"needle"}],"d":{"e":3}}`, languageJSON, defaultDisplayLimit)

	test.Run("SRCH-009/every fold region containing a match is expanded", func(test *testing.T) {
		_, summary := text.search(searchQuery{Mode: searchText, Expression: "needle"})
		if summary.Count != 1 || !reflect.DeepEqual(summary.Folds, []int64{0, 1, 5}) {
			test.Errorf("summary = %+v", summary)
		}
	})

	test.Run("SRCH-009/a match on the first line of a fold region does not expand it", func(test *testing.T) {
		_, summary := text.search(searchQuery{Mode: searchText, Expression: `"d"`})
		if !reflect.DeepEqual(summary.Folds, []int64{0}) {
			test.Errorf("summary = %+v", summary)
		}
	})

	test.Run("SRCH-008/navigating expands the fold regions hiding the match", func(test *testing.T) {
		result, _ := text.search(searchQuery{Mode: searchText, Expression: "needle"})
		if got := result.FoldsContaining(0, false); !reflect.DeepEqual(got, []int64{0, 1, 5}) {
			test.Errorf("folds = %v", got)
		}
		if got := result.FoldsContaining(1, false); got != nil {
			test.Errorf("folds of a missing match = %v", got)
		}
	})
}

func TestSearchJSONPath(test *testing.T) {
	body := `{"items":[{"id":1,"name":"a"},{"id":2,"name":"b"},{"id":3,"name":"c"}],"id":0}`
	text := newResponseText(body, languageJSON, defaultDisplayLimit)

	test.Run("SRCH-010/every resulting value is highlighted", func(test *testing.T) {
		result, summary := text.search(searchQuery{Mode: searchJSONPath, Expression: `$.items[*].id`})
		if summary.Count != 3 || summary.Total != 0 || summary.Error != "" {
			test.Fatalf("summary = %+v", summary)
		}
		for idx := range 3 {
			line, column, endLine, endColumn, _ := result.Match(int64(idx))
			lineText := strings.Split(text.text, "\n")[line]
			if endLine != line || strings.TrimSpace(lineText[:column]) != `"id":` || lineText[column:endColumn] != string(rune('1'+idx)) {
				test.Errorf("match %d = %q", idx, lineText[column:endColumn])
			}
		}
	})

	test.Run("SRCH-010/results are highlighted in document order", func(test *testing.T) {
		result, summary := text.search(searchQuery{Mode: searchJSONPath, Expression: `$..id`})
		if summary.Count != 4 {
			test.Fatalf("summary = %+v", summary)
		}
		var lines []int64
		for idx := range 4 {
			line, _, _, _, _ := result.Match(int64(idx))
			lines = append(lines, line)
		}
		if !reflect.DeepEqual(lines, []int64{3, 7, 11, 15}) {
			test.Errorf("lines = %v", lines)
		}
	})

	test.Run("SRCH-010/a container is highlighted with all its lines", func(test *testing.T) {
		result, _ := text.search(searchQuery{Mode: searchJSONPath, Expression: `$.items[1]`})
		line, column, endLine, endColumn, _ := result.Match(0)
		if line != 6 || column != 4 || endLine != 9 || endColumn != 5 {
			test.Errorf("match = %d:%d-%d:%d", line, column, endLine, endColumn)
		}
	})

	test.Run("SRCH-010/member names with escapes are found", func(test *testing.T) {
		escaped := newResponseText(`{"a\"b":1,"ä":2}`, languageJSON, defaultDisplayLimit)
		if _, summary := escaped.search(searchQuery{Mode: searchJSONPath, Expression: `$['a"b','ä']`}); summary.Count != 2 {
			test.Errorf("summary = %+v", summary)
		}
	})

	test.Run("SRCH-011/with a shortened body the total is shown", func(test *testing.T) {
		long := newResponseText(`[`+strings.Repeat(`{"id":1},`, 50)+`{"id":2}]`, languageJSON, 200)
		_, summary := long.search(searchQuery{Mode: searchJSONPath, Expression: `$[*].id`})
		if summary.Count == 0 || summary.Count >= 51 || summary.Total != 51 {
			test.Errorf("summary = %+v", summary)
		}
		if _, all := long.search(searchQuery{Mode: searchJSONPath, Expression: `$[*].id`, All: true}); all.Count != 51 || all.Total != 0 {
			test.Errorf("view all: summary = %+v", all)
		}
	})

	test.Run("SRCH-004/an invalid JSONPath expression reports its error position", func(test *testing.T) {
		cases := map[string]int{`$.items[?@.id]`: 8, `äö`: 0, `$['ä'`: 5}
		for expression, want := range cases {
			result, summary := text.search(searchQuery{Mode: searchJSONPath, Expression: expression})
			if result != nil || summary.Error == "" || summary.ErrorOffset != want {
				test.Errorf("%q: summary = %+v, want offset %d", expression, summary, want)
			}
		}
	})

	test.Run("SRCH-010/JSONPath needs a JSON body", func(test *testing.T) {
		for _, other := range []*responseText{
			newResponseText("plain", languageText, defaultDisplayLimit),
			newResponseText(`{"broken"`, languageJSON, defaultDisplayLimit),
		} {
			if result, summary := other.search(searchQuery{Mode: searchJSONPath, Expression: `$`}); result != nil || summary.Error == "" {
				test.Errorf("summary = %+v", summary)
			}
		}
	})
}

func TestSearchCommand(test *testing.T) {
	test.Run("SRCH-001/the search command searches the shown response", func(test *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			writer.Write([]byte(`{"a":"needle","b":["needle"]}`))
		}))
		defer server.Close()
		presenter, screen, _ := newOpenPresenter(test)
		addRequest(test, presenter, "search")
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		pump(test, screen, func() bool { return len(screen.responses) > 0 })
		state, _ := json.Marshal(searchQuery{Mode: searchText, Expression: "NEEDLE", Serial: 7})
		presenter.Command(`{"command":"search","state":` + string(state) + `}`)
		pump(test, screen, func() bool { return len(screen.searches) > 0 })
		if summary := screen.searches[0]; summary.Serial != 7 || summary.Count != 2 || screen.results[0] == nil {
			test.Errorf("summary = %+v", summary)
		}
	})

	test.Run("SRCH-001/an empty expression or no response yields no matches", func(test *testing.T) {
		presenter, screen, _ := newOpenPresenter(test)
		presenter.Command(`{"command":"search","state":{"mode":"text","expression":"x","serial":3}}`)
		if len(screen.searches) != 1 || screen.searches[0].Serial != 3 || screen.searches[0].Count != 0 || screen.results[0] != nil {
			test.Errorf("searches = %+v", screen.searches)
		}
	})
}
