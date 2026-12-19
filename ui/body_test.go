package ui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestResponseText(t *testing.T) {
	t.Run("RSP-016/JSON is pretty-printed and divided into fold regions with levels", func(t *testing.T) {
		text := newResponseText(`{"a":[{"b":1},{"c":[2]}],"d":{"e":3},"f":[]}`, languageJSON, defaultDisplayLimit)
		want := []foldRegion{{0, 15, 0}, {1, 10, 1}, {2, 4, 2}, {5, 9, 2}, {6, 8, 3}, {11, 13, 1}}
		if len(text.folds) != len(want) {
			t.Fatalf("folds = %v, want %v\n%s", text.folds, want, text.text)
		}
		for idx, region := range want {
			if text.folds[idx] != region {
				t.Errorf("fold %d = %v, want %v", idx, text.folds[idx], region)
			}
		}
	})

	t.Run("RSP-040/fold regions, the JSONPath at the cursor and the search work on the displayed text", func(t *testing.T) {
		text := newResponseText(`{"\u00e4":{"html":"\u003cp\u003e\u0026"}}`, languageJSON, defaultDisplayLimit)
		want := "{\n  \"ä\": {\n    \"html\": \"<p>&\"\n  }\n}"
		if text.text != want || !reflect.DeepEqual(text.folds, []foldRegion{{0, 4, 0}, {1, 3, 1}}) {
			t.Fatalf("text %q, folds %v", text.text, text.folds)
		}
		// The cursor stands on < in line 2.
		if path, ok := text.pathAt(2, 13); !ok || path != "$['ä'].html" {
			t.Errorf("pathAt = %q, %v", path, ok)
		}
		for _, query := range []searchQuery{{Mode: searchText, Expression: "<p>&"}, {Mode: searchJSONPath, Expression: "$.ä.html"}} {
			result, summary := text.search(query)
			if summary.Count != 1 || result.matches[0].start.line != 2 {
				t.Errorf("%s: summary %+v", query.Expression, summary)
			}
		}
	})

	t.Run("RSP-016/XML is pretty-printed and divided into fold regions with levels", func(t *testing.T) {
		text := newResponseText(`<a><b><c/></b><d>text</d><e><f><g/></f></e></a>`, languageXML, defaultDisplayLimit)
		want := []foldRegion{{0, 10, 0}, {1, 3, 1}, {5, 9, 1}, {6, 8, 2}}
		if len(text.folds) != len(want) {
			t.Fatalf("folds = %v, want %v\n%s", text.folds, want, text.text)
		}
		for idx, region := range want {
			if text.folds[idx] != region {
				t.Errorf("fold %d = %v, want %v", idx, text.folds[idx], region)
			}
		}
	})

	t.Run("RSP-017/invalid JSON and other bodies are shown unchanged without fold regions", func(t *testing.T) {
		for body, language := range map[string]string{`{"a": [1,`: languageJSON, "<a><b": languageXML, "line one\n{\n}": languageText} {
			text := newResponseText(body, language, defaultDisplayLimit)
			if text.text != body || len(text.folds) != 0 || text.json {
				t.Errorf("%q: text = %q, folds = %v", body, text.text, text.folds)
			}
		}
	})

	t.Run("RSP-018/a fold region is found by its first line only", func(t *testing.T) {
		text := newResponseText(`{"a":{"b":1}}`, languageJSON, defaultDisplayLimit)
		if last, level, ok := text.FoldAt(1, false); !ok || last != 3 || level != 1 {
			t.Errorf("FoldAt(1) = %d, %d, %v", last, level, ok)
		}
		if _, _, ok := text.FoldAt(2, false); ok {
			t.Error("a fold region starts at line 2")
		}
		if lines := text.FoldsOfLevel(1, false); len(lines) != 2 || lines[0] != 1 || lines[1] != 3 {
			t.Errorf("FoldsOfLevel(1) = %v", lines)
		}
	})

	t.Run("RSP-023/RSP-024/only the beginning is displayed unless view all is enabled", func(t *testing.T) {
		element := `{"id":1,"name":"element"},`
		body := "[" + strings.Repeat(element, defaultDisplayLimit/len(element)+10) + `{"id":2}]`
		text := newResponseText(body, languageJSON, defaultDisplayLimit)
		if !text.Truncated() || text.Size(false) > defaultDisplayLimit || text.Size(true) != int64(len(text.text)) {
			t.Fatalf("size = %d of %d, truncated %v", text.Size(false), len(text.text), text.Truncated())
		}
		if text.text[text.Size(false)-1] != '\n' {
			t.Error("the displayed beginning does not end at a line break")
		}
		if text.LineCount(false) >= text.LineCount(true) {
			t.Errorf("lines = %d of %d", text.LineCount(false), text.LineCount(true))
		}
		if small := newResponseText(`{"a":1}`, languageJSON, defaultDisplayLimit); small.Truncated() {
			t.Error("a small body is truncated")
		}
	})

	t.Run("RSP-026/a fold region reaching beyond the displayed beginning ends with it", func(t *testing.T) {
		element := `{"id":1,"name":"element"},`
		body := "[" + strings.Repeat(element, defaultDisplayLimit/len(element)+10) + `{"id":2}]`
		text := newResponseText(body, languageJSON, defaultDisplayLimit)
		lastShown := int64(text.LineCount(false) - 1)
		if last, level, ok := text.FoldAt(0, false); !ok || last != lastShown || level != 0 {
			t.Errorf("FoldAt(0) without view all = %d, %d, %v, want %d", last, level, ok, lastShown)
		}
		if last, _, _ := text.FoldAt(0, true); last != int64(text.LineCount(true)-1) {
			t.Errorf("FoldAt(0) with view all = %d", last)
		}
	})

	t.Run("RSP-015/portions end at character boundaries", func(t *testing.T) {
		text := newResponseText("ä€😀x", languageText, defaultDisplayLimit)
		var read string
		for offset := int64(0); offset < text.Size(true); {
			portion := text.Read(offset, 2)
			if len(portion) == 0 {
				t.Fatalf("no progress at %d", offset)
			}
			if !strings.HasPrefix(text.text[offset:], string(portion)) || !utf8Complete(portion) {
				t.Fatalf("portion %q at %d splits a character", portion, offset)
			}
			read += string(portion)
			offset += int64(len(portion))
		}
		if read != text.text {
			t.Errorf("read %q, want %q", read, text.text)
		}
	})

	t.Run("RSP-027/the JSONPath of the innermost value at the cursor follows Appendix D.2", func(t *testing.T) {
		text := newResponseText(`{"items":[{"id":7,"tags":["a","b"]}],"a b":{"x":null}}`, languageJSON, defaultDisplayLimit)
		cases := []struct {
			line, column int
			want         string
		}{
			{0, 0, "$"},
			{1, 5, "$.items"},
			{1, 12, "$.items"},
			{2, 4, "$.items[0]"},
			{3, 13, "$.items[0].id"},
			{3, 7, "$.items[0].id"},
			{5, 8, "$.items[0].tags[0]"},
			{6, 8, "$.items[0].tags[1]"},
			{10, 6, "$['a b']"},
			{11, 11, "$['a b'].x"},
		}
		for _, testCase := range cases {
			if got, ok := text.pathAt(testCase.line, testCase.column); !ok || got != testCase.want {
				t.Errorf("pathAt(%d, %d) = %q, want %q\n%s", testCase.line, testCase.column, got, testCase.want, text.text)
			}
		}
		if _, ok := newResponseText("<a/>", languageXML, defaultDisplayLimit).pathAt(0, 0); ok {
			t.Error("an XML body has paths")
		}
	})

	t.Run("RSP-027/columns count UTF-16 code units", func(t *testing.T) {
		text := newResponseText(`{"😀":"x","b":1}`, languageJSON, defaultDisplayLimit)
		if got, _ := text.pathAt(2, 3); got != "$.b" {
			t.Errorf("pathAt = %q\n%s", got, text.text)
		}
		if got, _ := text.pathAt(1, 10); got != "$['😀']" {
			t.Errorf("pathAt after a surrogate pair = %q", got)
		}
	})
}

