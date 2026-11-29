package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nightwulf.org/alviss/model"
)

func TestCommandErrors(t *testing.T) {
	t.Run("an invalid command is reported", func(t *testing.T) {
		presenter, screen := newTestPresenter(t)
		presenter.Command("not json")
		if len(screen.messages) != 1 {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("WS-004/changes without workspace are ignored", func(t *testing.T) {
		presenter, screen := newTestPresenter(t)
		for _, command := range []string{
			`{"command":"save"}`,
			`{"command":"rename","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","name":"x"}`,
			`{"command":"new_api","name":"x"}`,
			`{"command":"delete","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV"}`,
			`{"command":"move","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","position":0}`,
			`{"command":"edit_group","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","state":{}}`,
			`{"command":"choose_file","target":"binary","path":"/tmp/file"}`,
		} {
			presenter.Command(command)
		}
		presenter.EditorChanged(editorJSON("GET", "/", ""))
		if len(screen.messages) != 0 || len(screen.questions) != 0 || len(screen.snapshots) != 0 {
			t.Errorf("messages = %v, questions = %v", screen.messages, screen.questions)
		}
	})

	t.Run("ORG-001/creating elements reports what is missing or wrong", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		presenter.Command(`{"command":"new_group","name":"group"}`)
		presenter.Command(`{"command":"new_api","name":""}`)
		presenter.Command(`{"command":"new_api","name":"API"}`)
		presenter.Command(`{"command":"new_group","name":""}`)
		presenter.Command(`{"command":"new_request","name":""}`)
		want := []string{"Create an API first.", "Enter a name.", "Enter a name.", "Enter a name."}
		if strings.Join(screen.messages, "|") != strings.Join(want, "|") {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("ORG-001/a new element is created next to a selected request, else in the last API", func(t *testing.T) {
		presenter, _, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "first")
		presenter.Command(`{"command":"new_request","name":"second","id":"` + string(requestID) + `"}`)
		presenter.Command(`{"command":"new_request","name":"third"}`)
		api := presenter.workspace.APIs[0]
		if len(api.Items) != 3 {
			t.Errorf("items = %d", len(api.Items))
		}
	})

	t.Run("ORG-006/an invalid move and a failing change are reported", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "request")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_group","name":"group","id":"` + string(api.ID) + `"}`)
		group := presenter.selected
		presenter.Command(`{"command":"move","id":"` + string(group) + `","parent":"` + string(group) + `","position":0}`)
		presenter.Command(`{"command":"rename_environment","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","name":"x"}`)
		if len(screen.messages) != 2 || screen.messages[0] != "The element cannot be moved there." {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("ORG-006/APIs are moved to the top level without inheritance report", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		presenter.Command(`{"command":"new_api","name":"first"}`)
		presenter.Command(`{"command":"new_api","name":"second"}`)
		second := presenter.workspace.APIs[1]
		presenter.Command(`{"command":"move","id":"` + string(second.ID) + `","position":0}`)
		if presenter.workspace.APIs[0] != second || len(screen.messages) != 0 {
			t.Errorf("first API = %s, messages = %v", presenter.workspace.APIs[0].Name, screen.messages)
		}
	})

	t.Run("ORG-008/moving within an API reports nothing", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "request")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_group","name":"group","id":"` + string(api.ID) + `"}`)
		presenter.Command(`{"command":"move","id":"` + string(requestID) + `","parent":"` + string(presenter.selected) + `","position":0}`)
		if len(screen.messages) != 0 {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("ORG-008/changed headers and settings are reported", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		presenter.Command(`{"command":"new_api","name":"Other"}`)
		settings := model.DefaultSettings()
		settings.TimeoutMS++
		presenter.workspace.APIs[0].Values = model.NewTracked(model.APIValues{Settings: settings,
			Headers: []model.Header{{Name: "X-A", Value: "1", Enabled: true}}})
		other := presenter.workspace.APIs[1]
		presenter.Command(`{"command":"move","id":"` + string(requestID) + `","parent":"` + string(other.ID) + `","position":0}`)
		if len(screen.messages) == 0 || !strings.Contains(screen.messages[len(screen.messages)-1], "headers, settings") {
			t.Errorf("messages = %v", screen.messages)
		}
	})
}

func TestDeleteDeclined(t *testing.T) {
	t.Run("ORG-011/a declined deletion keeps the element", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "request")
		screen.answer = false
		presenter.Command(`{"command":"delete","id":"` + string(requestID) + `"}`)
		if len(screen.questions) != 1 || presenter.workspace.Request(requestID) == nil {
			t.Errorf("questions = %v", screen.questions)
		}
	})
}

func TestEditorInput(t *testing.T) {
	t.Run("WS-005/editor states without request or in invalid form are ignored", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "request")
		request := presenter.workspace.Request(presenter.selected)
		presenter.EditorChanged("not json")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"select","id":"` + string(api.ID) + `"}`)
		presenter.EditorChanged(editorJSON("POST", "/changed", ""))
		presenter.Command(`{"command":"edit_group","id":"` + string(request.ID) + `","state":{}}`)
		if request.Modified() || len(screen.composed) != 0 {
			t.Errorf("request modified = %v, composed = %v", request.Modified(), screen.composed)
		}
	})

	t.Run("HTTP-005/a chosen file becomes a file part, other targets are ignored", func(t *testing.T) {
		presenter, _, path := newOpenPresenter(t)
		addRequest(t, presenter, "upload")
		state, _ := json.Marshal(editorState{Method: "POST", Body: bodyState{Type: model.BodyMultipart, Parts: []partRow{{Name: "file", Kind: model.PartText, Value: "x"}}}})
		presenter.EditorChanged(string(state))
		file := filepath.Join(filepath.Dir(path), "upload.bin")
		presenter.Command(`{"command":"choose_file","target":"binary","path":"` + file + `"}`)
		presenter.Command(`{"command":"choose_file","target":"part","position":0,"path":"` + file + `"}`)
		part := presenter.workspace.Request(presenter.selected).Values.Working().Body.Parts[0]
		if part.Kind != model.PartFile || part.Path != "upload.bin" || part.Value != "" {
			t.Errorf("part = %+v", part)
		}
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"select","id":"` + string(api.ID) + `"}`)
		presenter.Command(`{"command":"choose_file","target":"part","position":0,"path":"` + file + `"}`)
	})
}

