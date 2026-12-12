package bridge

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"reflect"
	"regexp"
	"runtime"
	"runtime/cgo"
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

// runStarted is when TestMain started the application.
var runStarted time.Time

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

func TestMain(m *testing.M) {
	os.Setenv("QT_QPA_PLATFORM", "offscreen")
	// A style other than the default shows that the configured style stays in
	// use.
	os.Setenv("QT_STYLE_OVERRIDE", configuredStyle)
	// The tests run once the application started through Run, so that Run
	// itself is tested.
	started := func() {
		go func() {
			result := m.Run()
			Dispatch(func() { quit(result) })
		}()
	}
	image, err := os.ReadFile("../media/alviss.png")
	if err != nil {
		panic(err)
	}
	runStarted = time.Now()
	os.Exit(Run(Handlers{Started: started}, WindowState{Geometry: []byte("invalid"), SplitterState: []byte("invalid"), Appearance: "dark", HighlightLimit: 2 << 20, ResponseCacheLimit: 32 << 20,
		Splash: image, ShowSplash: true, AboutImage: image, Version: "v9.9.9"}, image))
}

func TestSplash(t *testing.T) {
	t.Run("PLAT-011/the splash screen stays at least 1.5 seconds and closes once the main window is ready", func(t *testing.T) {
		var visible bool
		for visible = true; visible && time.Since(runStarted) < 10*time.Second; {
			runOnUIThread(func() { visible = splashVisible() })
			if visible {
				time.Sleep(20 * time.Millisecond)
			}
		}
		if elapsed := time.Since(runStarted); visible || elapsed < 1500*time.Millisecond {
			t.Errorf("visible = %v after %v", visible, elapsed)
		}
	})

	t.Run("PLAT-012/a click closes the splash screen", func(t *testing.T) {
		var before, after bool
		runOnUIThread(func() {
			showSplash(icon(t))
			before = splashVisible()
			clickSplash()
			after = splashVisible()
		})
		if !before || after {
			t.Errorf("visible before = %v, after = %v", before, after)
		}
	})

	t.Run("PLAT-011/the splash screen lies centered over the main window, smaller if the window is smaller", func(t *testing.T) {
		// 1 × 1 becomes the minimum size of the main window, which depends on
		// fonts and style.
		for _, size := range [][2]int{{1200, 900}, {1, 1}} {
			var window, area image.Rectangle
			runOnUIThread(func() {
				showSplash(icon(t))
				window, area = splashGeometry(size[0], size[1])
				clickSplash()
			})
			side := min(512, window.Dx(), window.Dy())
			left, top := (window.Dx()-side)/2, (window.Dy()-side)/2
			want := image.Rect(left, top, left+side, top+side)
			if area != want {
				t.Errorf("window %v: splash screen = %v, want %v", window, area, want)
			}
		}
	})
}

// The tests of the overlay shown while sending never wait for its timers:
// they let the delay pass and set the elapsed time themselves.
func TestSendingOverlay(t *testing.T) {
	t.Run("MET-013/the overlay appears after the delay over the response column and counts with one decimal", func(t *testing.T) {
		var before, after overlayState
		var texts []string
		runOnUIThread(func() {
			SetSending(true)
			before = sendingOverlay()
			expireSendingOverlay()
			after = sendingOverlay()
			for _, milliseconds := range []int64{0, 2049, 12400, 125960} {
				showSendingOverlayElapsed(milliseconds)
				texts = append(texts, sendingOverlay().Text)
			}
			SetSending(false)
		})
		if before.Visible || !before.Waiting || before.Counting {
			t.Errorf("before the delay = %+v", before)
		}
		if !after.Visible || after.Waiting || !after.Counting || !strings.HasPrefix(after.Text, "Sending… ") {
			t.Errorf("after the delay = %+v", after)
		}
		want := []string{"Sending… 0.0 s", "Sending… 2.0 s", "Sending… 12.4 s", "Sending… 126.0 s"}
		if !reflect.DeepEqual(texts, want) {
			t.Errorf("texts = %q", texts)
		}
	})

	t.Run("MET-013/Cancel in the overlay cancels like Cancel in the request row", func(t *testing.T) {
		cancelled := false
		runOnUIThread(func() {
			saved := handlers
			defer func() { handlers = saved }()
			handlers = Handlers{CancelRequested: func() { cancelled = true }}
			SetSending(true)
			expireSendingOverlay()
			cancelSendingOverlay()
			SetSending(false)
		})
		if !cancelled {
			t.Error("Cancel in the overlay did not cancel")
		}
	})

	t.Run("MET-014/the overlay disappears when sending ends, and never appears for a short send operation", func(t *testing.T) {
		var ended, short overlayState
		runOnUIThread(func() {
			SetSending(true)
			expireSendingOverlay()
			SetSending(false)
			ended = sendingOverlay()
			SetSending(true)
			SetSending(false)
			expireSendingOverlay()
			short = sendingOverlay()
		})
		if ended.Visible || ended.Counting || short.Visible || short.Waiting || short.Counting {
			t.Errorf("after sending = %+v, after a short send = %+v", ended, short)
		}
	})
}

func TestDispatch(t *testing.T) {
	t.Run("tasks from many goroutines run on the UI thread", func(t *testing.T) {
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
			t.Errorf("executed %d tasks, want %d", executed, goroutineCount*tasksPerGoroutine)
		}
		if offUIThread != 0 {
			t.Errorf("%d tasks ran outside the UI thread", offUIThread)
		}
	})

	t.Run("tasks from one goroutine run in dispatch order", func(t *testing.T) {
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
				t.Fatalf("task %d ran at position %d", value, idx)
			}
		}
		if len(order) != tasksPerGoroutine {
			t.Errorf("executed %d tasks, want %d", len(order), tasksPerGoroutine)
		}
	})
}

func TestMainWindowLayout(t *testing.T) {
	sizes := [][2]int{{1024, 768}, {1280, 1024}, {1600, 900}, {1920, 1080}, {2560, 1440}, {3840, 2160}}
	for _, size := range sizes {
		t.Run(fmt.Sprintf("columns start at 2:3:3 in a %dx%d window", size[0], size[1]), func(t *testing.T) {
			var columns [3]int
			runOnUIThread(func() { columns, _ = measureMainWindow(size[0], size[1]) })
			total := columns[0] + columns[1] + columns[2]
			t.Logf("columns %v of %d", columns, total)
			for idx, share := range []float64{0.25, 0.375, 0.375} {
				want := share * float64(total)
				if math.Abs(float64(columns[idx])-want) > 2 {
					t.Errorf("column %d is %d pixels wide, want %.1f (%.1f %% of %d)", idx, columns[idx], want, share*100, total)
				}
			}
		})
	}

	t.Run("minimum widths take precedence over the ratio in a small window", func(t *testing.T) {
		const width = 600
		var columns, minimums [3]int
		runOnUIThread(func() { columns, minimums = measureMainWindow(width, 600) })
		t.Logf("columns %v, minimum widths %v", columns, minimums)
		exceeded := false
		for idx, share := range []float64{0.25, 0.375, 0.375} {
			if minimums[idx] <= 0 || columns[idx] < minimums[idx] {
				t.Errorf("column %d is %d pixels wide, below its minimum width %d", idx, columns[idx], minimums[idx])
			}
			// The window is small enough only if some minimum width exceeds
			// the share of its column.
			exceeded = exceeded || float64(minimums[idx]) > share*width
		}
		if !exceeded {
			t.Errorf("no minimum width %v exceeds its share of %d pixels; the window is too large for this test", minimums, width)
		}
	})

	// The views that could reach into the bands: the API editor with its
	// title, an error message of two lines with a notice about the body, the
	// warning about disabled TLS verification and the run list of a chain.
	views := []struct {
		name string
		show func()
	}{
		{"an API", func() {
			ShowAPI(`{"id":"a","name":"API","variables":[],"secrets":[],"environments":[]}`)
			ShowResponse(`{"state":"none"}`, nil, 0)
		}},
		{"an error message of two lines and a notice", func() {
			ShowResponse(`{"state":"error","error":"`+strings.Repeat("connection refused ", 40)+`","notice":"The charset latin-9 is not supported."}`, nil, 0)
		}},
		{"disabled TLS verification", func() {
			SetEnvironments(`{"api":"a","environments":[{"id":"e","label":"live"}],"active":"e","insecure":true}`)
		}},
		{"the run list of a chain", func() {
			ShowChain(`{"id":"c","name":"Booking","headers":[],"inherited":[],"auth":{"type":"inherit"},"requests":[],"actions":[]}`)
			SetChainRun(`{"chain":"c","selected":0,"entries":[{"request":"r1","name":"region search","state":"done","status":200,"duration_us":120000}]}`)
		}},
	}
	runOnUIThread(func() { showMainWindow() })
	t.Cleanup(func() { runOnUIThread(func() { SetEnvironments(`{"api":"","environments":[]}`) }) })
	for _, view := range views {
		t.Run("PLAT-020/the bands of the columns are level with "+view.name, func(t *testing.T) {
			var bands [3]columnBand
			runOnUIThread(func() {
				view.show()
				bands = measureBands()
			})
			for idx, band := range bands {
				if band != bands[0] || band.Content < band.Bottom {
					t.Errorf("column %d: band %+v, left column %+v", idx, band, bands[0])
				}
			}
		})
	}
}

