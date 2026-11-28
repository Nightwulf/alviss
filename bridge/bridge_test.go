package bridge

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	goroutineCount    = 50
	tasksPerGoroutine = 200
	// largeBodySize is the body size the user interface must open without
	// freezing, freezeLimit the longest acceptable delay of the UI thread.
	largeBodySize = 50 << 20
	freezeLimit   = 250 * time.Millisecond
	// observationPeriod is how long the UI thread is observed while the
	// large body loads.
	observationPeriod = 5 * time.Second
	// displayLimit is the size of the displayed beginning of a long body.
	displayLimit = 10 << 20

	configuredStyle = "windows"
)

// textSource is a response source with a fixed text and fold regions, as
// the presenter prepares them.
type textSource struct {
	text string
	// limit is the length of the beginning displayed without view all.
	limit int
	// folds hold the first line, the last line and the level of every fold
	// region.
	folds [][3]int64
}

// matchResult is a search result with fixed matches, each given as line,
// column, end line and end column on one line.
type matchResult struct {
	matches [][4]int64
	folds   []int64
}

func init() {
	runtime.LockOSThread()
}

func TestMain(suite *testing.M) {
	os.Setenv("QT_QPA_PLATFORM", "offscreen")
	// A style other than the default shows that the configured style stays in
	// use.
	os.Setenv("QT_STYLE_OVERRIDE", configuredStyle)
	startApplication()
	go func() {
		result := suite.Run()
		Dispatch(func() { quit(result) })
	}()
	os.Exit(exec())
}

func TestDispatch(test *testing.T) {
	test.Run("tasks from many goroutines run on the UI thread", func(test *testing.T) {
		var done sync.WaitGroup
		executed := 0
		offUIThread := 0
		done.Add(goroutineCount * tasksPerGoroutine)
		for range goroutineCount {
			go func() {
				for range tasksPerGoroutine {
					Dispatch(func() {
						if !onUIThread() {
							offUIThread++
						}
						executed++
						done.Done()
					})
				}
			}()
		}
		done.Wait()
		if executed != goroutineCount*tasksPerGoroutine {
			test.Errorf("executed %d tasks, want %d", executed, goroutineCount*tasksPerGoroutine)
		}
		if offUIThread != 0 {
			test.Errorf("%d tasks ran outside the UI thread", offUIThread)
		}
	})

	test.Run("tasks from one goroutine run in dispatch order", func(test *testing.T) {
		var done sync.WaitGroup
		var order []int
		done.Add(tasksPerGoroutine)
		go func() {
			for idx := range tasksPerGoroutine {
				Dispatch(func() {
					order = append(order, idx)
					done.Done()
				})
			}
		}()
		done.Wait()
		for idx, value := range order {
			if value != idx {
				test.Fatalf("task %d ran at position %d", value, idx)
			}
		}
		if len(order) != tasksPerGoroutine {
			test.Errorf("executed %d tasks, want %d", len(order), tasksPerGoroutine)
		}
	})
}

func TestMainWindowLayout(test *testing.T) {
	sizes := [][2]int{{1024, 768}, {1280, 1024}, {1600, 900}, {1920, 1080}, {2560, 1440}, {3840, 2160}}
	for _, size := range sizes {
		test.Run(fmt.Sprintf("columns start at 2:3:3 in a %dx%d window", size[0], size[1]), func(test *testing.T) {
			var columns [3]int
			runOnUIThread(func() { columns = measureMainWindow(size[0], size[1]) })
			total := columns[0] + columns[1] + columns[2]
			test.Logf("columns %v of %d", columns, total)
			for idx, share := range []float64{0.25, 0.375, 0.375} {
				want := share * float64(total)
				if math.Abs(float64(columns[idx])-want) > 2 {
					test.Errorf("column %d is %d pixels wide, want %.1f (%.1f %% of %d)", idx, columns[idx], want, share*100, total)
				}
			}
		})
	}

	test.Run("minimum widths take precedence over the ratio in a small window", func(test *testing.T) {
		var columns [3]int
		runOnUIThread(func() { columns = measureMainWindow(800, 600) })
		test.Logf("columns %v", columns)
		if columns[1] <= int(0.375*float64(columns[0]+columns[1]+columns[2])) {
			test.Errorf("request column %d is not wider than its share, so its minimum width was not applied", columns[1])
		}
		for idx, width := range columns {
			if width <= 0 {
				test.Errorf("column %d collapsed to %d pixels", idx, width)
			}
		}
	})
}