func TestResponsePathPresenter(t *testing.T) {
	t.Run("RSP-027/the JSONPath at the cursor of the shown response is computed and shown", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			io.WriteString(writer, `{"items":[{"id":7}]}`)
		}))
		defer server.Close()
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if !screen.responses[0].Paths || screen.responses[0].Truncated {
			t.Fatalf("response = %+v", screen.responses[0])
		}
		presenter.Command(`{"command":"response_path","line":3,"column":13}`)
		pump(t, screen, func() bool { return len(screen.paths) > 0 })
		if screen.paths[0] != "$.items[0].id" {
			t.Errorf("path = %q", screen.paths[0])
		}
	})
}

func utf8Complete(data []byte) bool {
	return strings.ToValidUTF8(string(data), "�") == string(data)
}

func TestResponseTextEdges(t *testing.T) {
	t.Run("RSP-024/reading outside the text returns nothing", func(t *testing.T) {
		text := newResponseText("abc", languageText, defaultDisplayLimit)
		for _, read := range [][2]int64{{-1, 2}, {3, 2}, {0, 0}} {
			if got := text.Read(read[0], read[1]); got != nil {
				t.Errorf("Read(%d, %d) = %q", read[0], read[1], got)
			}
		}
	})

	t.Run("RSP-023/a first line longer than the limit is cut at a character boundary", func(t *testing.T) {
		text := newResponseText("aaaaaäbbbb", languageText, 6)
		if !text.Truncated() || text.Size(false) != 5 {
			t.Errorf("size = %d", text.Size(false))
		}
	})

	t.Run("RSP-027/a closing bracket belongs to its container", func(t *testing.T) {
		// The pretty-printed text has the lines {, "a": {, "b": 1, } and }.
		text := newResponseText(`{"a":{"b":1}}`, languageJSON, defaultDisplayLimit)
		if path, ok := text.pathAt(3, 2); !ok || path != "$.a" {
			t.Errorf("pathAt(3, 2) = %q, %v", path, ok)
		}
		if path, ok := text.pathAt(4, 5); !ok || path != "$" {
			t.Errorf("pathAt(4, 5) = %q, %v", path, ok)
		}
	})
}

func TestJSONScanning(t *testing.T) {
	t.Run("RSP-027/an unterminated string ends with the text", func(t *testing.T) {
		if end := scalarEnd(`"abc`, 0); end != 4 {
			t.Errorf("scalarEnd() = %d", end)
		}
	})

	t.Run("RSP-018/empty lines neither open nor close fold regions", func(t *testing.T) {
		text := "{\n\n  \"a\": 1\n}"
		if got := jsonFolds(text, lineStarts(text)); !reflect.DeepEqual(got, []foldRegion{{first: 0, last: 3, level: 0}}) {
			t.Errorf("folds = %+v", got)
		}
	})
}
