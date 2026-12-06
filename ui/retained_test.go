package ui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/state"
	"nightwulf.org/alviss/transport"
)

func TestRetainedResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Add("X-Multi", "a")
		writer.Header().Add("X-Multi", "b")
		writer.WriteHeader(http.StatusCreated)
		writer.Write([]byte(`{"path":"` + request.URL.Path + `"}`))
	}))
	defer server.Close()
	// sendAndLeave sends a request named name to path and selects another
	// request.
	sendAndLeave := func(t *testing.T, presenter *Presenter, screen *fakeScreen, name, path string) model.ULID {
		t.Helper()
		id := addRequest(t, presenter, name)
		presenter.Send(editorJSON("GET", server.URL+path, ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		other := addRequest(t, presenter, name+" other")
		presenter.Command(`{"command":"select","id":"` + string(other) + `"}`)
		return id
	}
	selectAndWait := func(t *testing.T, presenter *Presenter, screen *fakeScreen, id model.ULID) responseView {
		t.Helper()
		before := len(screen.views)
		presenter.Command(`{"command":"select","id":"` + string(id) + `"}`)
		pump(t, screen, func() bool { return len(screen.views) > before })
		return screen.views[len(screen.views)-1]
	}

	t.Run("MET-007/MET-011/MET-012/selecting a request shows its last response with the time it was received", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		before := time.Now().Add(-time.Second)
		id := sendAndLeave(t, presenter, screen, "list", "/items")
		pump(t, screen, func() bool { return screen.views[len(screen.views)-1].State == stateNone })
		view := selectAndWait(t, presenter, screen, id)
		received, err := time.Parse(time.RFC3339, view.ReceivedAt)
		if view.State != stateOK || view.Status != http.StatusCreated || !strings.Contains(view.Body, "/items") || view.Metrics == nil ||
			!strings.Contains(view.EffectiveRequest, "GET /items") || err != nil || received.Before(before) {
			t.Errorf("view = %+v", view)
		}
		if len(view.Headers) < 3 || presenter.shown == nil {
			t.Errorf("headers = %v", view.Headers)
		}
	})

	t.Run("MET-012/a fresh response shows the time it was received", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if screen.responses[0].ReceivedAt == "" {
			t.Errorf("view = %+v", screen.responses[0])
		}
	})

	t.Run("MET-008/retained responses survive a restart", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		id := sendAndLeave(t, presenter, screen, "list", "/restart")
		presenter.Command(`{"command":"save"}`)
		flush(t, presenter)
		responses := presenter.responses
		presenter.Shutdown()
		restarted, restartedScreen := newTestPresenter(t)
		restarted.responses = responses
		openAndWait(t, restarted, restartedScreen, path)
		if view := selectAndWait(t, restarted, restartedScreen, id); view.State != stateOK || !strings.Contains(view.Body, "/restart") {
			t.Errorf("view = %+v", view)
		}
	})

	t.Run("MET-011/a response arriving after another request was selected is retained but not shown", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		id := addRequest(t, presenter, "slow")
		presenter.Send(editorJSON("GET", server.URL+"/slow", ""))
		other := addRequest(t, presenter, "other")
		presenter.Command(`{"command":"select","id":"` + string(other) + `"}`)
		flushTasks(t, presenter, screen)
		if len(screen.responses) != 0 {
			t.Errorf("shown = %+v", screen.responses)
		}
		if view := selectAndWait(t, presenter, screen, id); view.State != stateOK {
			t.Errorf("view = %+v", view)
		}
	})

	t.Run("MET-010/deleting a request, a group or an API deletes the retained responses", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		screen.answer = true
		first := sendAndLeave(t, presenter, screen, "first", "/1")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_chain","name":"group","id":"` + string(api.ID) + `"}`)
		group := presenter.selected
		presenter.Command(`{"command":"new_request","name":"inner","id":"` + string(group) + `"}`)
		inner := presenter.selected
		presenter.Send(editorJSON("GET", server.URL+"/inner", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 1 })
		flush(t, presenter)
		for _, id := range []model.ULID{first, group, api.ID} {
			presenter.Command(`{"command":"delete","id":"` + string(id) + `"}`)
		}
		flush(t, presenter)
		for _, id := range []model.ULID{first, inner} {
			if _, _, found, _ := presenter.responses.Load(presenter.workspace.ID, id); found {
				t.Errorf("the response of %s is still retained", id)
			}
		}
	})

	t.Run("MET-007/only responses are retained, not failures", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		id := addRequest(t, presenter, "failing")
		presenter.Send(editorJSON("GET", "http://127.0.0.1:1/", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		flush(t, presenter)
		if _, _, found, _ := presenter.responses.Load(presenter.workspace.ID, id); found {
			t.Error("a failure was retained")
		}
	})
}

func TestRetainedResponseFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Write([]byte("body"))
	}))
	defer server.Close()

	t.Run("MET-008/a response that cannot be retained is reported", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		blocked := filepath.Join(t.TempDir(), "file")
		os.WriteFile(blocked, nil, 0o600)
		presenter.responses = state.NewResponses(blocked)
		addRequest(t, presenter, "request")
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		retained := func() bool {
			for _, message := range screen.messages {
				if strings.HasPrefix(message, "The response cannot be retained: ") {
					return true
				}
			}
			return false
		}
		pump(t, screen, retained)
	})

	t.Run("MET-011/a retained response that cannot be read is reported, an unknown format ignored", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		directory := t.TempDir()
		presenter.responses = state.NewResponses(directory)
		id := addRequest(t, presenter, "request")
		other := addRequest(t, presenter, "other")
		workspaceDirectory := filepath.Join(directory, string(presenter.workspace.ID))
		os.MkdirAll(filepath.Join(workspaceDirectory, string(id)+".json", "inner"), 0o700)
		presenter.responses.Save(presenter.workspace.ID, other, []byte(`{"format":99}`), nil)
		presenter.Command(`{"command":"select","id":"` + string(id) + `"}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		if !strings.HasPrefix(screen.messages[0], "The retained response cannot be read: ") {
			t.Errorf("messages = %v", screen.messages)
		}
		before := len(screen.views)
		presenter.Command(`{"command":"select","id":"` + string(other) + `"}`)
		pump(t, screen, func() bool { return len(screen.views) > before })
		if view := screen.views[len(screen.views)-1]; view.State != stateNone {
			t.Errorf("view = %+v", view)
		}
	})

	t.Run("MET-010/retained responses that cannot be deleted are reported", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		directory := t.TempDir()
		presenter.responses = state.NewResponses(directory)
		id := addRequest(t, presenter, "request")
		os.MkdirAll(filepath.Join(directory, string(presenter.workspace.ID), string(id)+".json", "inner"), 0o700)
		screen.answer = true
		presenter.Command(`{"command":"delete","id":"` + string(id) + `"}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		if !strings.HasPrefix(screen.messages[0], "The retained responses cannot be deleted: ") {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("MET-007/without retained responses nothing is kept or read", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		presenter.responses = nil
		id := addRequest(t, presenter, "request")
		// The empty view is shown before sending; a response arriving first
		// would discard it.
		pump(t, screen, func() bool { return len(screen.views) > 0 })
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		screen.answer = true
		presenter.Command(`{"command":"delete","id":"` + string(id) + `"}`)
		flush(t, presenter)
		if screen.views[0].State != stateNone || len(screen.messages) != 0 {
			t.Errorf("views = %+v, messages = %v", screen.views, screen.messages)
		}
	})

	t.Run("MET-010/an element that does not exist holds no requests", func(t *testing.T) {
		presenter, _, _ := newOpenPresenter(t)
		if got := presenter.requestsIn("01JDX3K7Q4N9V8R2T6W5Y1Z0AZ"); got != nil {
			t.Errorf("requestsIn() = %v", got)
		}
	})

	t.Run("MET-007/a decoded response keeps its state", func(t *testing.T) {
		response := &transport.Response{StatusCode: 200, Headers: http.Header{"Content-Encoding": {"br"}}, Decoded: false}
		view := buildView(response, nil, failingDecoder, defaultDisplayLimit)
		retained := newRetainedResponse(view, response, time.Now())
		if retained.Decoded || retained.view(nil, defaultDisplayLimit).Notice == "" {
			t.Errorf("retained = %+v", retained)
		}
	})
}

// flushTasks waits until the pending saves are written and runs the tasks
// they dispatched.
func flushTasks(t *testing.T, presenter *Presenter, screen *fakeScreen) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for presenter.cancel != nil && time.Now().Before(deadline) {
		select {
		case task := <-screen.tasks:
			task()
		case <-time.After(10 * time.Millisecond):
		}
	}
	flush(t, presenter)
	for len(screen.tasks) > 0 {
		(<-screen.tasks)()
	}
}
