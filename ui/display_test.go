package ui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

// displayFixture is a presenter with requests whose responses echo their
// path.
type displayFixture struct {
	presenter *Presenter
	screen    *fakeScreen
	path      string
	server    *httptest.Server
}

func newDisplayFixture(t *testing.T) *displayFixture {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		io.WriteString(writer, `{"path":"`+request.URL.Path+`"}`)
	}))
	t.Cleanup(server.Close)
	presenter, screen, path := newOpenPresenter(t)
	return &displayFixture{presenter: presenter, screen: screen, path: path, server: server}
}

// send sends the selected request to path and waits for its response.
func (fixture *displayFixture) send(t *testing.T, path string) {
	t.Helper()
	before := len(fixture.screen.responses)
	fixture.presenter.Send(editorJSON("GET", fixture.server.URL+path, ""))
	pump(t, fixture.screen, func() bool { return len(fixture.screen.responses) > before && fixture.presenter.cancel == nil })
	flush(t, fixture.presenter)
}

// leaveAs lets the response view report state for the response shown, as if
// the user had folded and scrolled it so, and selects id. It returns the view
// shown for id and the state restored with it.
func (fixture *displayFixture) leaveAs(t *testing.T, state string, id model.ULID) (responseView, string) {
	t.Helper()
	fixture.screen.responseState = state
	before := len(fixture.screen.views)
	fixture.presenter.Command(`{"command":"select","id":"` + string(id) + `"}`)
	pump(t, fixture.screen, func() bool { return len(fixture.screen.views) > before })
	last := len(fixture.screen.views) - 1
	return fixture.screen.views[last], fixture.screen.restores[last]
}

// lastRestore returns the state restored with the last view shown.
func (fixture *displayFixture) lastRestore() string {
	return fixture.screen.restores[len(fixture.screen.restores)-1]
}

