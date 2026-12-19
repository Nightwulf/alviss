// Package state stores the per-user state in the standard directories
// (PLAT-006).
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"nightwulf.org/alviss/store"
)

const fileName = "state.json"

// ErrNoHome reports that the home directory is unknown.
var ErrNoHome = errors.New("the home directory is unknown")

// State is the content of the state file.
type State struct {
	// WindowGeometry and SplitterState are opaque data of the user interface.
	WindowGeometry []byte `json:"window_geometry,omitempty"`
	SplitterState  []byte `json:"splitter_state,omitempty"`
	// ExpandedNodes maps a workspace file to the expanded nodes of its tree.
	ExpandedNodes map[string][]string `json:"expanded_nodes,omitempty"`
	// ActiveEnvironments maps a workspace file to the active environment of each
	// API (ENV-007).
	ActiveEnvironments map[string]map[string]string `json:"active_environments,omitempty"`
	// LastWorkspace is the workspace open at the last exit, or empty (WS-022).
	LastWorkspace string `json:"last_workspace,omitempty"`
}

// ConfigDir returns the configuration directory (PLAT-006).
func ConfigDir() (string, error) {
	return platformDir("XDG_CONFIG_HOME", ".config")
}

// StateDir returns the directory of the state and retained responses
// (PLAT-006).
func StateDir() (string, error) {
	return platformDir("XDG_STATE_HOME", filepath.Join(".local", "state"))
}

// Load reads the state file. A missing state file yields an empty state.
func Load() (State, error) {
	directory, err := StateDir()
	if err != nil {
		return State{}, err
	}
	data, err := os.ReadFile(filepath.Join(directory, fileName))
	if errors.Is(err, os.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	var loaded State
	if err := json.Unmarshal(data, &loaded); err != nil {
		return State{}, fmt.Errorf("state file %s: %w", filepath.Join(directory, fileName), err)
	}
	return loaded, nil
}

// Save writes the state file readable by the user only.
func Save(current State) error {
	directory, err := StateDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		// not testable: State holds only plain data, whose encoding cannot
		// fail.
		return err
	}
	return store.WriteFile(filepath.Join(directory, fileName), append(data, '\n'), 0o600)
}

func platformDir(variable, fallback string) (string, error) {
	if runtime.GOOS == "darwin" {
		// not testable on Linux, where the tests run: the macOS directory.
		home, err := homeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Application Support", "Alviss"), nil
	}
	// Relative paths are ignored as by the XDG specification.
	if base := os.Getenv(variable); filepath.IsAbs(base) {
		return filepath.Join(base, "alviss"), nil
	}
	home, err := homeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, fallback, "alviss"), nil
}

func homeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", ErrNoHome
	}
	return home, nil
}
