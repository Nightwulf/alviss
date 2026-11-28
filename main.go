// Alviss is a native desktop client for REST and RESTful APIs.
package main

import (
	"os"
	"runtime"

	"nightwulf.org/alviss/bridge"
)

func init() {
	runtime.LockOSThread()
}

func main() {
	os.Exit(bridge.Run())
}
