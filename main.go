// Alviss is a native desktop client for REST and RESTful APIs.
package main

import (
	"os"
	"runtime"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/transport"
	"nightwulf.org/alviss/ui"
)

// version is the version of Alviss. Release builds set it with
// -ldflags "-X main.version=<version>".
var version = "dev"

func init() {
	runtime.LockOSThread()
}

func main() {
	presenter := ui.NewRequestPresenter(transport.NewClient(version))
	os.Exit(bridge.Run(bridge.Handlers{
		SendRequested:   presenter.Send,
		CancelRequested: presenter.Cancel,
	}))
}
