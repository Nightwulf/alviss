package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

// chainPresenter is a presenter with a chain of three requests.
type chainPresenter struct {
	presenter            *Presenter
	screen               *fakeScreen
	api                  *model.API
	chain                *model.Chain
	region, hotel, offer model.ULID
}

func newChainPresenter(t *testing.T) *chainPresenter {
	t.Helper()
	presenter, screen, _ := newOpenPresenter(t)
	addRequest(t, presenter, "outside")
	api := presenter.workspace.APIs[0]
	presenter.Command(`{"command":"new_chain","name":"Booking","id":"` + string(api.ID) + `"}`)
	chain, _ := presenter.workspace.Chain(presenter.selected)
	if chain == nil {
		t.Fatal("the chain was not created and selected")
	}
	// A request created with the chain selected lies in the API and is
	// added to the chain by dragging it onto the chain (CHN-014).
	add := func(name string) model.ULID {
		presenter.Command(`{"command":"new_request","name":"` + name + `","id":"` + string(chain.ID) + `"}`)
		id := presenter.selected
		presenter.Command(`{"command":"move","id":"` + string(id) + `","parent":"` + string(chain.ID) + `","position":99}`)
		return id
	}
	fixture := &chainPresenter{presenter: presenter, screen: screen, api: api, chain: chain,
		region: add("region search"), hotel: add("hotel search"), offer: add("offer search")}
	presenter.Command(`{"command":"select","id":"` + string(chain.ID) + `"}`)
	return fixture
}

func (fixture *chainPresenter) setAction(id string, state actionState) {
	encoded, _ := json.Marshal(state)
	fixture.presenter.Command(`{"command":"set_action","id":"` + string(fixture.chain.ID) + `","action":"` + id + `","state":` + string(encoded) + `}`)
}

func (fixture *chainPresenter) lastChain() chainEditorView {
	return fixture.screen.chains[len(fixture.screen.chains)-1]
}

