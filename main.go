// Alviss is a native desktop client for REST and RESTful APIs.
package main

import (
	_ "embed"
	"fmt"
	"os"
	"runtime"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/state"
	"nightwulf.org/alviss/transport"
	"nightwulf.org/alviss/ui"
)

// icon is the application icon shown for every window.
//
//go:embed media/alviss.png
var icon []byte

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
	settings, err := state.LoadSettings()
	if err != nil {
		fmt.Fprintln(os.Stderr, "alviss:", err)
	}
	presenter := ui.NewPresenter(transport.NewClient(version), saved, settings)
	exitCode := bridge.Run(presenter.Handlers(), presenter.WindowState(), icon)
	if err := state.Save(presenter.Shutdown()); err != nil {
		fmt.Fprintln(os.Stderr, "alviss:", err)
	}
	os.Exit(exitCode)
}
