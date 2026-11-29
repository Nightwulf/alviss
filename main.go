// Alviss is a native desktop client for REST and RESTful APIs.
package main

import (
	_ "embed"
	"fmt"
	"io"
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

// The functions and the error output main uses. Tests replace them.
var (
	loadState              = state.Load
	loadSettings           = state.LoadSettings
	saveState              = state.Save
	runUI                  = bridge.Run
	exit                   = os.Exit
	stderr       io.Writer = os.Stderr
)

func init() {
	runtime.LockOSThread()
}

func main() {
	saved, err := loadState()
	if err != nil {
		fmt.Fprintln(stderr, "alviss:", err)
	}
	settings, err := loadSettings()
	if err != nil {
		fmt.Fprintln(stderr, "alviss:", err)
	}
	presenter := ui.NewPresenter(transport.NewClient(version), saved, settings)
	exitCode := runUI(presenter.Handlers(), presenter.WindowState(), icon)
	if err := saveState(presenter.Shutdown()); err != nil {
		fmt.Fprintln(stderr, "alviss:", err)
	}
	exit(exitCode)
}