func TestDarkAppearance(test *testing.T) {
	var colors []uint32
	var style string
	runOnUIThread(func() { colors, style = appearance() })
	window, windowText, base, text := colors[0], colors[1], colors[2], colors[3]
	button, buttonText, highlight, highlightedText := colors[4], colors[5], colors[6], colors[7]
	toolTipBase, toolTipText, disabledText, placeholder := colors[8], colors[9], colors[10], colors[11]

	test.Run("PLAT-008/the backgrounds are dark", func(test *testing.T) {
		for name, color := range map[string]uint32{"window": window, "base": base, "button": button, "tool tip": toolTipBase} {
			if luminance(color) > 0.05 {
				test.Errorf("%s background #%06x is not dark", name, color)
			}
		}
	})

	test.Run("PLAT-008/text has readable contrast", func(test *testing.T) {
		pairs := []struct {
			name             string
			foreground, back uint32
			minimum          float64
		}{
			{"window text", windowText, window, 7},
			{"text", text, base, 7},
			{"button text", buttonText, button, 7},
			{"highlighted text", highlightedText, highlight, 4.5},
			{"tool tip text", toolTipText, toolTipBase, 7},
			{"disabled text", disabledText, base, 3},
			{"placeholder text", placeholder, base, 4.5},
		}
		for _, pair := range pairs {
			if ratio := contrast(pair.foreground, pair.back); ratio < pair.minimum {
				test.Errorf("%s #%06x on #%06x has contrast %.1f, want at least %.1f", pair.name, pair.foreground, pair.back, ratio, pair.minimum)
			}
		}
	})

	test.Run("PLAT-008/syntax highlighting colors are readable on the dark background", func(test *testing.T) {
		for idx, name := range []string{"key", "string", "number", "literal", "comment"} {
			if ratio := contrast(colors[12+idx], base); ratio < 4.5 {
				test.Errorf("%s color #%06x has contrast %.1f on #%06x, want at least 4.5", name, colors[12+idx], ratio, base)
			}
		}
	})

	test.Run("PLAT-008/the configured widget style stays in use", func(test *testing.T) {
		if !strings.EqualFold(style, configuredStyle) {
			test.Errorf("style = %q, want the configured %q", style, configuredStyle)
		}
	})
}

func TestDecodeText(test *testing.T) {
	cases := []struct {
		name    string
		charset string
		data    string
		want    string
	}{
		{"RSP-008/ISO-8859-1 is decoded", "iso-8859-1", "Gr\xf6\xdfe", "Größe"},
		{"RSP-008/windows-1252 is decoded", "windows-1252", "\x80 5", "€ 5"},
		{"RSP-008/UTF-16 with byte order mark is decoded", "utf-16", "\xff\xfeA\x00\xe4\x00", "Aä"},
		{"RSP-008/UTF-16LE is decoded", "UTF-16LE", "A\x00\xe4\x00", "Aä"},
		{"RSP-008/an empty body is decoded", "iso-8859-1", "", ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			got, ok := DecodeText(testCase.charset, []byte(testCase.data))
			if !ok || got != testCase.want {
				test.Errorf("DecodeText(%q, %q) = %q, %v, want %q, true", testCase.charset, testCase.data, got, ok, testCase.want)
			}
		})
	}

	test.Run("RSP-008/an unknown charset is reported", func(test *testing.T) {
		if _, ok := DecodeText("x-unknown-charset", []byte("data")); ok {
			test.Error("DecodeText() reported success for an unknown charset")
		}
	})
}

