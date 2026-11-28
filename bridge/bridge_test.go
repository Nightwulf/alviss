package bridge

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"sync"
	"testing"
)

const (
	goroutineCount    = 50
	tasksPerGoroutine = 200
)

func init() {
	runtime.LockOSThread()
}

func TestMain(suite *testing.M) {
	os.Setenv("QT_QPA_PLATFORM", "offscreen")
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

func runOnUIThread(task func()) {
	done := make(chan struct{})
	Dispatch(func() {
		task()
		close(done)
	})
	<-done
}
