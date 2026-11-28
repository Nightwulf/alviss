package bridge

import (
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
