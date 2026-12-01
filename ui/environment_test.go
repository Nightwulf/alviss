package ui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
	"nightwulf.org/alviss/secret"
	"nightwulf.org/alviss/state"
)

func TestEnvironmentPresenter(t *testing.T) {
	t.Run("ENV-006/ENV-007/the active environment is used for requests and kept in the state file only", func(t *testing.T) {
		server := echoServer(t)
		presenter, screen, path := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		staging := addEnvironment(t, presenter, api, "staging")
		api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: "http://unused.invalid"})
		staging.Values.SetWorking(model.EnvironmentValues{BaseURL: server.URL + "/staging"})
		presenter.Command(`{"command":"save"}`)
		flush(t, presenter)
		before := readFile(t, path)
		presenter.Command(`{"command":"activate_environment","id":"` + string(api.ID) + `","environment":"` + string(staging.ID) + `"}`)
		flush(t, presenter)
		if readFile(t, path) != before {
			t.Error("switching the environment changed the workspace file")
		}
		if active := presenter.Shutdown().ActiveEnvironments[path][string(api.ID)]; active != string(staging.ID) {
			t.Errorf("state = %q, want the staging environment", active)
		}
		presenter, screen = reopen(t, path, presenter.state)
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		state := editorJSON("GET", "/items", "")
		presenter.Send(state)
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if body := screen.responses[0].Body; body != "GET /staging/items " {
			t.Errorf("server received %q, error %q", body, screen.responses[0].Error)
		}
	})

	t.Run("ENV-005/ENV-008/the selector shows the environments of the selected element's API", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		addEnvironment(t, presenter, api, "staging")
		presenter.Command(`{"command":"select","id":"` + string(api.Items[0].ItemID()) + `"}`)
		selector := screen.selectors[len(screen.selectors)-1]
		if selector.API != string(api.ID) || len(selector.Environments) != 2 || selector.Active != string(api.BaseEnvironment.ID) {
			t.Errorf("selector = %+v", selector)
		}
		presenter.Command(`{"command":"select","id":""}`)
		if selector := screen.selectors[len(screen.selectors)-1]; selector.API != "" {
			t.Errorf("selector without selection = %+v", selector)
		}
	})

	t.Run("ENV-013/a renamed base environment shows its name in the selector, the API editor, header sources and secret labels", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"select","id":"` + string(api.ID) + `"}`)
		if label := screen.selectors[len(screen.selectors)-1].Environments[0].Label; label != "Base environment" {
			t.Errorf("default label = %q", label)
		}
		presenter.Command(`{"command":"rename_environment","id":"` + string(api.BaseEnvironment.ID) + `","name":"Defaults"}`)
		flush(t, presenter)
		if label := screen.selectors[len(screen.selectors)-1].Environments[0].Label; label != "Defaults" {
			t.Errorf("selector label = %q", label)
		}
		if entry := screen.apis[len(screen.apis)-1].Environments[0]; entry.Name != "Defaults" || entry.Label != "Defaults" || !entry.Base {
			t.Errorf("API editor entry = %+v", entry)
		}
		if label := sourceLabel(presenter.workspace, api.BaseEnvironment.ID); label != "Defaults" {
			t.Errorf("source label = %q", label)
		}
		secret, _ := presenter.workspace.AddSecret(api.ID, "token")
		if _, label, ok := presenter.secretAddress(secret.ID, api.BaseEnvironment.ID); !ok || label.Environment != "Defaults" {
			t.Errorf("secret label = %+v", label)
		}
		if content := readFile(t, path); !strings.Contains(content, `"name": "Defaults"`) {
			t.Errorf("workspace file:\n%s", content)
		}
	})

	t.Run("ENV-014/the base environment cannot be deleted", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		screen.answer = true
		presenter.Command(`{"command":"delete_environment","id":"` + string(api.BaseEnvironment.ID) + `"}`)
		if environment, _ := presenter.workspace.Environment(api.BaseEnvironment.ID); environment == nil || environment != api.BaseEnvironment {
			t.Error("the base environment was deleted")
		}
	})

	t.Run("ENV-009/a protected environment requires confirmation for unsafe methods", func(t *testing.T) {
		server := echoServer(t)
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "change")
		api := presenter.workspace.APIs[0]
		production := addEnvironment(t, presenter, api, "production")
		production.Values.SetWorking(model.EnvironmentValues{Protected: true, BaseURL: server.URL})
		presenter.Command(`{"command":"activate_environment","id":"` + string(api.ID) + `","environment":"` + string(production.ID) + `"}`)
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		screen.answer = false
		presenter.Send(editorJSON("DELETE", "/items/1", ""))
		if len(screen.questions) != 1 || !strings.Contains(screen.questions[0], "protected") || presenter.cancel != nil {
			t.Fatalf("questions = %v, sending = %v", screen.questions, presenter.cancel != nil)
		}
		presenter.Send(editorJSON("GET", "/items/1", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if len(screen.questions) != 1 || screen.responses[0].Body != "GET /items/1 " {
			t.Errorf("questions = %v, body = %q", screen.questions, screen.responses[0].Body)
		}
		screen.answer = true
		presenter.Send(editorJSON("DELETE", "/items/1", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 1 })
		if screen.responses[1].Body != "DELETE /items/1 " {
			t.Errorf("confirmed request: %q", screen.responses[1].Body)
		}
	})

	t.Run("ORG-012/variable names are unique within the API", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_variable","id":"` + string(api.ID) + `","name":"token"}`)
		presenter.Command(`{"command":"new_variable","id":"` + string(api.ID) + `","name":"token"}`)
		flush(t, presenter)
		if len(api.Variables) != 1 || len(screen.messages) != 1 || !strings.Contains(screen.messages[0], "already in use") {
			t.Errorf("variables = %+v, messages = %v", api.Variables, screen.messages)
		}
		if saved := readWorkspace(t, path).APIs[0]; len(saved.Variables) != 1 {
			t.Error("the new variable was not saved")
		}
	})

	t.Run("WS-005/WS-007/ENV-010/edited environment values and headers are marked and saved", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_variable","id":"` + string(api.ID) + `","name":"version"}`)
		variable := api.Variables[0]
		state := environmentState{BaseURL: "https://api.example.org", Values: []valueRow{{Variable: string(variable.ID), Set: true, Value: "v1"}},
			Headers: []editorRow{{Name: "X-Version", Value: "{{env.version}}", Enabled: true}}}
		editEnvironment(presenter, api.BaseEnvironment.ID, state)
		if !screen.marked[string(api.BaseEnvironment.ID)] || !screen.lastSnapshot().Nodes[0].Modified {
			t.Error("the edited environment is not marked as modified")
		}
		presenter.Command(`{"command":"save"}`)
		flush(t, presenter)
		saved := readWorkspace(t, path).APIs[0].BaseEnvironment.Values.Saved()
		if saved.BaseURL != "https://api.example.org" || len(saved.Values) != 1 || saved.Values[0].Value != "v1" || saved.Values[0].Variable.Name != "version" ||
			len(saved.Headers) != 1 || saved.Headers[0].Value != "{{env.version@"+string(variable.ID)+"}}" {
			t.Errorf("saved = %+v", saved)
		}
	})

	t.Run("ORG-011/deleting a referenced variable lists the referencing requests", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_variable","id":"` + string(api.ID) + `","name":"version"}`)
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		presenter.EditorChanged(editorJSON("GET", "/{{env.version}}/items", ""))
		screen.answer = true
		presenter.Command(`{"command":"delete_variable","id":"` + string(api.Variables[0].ID) + `"}`)
		if len(screen.questions) != 1 || !strings.Contains(screen.questions[0], "list") || len(api.Variables) != 0 {
			t.Errorf("questions = %v, variables = %v", screen.questions, api.Variables)
		}
	})

	t.Run("TPL-010/the editor shows display form and stores storage form", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_variable","id":"` + string(api.ID) + `","name":"version"}`)
		id := string(api.Variables[0].ID)
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		presenter.EditorChanged(editorJSON("GET", "/{{env.version}}/items", "{{env.version}}"))
		working := presenter.workspace.Request(requestID).Values.Working()
		if working.URL != "/{{env.version@"+id+"}}/items" || working.Body.Lines[0] != "{{env.version@"+id+"}}" {
			t.Errorf("working = %+v", working)
		}
		presenter.Command(`{"command":"rename_variable","id":"` + id + `","name":"api_version"}`)
		if shown := screen.lastRequest(); shown.URL != "/{{env.api_version}}/items" || shown.Body.Text != "{{env.api_version}}" {
			t.Errorf("editor = %+v", shown)
		}
	})

	t.Run("TPL-012/renaming a variable updates the stored names on the next save", func(t *testing.T) {
		presenter, _, path := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_variable","id":"` + string(api.ID) + `","name":"old"}`)
		id := string(api.Variables[0].ID)
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		presenter.EditorChanged(editorJSON("GET", "/{{env.old}}", ""))
		presenter.Command(`{"command":"save"}`)
		presenter.Command(`{"command":"rename_variable","id":"` + id + `","name":"new"}`)
		flush(t, presenter)
		if content := readFile(t, path); !strings.Contains(content, `"url": "/{{env.new@`+id+`}}"`) {
			t.Errorf("saved file:\n%s", content)
		}
	})

	t.Run("saving skips elements whose templates cannot be stored", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		brokenID := addRequest(t, presenter, "broken")
		fineID := addRequest(t, presenter, "fine")
		presenter.Command(`{"command":"select","id":"` + string(brokenID) + `"}`)
		presenter.EditorChanged(editorJSON("GET", "http://example.org/{{env.undeclared}}", ""))
		presenter.Command(`{"command":"select","id":"` + string(fineID) + `"}`)
		presenter.EditorChanged(editorJSON("POST", "http://example.org/fine", ""))
		presenter.Command(`{"command":"save"}`)
		flush(t, presenter)
		saved := readWorkspace(t, path)
		if saved.Request(fineID).Values.Saved().Method != "POST" || saved.Request(brokenID).Values.Saved().URL != "" {
			t.Errorf("saved = %+v / %+v", saved.Request(fineID).Values.Saved(), saved.Request(brokenID).Values.Saved())
		}
		if !presenter.workspace.Request(brokenID).Modified() || len(screen.messages) != 1 || !strings.Contains(screen.messages[0], "broken") {
			t.Errorf("modified = %v, messages = %v", presenter.workspace.Request(brokenID).Modified(), screen.messages)
		}
	})

	t.Run("HTTP-023/a group suppresses inherited headers", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		api.Values = model.NewTracked(model.APIValues{Settings: model.DefaultSettings(), Headers: []model.Header{{Name: "X-Trace", Value: "1", Enabled: true}}})
		presenter.Command(`{"command":"new_group","name":"Group","id":"` + string(api.ID) + `"}`)
		groupID := presenter.selected
		if shown := screen.groups[len(screen.groups)-1]; len(shown.Inherited) != 1 || !shown.Inherited[0].Sent || shown.Inherited[0].From != api.Name {
			t.Fatalf("group editor = %+v", shown)
		}
		encoded, _ := json.Marshal(groupState{Headers: []editorRow{{Name: "X-Group", Value: "g", Enabled: true}}, SuppressHeaders: []string{"X-Trace"}})
		presenter.Command(`{"command":"edit_group","id":"` + string(groupID) + `","state":` + string(encoded) + `}`)
		presenter.Command(`{"command":"save"}`)
		flush(t, presenter)
		saved := readWorkspace(t, path).APIs[0].Items[1].(*model.Group).Values.Saved()
		if len(saved.SuppressHeaders) != 1 || saved.Headers[0].Name != "X-Group" {
			t.Errorf("saved group = %+v", saved)
		}
	})

	t.Run("HTTP-005/moving the workspace directory with its files keeps requests working", func(t *testing.T) {
		server := echoServer(t)
		presenter, screen, path := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "upload")
		directory := filepath.Dir(path)
		if err := os.WriteFile(filepath.Join(directory, "payload.txt"), []byte("file content"), 0o644); err != nil {
			t.Fatal(err)
		}
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		state, _ := json.Marshal(editorState{Method: "PUT", URL: server.URL + "/upload", Body: bodyState{Type: model.BodyBinary}})
		presenter.EditorChanged(string(state))
		presenter.Command(`{"command":"choose_file","target":"binary","path":"` + filepath.Join(directory, "payload.txt") + `"}`)
		if stored := presenter.workspace.Request(requestID).Values.Working().Body.Path; stored != "payload.txt" {
			t.Fatalf("stored path = %q", stored)
		}
		presenter.Command(`{"command":"save"}`)
		saved := presenter.Shutdown()
		moved := filepath.Join(t.TempDir(), "moved")
		if err := os.Rename(directory, moved); err != nil {
			t.Fatal(err)
		}
		presenter, screen = reopen(t, filepath.Join(moved, filepath.Base(path)), saved)
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		state, _ = json.Marshal(editorState{Method: "PUT", URL: server.URL + "/upload", Body: bodyState{Type: model.BodyBinary, Path: "payload.txt"}})
		presenter.Send(string(state))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if body := screen.responses[0].Body; body != "PUT /upload file content" {
			t.Errorf("server received %q, error %q", body, screen.responses[0].Error)
		}
	})
}

