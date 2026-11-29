// Package state stores the per-user state of the user interface outside the
// workspace, in the platform's standard directories (PLAT-006).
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

// ErrNoHome reports that the home directory, needed for the standard
// directories, is unknown.
var ErrNoHome = errors.New("the home directory is unknown")

// State is the content of the state file.
type State struct {
	// WindowGeometry and SplitterState are opaque data of the user interface.
	WindowGeometry []byte `json:"window_geometry,omitempty"`
	SplitterState  []byte `json:"splitter_state,omitempty"`
	// ExpandedNodes maps the path of a workspace file to the identifiers of
	// the expanded nodes of its workspace tree.
	ExpandedNodes map[string][]string `json:"expanded_nodes,omitempty"`
	// ActiveEnvironments maps the path of a workspace file to a map from the
	// identifier of each API to the identifier of its active environment
	// (ENV-007).
	ActiveEnvironments map[string]map[string]string `json:"active_environments,omitempty"`
	// LastWorkspace is the path of the workspace that was open when the
	// client was last closed, or empty (WS-022).
	LastWorkspace string `json:"last_workspace,omitempty"`
}

// ConfigDir returns the directory for configuration: $XDG_CONFIG_HOME/alviss
// on Linux, falling back to ~/.config/alviss, and
// ~/Library/Application Support/Alviss on macOS.
func ConfigDir() (string, error) {
	return platformDir("XDG_CONFIG_HOME", ".config")
}

// StateDir returns the directory for the state file and retained responses:
// $XDG_STATE_HOME/alviss on Linux, falling back to ~/.local/state/alviss, and
// ~/Library/Application Support/Alviss on macOS.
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

// Save writes the state file. The directory is created with mode 0700 and
// the file with mode 0600, because the state belongs to the user alone.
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
	// The XDG Base Directory Specification requires absolute paths and
	// ignores relative ones.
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
