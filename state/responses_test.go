package state

import (
	"os"
	"path/filepath"
	"testing"

	"nightwulf.org/alviss/model"
)

const (
	testWorkspace = model.ULID("01JDX3K7Q4N9V8R2T6W5Y1Z0AB")
	testRequest   = model.ULID("01JDX3K7Q4N9V8R2T6W5Y1Z0AC")
)

func TestResponses(t *testing.T) {
	t.Run("MET-007/MET-008/a response is kept with restrictive permissions and read again", func(t *testing.T) {
		directory := filepath.Join(t.TempDir(), "responses")
		responses := NewResponses(directory)
		if err := responses.Save(testWorkspace, testRequest, []byte(`{"status":200}`), []byte("body")); err != nil {
			t.Fatal(err)
		}
		description, body, found, err := responses.Load(testWorkspace, testRequest)
		if err != nil || !found || string(description) != `{"status":200}` || string(body) != "body" {
			t.Errorf("Load() = %q, %q, %v, %v", description, body, found, err)
		}
		for path, want := range map[string]os.FileMode{
			directory: 0o700,
			filepath.Join(directory, string(testWorkspace)):                              0o700,
			filepath.Join(directory, string(testWorkspace), string(testRequest)+".json"): 0o600,
			filepath.Join(directory, string(testWorkspace), string(testRequest)+".body"): 0o600,
		} {
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
				t.Errorf("%s: mode = %v, %v, want %v", path, info.Mode().Perm(), err, want)
			}
		}
	})

	t.Run("MET-011/a request without retained response has none", func(t *testing.T) {
		responses := NewResponses(t.TempDir())
		if _, _, found, err := responses.Load(testWorkspace, testRequest); found || err != nil {
			t.Errorf("Load() = %v, %v", found, err)
		}
		responses.Save(testWorkspace, testRequest, []byte("{}"), nil)
		os.Remove(filepath.Join(responses.workspaceDirectory(testWorkspace), string(testRequest)+".body"))
		if _, _, found, err := responses.Load(testWorkspace, testRequest); found || err != nil {
			t.Errorf("Load() without body = %v, %v", found, err)
		}
	})

	t.Run("MET-010/deleted requests lose their retained responses, missing ones are no error", func(t *testing.T) {
		responses := NewResponses(t.TempDir())
		responses.Save(testWorkspace, testRequest, []byte("{}"), []byte("x"))
		if err := responses.Delete(testWorkspace, []model.ULID{testRequest, "01JDX3K7Q4N9V8R2T6W5Y1Z0AD"}); err != nil {
			t.Fatal(err)
		}
		if _, _, found, _ := responses.Load(testWorkspace, testRequest); found {
			t.Error("the response is still retained")
		}
	})

	t.Run("MET-008/files that cannot be written, read or removed are reported", func(t *testing.T) {
		blocked := filepath.Join(t.TempDir(), "file")
		os.WriteFile(blocked, nil, 0o600)
		if err := NewResponses(blocked).Save(testWorkspace, testRequest, nil, nil); err == nil {
			t.Error("Save() below a file succeeded")
		}
		responses := NewResponses(t.TempDir())
		directory := responses.workspaceDirectory(testWorkspace)
		os.MkdirAll(filepath.Join(directory, string(testRequest)+".body"), 0o700)
		if err := responses.Save(testWorkspace, testRequest, nil, nil); err == nil {
			t.Error("Save() over a directory succeeded")
		}
		os.WriteFile(filepath.Join(directory, string(testRequest)+".json"), nil, 0o600)
		if _, _, _, err := responses.Load(testWorkspace, testRequest); err == nil {
			t.Error("Load() of a directory body succeeded")
		}
		os.WriteFile(filepath.Join(directory, "x"), nil, 0o600)
		os.Remove(filepath.Join(directory, string(testRequest)+".json"))
		os.MkdirAll(filepath.Join(directory, string(testRequest)+".json", "inner"), 0o700)
		if _, _, _, err := responses.Load(testWorkspace, testRequest); err == nil {
			t.Error("Load() of a directory description succeeded")
		}
		if err := responses.Delete(testWorkspace, []model.ULID{testRequest}); err == nil {
			t.Error("Delete() of a non-empty directory succeeded")
		}
	})

	t.Run("PLAT-006/retained responses live in the state directory", func(t *testing.T) {
		base := t.TempDir()
		t.Setenv("XDG_STATE_HOME", base)
		responses, err := DefaultResponses()
		if err != nil || responses.directory != filepath.Join(base, "alviss", "responses") {
			t.Errorf("DefaultResponses() = %+v, %v", responses, err)
		}
		t.Setenv("XDG_STATE_HOME", "")
		t.Setenv("HOME", "")
		if _, err := DefaultResponses(); err == nil {
			t.Error("DefaultResponses() without home succeeded")
		}
	})
}
