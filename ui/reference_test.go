package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

func TestChainReferences(t *testing.T) {
	reference := func(fixture *chainPresenter, request model.ULID) string {
		return referenceID(fixture.chain.ID, request)
	}
	selectID := func(fixture *chainPresenter, id string) {
		fixture.presenter.Command(`{"command":"select","id":"` + id + `"}`)
	}
	lastMessage := func(fixture *chainPresenter) string {
		return fixture.screen.messages[len(fixture.screen.messages)-1]
	}

	t.Run("CHN-014/the tree shows the requests of a chain below it as references", func(t *testing.T) {
		fixture := newChainPresenter(t)
		var chain treeEntry
		for _, node := range fixture.screen.lastSnapshot().Nodes[0].Children {
			if node.ID == string(fixture.chain.ID) {
				chain = node
			}
		}
		if chain.Kind != model.KindChain || len(chain.Children) != 3 || chain.Children[1].Kind != kindReference ||
			chain.Children[1].ID != reference(fixture, fixture.hotel) || chain.Children[1].Name != "hotel search" {
			t.Errorf("chain node = %+v", chain)
		}
	})

	t.Run("CHN-015/a request selected below a chain is shown read-only and stays selected there", func(t *testing.T) {
		fixture := newChainPresenter(t)
		selectID(fixture, reference(fixture, fixture.hotel))
		if shown := fixture.screen.lastRequest(); shown.ID != string(fixture.hotel) || shown.Chain != "Booking" {
			t.Errorf("editor = %+v", shown)
		}
		fixture.presenter.showWorkspace()
		snapshot := fixture.screen.lastSnapshot()
		if snapshot.Selected != reference(fixture, fixture.hotel) || !slices.Contains(snapshot.Expanded, string(fixture.chain.ID)) {
			t.Errorf("selected %q, expanded %v", snapshot.Selected, snapshot.Expanded)
		}
		fixture.presenter.EditorChanged(editorJSON("DELETE", "/changed", ""))
		if fixture.presenter.workspace.Request(fixture.hotel).Modified() {
			t.Error("the read-only request was changed")
		}
		selectID(fixture, string(fixture.hotel))
		if shown := fixture.screen.lastRequest(); shown.Chain != "" {
			t.Errorf("the request in its API is shown read-only: %+v", shown)
		}
	})

	t.Run("CHN-011/CHN-015/a request selected below a chain is sent with its stored values", func(t *testing.T) {
		server := echoServer(t)
		fixture := newChainPresenter(t)
		fixture.presenter.workspace.Request(fixture.hotel).Values.SetWorking(model.RequestValues{Method: "PUT", URL: server.URL + "/hotels", Body: model.Body{Type: model.BodyNone}})
		selectID(fixture, reference(fixture, fixture.hotel))
		fixture.presenter.Send(editorJSON("DELETE", "/ignored", ""))
		pump(t, fixture.screen, func() bool { return len(fixture.screen.responses) > 0 })
		if body := fixture.screen.responses[0].Body; body != "PUT /hotels " {
			t.Errorf("sent %q", body)
		}
	})

	t.Run("CHN-015/a request below a chain is neither renamed nor duplicated", func(t *testing.T) {
		fixture := newChainPresenter(t)
		items := len(fixture.api.Items)
		fixture.presenter.Command(`{"command":"rename","id":"` + reference(fixture, fixture.hotel) + `","name":"renamed"}`)
		fixture.presenter.Command(`{"command":"duplicate","id":"` + reference(fixture, fixture.hotel) + `"}`)
		if fixture.presenter.workspace.Request(fixture.hotel).Name != "hotel search" || len(fixture.api.Items) != items {
			t.Error("the request below the chain was changed")
		}
	})

	t.Run("CHN-014/removing a request from a chain keeps the request", func(t *testing.T) {
		fixture := newChainPresenter(t)
		selectID(fixture, reference(fixture, fixture.hotel))
		fixture.presenter.Command(`{"command":"delete","id":"` + reference(fixture, fixture.hotel) + `"}`)
		if len(fixture.chain.Requests) != 2 || fixture.presenter.workspace.Request(fixture.hotel) == nil || fixture.presenter.selected != fixture.chain.ID ||
			fixture.presenter.selectedChain != "" {
			t.Errorf("chain = %v, selected %s", fixture.chain.Requests, fixture.presenter.selected)
		}
	})

	t.Run("CHN-014/requests are reordered within their chain only, and added once", func(t *testing.T) {
		fixture := newChainPresenter(t)
		fixture.presenter.Command(`{"command":"move","id":"` + reference(fixture, fixture.offer) + `","parent":"` + string(fixture.chain.ID) + `","position":0}`)
		if fixture.chain.Requests[0] != fixture.offer {
			t.Errorf("order = %v", fixture.chain.Requests)
		}
		fixture.presenter.Command(`{"command":"move","id":"` + reference(fixture, fixture.offer) + `","parent":"` + string(fixture.api.ID) + `","position":0}`)
		if lastMessage(fixture) != "The element cannot be moved there." || fixture.chain.Requests[0] != fixture.offer {
			t.Errorf("messages = %q, order = %v", fixture.screen.messages, fixture.chain.Requests)
		}
		fixture.presenter.Command(`{"command":"move","id":"` + string(fixture.offer) + `","parent":"` + string(fixture.chain.ID) + `","position":0}`)
		if lastMessage(fixture) != "The request is already in the chain." || len(fixture.chain.Requests) != 3 {
			t.Errorf("messages = %q", fixture.screen.messages)
		}
	})

	t.Run("CHN-021/deleting a request lists its chains and removes it from them", func(t *testing.T) {
		fixture := newChainPresenter(t)
		selectID(fixture, reference(fixture, fixture.hotel))
		fixture.screen.answer = true
		fixture.presenter.Command(`{"command":"delete","id":"` + string(fixture.hotel) + `"}`)
		question := fixture.screen.questions[len(fixture.screen.questions)-1]
		if !strings.Contains(question, "Booking") || len(fixture.chain.Requests) != 2 || fixture.presenter.selectedChain != "" || fixture.presenter.selected != "" {
			t.Errorf("question = %q, chain = %v, selected %q below %q", question, fixture.chain.Requests, fixture.presenter.selected, fixture.presenter.selectedChain)
		}
	})

	t.Run("ORG-018/a request created with a request below a chain selected lies in the API", func(t *testing.T) {
		fixture := newChainPresenter(t)
		fixture.presenter.Command(`{"command":"new_request","name":"new","id":"` + reference(fixture, fixture.hotel) + `"}`)
		if parent, _ := fixture.presenter.workspace.Parent(fixture.presenter.selected); parent != fixture.api.ID || len(fixture.chain.Requests) != 3 {
			t.Errorf("parent = %s", parent)
		}
	})
}

