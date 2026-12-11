package main

import (
	"bytes"
	"errors"
	"image/png"
	"reflect"
	"strings"
	"testing"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/state"
)

// fakes replaces the functions main uses and records what main passes to
// them.
type fakes struct {
	saved        state.State
	settings     state.Settings
	loadError    error
	settingError error
	saveError    error
	// exitCode is returned by the user interface, which closes the window
	// with geometry and splitter first.
	exitCode int
	geometry []byte
	splitter []byte

	window   bridge.WindowState
	icon     []byte
	stored   []state.State
	exited   []int
	output   bytes.Buffer
	uiCalled int
}

// install replaces the functions main uses by the fakes until the test ends.
func (fake *fakes) install(t *testing.T) {
	t.Helper()
	originalLoad, originalSettings, originalSave := loadState, loadSettings, saveState
	originalUI, originalExit, originalStderr := runUI, exit, stderr
	t.Cleanup(func() {
		loadState, loadSettings, saveState = originalLoad, originalSettings, originalSave
		runUI, exit, stderr = originalUI, originalExit, originalStderr
	})
	loadState = func() (state.State, error) { return fake.saved, fake.loadError }
	loadSettings = func() (state.Settings, error) { return fake.settings, fake.settingError }
	saveState = func(current state.State) error {
		fake.stored = append(fake.stored, current)
		return fake.saveError
	}
	runUI = func(handlers bridge.Handlers, window bridge.WindowState, icon []byte) int {
		fake.uiCalled++
		fake.window, fake.icon = window, icon
		if fake.geometry != nil {
			handlers.WindowClosing(fake.geometry, fake.splitter)
		}
		return fake.exitCode
	}
	exit = func(code int) { fake.exited = append(fake.exited, code) }
	stderr = &fake.output
}

func TestStartup(t *testing.T) {
	t.Run("PLAT-009/PLAT-011/PLAT-014/the saved appearance, the window state, the images and the version reach the user interface", func(t *testing.T) {
		fake := &fakes{
			saved:    state.State{WindowGeometry: []byte("geometry"), SplitterState: []byte("splitter")},
			settings: state.Settings{Appearance: state.AppearanceLight, ShowSplash: true},
		}
		fake.install(t)
		main()
		want := bridge.WindowState{Geometry: []byte("geometry"), SplitterState: []byte("splitter"), Appearance: state.AppearanceLight,
			HighlightLimit: 2 << 20, ResponseCacheLimit: 32 << 20, Splash: splash, ShowSplash: true, AboutImage: about, Version: "dev"}
		if fake.uiCalled != 1 || !reflect.DeepEqual(fake.window, want) {
			t.Errorf("window = %+v, user interface run %d times", fake.window, fake.uiCalled)
		}
		if !bytes.Equal(fake.icon, icon) || fake.output.Len() != 0 {
			t.Errorf("icon of %d bytes, output %q", len(fake.icon), fake.output.String())
		}
	})

	t.Run("WS-022/the state is saved when the window closes", func(t *testing.T) {
		fake := &fakes{geometry: []byte("closed geometry"), splitter: []byte("closed splitter")}
		fake.install(t)
		main()
		if len(fake.stored) != 1 || string(fake.stored[0].WindowGeometry) != "closed geometry" ||
			string(fake.stored[0].SplitterState) != "closed splitter" {
			t.Errorf("stored = %+v", fake.stored)
		}
	})

	t.Run("the exit code of the user interface ends the process", func(t *testing.T) {
		fake := &fakes{exitCode: 3}
		fake.install(t)
		main()
		if !reflect.DeepEqual(fake.exited, []int{3}) {
			t.Errorf("exited = %v", fake.exited)
		}
	})

	t.Run("errors loading the state or the settings are reported and the client starts", func(t *testing.T) {
		fake := &fakes{loadError: errors.New("state broken"), settingError: errors.New("settings broken")}
		fake.install(t)
		main()
		output := fake.output.String()
		if !strings.Contains(output, "alviss: state broken\n") || !strings.Contains(output, "alviss: settings broken\n") {
			t.Errorf("output = %q", output)
		}
		if fake.uiCalled != 1 || len(fake.stored) != 1 || !reflect.DeepEqual(fake.exited, []int{0}) {
			t.Errorf("user interface run %d times, stored %d, exited %v", fake.uiCalled, len(fake.stored), fake.exited)
		}
	})

	t.Run("an error saving the state is reported and does not change the exit code", func(t *testing.T) {
		fake := &fakes{saveError: errors.New("disk full"), exitCode: 2}
		fake.install(t)
		main()
		if fake.output.String() != "alviss: disk full\n" || !reflect.DeepEqual(fake.exited, []int{2}) {
			t.Errorf("output = %q, exited %v", fake.output.String(), fake.exited)
		}
	})

	t.Run("the version is dev unless set at build time", func(t *testing.T) {
		if version != "dev" {
			t.Errorf("version = %q", version)
		}
	})

	t.Run("PLAT-011/PLAT-014/the embedded icon and images are PNG images", func(t *testing.T) {
		for name, image := range map[string][]byte{"icon": icon, "splash": splash, "about": about} {
			if _, err := png.Decode(bytes.NewReader(image)); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}
