// Package bridge is the flat C interface between the Go core and the Qt 6
// user interface.
//
// The package requires that the main goroutine is locked to the main OS
// thread before Run is called. Every program using it, including test
// binaries, must call runtime.LockOSThread in an init function.
package bridge

// #cgo CXXFLAGS: -std=c++17
// #cgo pkg-config: Qt6Widgets
// #include "bridge.h"
import "C"

import (
	"runtime/cgo"
	"sync/atomic"
)

var started atomic.Bool

// Run creates the application, shows the main window and blocks until the
// last window is closed. It returns the exit code of the event loop. Run must
// be called from the main goroutine, which must have been locked to the main
// OS thread by calling runtime.LockOSThread in an init function.
func Run() int {
	startApplication()
	C.bridge_show_main_window()
	return exec()
}

// Dispatch schedules task to run on the UI thread and returns immediately. It
// is the only way for a goroutine to reach the user interface and may be
// called from any goroutine. Tasks dispatched from one goroutine run in the
// order of dispatch. A task must return quickly and must not block. Dispatch
// panics if the application has not been created yet.
func Dispatch(task func()) {
	if !started.Load() {
		panic("bridge: Dispatch called before the application was created")
	}
	C.bridge_dispatch(C.uintptr_t(cgo.NewHandle(task)))
}

// bridgeRunTask runs and releases the task referenced by handle. The bridge
// calls it on the UI thread exactly once for every handle passed to
// bridge_dispatch, which transfers ownership of handle back to Go.
//
//export bridgeRunTask
func bridgeRunTask(handle C.uintptr_t) {
	taskHandle := cgo.Handle(handle)
	task := taskHandle.Value().(func())
	taskHandle.Delete()
	task()
}

func startApplication() {
	C.bridge_init()
	started.Store(true)
}

func exec() int {
	return int(C.bridge_exec())
}

func quit(exitCode int) {
	C.bridge_quit(C.int(exitCode))
}

func onUIThread() bool {
	return C.bridge_on_ui_thread() != 0
}
