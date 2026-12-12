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

// showAt selects id and returns the view shown for it and its key.
func (fixture *displayFixture) showAt(t *testing.T, id model.ULID) (responseView, int64) {
	t.Helper()
	before := len(fixture.screen.views)
	fixture.presenter.Command(`{"command":"select","id":"` + string(id) + `"}`)
	pump(t, fixture.screen, func() bool { return len(fixture.screen.views) > before })
	last := len(fixture.screen.views) - 1
	return fixture.screen.views[last], fixture.screen.keys[last]
}

func TestResponseDisplay(t *testing.T) {
	// twoRequests sends a request to /a and one to /b and returns them with
	// the keys of their responses; the response of b is shown.
	twoRequests := func(t *testing.T, fixture *displayFixture) (model.ULID, model.ULID, int64, int64) {
		t.Helper()
		first := addRequest(t, fixture.presenter, "a")
		fixture.send(t, "/a")
		firstKey := fixture.lastKey()
		second := addRequest(t, fixture.presenter, "b")
		fixture.send(t, "/b")
		return first, second, firstKey, fixture.lastKey()
	}

	t.Run("RSP-038/switching between two responses shows each with the key of its response", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, second, firstKey, secondKey := twoRequests(t, fixture)
		// The bridge shows the retained view of a key as the user left it.
		steps := []struct {
			show model.ULID
			path string
			key  int64
		}{
			{first, "/a", firstKey},
			{second, "/b", secondKey},
			{first, "/a", firstKey},
			{second, "/b", secondKey},
		}
		for _, step := range steps {
			if view, key := fixture.showAt(t, step.show); !strings.Contains(view.Body, step.path) || key != step.key {
				t.Errorf("%s shown with key %d, want %s with key %d", view.Body, key, step.path, step.key)
			}
		}
	})

	t.Run("RSP-031/RSP-039/sending a request again shows its new response with a new key, the other keeps its key", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, second, firstKey, secondKey := twoRequests(t, fixture)
		fixture.showAt(t, first)
		fixture.send(t, "/a-again")
		newKey := fixture.lastKey()
		if newKey == firstKey || newKey == secondKey {
			t.Errorf("the new response of a has the key %d", newKey)
		}
		if _, key := fixture.showAt(t, second); key != secondKey {
			t.Errorf("b shown with key %d, want %d", key, secondKey)
		}
		if view, key := fixture.showAt(t, first); key != newKey || !strings.Contains(view.Body, "/a-again") {
			t.Errorf("a shown with key %d: %s", key, view.Body)
		}
	})

	t.Run("RSP-038/a failed send keeps the key of the last response", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, second, firstKey, _ := twoRequests(t, fixture)
		fixture.showAt(t, first)
		before := len(fixture.screen.responses)
		fixture.presenter.Send(editorJSON("GET", "http://127.0.0.1:1/unreachable", ""))
		pump(t, fixture.screen, func() bool { return len(fixture.screen.responses) > before && fixture.presenter.cancel == nil })
		if view := fixture.screen.responses[len(fixture.screen.responses)-1]; view.State != stateError {
			t.Fatalf("view = %+v", view)
		}
		fixture.showAt(t, second)
		if view, key := fixture.showAt(t, first); key != firstKey || !strings.Contains(view.Body, "/a") {
			t.Errorf("a shown with key %d, want %d: %s", key, firstKey, view.Body)
		}
	})

	t.Run("RSP-033/closing or switching the workspace forgets the responses shown", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, second, firstKey, secondKey := twoRequests(t, fixture)
		fixture.showAt(t, first)
		fixture.presenter.Command(`{"command":"save"}`)
		flush(t, fixture.presenter)
		other := filepath.Join(t.TempDir(), "other.json")
		fixture.presenter.Command(`{"command":"new_workspace","path":"` + other + `"}`)
		pump(t, fixture.screen, func() bool { return fixture.presenter.path == other && fixture.presenter.lock != nil })
		openAndWait(t, fixture.presenter, fixture.screen, fixture.path)
		// a is selected again on opening, so b is selected first.
		for _, id := range []model.ULID{second, first} {
			if view, key := fixture.showAt(t, id); view.State != stateOK || key == firstKey || key == secondKey {
				t.Errorf("%s shown with the former key %d: %+v", id, key, view)
			}
		}
		fixture.presenter.Command(`{"command":"close_workspace"}`)
		if len(fixture.presenter.displays) != 0 {
			t.Errorf("displays %v", fixture.presenter.displays)
		}
	})

	t.Run("RSP-033/after a restart, retained responses are shown again", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, _, _, _ := twoRequests(t, fixture)
		fixture.presenter.Command(`{"command":"save"}`)
		flush(t, fixture.presenter)
		responses := fixture.presenter.responses
		fixture.presenter.Shutdown()
		restarted, screen := newTestPresenter(t)
		restarted.responses = responses
		openAndWait(t, restarted, screen, fixture.path)
		again := &displayFixture{presenter: restarted, screen: screen, path: fixture.path, server: fixture.server}
		if view, key := again.showAt(t, first); view.State != stateOK || key == 0 {
			t.Errorf("a shown with key %d: %+v", key, view)
		}
	})

	t.Run("RSP-038/the responses of a chain run keep their keys, also at their requests", func(t *testing.T) {
		fixture := newBookingChain(t, bookingServer(t))
		fixture.run(t, "run_chain")
		screen, presenter := fixture.screen, fixture.presenter
		selectEntry := func(index int) int64 {
			t.Helper()
			before := len(screen.views)
			presenter.Command(`{"command":"select_run_entry","position":` + strconv.Itoa(index) + `}`)
			pump(t, screen, func() bool { return len(screen.views) > before })
			return screen.keys[len(screen.keys)-1]
		}
		region, hotel := selectEntry(0), selectEntry(1)
		if region == 0 || hotel == 0 || region == hotel {
			t.Fatalf("keys %d and %d", region, hotel)
		}
		if key := selectEntry(0); key != region {
			t.Errorf("region search shown with key %d, want %d", key, region)
		}
		if key := selectEntry(1); key != hotel {
			t.Errorf("hotel search shown with key %d, want %d", key, hotel)
		}
		// The response of a run is the last response of its request.
		views := &displayFixture{presenter: presenter, screen: screen}
		if view, key := views.showAt(t, fixture.hotel); key != hotel || !strings.Contains(view.Body, "hotels") {
			t.Errorf("hotel search shown with key %d: %s", key, view.Body)
		}
	})

	t.Run("MET-011/after a chain run was shown, selecting the request shown before shows its own response again", func(t *testing.T) {
		fixture := newBookingChain(t, bookingServer(t))
		fixture.run(t, "run_chain")
		screen, presenter := fixture.screen, fixture.presenter
		views := &displayFixture{presenter: presenter, screen: screen}
		if view, _ := views.showAt(t, fixture.region); !strings.Contains(view.Body, "regions") {
			t.Fatalf("region search shows %s", view.Body)
		}
		presenter.Command(`{"command":"select","id":"` + string(fixture.chain.ID) + `"}`)
		presenter.Command(`{"command":"select_run_entry","position":2}`)
		if view := screen.views[len(screen.views)-1]; !strings.Contains(view.Body, "query") {
			t.Fatalf("the run shows %s", view.Body)
		}
		if view, _ := views.showAt(t, fixture.region); !strings.Contains(view.Body, "regions") {
			t.Errorf("region search shows %s", view.Body)
		}
	})
}