func TestDarkAppearance(t *testing.T) {
	var colors []uint32
	var style string
	runOnUIThread(func() { colors, style = appearance() })
	window, windowText, base, text := colors[0], colors[1], colors[2], colors[3]
	button, buttonText, highlight, highlightedText := colors[4], colors[5], colors[6], colors[7]
	toolTipBase, toolTipText, disabledText, placeholder := colors[8], colors[9], colors[10], colors[11]

	t.Run("PLAT-008/the backgrounds are dark", func(t *testing.T) {
		for name, color := range map[string]uint32{"window": window, "base": base, "button": button, "tool tip": toolTipBase} {
			if luminance(color) > 0.05 {
				t.Errorf("%s background #%06x is not dark", name, color)
			}
		}
	})

	t.Run("PLAT-008/text has readable contrast", func(t *testing.T) {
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
				t.Errorf("%s #%06x on #%06x has contrast %.1f, want at least %.1f", pair.name, pair.foreground, pair.back, ratio, pair.minimum)
			}
		}
	})

	t.Run("PLAT-008/syntax highlighting colors are readable on the dark background", func(t *testing.T) {
		for idx, name := range []string{"key", "string", "number", "literal", "comment"} {
			if ratio := contrast(colors[12+idx], base); ratio < 4.5 {
				t.Errorf("%s color #%06x has contrast %.1f on #%06x, want at least 4.5", name, colors[12+idx], ratio, base)
			}
		}
	})

	t.Run("PLAT-008/the configured widget style stays in use", func(t *testing.T) {
		if !strings.EqualFold(style, configuredStyle) {
			t.Errorf("style = %q, want the configured %q", style, configuredStyle)
		}
	})
}

func TestDecodeText(t *testing.T) {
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
		t.Run(testCase.name, func(t *testing.T) {
			got, ok := DecodeText(testCase.charset, []byte(testCase.data))
			if !ok || got != testCase.want {
				t.Errorf("DecodeText(%q, %q) = %q, %v, want %q, true", testCase.charset, testCase.data, got, ok, testCase.want)
			}
		})
	}

	t.Run("RSP-008/an unknown charset is reported", func(t *testing.T) {
		if _, ok := DecodeText("x-unknown-charset", []byte("data")); ok {
			t.Error("DecodeText() reported success for an unknown charset")
		}
	})
}

func TestShowLargeResponse(t *testing.T) {
	if testing.Short() {
		t.Skip("skipped in short mode")
	}
	element := "  {\n    \"id\": 123456,\n    \"name\": \"element name\",\n    \"tags\": [\n      \"alpha\",\n      \"beta\"\n    ],\n    \"price\": 12.5\n  },\n"
	text := "[\n" + strings.Repeat(element, largeBodySize/len(element)) + "]"
	limit := strings.LastIndexByte(text[:displayLimit], '\n') + 1
	view := `{"state":"ok","status":200,"reason":"OK","language":"json","truncated":true,"paths":true}`
	runOnUIThread(showMainWindow)

	observe := func(t *testing.T, name string, action func()) {
		t.Helper()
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
		t.Logf("%s: %d MiB text, action took %v, observed for %v, still loading %v, longest UI thread delay %v",
			name, len(text)>>20, actionDuration, time.Since(started), loading, maxDelay)
		if actionDuration > freezeLimit {
			t.Errorf("%s blocked the UI thread for %v, want at most %v", name, actionDuration, freezeLimit)
		}
		if maxDelay > freezeLimit {
			t.Errorf("the UI thread was blocked for %v while loading after %s, want at most %v", maxDelay, name, freezeLimit)
		}
	}
	observe(t, "showing the response", func() { ShowResponse(view, &textSource{text: text, limit: limit}, 0) })
	observe(t, "enabling view all", func() { setViewAll(true) })
	observe(t, "showing another response", func() { ShowResponse(view, &textSource{text: text, limit: limit}, 0) })
	// An empty response stops loading the large one.
	runOnUIThread(func() { ShowResponse(view, nil, 0) })
}