func TestTemplateAssistance(t *testing.T) {
	newAssisted := func(t *testing.T) (*Presenter, *model.API) {
		presenter, _, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "getToken")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_variable","id":"` + string(api.ID) + `","name":"version"}`)
		presenter.Command(`{"command":"new_variable","id":"` + string(api.ID) + `","name":"unset value"}`)
		password, _ := presenter.workspace.AddSecret(api.ID, "password")
		api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{Values: []model.Value{{Variable: model.Reference{ID: api.Variables[0].ID}, Value: "v1"}}})
		address := secret.Address{Workspace: presenter.workspace.ID, API: api.ID, Environment: api.BaseEnvironment.ID, Secret: password.ID}
		presenter.store.Set(context.Background(), address, secret.Label{}, "hunter2")
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		return presenter, api
	}

	t.Run("TPL-014/TPL-008/TPL-009/expressions, errors and undefined references are highlighted", func(t *testing.T) {
		presenter, _ := newAssisted(t)
		var spans []span
		json.Unmarshal([]byte(presenter.TemplateSpans(`ä {{env.version}} {{env.nope}} {{env."unset value"}} {{bad`)), &spans)
		want := []span{
			{Start: 2, Length: 15, Kind: spanExpression},
			{Start: 18, Length: 12, Kind: spanUndefined},
			{Start: 31, Length: 21, Kind: spanUndefined},
			{Start: 53, Length: 3, Kind: spanError},
		}
		if len(spans) != len(want) {
			t.Fatalf("spans = %+v", spans)
		}
		for idx, entry := range spans {
			if entry.Start != want[idx].Start || entry.Length != want[idx].Length || entry.Kind != want[idx].Kind {
				t.Errorf("span %d = %+v, want %+v", idx, entry, want[idx])
			}
		}
	})

	t.Run("TPL-015/pointing at an expression shows its value, secrets masked", func(t *testing.T) {
		presenter, _ := newAssisted(t)
		text := "{{env.version}} {{secret.password}}"
		if hover := presenter.TemplateHover(text, 3); !strings.Contains(hover, "v1") || !strings.Contains(hover, "base environment") {
			t.Errorf("hover = %q", hover)
		}
		hover := presenter.TemplateHover(text, 20)
		if strings.Contains(hover, "hunter2") || !strings.Contains(hover, resolve.SecretMask) {
			t.Errorf("secret hover = %q", hover)
		}
		if hover := presenter.TemplateHover(text, 15); hover != "" {
			t.Errorf("hover between expressions = %q", hover)
		}
	})

	t.Run("TPL-016/typing an opening offers namespaces and names", func(t *testing.T) {
		presenter, _ := newAssisted(t)
		cases := map[string][]string{
			"/{{":         {"env.", "secret.", "ref."},
			"/{{ e":       {"env."},
			"/{{env.":     {"version}}", `"unset value"}}`},
			"/{{env.VER":  {"version}}"},
			"/{{secret.":  {"password}}"},
			"/{{ref.":     {"getToken."},
			"/{{env.x}} ": {},
			`/\{{`:        {},
		}
		for text, want := range cases {
			var result completions
			json.Unmarshal([]byte(presenter.TemplateCompletions(text, len(text))), &result)
			var got []string
			for _, item := range result.Items {
				got = append(got, item.Text)
			}
			if strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("completions for %q = %v, want %v", text, got, want)
			}
		}
		var result completions
		json.Unmarshal([]byte(presenter.TemplateCompletions("/{{env.ve}}", 9)), &result)
		if len(result.Items) != 1 || result.Items[0].Text != "version" || result.Start != 7 {
			t.Errorf("completion before closing braces = %+v", result)
		}
	})
}

func echoServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		io.WriteString(writer, request.Method+" "+request.URL.Path+" "+string(body))
	}))
	t.Cleanup(server.Close)
	return server
}

func addEnvironment(t *testing.T, presenter *Presenter, api *model.API, name string) *model.Environment {
	t.Helper()
	presenter.Command(`{"command":"new_environment","id":"` + string(api.ID) + `","name":"` + name + `"}`)
	environment := api.Environments[len(api.Environments)-1]
	if environment.Name != name {
		t.Fatalf("environment %q was not created", name)
	}
	return environment
}

func editEnvironment(presenter *Presenter, id model.ULID, state environmentState) {
	encoded, _ := json.Marshal(state)
	presenter.Command(`{"command":"edit_environment","id":"` + string(id) + `","state":` + string(encoded) + `}`)
}

// reopen opens the workspace at path in a new presenter with the state saved
// by a previous one.
func reopen(t *testing.T, path string, saved state.State) (*Presenter, *fakeScreen) {
	t.Helper()
	presenter, screen := newTestPresenter(t)
	presenter.state = saved
	openAndWait(t, presenter, screen, path)
	return presenter, screen
}
