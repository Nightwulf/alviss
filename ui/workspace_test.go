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
// shownBaseURL is a base URL shown with SetEnvironmentBaseURL.
type shownBaseURL struct {
	ID, BaseURL, Problem string
}

type fakeScreen struct {
	tasks          chan func()
	snapshots      []workspaceSnapshot
	requests       []requestEditorView
	apis           []apiEditorView
	chains         []chainEditorView
	actionProblems []string
	runs           []chainRunView
	pending        []string
	// highlightLimits are the limits of syntax highlighting set.
	highlightLimits []int64
	selectors       []environmentSelector
	marked          map[string]bool
	// secretStates and revealed record the secret states and the revealed
	// secret values shown.
	secretStates []secretStates
	revealed     []string
	// password answers password prompts; empty cancels them.
	password          string
	passwordQuestions []string
	appearances       []string
	composed          []string
	composedComplete  []bool
	baseURLs          []shownBaseURL
	paths             []string
	preferences       []string
	titles            []string
	messages          []string
	questions         []string
	// views holds all views shown, responses those of responses.
	views     []responseView
	responses []responseView
	// restores are the states to restore with the views shown;
	// responseState is the state the response view returns.
	restores      []string
	responseState string
	// keys are the keys of the responses shown; cacheLimits and forgotten
	// record the limits of kept documents set and the documents discarded.
	keys        []int64
	cacheLimits []int64
	forgotten   []forgottenResponses
	searches    []searchSummary
	previews    []importPreview
	// newWorkspaces are the file names proposed for new workspaces.
	newWorkspaces []string
	results       []*searchResult
	answer        bool
	// answers answer the next questions in order before answer applies;
	// onConfirm is called whenever a question is asked.
	answers   []bool
	onConfirm func()
}

// forgottenResponses records a call of ForgetResponses.
type forgottenResponses struct {
	keys []int64
	all  bool
}

