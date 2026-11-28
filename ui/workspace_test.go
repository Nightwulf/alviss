package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/secret"
	"nightwulf.org/alviss/state"
	"nightwulf.org/alviss/store"
	"nightwulf.org/alviss/transport"
)

// fakeScreen records what the presenter shows. Dispatched tasks run when the
// test pumps them.
type fakeScreen struct {
	tasks     chan func()
	snapshots []workspaceSnapshot
	requests  []requestEditorView
	apis      []apiEditorView
	groups    []groupEditorView
	selectors []environmentSelector
	marked    map[string]bool
	// secretStates and revealed record the secret states and the revealed
	// secret values shown.
	secretStates []secretStates
	revealed     []string
	// password answers password prompts; empty cancels them.
	password          string
	passwordQuestions []string
	appearances       []string
	composed          []string
	paths             []string
	preferences       []string
	titles            []string
	messages          []string
	questions         []string
	responses         []responseView
	searches          []searchSummary
	results           []*searchResult
	answer            bool
}

func TestWorkspacePresenter(test *testing.T) {
	test.Run("WS-004/a structural change saves the workspace", func(test *testing.T) {
		presenter, screen, path := newOpenPresenter(test)
		presenter.Command(`{"command":"new_api","name":"Shop"}`)
		flush(test, presenter)
		workspace := readWorkspace(test, path)
		if len(workspace.APIs) != 1 || workspace.APIs[0].Name != "Shop" {
			test.Fatalf("saved APIs = %+v", workspace.APIs)
		}
		api := workspace.APIs[0]
		presenter.Command(`{"command":"new_request","name":"list","id":"` + string(api.ID) + `"}`)
		flush(test, presenter)
		if saved := readWorkspace(test, path); len(saved.APIs[0].Items) != 1 {
			test.Errorf("the new request was not saved")
		}
		if last := screen.lastRequest(); last.Name != "list" || last.Method != "GET" {
			test.Errorf("the new request is not loaded into the editor: %+v", last)
		}
	})

	test.Run("WS-005/editing marks the request as modified without saving it", func(test *testing.T) {
		presenter, screen, path := newOpenPresenter(test)
		requestID := addRequest(test, presenter, "list")
		flush(test, presenter)
		before := readFile(test, path)
		presenter.EditorChanged(editorJSON("POST", "http://example.org/changed", "payload"))
		flush(test, presenter)
		if readFile(test, path) != before {
			test.Error("editing wrote the workspace file")
		}
		request := presenter.workspace.Request(requestID)
		if !request.Modified() || request.Values.Working().Method != "POST" {
			test.Errorf("modified = %v, working = %+v", request.Modified(), request.Values.Working())
		}
		if title := screen.titles[len(screen.titles)-1]; title != "list *" {
			test.Errorf("editor title = %q, want the modified mark", title)
		}
	})

	test.Run("WS-006/modified elements are marked in the workspace tree", func(test *testing.T) {
		presenter, screen, _ := newOpenPresenter(test)
		addRequest(test, presenter, "list")
		presenter.EditorChanged(editorJSON("GET", "http://example.org/changed", ""))
		snapshot := screen.lastSnapshot()
		if !snapshot.Modified || !snapshot.Nodes[0].Children[0].Modified || snapshot.Nodes[0].Modified {
			test.Errorf("snapshot = %+v", snapshot)
		}
	})

	test.Run("WS-007/saving writes all modified elements", func(test *testing.T) {
		presenter, screen, path := newOpenPresenter(test)
		addRequest(test, presenter, "list")
		presenter.EditorChanged(editorJSON("PUT", "http://example.org/saved", "line one\nline two"))
		presenter.Command(`{"command":"save"}`)
		flush(test, presenter)
		saved := firstRequest(readWorkspace(test, path)).Values.Saved()
		if saved.Method != "PUT" || saved.URL != "http://example.org/saved" || strings.Join(saved.Body.Lines, "|") != "line one|line two" {
			test.Errorf("saved values = %+v", saved)
		}
		if screen.lastSnapshot().Modified {
			test.Error("the workspace is still marked as modified after saving")
		}
	})

	test.Run("WS-008/a structural change writes only saved values and keeps the mark", func(test *testing.T) {
		presenter, screen, path := newOpenPresenter(test)
		requestID := addRequest(test, presenter, "list")
		presenter.EditorChanged(editorJSON("DELETE", "http://example.org/unsaved", ""))
		presenter.Command(`{"command":"rename","id":"` + string(requestID) + `","name":"renamed"}`)
		flush(test, presenter)
		saved := firstRequest(readWorkspace(test, path))
		if saved.Name != "renamed" || saved.Values.Saved().Method != "GET" || saved.Values.Saved().URL != "" {
			test.Errorf("saved request = %q %+v", saved.Name, saved.Values.Saved())
		}
		if !screen.lastSnapshot().Nodes[0].Children[0].Modified {
			test.Error("the request lost its modified mark")
		}
	})

	test.Run("WS-009/sending a modified request uses its unsaved values", func(test *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			body, _ := io.ReadAll(request.Body)
			io.WriteString(writer, request.Method+" "+request.URL.Path+" "+string(body))
		}))
		defer server.Close()
		presenter, screen, _ := newOpenPresenter(test)
		addRequest(test, presenter, "list")
		state := editorJSON("POST", server.URL+"/unsaved", "draft")
		presenter.EditorChanged(state)
		presenter.Send(state)
		pump(test, screen, func() bool { return len(screen.responses) > 0 })
		if body := screen.responses[0].Body; body != "POST /unsaved draft" {
			test.Errorf("server received %q", body)
		}
	})

	test.Run("WS-010/closing discards unsaved values", func(test *testing.T) {
		presenter, screen, path := newOpenPresenter(test)
		addRequest(test, presenter, "list")
		presenter.EditorChanged(editorJSON("PATCH", "http://example.org/discarded", ""))
		presenter.Command(`{"command":"close_workspace"}`)
		flush(test, presenter)
		if presenter.workspace != nil || screen.lastSnapshot().Open || screen.lastRequest().ID != "" {
			test.Error("the workspace is still shown after closing")
		}
		if saved := firstRequest(readWorkspace(test, path)).Values.Saved(); saved.Method != "GET" {
			test.Errorf("closing saved the unsaved values: %+v", saved)
		}
		if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
			test.Errorf("the lock was not released: %v", err)
		}
	})

	test.Run("WS-014/a workspace locked by another process opens read-only", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "locked.json")
		writeWorkspace(test, path, "Locked")
		other, err := store.AcquireLock(path)
		if err != nil {
			test.Fatal(err)
		}
		defer other.Release()
		presenter, screen := newTestPresenter(test)
		openAndWait(test, presenter, screen, path)
		if !presenter.readOnly || !screen.lastSnapshot().ReadOnly || len(screen.messages) == 0 {
			test.Fatalf("read-only = %v, messages = %v", presenter.readOnly, screen.messages)
		}
		before := readFile(test, path)
		presenter.Command(`{"command":"new_api","name":"Refused"}`)
		flush(test, presenter)
		if readFile(test, path) != before || len(presenter.workspace.APIs) != 0 {
			test.Error("a read-only workspace was changed")
		}
	})

	test.Run("WS-016/an external change without unsaved values reloads the workspace", func(test *testing.T) {
		presenter, screen, path := newOpenPresenter(test)
		flush(test, presenter)
		writeWorkspace(test, path, "Changed elsewhere")
		presenter.externalChange(presenter.generation)
		pump(test, screen, func() bool { return presenter.workspace.Name == "Changed elsewhere" })
		if len(screen.questions) != 0 {
			test.Errorf("the user was asked: %v", screen.questions)
		}
	})

	test.Run("WS-017/with unsaved values the user decides about reloading", func(test *testing.T) {
		for _, accept := range []bool{false, true} {
			presenter, screen, path := newOpenPresenter(test)
			addRequest(test, presenter, "list")
			presenter.EditorChanged(editorJSON("POST", "http://example.org/local", ""))
			flush(test, presenter)
			writeWorkspace(test, path, "Changed elsewhere")
			screen.answer = accept
			presenter.externalChange(presenter.generation)
			if len(screen.questions) != 1 {
				test.Fatalf("questions = %v", screen.questions)
			}
			if accept {
				pump(test, screen, func() bool { return presenter.workspace.Name == "Changed elsewhere" })
			} else {
				flush(test, presenter)
				if presenter.workspace.Name == "Changed elsewhere" || !presenter.workspace.Modified() {
					test.Error("the local changes were discarded although the user kept them")
				}
			}
		}
	})

	test.Run("WS-021/an invalid workspace file is refused with location and cause", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "broken.json")
		if err := os.WriteFile(path, []byte("{\n  \"schema_version\": 1,\n  \"id\": 5\n}\n"), 0o644); err != nil {
			test.Fatal(err)
		}
		presenter, screen := newTestPresenter(test)
		presenter.Command(`{"command":"open_workspace","path":"` + path + `"}`)
		pump(test, screen, func() bool { return len(screen.messages) > 0 })
		if presenter.workspace != nil || !strings.Contains(screen.messages[0], "line 3, column 9") {
			test.Errorf("message = %q", screen.messages[0])
		}
	})

	test.Run("WS-020/a newer schema version is refused and the user informed", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "newer.json")
		newer := `{"schema_version": 2, "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AB", "name": "Future", "apis": [], "colour": "blue"}`
		if err := os.WriteFile(path, []byte(newer), 0o644); err != nil {
			test.Fatal(err)
		}
		presenter, screen := newTestPresenter(test)
		presenter.Command(`{"command":"open_workspace","path":"` + path + `"}`)
		pump(test, screen, func() bool { return len(screen.messages) > 0 })
		if presenter.workspace != nil || !strings.Contains(screen.messages[0], "schema version 2 is not supported") {
			test.Errorf("workspace open = %v, message = %q", presenter.workspace != nil, screen.messages[0])
		}
		if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
			test.Errorf("the refused workspace is still locked: %v", err)
		}
		if readFile(test, path) != newer {
			test.Error("the refused file was changed")
		}
	})

	test.Run("ORG-008/moving to another API reports changed inherited settings", func(test *testing.T) {
		presenter, screen, _ := newOpenPresenter(test)
		requestID := addRequest(test, presenter, "list")
		presenter.Command(`{"command":"new_api","name":"Other"}`)
		first := presenter.workspace.APIs[0]
		first.Values = model.NewTracked(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthBearer, Token: "fake"}})
		other := presenter.workspace.APIs[1]
		presenter.Command(`{"command":"move","id":"` + string(requestID) + `","parent":"` + string(other.ID) + `","position":0}`)
		if len(screen.messages) == 0 || !strings.Contains(screen.messages[len(screen.messages)-1], "authentication") {
			test.Errorf("messages = %v", screen.messages)
		}
	})

	test.Run("ORG-011/deleting a referenced element lists the referencing elements", func(test *testing.T) {
		presenter, screen, path := newOpenPresenter(test)
		producerID := addRequest(test, presenter, "getToken")
		consumerID := addRequest(test, presenter, "consumer")
		consumer := presenter.workspace.Request(consumerID)
		consumer.Values = model.NewTracked(model.RequestValues{Method: "GET", URL: "/x/{{ref.getToken@" + string(producerID) + ".token@01JDX3K7Q4N9V8R2T6W5Y1Z0AK}}", Body: model.Body{Type: model.BodyNone}})
		screen.answer = true
		presenter.Command(`{"command":"delete","id":"` + string(producerID) + `"}`)
		flush(test, presenter)
		if len(screen.questions) != 1 || !strings.Contains(screen.questions[0], "consumer") {
			test.Fatalf("questions = %v", screen.questions)
		}
		if presenter.workspace.Request(producerID) != nil || len(readWorkspace(test, path).APIs[0].Items) != 1 {
			test.Error("the confirmed deletion was not performed and saved")
		}
	})

	test.Run("duplicates get unique names and are selected", func(test *testing.T) {
		presenter, screen, _ := newOpenPresenter(test)
		requestID := addRequest(test, presenter, "list")
		presenter.Command(`{"command":"duplicate","id":"` + string(requestID) + `"}`)
		presenter.Command(`{"command":"duplicate","id":"` + string(requestID) + `"}`)
		names := itemNames(presenter.workspace.APIs[0].Items)
		if strings.Join(names, "|") != "list|list copy 2|list copy" {
			test.Errorf("names = %v", names)
		}
		if screen.lastRequest().Name != "list copy 2" {
			test.Errorf("selected = %q", screen.lastRequest().Name)
		}
	})

	test.Run("expanded nodes are kept per workspace file", func(test *testing.T) {
		presenter, _, path := newOpenPresenter(test)
		presenter.Command(`{"command":"expansion","ids":["01JDX3K7Q4N9V8R2T6W5Y1Z0AC"]}`)
		saved := presenter.Shutdown()
		if got := saved.ExpandedNodes[path]; len(got) != 1 || got[0] != "01JDX3K7Q4N9V8R2T6W5Y1Z0AC" {
			test.Errorf("expanded nodes = %v", saved.ExpandedNodes)
		}
	})
}

