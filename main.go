// Alviss is a native desktop client for REST and RESTful APIs.
package main

import (
	"fmt"
	"os"
	"runtime"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/state"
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
	saved, err := state.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "alviss:", err)
	}
	presenter := ui.NewPresenter(transport.NewClient(version), saved)
	exitCode := bridge.Run(presenter.Handlers(), presenter.WindowState())
	if err := state.Save(presenter.Shutdown()); err != nil {
		fmt.Fprintln(os.Stderr, "alviss:", err)
	}
	os.Exit(exitCode)
}