func TestWorkspacePresenter(t *testing.T) {
	t.Run("WS-004/a structural change saves the workspace", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		presenter.Command(`{"command":"new_api","name":"Shop"}`)
		flush(t, presenter)
		workspace := readWorkspace(t, path)
		if len(workspace.APIs) != 1 || workspace.APIs[0].Name != "Shop" {
			t.Fatalf("saved APIs = %+v", workspace.APIs)
		}
		api := workspace.APIs[0]
		presenter.Command(`{"command":"new_request","name":"list","id":"` + string(api.ID) + `"}`)
		flush(t, presenter)
		if saved := readWorkspace(t, path); len(saved.APIs[0].Items) != 1 {
			t.Errorf("the new request was not saved")
		}
		if last := screen.lastRequest(); last.Name != "list" || last.Method != "GET" {
			t.Errorf("the new request is not loaded into the editor: %+v", last)
		}
	})

	t.Run("WS-005/editing marks the request as modified without saving it", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		flush(t, presenter)
		before := readFile(t, path)
		presenter.EditorChanged(editorJSON("POST", "http://example.org/changed", "payload"))
		flush(t, presenter)
		if readFile(t, path) != before {
			t.Error("editing wrote the workspace file")
		}
		request := presenter.workspace.Request(requestID)
		if !request.Modified() || request.Values.Working().Method != "POST" {
			t.Errorf("modified = %v, working = %+v", request.Modified(), request.Values.Working())
		}
		if title := screen.titles[len(screen.titles)-1]; title != "list *" {
			t.Errorf("editor title = %q, want the modified mark", title)
		}
	})

	t.Run("WS-006/modified elements are marked in the workspace tree", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		presenter.EditorChanged(editorJSON("GET", "http://example.org/changed", ""))
		snapshot := screen.lastSnapshot()
		if !snapshot.Modified || !snapshot.Nodes[0].Children[0].Modified || snapshot.Nodes[0].Modified {
			t.Errorf("snapshot = %+v", snapshot)
		}
	})

	t.Run("WS-007/saving writes all modified elements", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		presenter.EditorChanged(editorJSON("PUT", "http://example.org/saved", "line one\nline two"))
		presenter.Command(`{"command":"save"}`)
		flush(t, presenter)
		saved := firstRequest(readWorkspace(t, path)).Values.Saved()
		if saved.Method != "PUT" || saved.URL != "http://example.org/saved" || strings.Join(saved.Body.Lines, "|") != "line one|line two" {
			t.Errorf("saved values = %+v", saved)
		}
		if screen.lastSnapshot().Modified {
			t.Error("the workspace is still marked as modified after saving")
		}
	})

	t.Run("WS-008/a structural change writes only saved values and keeps the mark", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		presenter.EditorChanged(editorJSON("DELETE", "http://example.org/unsaved", ""))
		presenter.Command(`{"command":"rename","id":"` + string(requestID) + `","name":"renamed"}`)
		flush(t, presenter)
		saved := firstRequest(readWorkspace(t, path))
		if saved.Name != "renamed" || saved.Values.Saved().Method != "GET" || saved.Values.Saved().URL != "" {
			t.Errorf("saved request = %q %+v", saved.Name, saved.Values.Saved())
		}
		if !screen.lastSnapshot().Nodes[0].Children[0].Modified {
			t.Error("the request lost its modified mark")
		}
	})

	t.Run("WS-009/sending a modified request uses its unsaved values", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			body, _ := io.ReadAll(request.Body)
			io.WriteString(writer, request.Method+" "+request.URL.Path+" "+string(body))
		}))
		defer server.Close()
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		state := editorJSON("POST", server.URL+"/unsaved", "draft")
		presenter.EditorChanged(state)
		presenter.Send(state)
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if body := screen.responses[0].Body; body != "POST /unsaved draft" {
			t.Errorf("server received %q", body)
		}
	})

	t.Run("WS-010/closing discards unsaved values", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		presenter.EditorChanged(editorJSON("PATCH", "http://example.org/discarded", ""))
		presenter.Command(`{"command":"close_workspace"}`)
		flush(t, presenter)
		if presenter.workspace != nil || screen.lastSnapshot().Open || screen.lastRequest().ID != "" {
			t.Error("the workspace is still shown after closing")
		}
		if saved := firstRequest(readWorkspace(t, path)).Values.Saved(); saved.Method != "GET" {
			t.Errorf("closing saved the unsaved values: %+v", saved)
		}
		if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
			t.Errorf("the lock was not released: %v", err)
		}
	})

	t.Run("WS-014/a workspace locked by another process opens read-only", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "locked.json")
		writeWorkspace(t, path, "Locked")
		other, err := store.AcquireLock(path)
		if err != nil {
			t.Fatal(err)
		}
		defer other.Release()
		presenter, screen := newTestPresenter(t)
		openAndWait(t, presenter, screen, path)
		if !presenter.readOnly || !screen.lastSnapshot().ReadOnly || len(screen.messages) == 0 {
			t.Fatalf("read-only = %v, messages = %v", presenter.readOnly, screen.messages)
		}
		before := readFile(t, path)
		presenter.Command(`{"command":"new_api","name":"Refused"}`)
		flush(t, presenter)
		if readFile(t, path) != before || len(presenter.workspace.APIs) != 0 {
			t.Error("a read-only workspace was changed")
		}
	})

	t.Run("WS-016/an external change without unsaved values reloads the workspace", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		flush(t, presenter)
		writeWorkspace(t, path, "Changed elsewhere")
		presenter.externalChange(presenter.generation)
		pump(t, screen, func() bool { return presenter.workspace.Name == "Changed elsewhere" })
		if len(screen.questions) != 0 {
			t.Errorf("the user was asked: %v", screen.questions)
		}
	})

	t.Run("WS-017/with unsaved values the user decides about reloading", func(t *testing.T) {
		for _, accept := range []bool{false, true} {
			presenter, screen, path := newOpenPresenter(t)
			addRequest(t, presenter, "list")
			presenter.EditorChanged(editorJSON("POST", "http://example.org/local", ""))
			flush(t, presenter)
			writeWorkspace(t, path, "Changed elsewhere")
			screen.answer = accept
			presenter.externalChange(presenter.generation)
			if len(screen.questions) != 1 {
				t.Fatalf("questions = %v", screen.questions)
			}
			if accept {
				pump(t, screen, func() bool { return presenter.workspace.Name == "Changed elsewhere" })
			} else {
				flush(t, presenter)
				if presenter.workspace.Name == "Changed elsewhere" || !presenter.workspace.Modified() {
					t.Error("the local changes were discarded although the user kept them")
				}
			}
		}
	})

	t.Run("WS-021/an invalid workspace file is refused with location and cause", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "broken.json")
		if err := os.WriteFile(path, []byte("{\n  \"schema_version\": 2,\n  \"id\": 5\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		presenter, screen := newTestPresenter(t)
		presenter.Command(`{"command":"open_workspace","path":"` + path + `"}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		if presenter.workspace != nil || !strings.Contains(screen.messages[0], "line 3, column 9") {
			t.Errorf("message = %q", screen.messages[0])
		}
	})

	t.Run("WS-020/a newer schema version is refused and the user informed", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "newer.json")
		newer := `{"schema_version": 3, "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AB", "name": "Future", "apis": [], "colour": "blue"}`
		if err := os.WriteFile(path, []byte(newer), 0o644); err != nil {
			t.Fatal(err)
		}
		presenter, screen := newTestPresenter(t)
		presenter.Command(`{"command":"open_workspace","path":"` + path + `"}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		if presenter.workspace != nil || !strings.Contains(screen.messages[0], "schema version 3 is not supported") {
			t.Errorf("workspace open = %v, message = %q", presenter.workspace != nil, screen.messages[0])
		}
		if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
			t.Errorf("the refused workspace is still locked: %v", err)
		}
		if readFile(t, path) != newer {
			t.Error("the refused file was changed")
		}
	})

	t.Run("ORG-008/moving to another API reports changed inherited settings", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		presenter.Command(`{"command":"new_api","name":"Other"}`)
		first := presenter.workspace.APIs[0]
		first.Values = model.NewTracked(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthBearer, Token: "fake"}})
		other := presenter.workspace.APIs[1]
		presenter.Command(`{"command":"move","id":"` + string(requestID) + `","parent":"` + string(other.ID) + `","position":0}`)
		if len(screen.messages) == 0 || !strings.Contains(screen.messages[len(screen.messages)-1], "authentication") {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("ORG-011/deleting a referenced element lists the referencing elements", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		producerID := addRequest(t, presenter, "getToken")
		consumerID := addRequest(t, presenter, "consumer")
		consumer := presenter.workspace.Request(consumerID)
		consumer.Values = model.NewTracked(model.RequestValues{Method: "GET", URL: "/x/{{ref.getToken@" + string(producerID) + ".token@01JDX3K7Q4N9V8R2T6W5Y1Z0AK}}", Body: model.Body{Type: model.BodyNone}})
		screen.answer = true
		presenter.Command(`{"command":"delete","id":"` + string(producerID) + `"}`)
		flush(t, presenter)
		if len(screen.questions) != 1 || !strings.Contains(screen.questions[0], "consumer") {
			t.Fatalf("questions = %v", screen.questions)
		}
		if presenter.workspace.Request(producerID) != nil || len(readWorkspace(t, path).APIs[0].Items) != 1 {
			t.Error("the confirmed deletion was not performed and saved")
		}
	})

	t.Run("duplicates get unique names and are selected", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		presenter.Command(`{"command":"duplicate","id":"` + string(requestID) + `"}`)
		presenter.Command(`{"command":"duplicate","id":"` + string(requestID) + `"}`)
		names := itemNames(presenter.workspace.APIs[0].Items)
		if strings.Join(names, "|") != "list|list copy 2|list copy" {
			t.Errorf("names = %v", names)
		}
		if screen.lastRequest().Name != "list copy 2" {
			t.Errorf("selected = %q", screen.lastRequest().Name)
		}
	})

	t.Run("expanded nodes are kept per workspace file", func(t *testing.T) {
		presenter, _, path := newOpenPresenter(t)
		presenter.Command(`{"command":"expansion","ids":["01JDX3K7Q4N9V8R2T6W5Y1Z0AC"]}`)
		saved := presenter.Shutdown()
		if got := saved.ExpandedNodes[path]; len(got) != 1 || got[0] != "01JDX3K7Q4N9V8R2T6W5Y1Z0AC" {
			t.Errorf("expanded nodes = %v", saved.ExpandedNodes)
		}
	})
}