func TestResponseDisplay(t *testing.T) {
	// twoRequests sends a request to /a and one to /b; the response of b is
	// shown.
	twoRequests := func(t *testing.T, fixture *displayFixture) (model.ULID, model.ULID) {
		t.Helper()
		first := addRequest(t, fixture.presenter, "a")
		fixture.send(t, "/a")
		second := addRequest(t, fixture.presenter, "b")
		fixture.send(t, "/b")
		return first, second
	}

	t.Run("RSP-031/RSP-032/switching between two responses keeps how each was left", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, second := twoRequests(t, fixture)
		if restore := fixture.lastRestore(); restore != "" {
			t.Fatalf("a new response is restored as %q", restore)
		}
		// The response of a was shown fresh and left expanded.
		view, restore := fixture.leaveAs(t, "b-1", first)
		if !strings.Contains(view.Body, "/a") || restore != "" {
			t.Errorf("a shown with %q: %s", restore, view.Body)
		}
		// Each step leaves the response shown with a state and expects the
		// state the next response was left with before.
		steps := []struct {
			leave   string
			show    model.ULID
			path    string
			restore string
		}{
			{"a-1", second, "/b", "b-1"},
			{"b-2", first, "/a", "a-1"},
			{"a-2", second, "/b", "b-2"},
			{"b-3", first, "/a", "a-2"},
		}
		for _, step := range steps {
			if view, restore := fixture.leaveAs(t, step.leave, step.show); !strings.Contains(view.Body, step.path) || restore != step.restore {
				t.Errorf("leaving as %s: %s shown with %q, want %q", step.leave, view.Body, restore, step.restore)
			}
		}
	})

	t.Run("RSP-032/sending a request again shows its new response expanded, the other keeps its state", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, second := twoRequests(t, fixture)
		fixture.leaveAs(t, "b-folded", first)
		fixture.screen.responseState = "a-old"
		fixture.send(t, "/a-again")
		if restore := fixture.lastRestore(); restore != "" {
			t.Errorf("the new response of a is restored as %q", restore)
		}
		if _, restore := fixture.leaveAs(t, "a-new", second); restore != "b-folded" {
			t.Errorf("b shown with %q", restore)
		}
		if view, restore := fixture.leaveAs(t, "b-folded", first); restore != "a-new" || !strings.Contains(view.Body, "/a-again") {
			t.Errorf("a shown with %q: %s", restore, view.Body)
		}
	})

	t.Run("RSP-032/a failed send keeps the state of the last response", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, second := twoRequests(t, fixture)
		fixture.leaveAs(t, "b-folded", first)
		fixture.screen.responseState = "a-folded"
		before := len(fixture.screen.responses)
		fixture.presenter.Send(editorJSON("GET", "http://127.0.0.1:1/unreachable", ""))
		pump(t, fixture.screen, func() bool { return len(fixture.screen.responses) > before && fixture.presenter.cancel == nil })
		if view := fixture.screen.responses[len(fixture.screen.responses)-1]; view.State != stateError {
			t.Fatalf("view = %+v", view)
		}
		fixture.leaveAs(t, "error", second)
		if view, restore := fixture.leaveAs(t, "b-folded", first); restore != "a-folded" || !strings.Contains(view.Body, "/a") {
			t.Errorf("a shown with %q: %s", restore, view.Body)
		}
	})

	t.Run("RSP-033/closing or switching the workspace forgets the states", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, second := twoRequests(t, fixture)
		fixture.leaveAs(t, "b-folded", first)
		fixture.leaveAs(t, "a-folded", second)
		fixture.presenter.Command(`{"command":"save"}`)
		flush(t, fixture.presenter)
		other := filepath.Join(t.TempDir(), "other.json")
		fixture.presenter.Command(`{"command":"new_workspace","path":"` + other + `"}`)
		pump(t, fixture.screen, func() bool { return fixture.presenter.path == other && fixture.presenter.lock != nil })
		openAndWait(t, fixture.presenter, fixture.screen, fixture.path)
		for _, id := range []model.ULID{first, second} {
			if view, restore := fixture.leaveAs(t, "", id); view.State != stateOK || restore != "" {
				t.Errorf("%s shown with %q: %+v", id, restore, view)
			}
		}
		fixture.presenter.Command(`{"command":"close_workspace"}`)
		if fixture.presenter.display != nil || len(fixture.presenter.displays) != 0 {
			t.Errorf("display %v, displays %v", fixture.presenter.display, fixture.presenter.displays)
		}
	})

	t.Run("RSP-033/after a restart, retained responses are shown expanded", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, _ := twoRequests(t, fixture)
		fixture.leaveAs(t, "b-folded", first)
		fixture.presenter.Command(`{"command":"save"}`)
		flush(t, fixture.presenter)
		responses := fixture.presenter.responses
		fixture.presenter.Shutdown()
		restarted, screen := newTestPresenter(t)
		restarted.responses = responses
		openAndWait(t, restarted, screen, fixture.path)
		again := &displayFixture{presenter: restarted, screen: screen, path: fixture.path, server: fixture.server}
		if view, restore := again.leaveAs(t, "", first); view.State != stateOK || restore != "" {
			t.Errorf("a shown with %q: %+v", restore, view)
		}
	})

	t.Run("RSP-032/the responses of a chain run keep their states, also at their requests", func(t *testing.T) {
		fixture := newBookingChain(t, bookingServer(t))
		fixture.run(t, "run_chain")
		screen, presenter := fixture.screen, fixture.presenter
		selectEntry := func(state string, index int) string {
			t.Helper()
			screen.responseState = state
			before := len(screen.views)
			presenter.Command(`{"command":"select_run_entry","position":` + strconv.Itoa(index) + `}`)
			pump(t, screen, func() bool { return len(screen.views) > before })
			return screen.restores[len(screen.restores)-1]
		}
		selectEntry("offer-folded", 0)
		selectEntry("region-folded", 1)
		if restore := selectEntry("hotel-folded", 0); restore != "region-folded" {
			t.Errorf("region search shown with %q", restore)
		}
		if restore := selectEntry("region-folded", 1); restore != "hotel-folded" {
			t.Errorf("hotel search shown with %q", restore)
		}
		// The response of a run is the last response of its request.
		views := &displayFixture{presenter: presenter, screen: screen}
		if view, restore := views.leaveAs(t, "hotel-folded-2", fixture.hotel); restore != "hotel-folded-2" || !strings.Contains(view.Body, "hotels") {
			t.Errorf("hotel search shown with %q: %s", restore, view.Body)
		}
	})

	t.Run("MET-011/after a chain run was shown, selecting the request shown before shows its own response again", func(t *testing.T) {
		fixture := newBookingChain(t, bookingServer(t))
		fixture.run(t, "run_chain")
		screen, presenter := fixture.screen, fixture.presenter
		views := &displayFixture{presenter: presenter, screen: screen}
		if view, _ := views.leaveAs(t, "", fixture.region); !strings.Contains(view.Body, "regions") {
			t.Fatalf("region search shows %s", view.Body)
		}
		presenter.Command(`{"command":"select","id":"` + string(fixture.chain.ID) + `"}`)
		presenter.Command(`{"command":"select_run_entry","position":2}`)
		if view := screen.views[len(screen.views)-1]; !strings.Contains(view.Body, "query") {
			t.Fatalf("the run shows %s", view.Body)
		}
		if view, _ := views.leaveAs(t, "", fixture.region); !strings.Contains(view.Body, "regions") {
			t.Errorf("region search shows %s", view.Body)
		}
	})
}
