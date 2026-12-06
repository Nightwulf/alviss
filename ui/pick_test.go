package ui

import (
	"strconv"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

func TestUseAsAction(t *testing.T) {
	body := "{\n  \"regionId\": null,\n  \"token\": \"Bearer {{env.token}}\",\n  \"count\": {{env.count}}\n}"
	selectReference := func(fixture *chainPresenter, request model.ULID) {
		fixture.presenter.Command(`{"command":"select","id":"` + referenceID(fixture.chain.ID, request) + `"}`)
	}
	target := func(fixture *chainPresenter, request model.ULID, value string, offset int) {
		selectReference(fixture, request)
		fixture.presenter.Command(`{"command":"action_target","value":` + quoteJSON(value) + `,"position":` + strconv.Itoa(offset) + `}`)
	}
	lastMessage := func(fixture *chainPresenter) string {
		return fixture.screen.messages[len(fixture.screen.messages)-1]
	}
	lastAction := func(fixture *chainPresenter) model.Action {
		actions := fixture.chain.Values.Working().Actions
		return actions[len(actions)-1]
	}

	t.Run("CHN-017/a value of a response of a run and a value of the JSON body of a later request become an action", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		fixture.run(t, "run_chain")
		fixture.presenter.Command(`{"command":"select_run_entry","position":0}`)
		// The response is {"regions": [{"id": "R-17"}]}, pretty-printed.
		fixture.presenter.Command(`{"command":"action_source","line":3,"column":12}`)
		if want := "Action source $.regions[0].id of region search in Booking. Now use as action target on a value of the JSON body of a later request of the chain."; len(fixture.screen.pending) != 1 || fixture.screen.pending[0] != want {
			t.Fatalf("pending = %q", fixture.screen.pending)
		}
		target(fixture, fixture.offer, body, strings.Index(body, "null"))
		if created := lastAction(fixture); created.From != fixture.region || created.To != fixture.offer || created.SourceExpression != "$.regions[0].id" || created.TargetExpression != "$.regionId" {
			t.Errorf("action = %+v", created)
		}
		if last := fixture.screen.pending[len(fixture.screen.pending)-1]; last != "Action created in Booking: $.regions[0].id → body $.regionId" || fixture.presenter.picked != nil {
			t.Errorf("pending = %q", fixture.screen.pending)
		}
	})

	t.Run("CHN-017/the response of a request selected below the chain is a source", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		selectReference(fixture, fixture.region)
		fixture.presenter.Send(editorJSON("POST", "/regions", ""))
		pump(t, fixture.screen, func() bool { return len(fixture.screen.responses) > 0 })
		fixture.presenter.Command(`{"command":"action_source","line":1,"column":4}`)
		if picked := fixture.presenter.picked; picked == nil || picked.request != fixture.region || picked.chain != fixture.chain.ID || picked.path != "$.regions" {
			t.Errorf("picked = %+v", picked)
		}
	})

	t.Run("CHN-017/template expressions in the body do not move the target", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		fixture.presenter.picked = &pickedSource{chain: fixture.chain.ID, request: fixture.region, path: "$.regions[0].id"}
		target(fixture, fixture.hotel, body, strings.Index(body, "{{env.count}}")+3)
		if created := lastAction(fixture); created.TargetExpression != "$.count" {
			t.Errorf("action = %+v", created)
		}
	})

	t.Run("CHN-017/a source needs a JSON response of a request of a chain that later requests follow", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		fixture.presenter.Command(`{"command":"action_source","line":0,"column":0}`)
		if !strings.HasPrefix(lastMessage(fixture), "Use as action source takes") {
			t.Errorf("message without response = %q", fixture.screen.messages)
		}
		run := fixture.run(t, "run_chain")
		fixture.presenter.Command(`{"command":"select_run_entry","position":2}`)
		fixture.presenter.Command(`{"command":"action_source","line":0,"column":0}`)
		if len(fixture.screen.messages) != 2 {
			t.Errorf("messages for the last request = %q", fixture.screen.messages)
		}
		// The same request selected in its API belongs to no chain.
		fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.region) + `"}`)
		fixture.presenter.Command(`{"command":"action_source","line":0,"column":0}`)
		if len(fixture.screen.messages) != 3 {
			t.Errorf("messages for a request in its API = %q", fixture.screen.messages)
		}
		// A response that is no JSON offers no source.
		fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.chain.ID) + `"}`)
		run.views[0].view.text.json = false
		fixture.presenter.Command(`{"command":"select_run_entry","position":0}`)
		fixture.presenter.Command(`{"command":"action_source","line":3,"column":12}`)
		if fixture.presenter.picked != nil || len(fixture.screen.pending) != 0 {
			t.Errorf("picked = %+v", fixture.presenter.picked)
		}
	})

	t.Run("CHN-017/a target needs a source and a later request of its chain with a JSON body", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		target(fixture, fixture.hotel, body, 0)
		if !strings.HasPrefix(lastMessage(fixture), "Choose a value with use as action source") {
			t.Errorf("message without source = %q", fixture.screen.messages)
		}
		fixture.presenter.picked = &pickedSource{chain: fixture.chain.ID, request: fixture.hotel, path: "$.hotels[0].code"}
		target(fixture, fixture.region, body, 0)
		if !strings.HasPrefix(lastMessage(fixture), "The target must be a value of the JSON body of a later request") {
			t.Errorf("message for an earlier request = %q", fixture.screen.messages)
		}
		fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.offer) + `"}`)
		fixture.presenter.Command(`{"command":"action_target","value":"{}","position":0}`)
		if len(fixture.screen.messages) != 3 {
			t.Errorf("messages for a request in its API = %q", fixture.screen.messages)
		}
		target(fixture, fixture.offer, "{not json", 0)
		if lastMessage(fixture) != "The body of offer search is no valid JSON." || fixture.presenter.picked == nil {
			t.Errorf("message for an invalid body = %q", fixture.screen.messages)
		}
		fixture.presenter.picked.chain = "unknown"
		target(fixture, fixture.offer, body, 0)
		if len(fixture.screen.messages) != 5 {
			t.Errorf("messages for an unknown chain = %q", fixture.screen.messages)
		}
		presenter, _ := newTestPresenter(t)
		presenter.Command(`{"command":"action_source","line":0,"column":0}`)
		presenter.Command(`{"command":"action_target","value":"{}","position":0}`)
	})

	t.Run("CHN-017/a request not in the chain has no later request", func(t *testing.T) {
		fixture := newChainPresenter(t)
		if hasLater(fixture.chain, "unknown") || hasLater(fixture.chain, fixture.offer) || !hasLater(fixture.chain, fixture.region) {
			t.Error("hasLater() is wrong")
		}
	})
}
