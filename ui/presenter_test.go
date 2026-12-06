package ui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"nightwulf.org/alviss/state"
	"nightwulf.org/alviss/transport"
)

func TestNewPresenter(t *testing.T) {
	t.Run("PLAT-009/the presenter starts with the normalized settings and the saved window", func(t *testing.T) {
		saved := state.State{WindowGeometry: []byte("geometry"), SplitterState: []byte("splitter")}
		presenter := NewPresenter(transport.NewClient("test"), saved, state.Settings{Appearance: "purple"})
		defer presenter.Shutdown()
		window := presenter.WindowState()
		if window.Appearance != state.AppearanceDark || string(window.Geometry) != "geometry" || string(window.SplitterState) != "splitter" ||
			window.HighlightLimit != 2<<20 {
			t.Errorf("window = %+v", window)
		}
		handlers := presenter.Handlers()
		if handlers.SendRequested == nil || handlers.CancelRequested == nil || handlers.EditorChanged == nil || handlers.Command == nil ||
			handlers.WindowClosing == nil || handlers.Started == nil || handlers.TemplateSpans == nil || handlers.TemplateHover == nil ||
			handlers.TemplateCompletions == nil {
			t.Errorf("handlers = %+v", handlers)
		}
	})

	t.Run("the state of the closing window is kept", func(t *testing.T) {
		presenter, _ := newTestPresenter(t)
		presenter.WindowClosing([]byte("closed geometry"), []byte("closed splitter"))
		if saved := presenter.Shutdown(); string(saved.WindowGeometry) != "closed geometry" || string(saved.SplitterState) != "closed splitter" {
			t.Errorf("saved = %+v", saved)
		}
	})
}

func TestSendAndCancel(t *testing.T) {
	t.Run("HTTP-001/only a selected request is sent, one at a time", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		presenter.Command(`{"command":"new_api","name":"API"}`)
		presenter.Send(editorJSON("GET", "http://127.0.0.1:1/", ""))
		addRequest(t, presenter, "request")
		if presenter.cancel != nil {
			t.Error("a request was sent without a selected request")
		}
		running := func() {}
		presenter.cancel = running
		presenter.Send(editorJSON("GET", "http://127.0.0.1:1/", ""))
		if len(screen.responses) != 0 || presenter.workspace.Request(presenter.selected).Values.Working().URL != "" {
			t.Errorf("responses = %d", len(screen.responses))
		}
		presenter.cancel = nil
	})

	t.Run("HTTP-015/a request cancelled before it is sent shows the cancellation", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "request")
		presenter.Send(editorJSON("GET", "http://127.0.0.1:1/", ""))
		presenter.Cancel()
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if screen.responses[0].State != stateCancelled {
			t.Errorf("view = %+v", screen.responses[0])
		}
	})
}

func TestPresenterResponseCommands(t *testing.T) {
	t.Run("RSP-014/without a response nothing is saved, a failed save is reported", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Write([]byte("body"))
		}))
		defer server.Close()
		presenter, screen, path := newOpenPresenter(t)
		target := filepath.Join(filepath.Dir(path), "missing", "body.txt")
		presenter.Command(`{"command":"save_body","path":"` + target + `"}`)
		addRequest(t, presenter, "request")
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		presenter.Command(`{"command":"save_body","path":"` + target + `"}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		if !strings.HasPrefix(screen.messages[0], "The body cannot be saved: ") {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("SRCH-001/RSP-027/invalid searches and paths without a response are ignored", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		presenter.Command(`{"command":"search","state":"not an object"}`)
		presenter.Command(`{"command":"response_path","line":0,"column":0}`)
		if len(screen.searches) != 0 || len(screen.paths) != 0 || presenter.pathRequest != 0 {
			t.Errorf("searches = %v, paths = %v", screen.searches, screen.paths)
		}
	})
}
