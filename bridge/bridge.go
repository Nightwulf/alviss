// Package bridge is the flat C interface between the Go core and the Qt 6
// user interface.
//
// The package requires that the main goroutine is locked to the main OS
// thread before Run is called. Every program using it, including test
// binaries, must call runtime.LockOSThread in an init function.
package bridge

// #cgo CXXFLAGS: -std=c++17
// #cgo pkg-config: Qt6Widgets
// #include <stdlib.h>
// #include "bridge.h"
import "C"

import (
	"runtime/cgo"
	"sync/atomic"
	"unsafe"
)

var (
	started atomic.Bool
	// handlers is set by Run before the event loop starts and read only on
	// the UI thread afterwards.
	handlers Handlers
)

// Handlers receive the user's actions. They are called on the UI thread and
// must return immediately.
type Handlers struct {
	// SendRequested receives the editor state as JSON, as described at
	// bridge_show_main_window in bridge.h.
	SendRequested func(editorState string)
	// CancelRequested is called when the user cancels the running request.
	CancelRequested func()
}

// Run creates the application, shows the main window and blocks until the
// last window is closed. It returns the exit code of the event loop. Run must
// be called from the main goroutine, which must have been locked to the main
// OS thread by calling runtime.LockOSThread in an init function.
func Run(eventHandlers Handlers) int {
	handlers = eventHandlers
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

// SetSending switches the request editor between the idle and the sending
// state. It must be called on the UI thread.
func SetSending(sending bool) {
	value := C.int(0)
	if sending {
		value = 1
	}
	C.bridge_set_sending(value)
}

// ShowResponse shows a response, given as JSON as described at
// bridge_show_response in bridge.h. It must be called on the UI thread.
func ShowResponse(responseView string) {
	C.bridge_show_response(stringData(responseView), C.size_t(len(responseView)))
}

// DecodeText converts data from the named character set to UTF-8. It reports
// false if the character set is unknown. It may be called from any goroutine.
func DecodeText(charset string, data []byte) (string, bool) {
	name := C.CString(charset)
	defer C.free(unsafe.Pointer(name))
	var dataPointer *C.char
	if len(data) > 0 {
		dataPointer = (*C.char)(unsafe.Pointer(&data[0]))
	}
	var resultLength C.size_t
	result := C.bridge_decode_text(name, dataPointer, C.size_t(len(data)), &resultLength)
	if result == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(result))
	return C.GoStringN(result, C.int(resultLength)), true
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

// bridgeSendRequested copies the editor state, which belongs to the bridge,
// and passes it to the SendRequested handler. It is called on the UI thread.
//
//export bridgeSendRequested
func bridgeSendRequested(data *C.char, length C.size_t) {
	editorState := C.GoStringN(data, C.int(length))
	if handlers.SendRequested != nil {
		handlers.SendRequested(editorState)
	}
}

// bridgeCancelRequested passes the cancellation to the CancelRequested
// handler. It is called on the UI thread.
//
//export bridgeCancelRequested
func bridgeCancelRequested() {
	if handlers.CancelRequested != nil {
		handlers.CancelRequested()
	}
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

// measureMainWindow returns the column widths of a main window of the given
// size right after it has been shown. It must be called on the UI thread.
func measureMainWindow(width, height int) [3]int {
	var sizes [3]C.int
	C.bridge_measure_main_window(C.int(width), C.int(height), &sizes[0], C.int(len(sizes)))
	return [3]int{int(sizes[0]), int(sizes[1]), int(sizes[2])}
}

// stringData returns a pointer to the bytes of text for the duration of a C
// call. The C side must not keep it.
func stringData(text string) *C.char {
	if len(text) == 0 {
		return nil
	}
	return (*C.char)(unsafe.Pointer(unsafe.StringData(text)))
}
