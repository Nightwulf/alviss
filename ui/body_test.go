package ui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponseText(test *testing.T) {
	test.Run("RSP-016/JSON is pretty-printed and divided into fold regions with levels", func(test *testing.T) {
		text := newResponseText(`{"a":[{"b":1},{"c":[2]}],"d":{"e":3},"f":[]}`, languageJSON, defaultDisplayLimit)
		want := []foldRegion{{0, 15, 0}, {1, 10, 1}, {2, 4, 2}, {5, 9, 2}, {6, 8, 3}, {11, 13, 1}}
		if len(text.folds) != len(want) {
			test.Fatalf("folds = %v, want %v\n%s", text.folds, want, text.text)
		}
		for idx, region := range want {
			if text.folds[idx] != region {
				test.Errorf("fold %d = %v, want %v", idx, text.folds[idx], region)
			}
		}
	})

	test.Run("RSP-016/XML is pretty-printed and divided into fold regions with levels", func(test *testing.T) {
		text := newResponseText(`<a><b><c/></b><d>text</d><e><f><g/></f></e></a>`, languageXML, defaultDisplayLimit)
		want := []foldRegion{{0, 10, 0}, {1, 3, 1}, {5, 9, 1}, {6, 8, 2}}
		if len(text.folds) != len(want) {
			test.Fatalf("folds = %v, want %v\n%s", text.folds, want, text.text)
		}
		for idx, region := range want {
			if text.folds[idx] != region {
				test.Errorf("fold %d = %v, want %v", idx, text.folds[idx], region)
			}
		}
	})

	test.Run("RSP-017/invalid JSON and other bodies are shown unchanged without fold regions", func(test *testing.T) {
		for body, language := range map[string]string{`{"a": [1,`: languageJSON, "<a><b": languageXML, "line one\n{\n}": languageText} {
			text := newResponseText(body, language, defaultDisplayLimit)
			if text.text != body || len(text.folds) != 0 || text.json {
				test.Errorf("%q: text = %q, folds = %v", body, text.text, text.folds)
			}
		}
	})

	test.Run("RSP-018/a fold region is found by its first line only", func(test *testing.T) {
		text := newResponseText(`{"a":{"b":1}}`, languageJSON, defaultDisplayLimit)
		if last, level, ok := text.FoldAt(1, false); !ok || last != 3 || level != 1 {
			test.Errorf("FoldAt(1) = %d, %d, %v", last, level, ok)
		}
		if _, _, ok := text.FoldAt(2, false); ok {
			test.Error("a fold region starts at line 2")
		}
		if lines := text.FoldsOfLevel(1, false); len(lines) != 2 || lines[0] != 1 || lines[1] != 3 {
			test.Errorf("FoldsOfLevel(1) = %v", lines)
		}
	})

	test.Run("RSP-023/RSP-024/only the beginning is displayed unless view all is enabled", func(test *testing.T) {
		element := `{"id":1,"name":"element"},`
		body := "[" + strings.Repeat(element, defaultDisplayLimit/len(element)+10) + `{"id":2}]`
		text := newResponseText(body, languageJSON, defaultDisplayLimit)
		if !text.Truncated() || text.Size(false) > defaultDisplayLimit || text.Size(true) != int64(len(text.text)) {
			test.Fatalf("size = %d of %d, truncated %v", text.Size(false), len(text.text), text.Truncated())
		}
		if text.text[text.Size(false)-1] != '\n' {
			test.Error("the displayed beginning does not end at a line break")
		}
		if text.LineCount(false) >= text.LineCount(true) {
			test.Errorf("lines = %d of %d", text.LineCount(false), text.LineCount(true))
		}
		if small := newResponseText(`{"a":1}`, languageJSON, defaultDisplayLimit); small.Truncated() {
			test.Error("a small body is truncated")
		}
	})

	test.Run("RSP-026/a fold region reaching beyond the displayed beginning ends with it", func(test *testing.T) {
		element := `{"id":1,"name":"element"},`
		body := "[" + strings.Repeat(element, defaultDisplayLimit/len(element)+10) + `{"id":2}]`
		text := newResponseText(body, languageJSON, defaultDisplayLimit)
		lastShown := int64(text.LineCount(false) - 1)
		if last, level, ok := text.FoldAt(0, false); !ok || last != lastShown || level != 0 {
			test.Errorf("FoldAt(0) without view all = %d, %d, %v, want %d", last, level, ok, lastShown)
		}
		if last, _, _ := text.FoldAt(0, true); last != int64(text.LineCount(true)-1) {
			test.Errorf("FoldAt(0) with view all = %d", last)
		}
	})

	test.Run("RSP-015/portions end at character boundaries", func(test *testing.T) {
		text := newResponseText("ä€😀x", languageText, defaultDisplayLimit)
		var read string
		for offset := int64(0); offset < text.Size(true); {
			portion := text.Read(offset, 2)
			if len(portion) == 0 {
				test.Fatalf("no progress at %d", offset)
			}
			if !strings.HasPrefix(text.text[offset:], string(portion)) || !utf8Complete(portion) {
				test.Fatalf("portion %q at %d splits a character", portion, offset)
			}
			read += string(portion)
			offset += int64(len(portion))
		}
		if read != text.text {
			test.Errorf("read %q, want %q", read, text.text)
		}
	})

	test.Run("RSP-027/the JSONPath of the innermost value at the cursor follows Appendix D.2", func(test *testing.T) {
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
				test.Errorf("pathAt(%d, %d) = %q, want %q\n%s", testCase.line, testCase.column, got, testCase.want, text.text)
			}
		}
		if _, ok := newResponseText("<a/>", languageXML, defaultDisplayLimit).pathAt(0, 0); ok {
			test.Error("an XML body has paths")
		}
	})

	test.Run("RSP-027/columns count UTF-16 code units", func(test *testing.T) {
		text := newResponseText(`{"😀":"x","b":1}`, languageJSON, defaultDisplayLimit)
		if got, _ := text.pathAt(2, 3); got != "$.b" {
			test.Errorf("pathAt = %q\n%s", got, text.text)
		}
		if got, _ := text.pathAt(1, 10); got != "$['😀']" {
			test.Errorf("pathAt after a surrogate pair = %q", got)
		}
	})
}

func TestResponsePathPresenter(test *testing.T) {
	test.Run("RSP-027/the JSONPath at the cursor of the shown response is computed and shown", func(test *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			io.WriteString(writer, `{"items":[{"id":7}]}`)
		}))
		defer server.Close()
		presenter, screen, _ := newOpenPresenter(test)
		addRequest(test, presenter, "list")
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		pump(test, screen, func() bool { return len(screen.responses) > 0 })
		if !screen.responses[0].Paths || screen.responses[0].Truncated {
			test.Fatalf("response = %+v", screen.responses[0])
		}
		presenter.Command(`{"command":"response_path","line":3,"column":13}`)
		pump(test, screen, func() bool { return len(screen.paths) > 0 })
		if screen.paths[0] != "$.items[0].id" {
			test.Errorf("path = %q", screen.paths[0])
		}
	})
}

func utf8Complete(data []byte) bool {
	return strings.ToValidUTF8(string(data), "�") == string(data)
}