func (screen *fakeScreen) Dispatch(task func())    { screen.tasks <- task }
func (screen *fakeScreen) SetSending(sending bool) {}
func (screen *fakeScreen) ShowResponse(view responseView, encodedView, restore string, key int64) {
	screen.views = append(screen.views, view)
	screen.restores = append(screen.restores, restore)
	screen.keys = append(screen.keys, key)
	if view.State != stateNone {
		screen.responses = append(screen.responses, view)
	}
}
func (screen *fakeScreen) SetResponseCacheLimit(limit int64) {
	screen.cacheLimits = append(screen.cacheLimits, limit)
}
func (screen *fakeScreen) ForgetResponses(keys []int64, all bool) {
	screen.forgotten = append(screen.forgotten, forgottenResponses{keys: keys, all: all})
}
func (screen *fakeScreen) ResponseState() string {
	return screen.responseState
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
func (screen *fakeScreen) AskNewWorkspace(proposed string) {
	screen.newWorkspaces = append(screen.newWorkspaces, proposed)
}
func (screen *fakeScreen) ShowImportPreview(preview string) {
	var decoded importPreview
	json.Unmarshal([]byte(preview), &decoded)
	screen.previews = append(screen.previews, decoded)
}
func (screen *fakeScreen) SetResponsePath(path string) {
	screen.paths = append(screen.paths, path)
}
func (screen *fakeScreen) SetComposedURL(address string, complete bool) {
	screen.composed = append(screen.composed, address)
	screen.composedComplete = append(screen.composedComplete, complete)
}
func (screen *fakeScreen) ShowAPI(api string) {
	var decoded apiEditorView
	json.Unmarshal([]byte(api), &decoded)
	screen.apis = append(screen.apis, decoded)
}
func (screen *fakeScreen) ShowChain(chain string) {
	var decoded chainEditorView
	json.Unmarshal([]byte(chain), &decoded)
	screen.chains = append(screen.chains, decoded)
}
func (screen *fakeScreen) SetChainRun(run string) {
	var decoded chainRunView
	json.Unmarshal([]byte(run), &decoded)
	screen.runs = append(screen.runs, decoded)
}
func (screen *fakeScreen) SetActionPending(text string) {
	screen.pending = append(screen.pending, text)
}
func (screen *fakeScreen) SetActionProblem(problem string) {
	screen.actionProblems = append(screen.actionProblems, problem)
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
func (screen *fakeScreen) SetEnvironmentBaseURL(id, baseURL, problem string) {
	screen.baseURLs = append(screen.baseURLs, shownBaseURL{ID: id, BaseURL: baseURL, Problem: problem})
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
func (screen *fakeScreen) SetHighlightLimit(limit int64) {
	screen.highlightLimits = append(screen.highlightLimits, limit)
}
func (screen *fakeScreen) ShowPreferences(settings string) {
	screen.preferences = append(screen.preferences, settings)
}
func (screen *fakeScreen) ShowMessage(text string) { screen.messages = append(screen.messages, text) }
func (screen *fakeScreen) Confirm(question string, answered func(bool)) {
	screen.questions = append(screen.questions, question)
	if screen.onConfirm != nil {
		screen.onConfirm()
	}
	answer := screen.answer
	if len(screen.answers) > 0 {
		answer, screen.answers = screen.answers[0], screen.answers[1:]
	}
	answered(answer)
}

func (screen *fakeScreen) lastSnapshot() workspaceSnapshot {
	return screen.snapshots[len(screen.snapshots)-1]
}

func (screen *fakeScreen) lastRequest() requestEditorView {
	return screen.requests[len(screen.requests)-1]
}

func newTestPresenter(t *testing.T) (*Presenter, *fakeScreen) {
	t.Helper()
	screen := &fakeScreen{tasks: make(chan func(), 100)}
	memory := secret.NewMemory()
	presenter := newPresenter(screen, transport.NewClient("test"), state.State{}, func(string, secret.PasswordPrompt) secret.Store { return memory })
	presenter.responses = state.NewResponses(t.TempDir())
	t.Cleanup(func() {
		defer func() { recover() }()
		presenter.Shutdown()
	})
	return presenter, screen
}

// newOpenPresenter returns a presenter with a new, empty workspace that has
// one API.
func newOpenPresenter(t *testing.T) (*Presenter, *fakeScreen, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "workspace.json")
	presenter, screen := newTestPresenter(t)
	presenter.Command(`{"command":"new_workspace","path":"` + path + `"}`)
	pump(t, screen, func() bool { return presenter.lock != nil })
	return presenter, screen, path
}

func openAndWait(t *testing.T, presenter *Presenter, screen *fakeScreen, path string) {
	t.Helper()
	presenter.Command(`{"command":"open_workspace","path":"` + path + `"}`)
	pump(t, screen, func() bool { return presenter.workspace != nil })
}

// addRequest adds a request to the first API, creating the API if needed.
func addRequest(t *testing.T, presenter *Presenter, name string) model.ULID {
	t.Helper()
	if len(presenter.workspace.APIs) == 0 {
		presenter.Command(`{"command":"new_api","name":"API"}`)
	}
	presenter.Command(`{"command":"new_request","name":"` + name + `","id":"` + string(presenter.workspace.APIs[0].ID) + `"}`)
	request := presenter.workspace.Request(presenter.selected)
	if request == nil || request.Name != name {
		t.Fatalf("request %q was not created and selected", name)
	}
	return request.ID
}

// pump runs dispatched tasks until condition holds.
func pump(t *testing.T, screen *fakeScreen, condition func() bool) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for !condition() {
		select {
		case task := <-screen.tasks:
			task()
		case <-deadline:
			t.Fatal("the condition was not reached")
		}
	}
}

// flush waits until all pending saves are written.
func flush(t *testing.T, presenter *Presenter) {
	t.Helper()
	done := make(chan struct{})
	presenter.saves.run(func() { close(done) })
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("pending saves did not finish")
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

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func readWorkspace(t *testing.T, path string) *model.Workspace {
	t.Helper()
	workspace, err := store.Decode([]byte(readFile(t, path)))
	if err != nil {
		t.Fatal(err)
	}
	return workspace
}

func writeWorkspace(t *testing.T, path, name string) {
	t.Helper()
	workspace, err := model.NewWorkspace(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(path, store.Encode(workspace), 0o644); err != nil {
		t.Fatal(err)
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