func TestShowLargeResponse(test *testing.T) {
	if testing.Short() {
		test.Skip("skipped in short mode")
	}
	element := "  {\n    \"id\": 123456,\n    \"name\": \"element name\",\n    \"tags\": [\n      \"alpha\",\n      \"beta\"\n    ],\n    \"price\": 12.5\n  },\n"
	text := "[\n" + strings.Repeat(element, largeBodySize/len(element)) + "]"
	limit := strings.LastIndexByte(text[:displayLimit], '\n') + 1
	view := `{"state":"ok","status":200,"reason":"OK","language":"json","truncated":true,"paths":true}`
	runOnUIThread(showMainWindow)

	observe := func(test *testing.T, name string, action func()) {
		test.Helper()
		var actionDuration time.Duration
		runOnUIThread(func() {
			started := time.Now()
			action()
			actionDuration = time.Since(started)
		})
		// Only the responsiveness of the UI thread while loading matters,
		// not how long loading takes, so the UI thread is observed for a
		// fixed period.
		started := time.Now()
		maxDelay := time.Duration(0)
		loading := true
		for loading && time.Since(started) < observationPeriod {
			sent := time.Now()
			runOnUIThread(func() { loading = responseLoading() })
			maxDelay = max(maxDelay, time.Since(sent))
			time.Sleep(5 * time.Millisecond)
		}
		test.Logf("%s: %d MiB text, action took %v, observed for %v, still loading %v, longest UI thread delay %v",
			name, len(text)>>20, actionDuration, time.Since(started), loading, maxDelay)
		if actionDuration > freezeLimit {
			test.Errorf("%s blocked the UI thread for %v, want at most %v", name, actionDuration, freezeLimit)
		}
		if maxDelay > freezeLimit {
			test.Errorf("the UI thread was blocked for %v while loading after %s, want at most %v", maxDelay, name, freezeLimit)
		}
	}
	observe(test, "showing the response", func() { ShowResponse(view, &textSource{text: text, limit: limit}) })
	observe(test, "enabling view all", func() { setViewAll(true) })
	observe(test, "showing another response", func() { ShowResponse(view, &textSource{text: text, limit: limit}) })
	// An empty response stops loading the large one.
	runOnUIThread(func() { ShowResponse(view, nil) })
}

func TestFolding(test *testing.T) {
	// The fold regions of this text have the levels 0 to 3.
	text := strings.Join([]string{
		`{`,
		`  "a": [`,
		`    {`,
		`      "b": 1`,
		`    },`,
		`    {`,
		`      "c": [`,
		`        2`,
		`      ]`,
		`    }`,
		`  ],`,
		`  "d": {`,
		`    "e": 3`,
		`  }`,
		`}`,
	}, "\n")
	folds := [][3]int64{{0, 14, 0}, {1, 10, 1}, {2, 4, 2}, {5, 9, 2}, {6, 8, 3}, {11, 13, 1}}
	show := func(test *testing.T) {
		test.Helper()
		runOnUIThread(func() {
			showMainWindow()
			ShowResponse(`{"state":"ok","language":"json"}`, &textSource{text: text, limit: len(text), folds: folds})
		})
		for loading := true; loading; {
			runOnUIThread(func() { loading = responseLoading() })
		}
	}
	visible := func() string {
		var lines strings.Builder
		runOnUIThread(func() {
			for line := range 15 {
				if lineVisible(line) {
					lines.WriteByte('+')
				} else {
					lines.WriteByte('-')
				}
			}
		})
		return lines.String()
	}
	click := func(test *testing.T, line int, right bool) {
		test.Helper()
		var found bool
		runOnUIThread(func() { found = clickFold(line, right) })
		if !found {
			test.Fatalf("no fold region starts at line %d", line)
		}
	}

	test.Run("RSP-022/a new response is shown with all fold regions expanded", func(test *testing.T) {
		show(test)
		if got := visible(); got != "+++++++++++++++" {
			test.Errorf("visible lines = %s", got)
		}
	})

	test.Run("RSP-019/a left click toggles one fold region", func(test *testing.T) {
		show(test)
		click(test, 11, false)
		if got := visible(); got != "++++++++++++--+" {
			test.Errorf("after collapsing: %s", got)
		}
		click(test, 11, false)
		if got := visible(); got != "+++++++++++++++" {
			test.Errorf("after expanding: %s", got)
		}
	})

	test.Run("RSP-019/nested collapsed fold regions stay collapsed when their parent expands", func(test *testing.T) {
		show(test)
		click(test, 6, false)
		click(test, 5, false)
		if got := visible(); got != "++++++----+++++" {
			test.Errorf("after collapsing both: %s", got)
		}
		click(test, 5, false)
		if got := visible(); got != "+++++++--++++++" {
			test.Errorf("after expanding the parent: %s", got)
		}
	})

	test.Run("RSP-020/a right click on a level-2 marker collapses every level-2 fold region", func(test *testing.T) {
		show(test)
		click(test, 2, true)
		if got := visible(); got != "+++--+----+++++" {
			test.Errorf("visible lines = %s, want levels 0 and 1 expanded", got)
		}
	})

	test.Run("RSP-021/a right click on a collapsed marker expands every fold region of its level", func(test *testing.T) {
		show(test)
		click(test, 2, true)
		click(test, 5, true)
		if got := visible(); got != "+++++++++++++++" {
			test.Errorf("visible lines = %s", got)
		}
	})

	test.Run("RSP-020/a right click on the outermost marker collapses the body to one line", func(test *testing.T) {
		show(test)
		click(test, 0, true)
		if got := visible(); got != "+--------------" {
			test.Errorf("visible lines = %s", got)
		}
	})

	test.Run("RSP-018/lines without fold region have no marker", func(test *testing.T) {
		show(test)
		var found bool
		runOnUIThread(func() { found = clickFold(3, false) })
		if found {
			test.Error("line 3 has a fold region")
		}
	})
}