func (screen *fakeScreen) Dispatch(task func())    { screen.tasks <- task }
func (screen *fakeScreen) SetSending(sending bool) {}
func (screen *fakeScreen) ShowResponse(view responseView, encodedView string) {
	screen.responses = append(screen.responses, view)
}
func (screen *fakeScreen) SetWorkspace(snapshot string) {
	var decoded workspaceSnapshot
	json.Unmarshal([]byte(snapshot), &decoded)
	screen.snapshots = append(screen.snapshots, decoded)
}
func (screen *fakeScreen) ShowRequest(request string) {
	var decoded requestEditorView
	json.Unmarshal([]byte(request), &decoded)
	screen.requests = append(screen.requests, decoded)
}
func (screen *fakeScreen) ShowSearch(summary string, result *searchResult) {
	var decoded searchSummary
	json.Unmarshal([]byte(summary), &decoded)
	screen.searches = append(screen.searches, decoded)
	screen.results = append(screen.results, result)
}
func (screen *fakeScreen) SetResponsePath(path string) {
	screen.paths = append(screen.paths, path)
}
func (screen *fakeScreen) SetComposedURL(address string) {
	screen.composed = append(screen.composed, address)
}
func (screen *fakeScreen) ShowAPI(api string) {
	var decoded apiEditorView
	json.Unmarshal([]byte(api), &decoded)
	screen.apis = append(screen.apis, decoded)
}
func (screen *fakeScreen) ShowGroup(group string) {
	var decoded groupEditorView
	json.Unmarshal([]byte(group), &decoded)
	screen.groups = append(screen.groups, decoded)
}
func (screen *fakeScreen) SetEnvironments(selector string) {
	var decoded environmentSelector
	json.Unmarshal([]byte(selector), &decoded)
	screen.selectors = append(screen.selectors, decoded)
}
func (screen *fakeScreen) SetEditorTitle(name string, modified bool) {
	if modified {
		name += " *"
	}
	screen.titles = append(screen.titles, name)
}
func (screen *fakeScreen) SetEnvironmentModified(id string, modified bool) {
	if screen.marked == nil {
		screen.marked = map[string]bool{}
	}
	screen.marked[id] = modified
}
func (screen *fakeScreen) SetSecretStates(states string) {
	var decoded secretStates
	json.Unmarshal([]byte(states), &decoded)
	screen.secretStates = append(screen.secretStates, decoded)
}
func (screen *fakeScreen) AskPassword(text string, create bool, answered func(string, bool)) {
	screen.passwordQuestions = append(screen.passwordQuestions, text)
	answered(screen.password, screen.password != "")
}
func (screen *fakeScreen) ShowSecretValue(environment, secret, value string) {
	screen.revealed = append(screen.revealed, value)
}
func (screen *fakeScreen) SetAppearance(mode string) {
	screen.appearances = append(screen.appearances, mode)
}
func (screen *fakeScreen) ShowPreferences(settings string) {
	screen.preferences = append(screen.preferences, settings)
}
func (screen *fakeScreen) ShowMessage(text string) { screen.messages = append(screen.messages, text) }
func (screen *fakeScreen) Confirm(question string, answered func(bool)) {
	screen.questions = append(screen.questions, question)
	answered(screen.answer)
}

