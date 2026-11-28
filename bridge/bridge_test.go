package bridge

import (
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

	configuredStyle = "windows"
)

// flatTree is a tree source with many top-level scalars.
type flatTree struct {
	count int64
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
	element := `{"id":123456,"name":"element name","tags":["alpha","beta"],"price":12.5},`
	count := largeBodySize / len(element)
	body := "[" + strings.Repeat(element, count-1) + strings.TrimSuffix(element, ",") + "]"
	prettyElement := "  {\n    \"id\": 123456,\n    \"name\": \"element name\",\n    \"tags\": [\n      \"alpha\",\n      \"beta\"\n    ],\n    \"price\": 12.5\n  },\n"
	pretty := "[\n" + strings.Repeat(prettyElement, count) + "]"
	view := `{"state":"ok","status":200,"reason":"OK","language":"json"}`

	runOnUIThread(showMainWindow)
	var showDuration time.Duration
	runOnUIThread(func() {
		started := time.Now()
		ShowResponse(view, body, pretty, &flatTree{count: int64(count)})
		showDuration = time.Since(started)
	})

	// Only the responsiveness of the UI thread while loading matters, not how
	// long loading takes, so the UI thread is observed for a fixed period.
	started := time.Now()
	maxDelay := time.Duration(0)
	loading := true
	for loading && time.Since(started) < observationPeriod {
		sent := time.Now()
		runOnUIThread(func() { loading = responseLoading() })
		maxDelay = max(maxDelay, time.Since(sent))
		time.Sleep(5 * time.Millisecond)
	}
	// An empty response stops loading the large one.
	runOnUIThread(func() { ShowResponse(view, "", "", nil) })
	test.Logf("%d MiB body: shown in %v, observed for %v, still loading %v, longest UI thread delay %v",
		len(body)>>20, showDuration, time.Since(started), loading, maxDelay)
	if showDuration > freezeLimit {
		test.Errorf("showing the response blocked the UI thread for %v, want at most %v", showDuration, freezeLimit)
	}
	if maxDelay > freezeLimit {
		test.Errorf("the UI thread was blocked for %v while loading, want at most %v", maxDelay, freezeLimit)
	}
}

func (tree *flatTree) ChildCount(parent int64) int64 {
	if parent == -1 {
		return tree.count
	}
	return 0
}

func (tree *flatTree) Children(parent, first, count int64) []TreeNode {
	var nodes []TreeNode
	for id := first; id < min(first+count, tree.ChildCount(parent)); id++ {
		nodes = append(nodes, TreeNode{ID: id, Label: fmt.Sprint(id), Value: "1", Kind: KindNumber})
	}
	return nodes
}

func (tree *flatTree) Path(node int64) string {
	return fmt.Sprintf("$[%d]", node)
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
