// Package bridge is the flat C interface between the Go core and the Qt 6
// user interface.
package bridge

// #cgo CXXFLAGS: -std=c++17
// #cgo pkg-config: Qt6Widgets
// #include "bridge.h"
import "C"

import "runtime"

func init() {
	runtime.LockOSThread()
}

// Run creates the application, shows the main window and blocks until the
// last window is closed. It returns the exit code of the event loop. Run must
// be called from the main goroutine.
func Run() int {
	return int(C.bridge_run())
}