func (screen *fakeScreen) lastSnapshot() workspaceSnapshot {
	return screen.snapshots[len(screen.snapshots)-1]
}

func (screen *fakeScreen) lastRequest() requestEditorView {
	return screen.requests[len(screen.requests)-1]
}

func newTestPresenter(test *testing.T) (*Presenter, *fakeScreen) {
	test.Helper()
	screen := &fakeScreen{tasks: make(chan func(), 100)}
	memory := secret.NewMemory()
	presenter := newPresenter(screen, transport.NewClient("test"), state.State{}, func(string, secret.PasswordPrompt) secret.Store { return memory })
	test.Cleanup(func() {
		defer func() { recover() }()
		presenter.Shutdown()
	})
	return presenter, screen
}

// newOpenPresenter returns a presenter with a new, empty workspace that has
// one API.
func newOpenPresenter(test *testing.T) (*Presenter, *fakeScreen, string) {
	test.Helper()
	path := filepath.Join(test.TempDir(), "workspace.json")
	presenter, screen := newTestPresenter(test)
	presenter.Command(`{"command":"new_workspace","path":"` + path + `"}`)
	pump(test, screen, func() bool { return presenter.lock != nil })
	return presenter, screen, path
}

func openAndWait(test *testing.T, presenter *Presenter, screen *fakeScreen, path string) {
	test.Helper()
	presenter.Command(`{"command":"open_workspace","path":"` + path + `"}`)
	pump(test, screen, func() bool { return presenter.workspace != nil })
}