func TestTokenChain(t *testing.T) {
	t.Run("CHN-019/CHN-020/the token of the first response reaches later requests, keeping the scheme of their authentication", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.URL.Path == "/token" {
				io.WriteString(writer, `{"access_token": "T0K3N", "token_type": "Bearer"}`)
				return
			}
			io.WriteString(writer, request.Method+" "+request.Header.Get("Authorization"))
		}))
		t.Cleanup(server.Close)
		fixture := newChainPresenter(t)
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: server.URL})
		fixture.api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthBearer, Token: "expired"}})
		set := func(id model.ULID, method, path string) {
			fixture.presenter.workspace.Request(id).Values.SetWorking(model.RequestValues{Method: method, URL: path, Body: model.Body{Type: model.BodyNone}})
		}
		set(fixture.region, "POST", "/token")
		set(fixture.hotel, "GET", "/orders")
		set(fixture.offer, "DELETE", "/orders/1")
		for _, target := range []model.ULID{fixture.hotel, fixture.offer} {
			fixture.setAction("", actionState{From: string(fixture.region), To: string(target), Source: model.SourceBody,
				SourceExpression: "$.access_token", Target: model.TargetHeader, TargetExpression: "Authorization"})
		}
		run := fixture.run(t, "run_chain")
		if states(run) != "done,done,done" {
			t.Fatalf("states = %s, %+v", states(run), run.entries)
		}
		if list, cancel := run.views[1].view.Body, run.views[2].view.Body; list != "GET Bearer T0K3N" || cancel != "DELETE Bearer T0K3N" {
			t.Errorf("list received %q, cancel %q", list, cancel)
		}
	})
}

func TestChainAndRequestEdits(t *testing.T) {
	t.Run("WS-007/a chain with changed actions is saved", func(t *testing.T) {
		fixture := newChainPresenter(t)
		fixture.setAction("", actionState{From: string(fixture.region), To: string(fixture.hotel), Source: model.SourceStatus,
			Target: model.TargetQuery, TargetExpression: "status"})
		fixture.presenter.Command(`{"command":"save"}`)
		if fixture.chain.Modified() {
			t.Error("the chain is still modified")
		}
	})

	t.Run("HTTP-029/HTTP-030/a request shows the headers of its API and suppresses them", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		api.Values = model.NewTracked(model.APIValues{Settings: model.DefaultSettings(), Headers: []model.Header{{Name: "X-Trace", Value: "1", Enabled: true}}})
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		if inherited := screen.lastRequest().Inherited; len(inherited) != 1 || inherited[0].From != api.Name || !inherited[0].Sent {
			t.Errorf("inherited = %+v", inherited)
		}
		state := editorState{Method: "GET", URL: "/", Body: bodyState{Type: model.BodyNone}, SuppressHeaders: []string{"X-Trace", " "}}
		encoded, _ := json.Marshal(state)
		presenter.EditorChanged(string(encoded))
		if suppressed := presenter.workspace.Request(requestID).Values.Working().SuppressHeaders; len(suppressed) != 1 || suppressed[0] != "X-Trace" {
			t.Errorf("suppressed = %v", suppressed)
		}
	})

	t.Run("ORG-009/an API is moved within the workspace", func(t *testing.T) {
		presenter, _, _ := newOpenPresenter(t)
		presenter.Command(`{"command":"new_api","name":"First"}`)
		presenter.Command(`{"command":"new_api","name":"Second"}`)
		second := presenter.workspace.APIs[1].ID
		presenter.Command(`{"command":"move","id":"` + string(second) + `","position":0}`)
		if presenter.workspace.APIs[0].ID != second {
			t.Error("the API was not moved")
		}
	})

	t.Run("ORG-009/a request is reordered within its API without message", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		first := addRequest(t, presenter, "first")
		addRequest(t, presenter, "second")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"move","id":"` + string(first) + `","parent":"` + string(api.ID) + `","position":1}`)
		if api.Items[1].ItemID() != first || len(screen.messages) != 0 {
			t.Errorf("items = %v, messages = %q", api.Items, screen.messages)
		}
	})
}