func TestWorkspaceFiles(t *testing.T) {
	t.Run("WS-001/a workspace that cannot be created is reported and closed", func(t *testing.T) {
		presenter, screen := newTestPresenter(t)
		path := filepath.Join(t.TempDir(), "missing", "workspace.json")
		presenter.Command(`{"command":"new_workspace","path":"` + path + `"}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		if !strings.Contains(screen.messages[0], "cannot be created") || presenter.workspace != nil {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("WS-001/WS-013/results for a workspace closed meanwhile are dropped", func(t *testing.T) {
		presenter, screen := newTestPresenter(t)
		directory := t.TempDir()
		presenter.Command(`{"command":"new_workspace","path":"` + filepath.Join(directory, "first.json") + `"}`)
		presenter.Command(`{"command":"close_workspace"}`)
		(<-screen.tasks)()
		presenter.Command(`{"command":"open_workspace","path":"` + filepath.Join(directory, "first.json") + `"}`)
		presenter.Command(`{"command":"close_workspace"}`)
		(<-screen.tasks)()
		flush(t, presenter)
		if presenter.workspace != nil || presenter.lock != nil || len(screen.messages) != 0 {
			t.Errorf("workspace = %v, messages = %v", presenter.workspace, screen.messages)
		}
		if _, err := os.Stat(filepath.Join(directory, "first.json.lock")); !os.IsNotExist(err) {
			t.Errorf("lock file: %v", err)
		}
	})

	t.Run("WS-013/a workspace that cannot be locked is opened read-only", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		flush(t, presenter)
		presenter.Command(`{"command":"close_workspace"}`)
		flush(t, presenter)
		if err := os.Mkdir(path+".lock", 0o755); err != nil {
			t.Fatal(err)
		}
		openAndWait(t, presenter, screen, path)
		if !presenter.readOnly || len(screen.messages) != 1 || !strings.Contains(screen.messages[0], "cannot be locked") {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("WS-007/a workspace that cannot be saved is reported", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		addRequest(t, presenter, "request")
		flush(t, presenter)
		if err := os.RemoveAll(filepath.Dir(path)); err != nil {
			t.Fatal(err)
		}
		presenter.Command(`{"command":"save"}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		if !strings.HasPrefix(screen.messages[0], "The workspace cannot be saved: ") {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("WS-015/WS-016/a change by another program is noticed and reloaded", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		flush(t, presenter)
		content := strings.Replace(readFile(t, path), `"name": "workspace"`, `"name": "external"`, 1)
		writeFile(t, path, content)
		deadline := time.Now().Add(10 * time.Second)
		for presenter.workspace.Name != "external" && time.Now().Before(deadline) {
			select {
			case task := <-screen.tasks:
				task()
			case <-time.After(100 * time.Millisecond):
			}
		}
		if presenter.workspace.Name != "external" {
			t.Errorf("name = %q", presenter.workspace.Name)
		}
	})

	t.Run("WS-015/WS-016/a changed file that cannot be read is reported, stale reloads are dropped", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		flush(t, presenter)
		presenter.externalChange(presenter.generation - 1)
		writeFile(t, path, "not json")
		presenter.reload()
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		presenter.reload()
		presenter.generation++
		(<-screen.tasks)()
		if len(screen.messages) != 1 || !strings.HasPrefix(screen.messages[0], "The changed workspace file cannot be read: ") {
			t.Errorf("messages = %v", screen.messages)
		}
	})
}

func TestDescribeError(t *testing.T) {
	t.Run("other errors are shown as they are", func(t *testing.T) {
		if got := describeError(os.ErrNotExist); got != os.ErrNotExist.Error() {
			t.Errorf("describeError() = %q", got)
		}
	})
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