// addRequest adds a request to the first API, creating the API if needed.
func addRequest(test *testing.T, presenter *Presenter, name string) model.ULID {
	test.Helper()
	if len(presenter.workspace.APIs) == 0 {
		presenter.Command(`{"command":"new_api","name":"API"}`)
	}
	presenter.Command(`{"command":"new_request","name":"` + name + `","id":"` + string(presenter.workspace.APIs[0].ID) + `"}`)
	request := presenter.workspace.Request(presenter.selected)
	if request == nil || request.Name != name {
		test.Fatalf("request %q was not created and selected", name)
	}
	return request.ID
}

// pump runs dispatched tasks until condition holds.
func pump(test *testing.T, screen *fakeScreen, condition func() bool) {
	test.Helper()
	deadline := time.After(10 * time.Second)
	for !condition() {
		select {
		case task := <-screen.tasks:
			task()
		case <-deadline:
			test.Fatal("the condition was not reached")
		}
	}
}

// flush waits until all pending saves are written.
func flush(test *testing.T, presenter *Presenter) {
	test.Helper()
	done := make(chan struct{})
	presenter.saves.run(func() { close(done) })
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		test.Fatal("pending saves did not finish")
	}
}

// editorJSON returns an editor state with a text body, or none if body is
// empty.
func editorJSON(method, url, body string) string {
	state := editorState{Method: method, URL: url, Body: bodyState{Type: model.BodyNone}}
	if body != "" {
		state.Body = bodyState{Type: model.BodyText, Text: body}
	}
	encoded, _ := json.Marshal(state)
	return string(encoded)
}

func readFile(test *testing.T, path string) string {
	test.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		test.Fatal(err)
	}
	return string(data)
}

func readWorkspace(test *testing.T, path string) *model.Workspace {
	test.Helper()
	workspace, err := store.Decode([]byte(readFile(test, path)))
	if err != nil {
		test.Fatal(err)
	}
	return workspace
}

func writeWorkspace(test *testing.T, path, name string) {
	test.Helper()
	workspace, err := model.NewWorkspace(name)
	if err != nil {
		test.Fatal(err)
	}
	if err := store.WriteFile(path, store.Encode(workspace), 0o644); err != nil {
		test.Fatal(err)
	}
}

func firstRequest(workspace *model.Workspace) *model.Request {
	return workspace.APIs[0].Items[0].(*model.Request)
}

func itemNames(items []model.Item) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.ItemName())
	}
	return names
}
