package state

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestDirectories(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("the XDG variables apply to Linux only")
	}
	cases := []struct {
		name      string
		configEnv string
		stateEnv  string
		config    string
		state     string
	}{
		{"PLAT-006/XDG_CONFIG_HOME and XDG_STATE_HOME are respected", "/xdg/config", "/xdg/state", "/xdg/config/alviss", "/xdg/state/alviss"},
		{"PLAT-006/the standard fallbacks apply when the variables are unset", "", "", "/home/tester/.config/alviss", "/home/tester/.local/state/alviss"},
		{"PLAT-006/relative paths in the variables are ignored", "relative", "relative", "/home/tester/.config/alviss", "/home/tester/.local/state/alviss"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("HOME", "/home/tester")
			t.Setenv("XDG_CONFIG_HOME", testCase.configEnv)
			t.Setenv("XDG_STATE_HOME", testCase.stateEnv)
			config, err := ConfigDir()
			if err != nil || config != testCase.config {
				t.Errorf("ConfigDir() = %q, %v, want %q", config, err, testCase.config)
			}
			state, err := StateDir()
			if err != nil || state != testCase.state {
				t.Errorf("StateDir() = %q, %v, want %q", state, err, testCase.state)
			}
		})
	}
}

func TestLoadAndSave(t *testing.T) {
	t.Run("PLAT-006/ENV-007/the state file is kept in the state directory", func(t *testing.T) {
		base := t.TempDir()
		t.Setenv("HOME", base)
		t.Setenv("XDG_STATE_HOME", filepath.Join(base, "state"))
		empty, err := Load()
		if err != nil || !reflect.DeepEqual(empty, State{}) {
			t.Fatalf("Load() without file = %+v, %v", empty, err)
		}
		saved := State{
			WindowGeometry: []byte{1, 2, 3},
			SplitterState:  []byte{4, 5},
			ExpandedNodes:  map[string][]string{"/work/apis.json": {"01JDX3K7Q4N9V8R2T6W5Y1Z0AC"}},
			ActiveEnvironments: map[string]map[string]string{
				"/work/apis.json": {"01JDX3K7Q4N9V8R2T6W5Y1Z0AC": "01JDX3K7Q4N9V8R2T6W5Y1Z0AG"},
			},
		}
		if err := Save(saved); err != nil {
			t.Fatal(err)
		}
		loaded, err := Load()
		if err != nil || !reflect.DeepEqual(loaded, saved) {
			t.Errorf("Load() = %+v, %v, want %+v", loaded, err, saved)
		}
		directory, _ := StateDir()
		if info, err := os.Stat(directory); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("state directory mode = %v, %v, want 0700", info.Mode().Perm(), err)
		}
		if info, err := os.Stat(filepath.Join(directory, fileName)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("state file mode = %v, %v, want 0600", info.Mode().Perm(), err)
		}
	})
}
