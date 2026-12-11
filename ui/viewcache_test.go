package ui

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

// blockSaves keeps pending saves from running until the returned function is
// called.
func blockSaves(t *testing.T, presenter *Presenter) func() {
	t.Helper()
	gate := make(chan struct{})
	presenter.saves.run(func() { <-gate })
	released := false
	release := func() {
		if !released {
			released = true
			close(gate)
		}
	}
	t.Cleanup(release)
	return release
}

// lastKey returns the key the last view was shown with.
func (fixture *displayFixture) lastKey() int64 {
	return fixture.screen.keys[len(fixture.screen.keys)-1]
}

// forgottenKeys returns all keys whose documents the bridge was told to
// discard, and whether it was told to discard all.
func (fixture *displayFixture) forgottenKeys() ([]int64, bool) {
	var keys []int64
	all := false
	for _, call := range fixture.screen.forgotten {
		keys = append(keys, call.keys...)
		all = all || call.all
	}
	slices.Sort(keys)
	return keys, all
}

func TestKeptViews(t *testing.T) {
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

	t.Run("RSP-035/a kept view is shown at once with the key of its response, without waiting for saves", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, second, firstKey, secondKey := twoRequests(t, fixture)
		if firstKey == 0 || secondKey == 0 || firstKey == secondKey {
			t.Fatalf("keys %d and %d", firstKey, secondKey)
		}
		release := blockSaves(t, fixture.presenter)
		for round := range 2 {
			for _, step := range []struct {
				id   model.ULID
				path string
				key  int64
			}{{first, "/a", firstKey}, {second, "/b", secondKey}} {
				before := len(fixture.screen.views)
				fixture.presenter.Command(`{"command":"select","id":"` + string(step.id) + `"}`)
				if len(fixture.screen.views) != before+1 {
					t.Fatalf("round %d: %s was not shown at once", round, step.path)
				}
				if view := fixture.screen.views[before]; !strings.Contains(view.Body, step.path) || fixture.lastKey() != step.key {
					t.Errorf("round %d: shown %s with key %d, want %s with key %d", round, view.Body, fixture.lastKey(), step.path, step.key)
				}
			}
		}
		release()
	})

	t.Run("RSP-036/a view whose document the bridge discarded is read again", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, _, firstKey, _ := twoRequests(t, fixture)
		fixture.presenter.Command(`{"command":"response_discarded","key":` + strconv.FormatInt(firstKey, 10) + `}`)
		fixture.presenter.Command(`{"command":"response_discarded","key":999}`)
		if display := fixture.presenter.displays[first]; display.view != nil || fixture.presenter.kept[firstKey] != nil {
			t.Fatal("the view was not released")
		}
		release := blockSaves(t, fixture.presenter)
		before := len(fixture.screen.views)
		fixture.presenter.Command(`{"command":"select","id":"` + string(first) + `"}`)
		if len(fixture.screen.views) != before {
			t.Fatal("the view was shown without reading the retained response")
		}
		release()
		pump(t, fixture.screen, func() bool { return len(fixture.screen.views) > before })
		if view := fixture.screen.views[len(fixture.screen.views)-1]; !strings.Contains(view.Body, "/a") || fixture.lastKey() != firstKey {
			t.Errorf("shown %s with key %d", view.Body, fixture.lastKey())
		}
		if fixture.presenter.kept[firstKey] == nil {
			t.Error("the view read again is not kept")
		}
	})

	t.Run("RSP-037/sending a request again discards the views of its former responses only", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		first, second, firstKey, secondKey := twoRequests(t, fixture)
		fixture.leaveAs(t, "", first)
		formerDisplay := fixture.presenter.displays[first]
		fixture.screen.forgotten = nil
		fixture.send(t, "/a-again")
		newKey := fixture.lastKey()
		if keys, all := fixture.forgottenKeys(); !slices.Equal(keys, []int64{firstKey}) || all {
			t.Errorf("forgotten %v, all %v", keys, all)
		}
		if formerDisplay.view != nil || fixture.presenter.kept[firstKey] != nil || newKey == firstKey || fixture.presenter.kept[newKey] == nil {
			t.Error("the former view is still kept or the new one is not")
		}
		if fixture.presenter.kept[secondKey] == nil || fixture.presenter.displays[second].view == nil {
			t.Error("the view of the other request was released")
		}
	})

	t.Run("RSP-037/deleting a request discards the views of its responses", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		fixture.screen.answer = true
		first, _, firstKey, secondKey := twoRequests(t, fixture)
		fixture.screen.forgotten = nil
		fixture.presenter.Command(`{"command":"delete","id":"` + string(first) + `"}`)
		if keys, _ := fixture.forgottenKeys(); !slices.Equal(keys, []int64{firstKey}) {
			t.Errorf("forgotten %v", keys)
		}
		if fixture.presenter.kept[firstKey] != nil || fixture.presenter.kept[secondKey] == nil {
			t.Error("the wrong views were released")
		}
	})

	t.Run("RSP-037/closing the workspace discards all views", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		twoRequests(t, fixture)
		fixture.screen.forgotten = nil
		fixture.presenter.Command(`{"command":"close_workspace"}`)
		if _, all := fixture.forgottenKeys(); !all || len(fixture.presenter.kept) != 0 {
			t.Errorf("all %v, kept %v", all, fixture.presenter.kept)
		}
	})

	t.Run("RSP-037/running a chain again discards the views of the responses of its former run", func(t *testing.T) {
		chain := newBookingChain(t, bookingServer(t))
		fixture := &displayFixture{presenter: chain.presenter, screen: chain.screen}
		chain.run(t, "run_chain")
		var former []int64
		for index := range 3 {
			chain.presenter.Command(`{"command":"select_run_entry","position":` + strconv.Itoa(index) + `}`)
			former = append(former, fixture.lastKey())
		}
		slices.Sort(former)
		chain.run(t, "run_chain")
		keys, _ := fixture.forgottenKeys()
		for _, key := range former {
			if !slices.Contains(keys, key) || chain.presenter.kept[key] != nil {
				t.Errorf("the view %d of the former run is kept, forgotten %v", key, keys)
			}
		}
	})

	t.Run("RSP-036/the size of kept views reaches the bridge at start and on every change", func(t *testing.T) {
		fixture := newDisplayFixture(t)
		if window := fixture.presenter.WindowState(); window.ResponseCacheLimit != 32<<20 {
			t.Errorf("window = %+v", window)
		}
		fixture.presenter.Command(`{"command":"preferences","state":{"appearance":"dark","secret_store":"system","vault_lock_minutes":15,"response_cache_mib":8}}`)
		if limits := fixture.screen.cacheLimits; len(limits) != 1 || limits[0] != 8<<20 {
			t.Errorf("limits = %v", limits)
		}
	})
}