func TestFolding(t *testing.T) {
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
	show := func(t *testing.T) {
		t.Helper()
		runOnUIThread(func() {
			showMainWindow()
			ShowResponse(`{"state":"ok","language":"json"}`, &textSource{text: text, limit: len(text), folds: folds}, 0)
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
	click := func(t *testing.T, line int, right bool) {
		t.Helper()
		var found bool
		runOnUIThread(func() { found = clickFold(line, right) })
		if !found {
			t.Fatalf("no fold region starts at line %d", line)
		}
	}

	t.Run("RSP-031/a new response is shown with all fold regions expanded", func(t *testing.T) {
		show(t)
		if got := visible(); got != "+++++++++++++++" {
			t.Errorf("visible lines = %s", got)
		}
	})

	t.Run("RSP-019/a left click toggles one fold region", func(t *testing.T) {
		show(t)
		click(t, 11, false)
		if got := visible(); got != "++++++++++++--+" {
			t.Errorf("after collapsing: %s", got)
		}
		click(t, 11, false)
		if got := visible(); got != "+++++++++++++++" {
			t.Errorf("after expanding: %s", got)
		}
	})

	t.Run("RSP-019/nested collapsed fold regions stay collapsed when their parent expands", func(t *testing.T) {
		show(t)
		click(t, 6, false)
		click(t, 5, false)
		if got := visible(); got != "++++++----+++++" {
			t.Errorf("after collapsing both: %s", got)
		}
		click(t, 5, false)
		if got := visible(); got != "+++++++--++++++" {
			t.Errorf("after expanding the parent: %s", got)
		}
	})

	t.Run("RSP-020/a right click on a level-2 marker collapses every level-2 fold region", func(t *testing.T) {
		show(t)
		click(t, 2, true)
		if got := visible(); got != "+++--+----+++++" {
			t.Errorf("visible lines = %s, want levels 0 and 1 expanded", got)
		}
	})

	t.Run("RSP-021/a right click on a collapsed marker expands every fold region of its level", func(t *testing.T) {
		show(t)
		click(t, 2, true)
		click(t, 5, true)
		if got := visible(); got != "+++++++++++++++" {
			t.Errorf("visible lines = %s", got)
		}
	})

	t.Run("RSP-020/a right click on the outermost marker collapses the body to one line", func(t *testing.T) {
		show(t)
		click(t, 0, true)
		if got := visible(); got != "+--------------" {
			t.Errorf("visible lines = %s", got)
		}
	})

	t.Run("RSP-018/lines without fold region have no marker", func(t *testing.T) {
		show(t)
		var found bool
		runOnUIThread(func() { found = clickFold(3, false) })
		if found {
			t.Error("line 3 has a fold region")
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

func TestSearch(t *testing.T) {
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
	t.Cleanup(func() { runOnUIThread(func() { handlers.Command = nil }) })
	show := func(t *testing.T) {
		t.Helper()
		runOnUIThread(func() {
			showMainWindow()
			searchFor("text", "", false)
			ShowResponse(`{"state":"ok","language":"json"}`, &textSource{text: text, limit: len(text), folds: folds}, 0)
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
	search := func(t *testing.T, mode, expression string) int {
		t.Helper()
		commands = nil
		runOnUIThread(func() { searchFor(mode, expression, false) })
		if len(commands) != 1 {
			t.Fatalf("commands = %v", commands)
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
			t.Fatalf("command = %s", commands[0])
		}
		return command.State.Serial
	}
	state := func() (int, string) {
		var count int
		var status string
		runOnUIThread(func() { count, status = searchState() })
		return count, status
	}

	t.Run("SRCH-009/matches are highlighted and the fold regions containing them expanded", func(t *testing.T) {
		show(t)
		serial := search(t, "text", `"c"`)
		if count, status := state(); count != -1 || status != "Searching…" {
			t.Errorf("while searching: %d, %q", count, status)
		}
		var visible bool
		runOnUIThread(func() {
			ShowSearch(fmt.Sprintf(`{"serial":%d,"count":1,"folds":[0,1,5]}`, serial), &matchResult{matches: [][4]int64{{6, 6, 6, 9}}})
			renderResponse()
			visible = lineVisible(6)
		})
		if !visible {
			t.Error("line 6 stays hidden")
		}
		if count, status := state(); count != 1 || status != "1 match" {
			t.Errorf("after searching: %d, %q", count, status)
		}
	})

	t.Run("SRCH-008/navigation selects the matches in turn and expands their fold regions", func(t *testing.T) {
		show(t)
		serial := search(t, "text", "2")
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
			t.Errorf("lines = %v, line 7 visible = %v", lines, visible)
		}
		if _, status := state(); status != "2 of 2" {
			t.Errorf("status = %q", status)
		}
	})

	t.Run("SRCH-008/a match the result does not hold is not selected", func(t *testing.T) {
		show(t)
		serial := search(t, "text", "2")
		var lines []int
		runOnUIThread(func() {
			ShowSearch(fmt.Sprintf(`{"serial":%d,"count":2}`, serial), &matchResult{matches: [][4]int64{{3, 11, 3, 12}}})
			lines = append(lines, searchNext(false), searchNext(false))
		})
		if fmt.Sprint(lines) != "[3 -1]" {
			t.Errorf("lines = %v", lines)
		}
	})

	t.Run("SRCH-011/the total number of JSONPath results is shown", func(t *testing.T) {
		show(t)
		serial := search(t, "jsonpath", "$..b")
		runOnUIThread(func() {
			ShowSearch(fmt.Sprintf(`{"serial":%d,"count":1,"total":5}`, serial), &matchResult{matches: [][4]int64{{3, 11, 3, 12}}})
		})
		if _, status := state(); status != "1 match (5 in the complete body)" {
			t.Errorf("status = %q", status)
		}
	})

	t.Run("SRCH-004/an invalid expression is reported with its position", func(t *testing.T) {
		show(t)
		serial := search(t, "regexp", "a(b")
		runOnUIThread(func() {
			ShowSearch(fmt.Sprintf(`{"serial":%d,"error":"missing closing )","error_offset":3}`, serial), nil)
		})
		if count, status := state(); count != 0 || status != "Invalid at position 4: missing closing )" {
			t.Errorf("%d, %q", count, status)
		}
	})

	t.Run("SRCH-001/results of an earlier search are ignored", func(t *testing.T) {
		show(t)
		serial := search(t, "text", "x")
		runOnUIThread(func() {
			ShowSearch(fmt.Sprintf(`{"serial":%d,"count":4}`, serial-1), &matchResult{})
		})
		if count, _ := state(); count != -1 {
			t.Errorf("count = %d", count)
		}
	})

	t.Run("SRCH-001/a new response is searched again", func(t *testing.T) {
		show(t)
		search(t, "text", "x")
		commands = nil
		runOnUIThread(func() {
			ShowResponse(`{"state":"ok","language":"text"}`, &textSource{text: "x", limit: 1}, 0)
		})
		if len(commands) != 1 || !strings.Contains(commands[0], `"search"`) {
			t.Errorf("commands = %v", commands)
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

func TestWrappers(t *testing.T) {
	t.Run("the views accept their descriptions", func(t *testing.T) {
		runOnUIThread(func() {
			showMainWindow()
			SetWorkspace(`{"workspace":"","nodes":[]}`)
			ShowRequest(`{"id":"r","name":"request","method":"GET","url":"/","body":{"type":"none"}}`)
			SetComposedURL("https://example.org/", true)
			SetComposedURL("", false)
			ShowAPI(`{"id":"a","name":"API","variables":[],"secrets":[],"environments":[]}`)
			ShowChain(`{"id":"g","name":"group"}`)
			SetEnvironments(`{"api":"","active":"","environments":[]}`)
			SetSecretStates(`{"api":"a","states":{}}`)
			ShowSecretValue("e", "s", "value")
			SetEditorTitle("request", true)
			SetEnvironmentModified("e", true)
			ShowMessage("message")
			SetAppearance("light")
			ShowPreferences(`{"appearance":"dark","secret_store":"system","vault_lock_minutes":15,"display_limit_mib":10,"response_cache_mib":32}`)
			SetSending(true)
			SetSending(false)
			SetResponsePath("$.a")
			ShowImportPreview(`{"apis":[{"name":"Shop","conflict":true,"items":[{"kind":"group","name":"g","items":[{"kind":"request","name":"r","method":"GET"}]}],"environments":["Base environment"],"variables":["host"]}],"problems":[{"element":"script","reason":"unsupported"}]}`)
			AskNewWorkspace("Shop.json")
			SetResponseCacheLimit(32 << 20)
			ForgetResponses([]int64{1, 2}, false)
			ForgetResponses(nil, true)
			SetAppearance("dark")
		})
	})

}

func TestCallbacks(t *testing.T) {
	// call calls the exported callback function with args, converting each
	// to the C type of its parameter. Pointer parameters receive new values.
	call := func(function any, args ...any) []reflect.Value {
		value := reflect.ValueOf(function)
		var in []reflect.Value
		for idx := range value.Type().NumIn() {
			parameter := value.Type().In(idx)
			if idx < len(args) && args[idx] != nil {
				in = append(in, reflect.ValueOf(args[idx]).Convert(parameter))
			} else {
				in = append(in, reflect.New(parameter.Elem()))
			}
		}
		return value.Call(in)
	}
	text := "state"
	data := func() any { return stringData(text) }
	var received []string
	runOnUIThread(func() {
		saved := handlers
		defer func() { handlers = saved }()
		for _, set := range []bool{false, true} {
			handlers = Handlers{}
			if set {
				handlers = Handlers{
					SendRequested:   func(state string) { received = append(received, "send "+state) },
					CancelRequested: func() { received = append(received, "cancel") },
					EditorChanged:   func(state string) { received = append(received, "edit "+state) },
					WindowClosing: func(geometry, splitter []byte) {
						received = append(received, "closing "+string(geometry)+" "+string(splitter))
					},
					TemplateSpans:       func(text string) string { return "spans " + text },
					TemplateHover:       func(text string, position int) string { return fmt.Sprintf("hover %s %d", text, position) },
					TemplateCompletions: func(text string, position int) string { return fmt.Sprintf("completions %s %d", text, position) },
				}
			}
			call(bridgeSendRequested, data(), len(text))
			call(bridgeCancelRequested)
			call(bridgeEditorChanged, data(), len(text))
			call(bridgeWindowClosing, data(), len(text), data(), len(text))
			for _, function := range []any{bridgeTemplateSpans} {
				result := call(function, data(), len(text), nil)
				received = append(received, fmt.Sprint(result[0].IsNil()))
			}
			call(bridgeTemplateHover, data(), len(text), 3, nil)
			call(bridgeTemplateCompletions, data(), len(text), 3, nil)
		}
	})
	want := "false|send state|cancel|edit state|closing state state|false"
	if got := strings.Join(received, "|"); got != want {
		t.Errorf("received = %s, want %s", got, want)
	}

	t.Run("answers reach their callbacks", func(t *testing.T) {
		var answers []string
		runOnUIThread(func() {
			confirmed := cgo.NewHandle(func(accepted bool) { answers = append(answers, fmt.Sprint(accepted)) })
			call(bridgeConfirmed, uintptr(confirmed), 1)
			entered := cgo.NewHandle(func(password string, accepted bool) { answers = append(answers, password+" "+fmt.Sprint(accepted)) })
			call(bridgePasswordEntered, uintptr(entered), data(), len(text), 0)
		})
		if strings.Join(answers, "|") != "true|state false" {
			t.Errorf("answers = %v", answers)
		}
	})

	t.Run("empty data is passed as null pointer", func(t *testing.T) {
		if bytesData(nil) != nil || stringData("") != nil {
			t.Error("empty data has a pointer")
		}
	})

	t.Run("dispatching before the application exists is a defect", func(t *testing.T) {
		started.Store(false)
		defer started.Store(true)
		defer func() {
			if recover() == nil {
				t.Error("Dispatch() did not panic")
			}
		}()
		Dispatch(func() {})
	})

	t.Run("questions and password prompts are shown", func(t *testing.T) {
		runOnUIThread(func() {
			showMainWindow()
			Confirm("question?", func(bool) {})
			AskPassword("password?", true, func(string, bool) {})
		})
	})
}

// icon returns the application icon.
func icon(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../media/alviss.png")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestBaseURLField(t *testing.T) {
	var commands []string
	runOnUIThread(func() {
		handlers.Command = func(command string) { commands = append(commands, command) }
	})
	t.Cleanup(func() { runOnUIThread(func() { handlers.Command = nil }) })
	const problem = "The base URL must start with http:// or https://."
	field := func() baseURLField {
		var state baseURLField
		runOnUIThread(func() { state = baseURLFieldState() })
		return state
	}
	runOnUIThread(func() {
		showMainWindow()
		ShowAPI(`{"id":"a","name":"API","variables":[],"secrets":[],"environments":[` +
			`{"id":"e1","name":"staging","label":"staging","base_url":"staging.example.org","base_url_problem":"` + problem + `","values":[],"headers":[]},` +
			`{"id":"e2","name":"live","label":"live","base_url":"https://live.example.org","values":[],"headers":[]}]}`)
	})

	t.Run("ENV-017/a stored invalid base URL is shown unchanged and marked", func(t *testing.T) {
		if state := field(); state != (baseURLField{Text: "staging.example.org", Problem: problem, Marked: true}) {
			t.Errorf("field = %+v", state)
		}
	})

	t.Run("ENV-015/leaving the field asks Go to complete it; a completion popup or another window does not leave it", func(t *testing.T) {
		commands = nil
		runOnUIThread(func() {
			leaveBaseURL(1)
			leaveBaseURL(2)
		})
		if len(commands) != 0 {
			t.Errorf("commands = %v", commands)
		}
		runOnUIThread(func() { leaveBaseURL(0) })
		if len(commands) != 1 || commands[0] != `{"command":"leave_base_url","id":"e1"}` {
			t.Errorf("commands = %v", commands)
		}
	})

	t.Run("ENV-015/confirming the field with Enter asks Go to complete it", func(t *testing.T) {
		commands = nil
		runOnUIThread(func() { confirmBaseURL() })
		if len(commands) != 1 || commands[0] != `{"command":"leave_base_url","id":"e1"}` {
			t.Errorf("commands = %v", commands)
		}
	})

	t.Run("ENV-016/showing a problem keeps the height of the environment list", func(t *testing.T) {
		var before, after int
		runOnUIThread(func() {
			SetEnvironmentBaseURL("e1", "https://staging.example.org", "")
			before = environmentListHeight()
			SetEnvironmentBaseURL("e1", "foo", "The base URL needs a host such as api.example.org, localhost or an IP address.")
			after = environmentListHeight()
		})
		if after != before {
			t.Errorf("height of the environment list = %d, before %d", after, before)
		}
	})

	t.Run("ENV-015/ENV-016/the completed base URL is shown without sending an edit, and its mark follows the problem", func(t *testing.T) {
		commands = nil
		runOnUIThread(func() { SetEnvironmentBaseURL("e1", "https://staging.example.org", "") })
		if state := field(); state != (baseURLField{Text: "https://staging.example.org"}) {
			t.Errorf("field = %+v", state)
		}
		runOnUIThread(func() { SetEnvironmentBaseURL("e1", "https://staging.example.org", problem) })
		if state := field(); state != (baseURLField{Text: "https://staging.example.org", Problem: problem, Marked: true}) {
			t.Errorf("field = %+v", state)
		}
		runOnUIThread(func() { SetEnvironmentBaseURL("e2", "ftp://live", problem) })
		if state := field(); state.Text != "https://staging.example.org" {
			t.Errorf("another environment changed the field: %+v", state)
		}
		if len(commands) != 0 {
			t.Errorf("commands = %v", commands)
		}
	})

	t.Run("HTTP-025/an incomplete composed URL is marked", func(t *testing.T) {
		marked := func() bool {
			var result bool
			runOnUIThread(func() { result = composedURLMarked() })
			return result
		}
		runOnUIThread(func() {
			ShowRequest(`{"id":"r","name":"request","method":"GET","url":"/x","composed_url":"/x","composed_incomplete":true,"body":{"type":"none"}}`)
		})
		if !marked() {
			t.Error("the composed URL of the request is not marked")
		}
		runOnUIThread(func() { SetComposedURL("https://example.org/x", true) })
		if marked() {
			t.Error("a complete URL is marked")
		}
		runOnUIThread(func() { SetComposedURL("/x", false) })
		if !marked() {
			t.Error("an incomplete URL is not marked")
		}
	})
}

func TestStableColumns(t *testing.T) {
	long := strings.Repeat("dial tcp 127.0.0.1:9: connect: connection refused while sending the request ", 12)
	widths := func() [3]int {
		var result [3]int
		runOnUIThread(func() { result = columnWidths(1280, 800) })
		return result
	}
	runOnUIThread(func() {
		showMainWindow()
		ShowResponse(`{"state":"none"}`, nil, 0)
		ShowRequest(`{"id":"r","name":"request","method":"GET","url":"/","body":{"type":"none"}}`)
		SetEditorTitle("request", false)
		SetEnvironments(`{"api":"a","active":"e","environments":[{"id":"e","label":"staging"}]}`)
	})
	before := widths()

	t.Run("PLAT-016/a long error message, request name, URL and environment name leave the column widths unchanged", func(t *testing.T) {
		runOnUIThread(func() {
			ShowResponse(`{"state":"error","error":"`+long+`"}`, nil, 0)
			SetEditorTitle(strings.Repeat("a very long request name ", 20), true)
			SetComposedURL("https://example.org/"+strings.Repeat("segment/", 60), true)
			SetEnvironments(`{"api":"a","active":"e","environments":[{"id":"e","label":"` + strings.Repeat("environment ", 20) + `"}]}`)
		})
		if after := widths(); after != before {
			t.Errorf("columns = %v, before %v", after, before)
		}
	})

	t.Run("RSP-029/a long error message takes at most two lines and ends with an ellipsis", func(t *testing.T) {
		var lines []string
		runOnUIThread(func() { lines = statusLines() })
		if len(lines) != 2 || !strings.HasPrefix(lines[0], "Error: dial tcp") || !strings.HasSuffix(lines[1], "…") {
			t.Errorf("lines = %q", lines)
		}
	})

	t.Run("RSP-030/a click on the error message shows the complete message selectable in a popup", func(t *testing.T) {
		var text string
		var opened, selectable bool
		runOnUIThread(func() { text, opened, selectable = clickStatus() })
		if !opened || !selectable || text != "Error: "+long {
			t.Errorf("popup opened %v, selectable %v, text %q", opened, selectable, text)
		}
	})

	t.Run("RSP-029/a short message takes one line, and a status is not clickable", func(t *testing.T) {
		var lines []string
		var opened bool
		runOnUIThread(func() {
			ShowResponse(`{"state":"error","error":"refused"}`, nil, 0)
			lines = statusLines()
		})
		if len(lines) != 1 || lines[0] != "Error: refused" {
			t.Errorf("lines = %q", lines)
		}
		runOnUIThread(func() {
			ShowResponse(`{"state":"cancelled"}`, nil, 0)
			_, opened, _ = clickStatus()
		})
		if opened {
			t.Error("a click on a status that is no error opened a popup")
		}
		runOnUIThread(func() {
			ShowResponse(`{"state":"none"}`, nil, 0)
			lines = statusLines()
		})
		if lines != nil {
			t.Errorf("lines without response = %q", lines)
		}
	})
}

func TestChainEditor(t *testing.T) {
	var commands, states []string
	runOnUIThread(func() {
		handlers.Command = func(command string) { commands = append(commands, command) }
		handlers.EditorChanged = func(state string) { states = append(states, state) }
	})
	t.Cleanup(func() {
		runOnUIThread(func() {
			handlers.Command = nil
			handlers.EditorChanged = nil
		})
	})
	const chain = `{"id":"c","name":"Booking","headers":[],"inherited":[],"auth":{"type":"inherit"},
		"requests":[{"id":"r1","name":"region search","method":"GET"},{"id":"r2","name":"hotel search","method":"POST","warn":true},
			{"id":"r3","name":"offer search","method":"GET"}],
		"actions":[{"id":"a1","from":"r1","to":"r2","source":"body","source_expression":"$.id","target":"header","target_expression":"X-Id","template":"R-{{value}}","label":"$.id → header X-Id as R-{{value}}"},
			{"id":"a2","from":"r2","to":"r1","source":"status","target":"query","target_expression":"s","label":"status → query s","invalid":true},
			{"id":"a3","from":"gone","to":"r3","source":"status","target":"query","target_expression":"s","label":"orphan","invalid":true}]}`
	steps := func() []string {
		var result []string
		runOnUIThread(func() { result = chainSteps() })
		return result
	}
	dialog := func(accept bool) (bool, string) {
		var open bool
		var problem string
		runOnUIThread(func() { open, problem = actionDialog(accept) })
		return open, problem
	}
	runOnUIThread(func() {
		showMainWindow()
		ShowChain(chain)
	})

	t.Run("CHN-002/CHN-016/CHN-018/the requests are shown as cards with the actions into later requests below them", func(t *testing.T) {
		want := []string{"GET  region search", "    ↓ to hotel search: $.id → header X-Id as R-{{value}}", "POST  hotel search   (warn before execute)",
			"    ↓ to region search: status → query s   (invalid: the source no longer comes before the target)", "GET  offer search",
			"    ↓ to offer search: orphan   (invalid: the source no longer comes before the target)"}
		if got := steps(); !reflect.DeepEqual(got, want) {
			t.Errorf("steps = %q", got)
		}
	})

	t.Run("CHN-003/a new action starts from the selected card and is sent to Go", func(t *testing.T) {
		var edit bool
		runOnUIThread(func() {
			selectChainStep(2)
			edit = clickChainButton(1)
			commands = nil
			clickChainButton(0)
			fillActionDialog(`{"source":"status","target":"query","target_expression":"hotel","template":""}`)
		})
		if edit {
			t.Error("Edit action is enabled on a card")
		}
		if open, problem := dialog(true); !open || problem != "" {
			t.Errorf("dialog open %v, problem %q", open, problem)
		}
		var command struct {
			Command, ID, Action string
			State               map[string]string
		}
		if len(commands) != 1 || json.Unmarshal([]byte(commands[0]), &command) != nil || command.Command != "set_action" || command.ID != "c" ||
			command.Action != "" || command.State["from"] != "r2" || command.State["to"] != "r3" || command.State["source"] != "status" ||
			command.State["target"] != "query" || command.State["target_expression"] != "hotel" {
			t.Fatalf("commands = %q", commands)
		}
	})

	t.Run("CHN-004/the dialog stays open with the reason until Go accepts the action", func(t *testing.T) {
		runOnUIThread(func() { SetActionProblem("The path must select exactly one value.") })
		if open, problem := dialog(false); !open || problem != "The path must select exactly one value." {
			t.Errorf("dialog open %v, problem %q", open, problem)
		}
		runOnUIThread(func() { SetActionProblem("") })
		if open, _ := dialog(false); open {
			t.Error("the dialog is still open")
		}
		runOnUIThread(func() { SetActionProblem("no dialog") })
	})

	t.Run("CHN-003/an action is edited with its values and deleted", func(t *testing.T) {
		var command struct {
			Command, ID, Action string
			State               map[string]string
		}
		runOnUIThread(func() {
			selectChainStep(1)
			commands = nil
			clickChainButton(1)
		})
		if open, _ := dialog(true); !open || len(commands) != 1 || json.Unmarshal([]byte(commands[0]), &command) != nil {
			t.Fatalf("commands = %q", commands)
		}
		if command.Action != "a1" || command.State["from"] != "r1" || command.State["source"] != "body" || command.State["source_expression"] != "$.id" ||
			command.State["target"] != "header" || command.State["target_expression"] != "X-Id" || command.State["template"] != "R-{{value}}" {
			t.Errorf("command = %+v", command)
		}
		runOnUIThread(func() {
			closeActionDialog()
			commands = nil
			clickChainButton(2)
		})
		if len(commands) != 1 || commands[0] != `{"action":"a1","command":"delete_action","id":"c"}` {
			t.Errorf("commands = %q", commands)
		}
	})

	t.Run("CHN-003/the selection is kept when the chain is shown again, and an action opens on double click", func(t *testing.T) {
		var open bool
		runOnUIThread(func() {
			selectChainStep(3)
			ShowChain(chain)
			open = clickChainButton(2)
		})
		if !open {
			t.Error("the selected action is no longer selected")
		}
	})

	t.Run("CHN-002/an empty chain shows no cards", func(t *testing.T) {
		var shown []string
		runOnUIThread(func() {
			ShowChain(`{"id":"c","name":"Empty","headers":[],"inherited":[],"auth":{"type":"inherit"},"requests":[],"actions":[]}`)
			shown = chainSteps()
		})
		if shown != nil {
			t.Errorf("steps = %q", shown)
		}
	})

	t.Run("CHN-003/an action needs two requests", func(t *testing.T) {
		runOnUIThread(func() {
			ShowChain(`{"id":"c","name":"Short","headers":[],"inherited":[],"auth":{"type":"inherit"},"requests":[{"id":"r1","name":"only","method":"GET"}],"actions":[]}`)
			clickChainButton(0)
		})
		if open, _ := dialog(false); open {
			t.Error("the action dialog opened")
		}
		runOnUIThread(func() { closeActionDialog() })
	})

	t.Run("HTTP-026/the request editor shows and sends the marking warn before execute", func(t *testing.T) {
		runOnUIThread(func() {
			ShowRequest(`{"id":"r","name":"request","method":"GET","url":"/","body":{"type":"none"},"warn_before_execute":true}`)
			states = nil
			clickWarnBeforeExecute()
			clickWarnBeforeExecute()
		})
		if len(states) != 2 || !strings.Contains(states[0], `"warn_before_execute":false`) || !strings.Contains(states[1], `"warn_before_execute":true`) {
			t.Errorf("states = %q", states)
		}
	})
}

func TestChainRunList(t *testing.T) {
	var commands []string
	runOnUIThread(func() {
		handlers.Command = func(command string) { commands = append(commands, command) }
	})
	t.Cleanup(func() { runOnUIThread(func() { handlers.Command = nil }) })
	state := func() ([]string, bool) {
		var lines []string
		var shown bool
		runOnUIThread(func() { lines, shown = chainRunState() })
		// The decimal separator of durations follows the locale.
		for idx := range lines {
			lines[idx] = strings.ReplaceAll(lines[idx], ",0 ms", ".0 ms")
		}
		return lines, shown
	}
	runOnUIThread(func() {
		showMainWindow()
		ShowChain(`{"id":"c","name":"Booking","headers":[],"inherited":[],"auth":{"type":"inherit"},"requests":[],"actions":[]}`)
		SetChainRun(`{"chain":"c","selected":1,"restart":"hotel search","entries":[
			{"request":"r1","name":"region search","state":"done","status":200,"duration_us":120000},
			{"request":"r2","name":"hotel search","state":"failed","status":404,"duration_us":80000,"reason":"The request returned the status 404."},
			{"request":"r3","name":"offer search","state":"pending"}]}`)
	})

	t.Run("CHN-009/CHN-007/the run list shows state, status and duration, the reason and the restart", func(t *testing.T) {
		lines, shown := state()
		want := []string{"region search | Done | 200 | 120.0 ms", "hotel search | Failed | 404 | 80.0 ms *", "offer search | Waiting |  | ",
			"reason: The request returned the status 404.", "restart: Restart from hotel search"}
		if !shown || !reflect.DeepEqual(lines, want) {
			t.Errorf("shown %v, lines = %q", shown, lines)
		}
	})

	t.Run("CHN-009/CHN-007/selecting a row and restarting are sent to Go", func(t *testing.T) {
		runOnUIThread(func() {
			commands = nil
			selectRunRow(0)
			clickRun(1)
			clickRun(0)
		})
		want := []string{`{"command":"select_run_entry","position":0}`, `{"command":"restart_chain","id":"c"}`, `{"command":"run_chain","id":"c"}`}
		if !reflect.DeepEqual(commands, want) {
			t.Errorf("commands = %q", commands)
		}
	})

	t.Run("CHN-009/a running run shows the running request, without restart", func(t *testing.T) {
		runOnUIThread(func() {
			commands = nil
			SetChainRun(`{"chain":"c","selected":0,"running":true,"entries":[{"request":"r1","name":"region search","state":"running"}]}`)
		})
		if lines, _ := state(); lines[0] != "region search | Running… |  |  *" || lines[2] != "restart: " || len(commands) != 0 {
			t.Errorf("lines = %q, commands = %q", lines, commands)
		}
		runOnUIThread(func() { SetChainRun(`{}`) })
		if _, shown := state(); shown {
			t.Error("the empty run is shown")
		}
	})

	t.Run("CHN-005/Run chain of the menu runs the selected chain", func(t *testing.T) {
		var enabled [2]bool
		runOnUIThread(func() {
			SetWorkspace(`{"open":true,"nodes":[{"id":"a","kind":"api","name":"API","children":[{"id":"c","kind":"chain","name":"Booking"},{"id":"r","kind":"request","name":"r"}]}],"selected":"r"}`)
			enabled[0] = runChainEnabled()
			SetWorkspace(`{"open":true,"nodes":[{"id":"a","kind":"api","name":"API","children":[{"id":"c","kind":"chain","name":"Booking"},{"id":"r","kind":"request","name":"r"}]}],"selected":"c"}`)
			enabled[1] = runChainEnabled()
			commands = nil
			clickRun(2)
		})
		if enabled[0] || !enabled[1] || len(commands) != 1 || commands[0] != `{"command":"run_chain","id":"c"}` {
			t.Errorf("enabled = %v, commands = %q", enabled, commands)
		}
		runOnUIThread(func() { SetWorkspace(`{"open":false}`) })
	})
}

func TestActionMenus(t *testing.T) {
	var commands []string
	runOnUIThread(func() {
		handlers.Command = func(command string) { commands = append(commands, command) }
	})
	t.Cleanup(func() { runOnUIThread(func() { handlers.Command = nil }) })
	text := "{\n  \"regions\": [\n    {\n      \"id\": \"R-17\"\n    }\n  ]\n}"

	t.Run("CHN-012/Use as action source sends the position clicked in a JSON response", func(t *testing.T) {
		runOnUIThread(func() {
			showMainWindow()
			ShowResponse(`{"state":"ok","language":"json","paths":true}`, &textSource{text: text, limit: len(text)}, 0)
		})
		for loading := true; loading; {
			runOnUIThread(func() { loading = responseLoading() })
		}
		var enabled bool
		runOnUIThread(func() {
			commands = nil
			enabled = responseMenu(3, 13, true)
		})
		if !enabled || len(commands) != 1 || commands[0] != `{"column":13,"command":"action_source","line":3}` {
			t.Errorf("enabled %v, commands = %q", enabled, commands)
		}
		runOnUIThread(func() {
			ShowResponse(`{"state":"ok","language":"text"}`, &textSource{text: "plain", limit: 5}, 0)
			enabled = responseMenu(0, 0, false)
		})
		if enabled {
			t.Error("Use as action source is enabled for a text response")
		}
	})

	t.Run("CHN-012/Use as action target sends the body and the position clicked in a JSON body", func(t *testing.T) {
		var enabled [2]bool
		runOnUIThread(func() {
			ShowRequest(`{"id":"r","name":"hotel search","method":"POST","url":"/","body":{"type":"json","text":"{\"regionId\": null}"}}`)
			commands = nil
			enabled[0] = bodyMenu(13, true)
			ShowRequest(`{"id":"r","name":"hotel search","method":"POST","url":"/","body":{"type":"text","text":"plain"}}`)
			enabled[1] = bodyMenu(0, false)
		})
		if !enabled[0] || enabled[1] || len(commands) != 1 || commands[0] != `{"command":"action_target","position":13,"value":"{\"regionId\": null}"}` {
			t.Errorf("enabled %v, commands = %q", enabled, commands)
		}
	})

	t.Run("CHN-012/the pending action is shown in the status bar", func(t *testing.T) {
		var shown [2]string
		runOnUIThread(func() {
			SetActionPending("Action source $.regions[0].id of region search.")
			shown[0] = statusMessage()
			SetActionPending("")
			shown[1] = statusMessage()
		})
		if shown[0] != "Action source $.regions[0].id of region search." || shown[1] != "" {
			t.Errorf("status = %q", shown)
		}
	})
}

func TestChainReferences(t *testing.T) {
	var commands []string
	runOnUIThread(func() {
		handlers.Command = func(command string) { commands = append(commands, command) }
	})
	t.Cleanup(func() { runOnUIThread(func() { handlers.Command = nil }) })
	const request = `{"id":"r","name":"login","method":"POST","url":"/token","body":{"type":"json","text":"{}"}`
	editable := func() (string, int) {
		var title string
		var state int
		runOnUIThread(func() { title, state = requestEditable() })
		return title, state
	}

	t.Run("CHN-015/a request below a chain is read-only and can be sent", func(t *testing.T) {
		runOnUIThread(func() {
			showMainWindow()
			ShowRequest(request + `,"chain":"Booking"}`)
		})
		if title, state := editable(); title != "login in Booking (read-only)" || state != 16 {
			t.Errorf("title %q, editable %b", title, state)
		}
		runOnUIThread(func() { ShowRequest(request + `}`) })
		if title, state := editable(); title != "login" || state != 31 {
			t.Errorf("title %q, editable %b", title, state)
		}
	})

	t.Run("CHN-014/CHN-015/a request below a chain is not renamed or duplicated, but removed", func(t *testing.T) {
		tree := `{"open":true,"nodes":[{"id":"a","kind":"api","name":"API","children":[{"id":"r","kind":"request","name":"login"},` +
			`{"id":"c","kind":"chain","name":"Booking","children":[{"id":"c/r","kind":"reference","name":"login"}]}]}],"selected":"%s"}`
		var states [2]int
		runOnUIThread(func() {
			SetWorkspace(fmt.Sprintf(tree, "c/r"))
			states[0] = workspaceActions()
			SetWorkspace(fmt.Sprintf(tree, "r"))
			states[1] = workspaceActions()
			SetWorkspace(`{"open":false}`)
		})
		if states[0] != 4 || states[1] != 7 {
			t.Errorf("actions = %b", states)
		}
	})

	t.Run("CHN-016/an action goes from a request to any later request", func(t *testing.T) {
		runOnUIThread(func() {
			ShowChain(`{"id":"c","name":"Booking","requests":[{"id":"r1","name":"login","method":"POST"},{"id":"r2","name":"list","method":"GET"},
				{"id":"r3","name":"cancel","method":"DELETE"}],"actions":[]}`)
			selectChainStep(0)
			clickChainButton(0)
			fillActionDialog(`{"to":"r3","source":"body","source_expression":"$.access_token","target":"header","target_expression":"Authorization"}`)
			commands = nil
			actionDialog(true)
			fillActionDialog(`{"from":"r2"}`)
			actionDialog(true)
			closeActionDialog()
		})
		var first, second struct{ State map[string]string }
		if len(commands) != 2 || json.Unmarshal([]byte(commands[0]), &first) != nil || json.Unmarshal([]byte(commands[1]), &second) != nil {
			t.Fatalf("commands = %q", commands)
		}
		if first.State["from"] != "r1" || first.State["to"] != "r3" || second.State["from"] != "r2" || second.State["to"] != "r3" {
			t.Errorf("commands = %q", commands)
		}
	})
}

func TestChainAuthEditor(t *testing.T) {
	var states []string
	runOnUIThread(func() {
		handlers.EditorChanged = func(state string) { states = append(states, state) }
	})
	t.Cleanup(func() { runOnUIThread(func() { handlers.EditorChanged = nil }) })
	auth := func(t *testing.T) map[string]any {
		t.Helper()
		var state struct{ Auth map[string]any }
		if len(states) == 0 || json.Unmarshal([]byte(states[len(states)-1]), &state) != nil {
			t.Fatalf("states = %q", states)
		}
		return state.Auth
	}

	t.Run("AUTH-015/the chain, the path, the application and the name are shown and sent", func(t *testing.T) {
		runOnUIThread(func() {
			showMainWindow()
			ShowRequest(`{"id":"r","name":"orders","method":"GET","url":"/","body":{"type":"none"},"auth":{"type":"chain","chain":"c2",` +
				`"source":"$.data.token","apply":"header","name":"X-Token","chains":[{"id":"c1","name":"Other"},{"id":"c2","name":"Login"}]}}`)
			states = nil
			clickWarnBeforeExecute()
		})
		got := auth(t)
		if got["type"] != "chain" || got["chain"] != "c2" || got["source"] != "$.data.token" || got["apply"] != "header" || got["name"] != "X-Token" {
			t.Errorf("auth = %v", got)
		}
	})

	t.Run("AUTH-015/another type keeps the name of the API key", func(t *testing.T) {
		runOnUIThread(func() {
			ShowRequest(`{"id":"r","name":"orders","method":"GET","url":"/","body":{"type":"none"},"auth":{"type":"api_key","name":"X-Key","value":"v","in":"header"}}`)
			states = nil
			clickWarnBeforeExecute()
		})
		if got := auth(t); got["type"] != "api_key" || got["name"] != "X-Key" || got["apply"] != "bearer" {
			t.Errorf("auth = %v", got)
		}
	})
}

func TestConnectionEditors(t *testing.T) {
	var commands []string
	runOnUIThread(func() {
		handlers.Command = func(command string) { commands = append(commands, command) }
	})
	t.Cleanup(func() { runOnUIThread(func() { handlers.Command = nil }) })
	const api = `{"id":"a","name":"API","variables":[],"secrets":[{"id":"s1","name":"key password"}],"headers":[],"auth":{"type":"none"},
		"settings":{"timeout_ms":5000,"follow_redirects":true,"max_redirects":4,"cookies":true,"proxy":"http://proxy:3128"},
		"environments":[{"id":"e1","name":"staging","label":"staging","values":[],"headers":[],
			"tls":{"own":true,"verify":false,"ca_files":["ca.pem","other.pem"],"cert_file":"client.pem","key_file":"client.key","key_password_secret":"s1"}}]}`
	command := func(t *testing.T, name string) map[string]any {
		t.Helper()
		for _, text := range commands {
			var decoded struct {
				Command string
				State   map[string]any
			}
			if json.Unmarshal([]byte(text), &decoded) == nil && decoded.Command == name {
				return decoded.State
			}
		}
		t.Fatalf("no command %s in %q", name, commands)
		return nil
	}

	t.Run("HTTP-010/HTTP-011/HTTP-015/HTTP-017/the settings of the API are shown and sent", func(t *testing.T) {
		runOnUIThread(func() {
			showMainWindow()
			ShowAPI(api)
			commands = nil
			emitEditorStates()
		})
		settings, _ := json.Marshal(command(t, "edit_api")["settings"])
		if string(settings) != `{"cookies":true,"follow_redirects":true,"max_redirects":4,"proxy":"http://proxy:3128","timeout_ms":5000}` {
			t.Errorf("settings = %s", settings)
		}
	})

	t.Run("HTTP-012/HTTP-013/HTTP-014/the TLS settings of the environment are shown and sent", func(t *testing.T) {
		tls, _ := json.Marshal(command(t, "edit_environment")["tls"])
		if string(tls) != `{"ca_files":["ca.pem","other.pem"],"cert_file":"client.pem","key_file":"client.key","key_password_secret":"s1","verify":false}` {
			t.Errorf("tls = %s", tls)
		}
	})

	t.Run("HTTP-018/Clear cookies is sent for the API", func(t *testing.T) {
		runOnUIThread(func() {
			commands = nil
			clickClearCookies()
		})
		if len(commands) != 1 || commands[0] != `{"command":"clear_cookies","id":"a"}` {
			t.Errorf("commands = %q", commands)
		}
	})

	t.Run("HTTP-013/the disabled verification of the active environment is indicated", func(t *testing.T) {
		var shown [2]bool
		runOnUIThread(func() {
			SetEnvironments(`{"api":"a","active":"e1","environments":[{"id":"e1","label":"staging"}],"insecure":true}`)
			shown[0] = insecureShown()
			SetEnvironments(`{"api":"a","active":"e1","environments":[{"id":"e1","label":"staging"}]}`)
			shown[1] = insecureShown()
		})
		if !shown[0] || shown[1] {
			t.Errorf("shown = %v", shown)
		}
	})
}

func TestPreferencesLogLevel(t *testing.T) {
	var commands []string
	runOnUIThread(func() {
		handlers.Command = func(command string) { commands = append(commands, command) }
	})
	t.Cleanup(func() { runOnUIThread(func() { handlers.Command = nil }) })

	t.Run("PRIV-003/the log level is chosen from Info and Debug with a description", func(t *testing.T) {
		var before, after, none int
		var info, debug string
		runOnUIThread(func() {
			showMainWindow()
			ShowPreferences(`{"appearance":"dark","secret_store":"system","vault_lock_minutes":15,"display_limit_mib":10,"log_level":"debug","response_cache_mib":32}`)
			before, debug = preferencesLogLevel(-1, false)
			_, info = preferencesLogLevel(0, false)
			after, _ = preferencesLogLevel(1, true)
			none, _ = preferencesLogLevel(-1, false)
		})
		if before != 1 || after != 0 || none != -1 || info != "Logs API, request and chain, no content." || debug != "Logs API, request, response and chain including content, secrets masked." {
			t.Errorf("before %d, after %d, none %d, info %q, debug %q", before, after, none, info, debug)
		}
		if len(commands) != 1 || !strings.Contains(commands[0], `"log_level":"debug"`) {
			t.Errorf("commands = %q", commands)
		}
	})
}

func TestPreferencesHighlightLimit(t *testing.T) {
	var commands []string
	runOnUIThread(func() {
		handlers.Command = func(command string) { commands = append(commands, command) }
	})
	t.Cleanup(func() { runOnUIThread(func() { handlers.Command = nil }) })

	t.Run("RSP-003/the size limit of highlighting is entered as whole MiB from 1 to 1024", func(t *testing.T) {
		var accepted map[string]bool
		runOnUIThread(func() {
			showMainWindow()
			ShowPreferences(`{"appearance":"dark","secret_store":"system","vault_lock_minutes":15,"display_limit_mib":10,"log_level":"info","highlight_limit_mib":2,"response_cache_mib":32}`)
			accepted = map[string]bool{}
			for _, text := range []string{"0", "1025", "abc", "", "1024", "5"} {
				accepted[text] = enterHighlightLimit(text)
			}
			preferencesLogLevel(-1, true)
		})
		want := map[string]bool{"0": false, "1025": false, "abc": false, "": false, "1024": true, "5": true}
		if !reflect.DeepEqual(accepted, want) {
			t.Errorf("accepted = %v", accepted)
		}
		if len(commands) != 1 || !strings.Contains(commands[0], `"highlight_limit_mib":5`) {
			t.Errorf("commands = %q", commands)
		}
	})

	t.Run("RSP-003/a body above the limit is shown without highlighting", func(t *testing.T) {
		text := `{"a": 1}`
		var highlighted [2]bool
		for idx, limit := range []int64{1 << 20, 4} {
			runOnUIThread(func() {
				SetHighlightLimit(limit)
				ShowResponse(`{"state":"ok","language":"json"}`, &textSource{text: text, limit: len(text)}, 0)
			})
			for loading := true; loading; {
				runOnUIThread(func() { loading = responseLoading() })
			}
			runOnUIThread(func() { highlighted[idx] = responseHighlighted() })
		}
		if !highlighted[0] || highlighted[1] {
			t.Errorf("highlighted = %v", highlighted)
		}
		runOnUIThread(func() { SetHighlightLimit(2 << 20) })
	})

	t.Run("RSP-034/the response shown follows a changed limit at once", func(t *testing.T) {
		text := `{"a": 1}`
		runOnUIThread(func() {
			SetHighlightLimit(4)
			ShowResponse(`{"state":"ok","language":"json"}`, &textSource{text: text, limit: len(text)}, 0)
		})
		for loading := true; loading; {
			runOnUIThread(func() { loading = responseLoading() })
		}
		var highlighted [3]bool
		runOnUIThread(func() {
			highlighted[0] = responseHighlighted()
			SetHighlightLimit(2 << 20)
			highlighted[1] = responseHighlighted()
			SetHighlightLimit(4)
			highlighted[2] = responseHighlighted()
			SetHighlightLimit(2 << 20)
		})
		if highlighted != [3]bool{false, true, false} {
			t.Errorf("highlighted before, after raising and after lowering the limit = %v", highlighted)
		}
	})
}

func TestHighlightingIsNoChange(t *testing.T) {
	var states []string
	runOnUIThread(func() {
		showMainWindow()
		handlers.EditorChanged = func(state string) { states = append(states, state) }
	})
	t.Cleanup(func() { runOnUIThread(func() { handlers.EditorChanged = nil }) })
	// The editor would report the body with \n instead of \r\n, which
	// differs from the stored body.
	show := func() {
		ShowRequest(`{"id":"r","name":"request","method":"POST","url":"{{base}}/x","body":{"type":"json","text":"{\r\n  \"a\": \"{{value}}\"\r\n}"}}`)
	}
	changes := []struct {
		name   string
		change func()
	}{
		{"the environments change", func() {
			SetEnvironments(`{"api":"a","environments":[{"id":"e","label":"live"}],"active":"e"}`)
		}},
		{"the size limit of highlighting changes", func() {
			SetHighlightLimit(4)
			SetHighlightLimit(2 << 20)
		}},
		{"the appearance changes", func() {
			SetAppearance("light")
			SetAppearance("dark")
		}},
	}
	for _, change := range changes {
		t.Run("WS-006/highlighting again when "+change.name+" does not report a change of the request", func(t *testing.T) {
			runOnUIThread(func() {
				show()
				states = nil
				change.change()
			})
			if len(states) != 0 {
				t.Errorf("reported %d changes, the last %s", len(states), states[len(states)-1])
			}
		})
	}
}

func TestRequestBodyHighlighting(t *testing.T) {
	expressions := regexp.MustCompile(`\{\{[^}]*\}\}`)
	runOnUIThread(func() {
		handlers.TemplateSpans = func(text string) string {
			var spans []string
			for _, match := range expressions.FindAllStringIndex(text, -1) {
				spans = append(spans, fmt.Sprintf(`{"start":%d,"length":%d,"kind":"expression"}`, match[0], match[1]-match[0]))
			}
			return "[" + strings.Join(spans, ",") + "]"
		}
	})
	t.Cleanup(func() { runOnUIThread(func() { handlers.TemplateSpans = nil }) })
	var colors []uint32
	runOnUIThread(func() { colors, _ = appearance() })
	key, str, number, literal := colors[12], colors[13], colors[14], colors[15]
	const jsonBody = `{"name": "x{{base.user}}", "count": 3}`
	const xmlBody = `<order id="7">{{base.user}}</order>`
	show := func(kind, text, chain string) {
		request := map[string]any{"id": "r", "name": "create", "method": "POST", "url": "/orders",
			"body": map[string]string{"type": kind, "text": text}, "chain": chain}
		encoded, _ := json.Marshal(request)
		runOnUIThread(func() {
			showMainWindow()
			ShowRequest(string(encoded))
		})
	}
	// colorsAt returns the colors at positions, 0 for a character without a
	// color of its own.
	colorsAt := func(positions ...int) []uint32 {
		var result []uint32
		runOnUIThread(func() {
			for _, position := range positions {
				color, _ := requestBodyColor(position)
				result = append(result, color)
			}
		})
		return result
	}
	// Positions in jsonBody: the key "name", the x in the string value, the
	// expression in it and the number 3.
	jsonPositions := []int{2, 10, 13, 36}
	jsonColors := []uint32{key, str, key, number}

	t.Run("HTTP-031/a JSON body is highlighted, expressions inside strings keep their highlighting", func(t *testing.T) {
		show("json", jsonBody, "")
		if got := colorsAt(jsonPositions...); !reflect.DeepEqual(got, jsonColors) {
			t.Errorf("colors %06x, want %06x", got, jsonColors)
		}
	})

	t.Run("HTTP-031/an XML body is highlighted", func(t *testing.T) {
		show("xml", xmlBody, "")
		// The tag, the attribute, its value and the expression.
		if got, want := colorsAt(1, 7, 10, 16), []uint32{key, literal, str, key}; !reflect.DeepEqual(got, want) {
			t.Errorf("colors %06x, want %06x", got, want)
		}
	})

	t.Run("HTTP-031/switching the body type changes the highlighting at once", func(t *testing.T) {
		show("json", jsonBody, "")
		var asText, asJSON []uint32
		runOnUIThread(func() { selectBodyType("text") })
		asText = colorsAt(jsonPositions...)
		runOnUIThread(func() { selectBodyType("json") })
		asJSON = colorsAt(jsonPositions...)
		if want := []uint32{0, 0, key, 0}; !reflect.DeepEqual(asText, want) || !reflect.DeepEqual(asJSON, jsonColors) {
			t.Errorf("as text %06x, as JSON %06x", asText, asJSON)
		}
	})

	t.Run("HTTP-031/a body above the size limit keeps only the highlighted expressions", func(t *testing.T) {
		runOnUIThread(func() { SetHighlightLimit(int64(len(jsonBody) - 1)) })
		show("json", jsonBody, "")
		above := colorsAt(jsonPositions...)
		runOnUIThread(func() { SetHighlightLimit(int64(len(jsonBody))) })
		at := colorsAt(jsonPositions...)
		runOnUIThread(func() { SetHighlightLimit(2 << 20) })
		if want := []uint32{0, 0, key, 0}; !reflect.DeepEqual(above, want) || !reflect.DeepEqual(at, jsonColors) {
			t.Errorf("above the limit %06x, at the limit %06x", above, at)
		}
	})

	t.Run("HTTP-031/a read-only request below a chain is highlighted as well", func(t *testing.T) {
		show("json", jsonBody, "Booking")
		if got := colorsAt(jsonPositions...); !reflect.DeepEqual(got, jsonColors) {
			t.Errorf("colors %06x, want %06x", got, jsonColors)
		}
		show("json", "{}", "")
	})
}

func TestResponseFoldState(t *testing.T) {
	// The fold regions of TestFolding, followed by 200 lines, so that the
	// view can scroll.
	lines := []string{`{`, `  "a": [`, `    {`, `      "b": 1`, `    },`, `    {`, `      "c": [`, `        2`, `      ]`, `    }`, `  ],`,
		`  "d": {`, `    "e": 3`, `  }`, `}`}
	for idx := range 200 {
		lines = append(lines, fmt.Sprintf("line %d", idx+15))
	}
	text := strings.Join(lines, "\n")
	folds := [][3]int64{{0, 14, 0}, {1, 10, 1}, {2, 4, 2}, {5, 9, 2}, {6, 8, 3}, {11, 13, 1}}
	var commands []string
	// The main window is shown once, because showing it again replaces the
	// response view with its retained views.
	runOnUIThread(func() {
		showMainWindow()
		handlers.Command = func(command string) { commands = append(commands, command) }
	})
	// reset shows no response and discards all retained views, so that every
	// case starts without them.
	reset := func() {
		runOnUIThread(func() {
			ShowResponse(`{"state":"none"}`, nil, 0)
			ForgetResponses(nil, true)
		})
	}
	t.Cleanup(func() {
		reset()
		runOnUIThread(func() { handlers.Command = nil })
	})
	wait := func() {
		for loading := true; loading; {
			runOnUIThread(func() { loading = responseLoading() })
		}
	}
	show := func(view string, key int64) {
		runOnUIThread(func() {
			ShowResponse(view, &textSource{text: text, limit: len(text), folds: folds}, key)
		})
		wait()
	}
	visible := func() string {
		var shown strings.Builder
		runOnUIThread(func() {
			for line := range 15 {
				shown.WriteString(map[bool]string{true: "+", false: "-"}[lineVisible(line)])
			}
		})
		return shown.String()
	}
	allChecked := func() bool {
		var all bool
		runOnUIThread(func() { all = viewAllChecked() })
		return all
	}
	// leave shows the response key with view all enabled and the fold
	// regions at lines 1 and 11 collapsed.
	leave := func(t *testing.T, key int64) {
		t.Helper()
		show(truncatedView, key)
		runOnUIThread(func() { setViewAll(true) })
		wait()
		runOnUIThread(func() {
			clickFold(11, false)
			clickFold(1, false)
		})
		if got := visible(); got != "++---------+--+" || !allChecked() {
			t.Fatalf("left with visible %s, view all %v", got, allChecked())
		}
	}
	const plain = `{"state":"ok","language":"json"}`

	t.Run("RSP-031/a response shown for the first time starts expanded with view all disabled", func(t *testing.T) {
		show(truncatedView, 1)
		if got := visible(); got != "+++++++++++++++" || allChecked() {
			t.Errorf("visible %s, view all %v", got, allChecked())
		}
		reset()
	})

	t.Run("RSP-038/a retained view is shown again with its fold regions and view all setting", func(t *testing.T) {
		leave(t, 1)
		show(plain, 2)
		if got := visible(); got != "+++++++++++++++" || allChecked() {
			t.Errorf("the other response is shown with visible %s, view all %v", got, allChecked())
		}
		show(truncatedView, 1)
		if got := visible(); got != "++---------+--+" || !allChecked() {
			t.Errorf("shown again with visible %s, view all %v", got, allChecked())
		}
		reset()
	})

	// Every way the bridge discards a retained view, while the response 2
	// is shown.
	discards := []struct {
		name    string
		discard func()
	}{
		{"the size of retained views is lowered", func() {
			SetResponseCacheLimit(0)
			SetResponseCacheLimit(32 << 20)
		}},
		{"the response gets a new one or its request is deleted", func() { ForgetResponses([]int64{1}, false) }},
		{"the workspace is closed", func() { ForgetResponses(nil, true) }},
		{"the appearance changes", func() {
			SetAppearance("light")
			SetAppearance("dark")
		}},
		{"the size limit of highlighting changes", func() {
			SetHighlightLimit(1 << 20)
			SetHighlightLimit(2 << 20)
		}},
	}
	for _, discard := range discards {
		t.Run("RSP-039/a view discarded because "+discard.name+" is shown again like for the first time", func(t *testing.T) {
			leave(t, 1)
			show(plain, 2)
			runOnUIThread(discard.discard)
			show(truncatedView, 1)
			if got := visible(); got != "+++++++++++++++" || allChecked() {
				t.Errorf("visible %s, view all %v", got, allChecked())
			}
			reset()
		})
	}

	t.Run("RSP-039/a view discarded while it is shown is shown again like for the first time", func(t *testing.T) {
		leave(t, 1)
		runOnUIThread(func() { ForgetResponses([]int64{1}, false) })
		show(plain, 2)
		show(truncatedView, 1)
		if got := visible(); got != "+++++++++++++++" || allChecked() {
			t.Errorf("visible %s, view all %v", got, allChecked())
		}
		reset()
	})

	t.Run("RSP-038/SRCH-009/a search keeps the fold regions of a retained view until the user changes it", func(t *testing.T) {
		runOnUIThread(func() { searchFor("text", "", false) })
		show(plain, 1)
		runOnUIThread(func() { clickFold(11, false) })
		show(plain, 2)
		runOnUIThread(func() {
			searchFor("text", "e", false)
			commands = nil
			ShowResponse(plain, &textSource{text: text, limit: len(text), folds: folds}, 1)
		})
		serial := func() int {
			var command struct{ State struct{ Serial int } }
			json.Unmarshal([]byte(commands[len(commands)-1]), &command)
			return command.State.Serial
		}
		var kept, expanded bool
		runOnUIThread(func() {
			ShowSearch(fmt.Sprintf(`{"serial":%d,"count":1,"folds":[11]}`, serial()), &matchResult{matches: [][4]int64{{12, 5, 12, 6}}})
			kept = !lineVisible(12)
			searchFor("text", "e", true)
			ShowSearch(fmt.Sprintf(`{"serial":%d,"count":1,"folds":[11]}`, serial()), &matchResult{matches: [][4]int64{{12, 5, 12, 6}}})
			expanded = lineVisible(12)
			searchFor("text", "", false)
		})
		if !kept || !expanded {
			t.Errorf("kept on showing %v, expanded after changing the search %v", kept, expanded)
		}
		reset()
	})
}

// truncatedView describes a JSON response whose body is shortened, so that
// view all is offered.
const truncatedView = `{"state":"ok","language":"json","truncated":true}`