func TestChainEditor(t *testing.T) {
	t.Run("CHN-014/a chain is created in the API of the selected element and refers to requests dragged onto it", func(t *testing.T) {
		fixture := newChainPresenter(t)
		for _, selection := range []string{string(fixture.hotel), string(fixture.chain.ID), referenceID(fixture.chain.ID, fixture.hotel)} {
			fixture.presenter.Command(`{"command":"new_chain","name":"Chain ` + selection + `","id":"` + selection + `"}`)
			if _, api := fixture.presenter.workspace.Chain(fixture.presenter.selected); api != fixture.api {
				t.Errorf("the chain created with %s selected is not in the API", selection)
			}
		}
		if len(fixture.chain.Requests) != 3 || len(fixture.api.Items) != 8 {
			t.Errorf("chain = %v, API items = %d", fixture.chain.Requests, len(fixture.api.Items))
		}
	})

	t.Run("CHN-002/the chain editor shows the requests in execution order", func(t *testing.T) {
		fixture := newChainPresenter(t)
		shown := fixture.lastChain()
		var names []string
		for _, request := range shown.Requests {
			names = append(names, request.Method+" "+request.Name)
		}
		if strings.Join(names, ",") != "GET region search,GET hotel search,GET offer search" || len(shown.Actions) != 0 {
			t.Errorf("requests = %v, actions = %+v", names, shown.Actions)
		}
	})

	t.Run("CHN-003/actions are added, changed and deleted and shown with a label", func(t *testing.T) {
		fixture := newChainPresenter(t)
		fixture.setAction("", actionState{From: string(fixture.region), To: string(fixture.hotel), Source: model.SourceBody,
			SourceExpression: "$.regions[0].id", Target: model.TargetBody, TargetExpression: "$.regionId"})
		if problems := fixture.screen.actionProblems; len(problems) != 1 || problems[0] != "" {
			t.Fatalf("problems = %q", problems)
		}
		shown := fixture.lastChain()
		if len(shown.Actions) != 1 || shown.Actions[0].Label != "$.regions[0].id → body $.regionId" || !shown.Modified {
			t.Fatalf("chain = %+v", shown)
		}
		if !fixture.screen.lastSnapshot().Nodes[0].Children[1].Modified {
			t.Error("the modified chain is not marked in the tree")
		}
		changed := shown.Actions[0].actionState
		changed.Source, changed.SourceExpression, changed.Template = model.SourceHeader, "X-Region", "R-{{value}}"
		fixture.setAction(shown.Actions[0].ID, changed)
		if label := fixture.lastChain().Actions[0].Label; label != "header X-Region → body $.regionId as R-{{value}}" {
			t.Errorf("label = %q", label)
		}
		fixture.setAction("", actionState{From: string(fixture.hotel), To: string(fixture.offer), Source: model.SourceStatus,
			SourceExpression: "ignored", Target: model.TargetQuery, TargetExpression: "status"})
		third := fixture.lastChain().Actions[1]
		if third.Label != "status → query status" || third.SourceExpression != "" {
			t.Errorf("action = %+v", third)
		}
		fixture.setAction("", actionState{From: string(fixture.hotel), To: string(fixture.offer), Source: model.SourceStatus,
			Target: model.TargetHeader, TargetExpression: "X-Status"})
		if label := fixture.lastChain().Actions[2].Label; label != "status → header X-Status" {
			t.Errorf("label = %q", label)
		}
		fixture.presenter.Command(`{"command":"delete_action","id":"` + string(fixture.chain.ID) + `","action":"` + third.ID + `"}`)
		if actions := fixture.lastChain().Actions; len(actions) != 2 {
			t.Errorf("actions after deleting = %+v", actions)
		}
	})

	t.Run("CHN-004/an action that cannot be saved keeps the dialog open with the reason", func(t *testing.T) {
		fixture := newChainPresenter(t)
		valid := actionState{From: string(fixture.region), To: string(fixture.hotel), Source: model.SourceBody,
			SourceExpression: "$.hotels[0].code", Target: model.TargetQuery, TargetExpression: "code"}
		cases := map[string]func(state *actionState){
			"The path must select exactly one value, for example with an index such as [0].": func(state *actionState) { state.SourceExpression = "$.hotels[*].code" },
			"The path is no valid JSONPath":                                       func(state *actionState) { state.SourceExpression = "hotels" },
			"Enter the name of the header or query parameter.":                    func(state *actionState) { state.TargetExpression = " " },
			"The target request must come after the source request in the chain.": func(state *actionState) { state.From, state.To = string(fixture.offer), string(fixture.region) },
			"Choose a source and a target.":                                       func(state *actionState) { state.Source = "cookie" },
		}
		for want, change := range cases {
			state := valid
			change(&state)
			fixture.setAction("", state)
			if problem := fixture.screen.actionProblems[len(fixture.screen.actionProblems)-1]; !strings.HasPrefix(problem, want) {
				t.Errorf("problem = %q, want %q", problem, want)
			}
		}
		if fixture.chain.Modified() {
			t.Error("a refused action was stored")
		}
	})

	t.Run("CHN-018/actions whose source no longer precedes their target are marked invalid", func(t *testing.T) {
		fixture := newChainPresenter(t)
		fixture.setAction("", actionState{From: string(fixture.region), To: string(fixture.hotel), Source: model.SourceStatus,
			Target: model.TargetQuery, TargetExpression: "status"})
		fixture.presenter.Command(`{"command":"move","id":"` + referenceID(fixture.chain.ID, fixture.region) + `","parent":"` + string(fixture.chain.ID) + `","position":2}`)
		fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.chain.ID) + `"}`)
		if actions := fixture.lastChain().Actions; len(actions) != 1 || !actions[0].Invalid {
			t.Errorf("actions = %+v", actions)
		}
	})

	t.Run("CHN-003/action commands for unknown chains, invalid states and without workspace are ignored", func(t *testing.T) {
		fixture := newChainPresenter(t)
		fixture.presenter.Command(`{"command":"set_action","id":"` + string(fixture.chain.ID) + `","state":1}`)
		fixture.presenter.Command(`{"command":"set_action","id":"` + string(fixture.hotel) + `","state":{}}`)
		fixture.presenter.Command(`{"command":"delete_action","id":"` + string(fixture.hotel) + `","action":"x"}`)
		fixture.presenter.Command(`{"command":"delete_action","id":"` + string(fixture.chain.ID) + `","action":"x"}`)
		shown := len(fixture.screen.chains)
		presenter, screen := newTestPresenter(t)
		presenter.Command(`{"command":"set_action","id":"x","state":{}}`)
		presenter.Command(`{"command":"delete_action","id":"x","action":"y"}`)
		if len(fixture.screen.actionProblems) != 0 || len(fixture.screen.chains) != shown || len(screen.actionProblems) != 0 {
			t.Errorf("problems = %q", fixture.screen.actionProblems)
		}
	})

	t.Run("CHN-003/a changed action of a chain that is not selected is not shown", func(t *testing.T) {
		fixture := newChainPresenter(t)
		fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.hotel) + `"}`)
		shown := len(fixture.screen.chains)
		fixture.setAction("", actionState{From: string(fixture.region), To: string(fixture.hotel), Source: model.SourceStatus,
			Target: model.TargetQuery, TargetExpression: "status"})
		if len(fixture.screen.chains) != shown || !fixture.chain.Modified() {
			t.Errorf("chains shown = %d, before %d", len(fixture.screen.chains), shown)
		}
	})
}

