package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	base, err := os.MkdirTemp("", "alviss-ui-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("HOME", base)
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	os.Setenv("XDG_STATE_HOME", filepath.Join(base, "state"))
	code := m.Run()
	os.RemoveAll(base)
	os.Exit(code)
}
