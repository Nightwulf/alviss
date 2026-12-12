package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMain runs the tests with a home, configuration and state directory of
// their own, so that no test reads or changes the settings, the state, the
// log or the retained responses of the user, for example by accepting the
// preferences. Tests that need other directories set them with t.Setenv.
func TestMain(m *testing.M) {
	base, err := os.MkdirTemp("", "alviss-ui-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// HOME covers macOS, where the directories lie below the home directory.
	os.Setenv("HOME", base)
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	os.Setenv("XDG_STATE_HOME", filepath.Join(base, "state"))
	code := m.Run()
	os.RemoveAll(base)
	os.Exit(code)
}