// Size implements ResponseSource.
func (source *textSource) Size(all bool) int64 {
	if all {
		return int64(len(source.text))
	}
	return int64(source.limit)
}

// LineCount implements ResponseSource.
func (source *textSource) LineCount(all bool) int64 {
	return int64(strings.Count(source.text[:source.Size(all)], "\n") + 1)
}

// Read implements ResponseSource. The test texts are ASCII.
func (source *textSource) Read(offset, count int64) []byte {
	end := min(offset+count, int64(len(source.text)))
	if offset >= end {
		return nil
	}
	return []byte(source.text[offset:end])
}

// FoldAt implements ResponseSource.
func (source *textSource) FoldAt(line int64, all bool) (int64, int, bool) {
	for _, region := range source.folds {
		if region[0] == line {
			return region[1], int(region[2]), true
		}
	}
	return 0, 0, false
}

// FoldsOfLevel implements ResponseSource.
func (source *textSource) FoldsOfLevel(level int, all bool) []int64 {
	var lines []int64
	for _, region := range source.folds {
		if region[2] == int64(level) {
			lines = append(lines, region[0], region[1])
		}
	}
	return lines
}

// luminance returns the relative luminance of an sRGB color as defined by
// WCAG 2.
func luminance(color uint32) float64 {
	channel := func(value uint32) float64 {
		linear := float64(value) / 255
		if linear <= 0.03928 {
			return linear / 12.92
		}
		return math.Pow((linear+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(color>>16&0xFF) + 0.7152*channel(color>>8&0xFF) + 0.0722*channel(color&0xFF)
}

// contrast returns the WCAG 2 contrast ratio of two colors.
func contrast(first, second uint32) float64 {
	lighter, darker := luminance(first), luminance(second)
	if darker > lighter {
		lighter, darker = darker, lighter
	}
	return (lighter + 0.05) / (darker + 0.05)
}

func runOnUIThread(task func()) {
	done := make(chan struct{})
	Dispatch(func() {
		task()
		close(done)
	})
	<-done
}

func TestSearch(test *testing.T) {
	text := strings.Join([]string{
		`{`,
		`  "a": [`,
		`    {`,
		`      "b": 1`,
		`    },`,
		`    {`,
		`      "c": [`,
		`        2`,
		`      ]`,
		`    }`,
		`  ],`,
		`  "d": {`,
		`    "e": 3`,
		`  }`,
		`}`,
	}, "\n")
	folds := [][3]int64{{0, 14, 0}, {1, 10, 1}, {2, 4, 2}, {5, 9, 2}, {6, 8, 3}, {11, 13, 1}}
	var commands []string
	runOnUIThread(func() {
		handlers.Command = func(command string) { commands = append(commands, command) }
	})
	test.Cleanup(func() { runOnUIThread(func() { handlers.Command = nil }) })
	show := func(test *testing.T) {
		test.Helper()
		runOnUIThread(func() {
			showMainWindow()
			searchFor("text", "", false)
			ShowResponse(`{"state":"ok","language":"json"}`, &textSource{text: text, limit: len(text), folds: folds})
		})
		for loading := true; loading; {
			runOnUIThread(func() { loading = responseLoading() })
		}
		runOnUIThread(func() {
			clickFold(1, false)
			clickFold(5, false)
		})
	}
	// search searches and returns the serial of the search command sent.
	search := func(test *testing.T, mode, expression string) int {
		test.Helper()
		commands = nil
		runOnUIThread(func() { searchFor(mode, expression, false) })
		if len(commands) != 1 {
			test.Fatalf("commands = %v", commands)
		}
		var command struct {
			Command string
			State   struct {
				Mode       string
				Expression string
				Serial     int
			}
		}
		json.Unmarshal([]byte(commands[0]), &command)
		if command.Command != "search" || command.State.Mode != mode || command.State.Expression != expression {
			test.Fatalf("command = %s", commands[0])
		}
		return command.State.Serial
	}
	state := func() (int, string) {
		var count int
		var status string
		runOnUIThread(func() { count, status = searchState() })
		return count, status
	}

	test.Run("SRCH-009/matches are highlighted and the fold regions containing them expanded", func(test *testing.T) {
		show(test)
		serial := search(test, "text", `"c"`)
		if count, status := state(); count != -1 || status != "Searching…" {
			test.Errorf("while searching: %d, %q", count, status)
		}
		var visible bool
		runOnUIThread(func() {
			ShowSearch(fmt.Sprintf(`{"serial":%d,"count":1,"folds":[0,1,5]}`, serial), &matchResult{matches: [][4]int64{{6, 6, 6, 9}}})
			renderResponse()
			visible = lineVisible(6)
		})
		if !visible {
			test.Error("line 6 stays hidden")
		}
		if count, status := state(); count != 1 || status != "1 match" {
			test.Errorf("after searching: %d, %q", count, status)
		}
	})

	test.Run("SRCH-008/navigation selects the matches in turn and expands their fold regions", func(test *testing.T) {
		show(test)
		serial := search(test, "text", "2")
		result := &matchResult{matches: [][4]int64{{3, 11, 3, 12}, {7, 8, 7, 9}}, folds: []int64{1, 5}}
		var lines []int
		var visible bool
		runOnUIThread(func() {
			ShowSearch(fmt.Sprintf(`{"serial":%d,"count":2}`, serial), result)
			lines = append(lines, searchNext(false), searchNext(false), searchNext(false), searchNext(true))
			renderResponse()
			visible = lineVisible(7)
		})
		if fmt.Sprint(lines) != "[3 7 3 7]" || !visible {
			test.Errorf("lines = %v, line 7 visible = %v", lines, visible)
		}
		if _, status := state(); status != "2 of 2" {
			test.Errorf("status = %q", status)
		}
	})

	test.Run("SRCH-011/the total number of JSONPath results is shown", func(test *testing.T) {
		show(test)
		serial := search(test, "jsonpath", "$..b")
		runOnUIThread(func() {
			ShowSearch(fmt.Sprintf(`{"serial":%d,"count":1,"total":5}`, serial), &matchResult{matches: [][4]int64{{3, 11, 3, 12}}})
		})
		if _, status := state(); status != "1 match (5 in the complete body)" {
			test.Errorf("status = %q", status)
		}
	})

	test.Run("SRCH-004/an invalid expression is reported with its position", func(test *testing.T) {
		show(test)
		serial := search(test, "regexp", "a(b")
		runOnUIThread(func() {
			ShowSearch(fmt.Sprintf(`{"serial":%d,"error":"missing closing )","error_offset":3}`, serial), nil)
		})
		if count, status := state(); count != 0 || status != "Invalid at position 4: missing closing )" {
			test.Errorf("%d, %q", count, status)
		}
	})

	test.Run("SRCH-001/results of an earlier search are ignored", func(test *testing.T) {
		show(test)
		serial := search(test, "text", "x")
		runOnUIThread(func() {
			ShowSearch(fmt.Sprintf(`{"serial":%d,"count":4}`, serial-1), &matchResult{})
		})
		if count, _ := state(); count != -1 {
			test.Errorf("count = %d", count)
		}
	})

	test.Run("SRCH-001/a new response is searched again", func(test *testing.T) {
		show(test)
		search(test, "text", "x")
		commands = nil
		runOnUIThread(func() {
			ShowResponse(`{"state":"ok","language":"text"}`, &textSource{text: "x", limit: 1})
		})
		if len(commands) != 1 || !strings.Contains(commands[0], `"search"`) {
			test.Errorf("commands = %v", commands)
		}
	})
}

// Segments implements SearchResult.
func (result *matchResult) Segments(firstLine, lastLine int64) []int64 {
	var values []int64
	for idx, match := range result.matches {
		if match[0] >= firstLine && match[0] <= lastLine {
			values = append(values, match[0], match[1], match[3], int64(idx))
		}
	}
	return values
}

// Match implements SearchResult.
func (result *matchResult) Match(index int64) (int64, int64, int64, int64, bool) {
	if index < 0 || index >= int64(len(result.matches)) {
		return 0, 0, 0, 0, false
	}
	match := result.matches[index]
	return match[0], match[1], match[2], match[3], true
}

// FoldsContaining implements SearchResult.
func (result *matchResult) FoldsContaining(index int64, all bool) []int64 {
	return result.folds
}