func TestWarnBeforeExecute(t *testing.T) {
	t.Run("HTTP-026/a request marked warn before execute requires confirmation before every sending", func(t *testing.T) {
		server := echoServer(t)
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "delete all")
		state := editorState{Method: "GET", URL: server.URL + "/items", Body: bodyState{Type: model.BodyNone}, WarnBeforeExecute: true}
		encoded, _ := json.Marshal(state)
		presenter.EditorChanged(string(encoded))
		if values := presenter.workspace.Request(requestID).Values.Working(); !values.WarnBeforeExecute {
			t.Fatal("the marking was not stored")
		}
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		if !screen.lastRequest().WarnBeforeExecute {
			t.Error("the editor does not show the marking")
		}
		screen.answer = false
		presenter.Send(string(encoded))
		if len(screen.questions) != 1 || screen.questions[0] != "The request delete all is marked warn before execute. Send the GET request delete all anyway?" || presenter.cancel != nil {
			t.Fatalf("questions = %q", screen.questions)
		}
		screen.answer = true
		presenter.Send(string(encoded))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if len(screen.questions) != 2 || screen.responses[0].Body != "GET /items " {
			t.Errorf("questions = %q, response = %q", screen.questions, screen.responses[0].Body)
		}
	})

	t.Run("HTTP-026/ENV-009/warn before execute and a protected environment are confirmed in one question", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "change")
		api := presenter.workspace.APIs[0]
		production := addEnvironment(t, presenter, api, "production")
		production.Values.SetWorking(model.EnvironmentValues{Protected: true, BaseURL: "http://localhost:9"})
		presenter.Command(`{"command":"activate_environment","id":"` + string(api.ID) + `","environment":"` + string(production.ID) + `"}`)
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		state, _ := json.Marshal(editorState{Method: "DELETE", URL: "/items", Body: bodyState{Type: model.BodyNone}, WarnBeforeExecute: true})
		presenter.Send(string(state))
		want := "The request change is marked warn before execute. The environment production is protected. Send the DELETE request change anyway?"
		if len(screen.questions) != 1 || screen.questions[0] != want {
			t.Errorf("questions = %q", screen.questions)
		}
	})
}
