package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

// bookingServer answers the three requests of the booking chain: the region
// search returns a region, the hotel search echoes its body and the header
// X-Region and returns a hotel, the offer search echoes its query. /missing
// answers 404.
func bookingServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/regions":
			io.WriteString(writer, `{"regions": [{"id": "R-17"}]}`)
		case "/hotels":
			echo, _ := json.Marshal(map[string]string{"body": string(body), "region": request.Header.Get("X-Region")})
			io.WriteString(writer, `{"hotels": [{"code": "H1"}], "echo": `+string(echo)+`}`)
		case "/offers":
			io.WriteString(writer, `{"query": "`+request.URL.RawQuery+`"}`)
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// newBookingChain returns a chain presenter whose requests send to server,
// with the actions of the acceptance criteria of T-66.
func newBookingChain(t *testing.T, server *httptest.Server) *chainPresenter {
	t.Helper()
	fixture := newChainPresenter(t)
	fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: server.URL})
	set := func(id model.ULID, values model.RequestValues) {
		fixture.presenter.workspace.Request(id).Values.SetWorking(values)
	}
	set(fixture.region, model.RequestValues{Method: "POST", URL: "/regions", Body: model.Body{Type: model.BodyNone}})
	set(fixture.hotel, model.RequestValues{Method: "POST", URL: "/hotels", Body: model.Body{Type: model.BodyJSON, Lines: []string{`{"regionId": null, "nights": 2}`}}})
	set(fixture.offer, model.RequestValues{Method: "GET", URL: "/offers?currency=EUR", Body: model.Body{Type: model.BodyNone}})
	fixture.setAction("", actionState{From: string(fixture.region), To: string(fixture.hotel), Source: model.SourceBody,
		SourceExpression: "$.regions[0].id", Target: model.TargetBody, TargetExpression: "$.regionId"})
	fixture.setAction("", actionState{From: string(fixture.region), To: string(fixture.hotel), Source: model.SourceBody,
		SourceExpression: "$.regions[0].id", Target: model.TargetHeader, TargetExpression: "X-Region"})
	fixture.setAction("", actionState{From: string(fixture.hotel), To: string(fixture.offer), Source: model.SourceBody,
		SourceExpression: "$.hotels[0].code", Target: model.TargetQuery, TargetExpression: "hotelCode"})
	return fixture
}

func (fixture *chainPresenter) run(t *testing.T, command string) *chainRun {
	t.Helper()
	fixture.presenter.Command(`{"command":"` + command + `","id":"` + string(fixture.chain.ID) + `"}`)
	run := fixture.presenter.runs[fixture.chain.ID]
	if run == nil {
		t.Fatal("no run was started")
	}
	pump(t, fixture.screen, func() bool { return !run.running })
	return run
}

func (fixture *chainPresenter) lastRun() chainRunView {
	return fixture.screen.runs[len(fixture.screen.runs)-1]
}

func states(run *chainRun) string {
	var result []string
	for _, entry := range run.entries {
		result = append(result, entry.State)
	}
	return strings.Join(result, ",")
}

func TestChainRun(t *testing.T) {
	t.Run("CHN-005/CHN-006/a run carries values into body, header and query of the following requests without changing them", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		run := fixture.run(t, "run_chain")
		if states(run) != "done,done,done" || fixture.presenter.cancel != nil {
			t.Fatalf("states = %s", states(run))
		}
		hotel := run.views[1].view.Body
		if !strings.Contains(hotel, `{\"regionId\": \"R-17\", \"nights\": 2}`) || !strings.Contains(hotel, `"region":"R-17"`) {
			t.Errorf("hotel search received %s", hotel)
		}
		if offer := run.views[2].view.Body; !strings.Contains(offer, `"query": "currency=EUR&hotelCode=H1"`) {
			t.Errorf("offer search received %s", offer)
		}
		if body := fixture.presenter.workspace.Request(fixture.hotel).Values.Working().Body.Lines; body[0] != `{"regionId": null, "nights": 2}` {
			t.Errorf("the stored request changed: %q", body)
		}
		shown := fixture.lastRun()
		if len(shown.Entries) != 3 || shown.Entries[2].Status != 200 || shown.Entries[0].DurationUS <= 0 || shown.Selected != 2 || shown.Restart != "" {
			t.Errorf("run = %+v", shown)
		}
	})

	t.Run("CHN-010/the responses of a run are retained", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		fixture.run(t, "run_chain")
		flush(t, fixture.presenter)
		for _, id := range []model.ULID{fixture.region, fixture.hotel, fixture.offer} {
			if _, _, found, err := fixture.presenter.responses.Load(fixture.presenter.workspace.ID, id); !found || err != nil {
				t.Errorf("the response of %s was not retained: %v", id, err)
			}
		}
	})

	t.Run("CHN-007/a status of 400 or higher stops the run, which restarts from that request", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		hotel := fixture.presenter.workspace.Request(fixture.hotel)
		values := hotel.Values.Working()
		values.URL = "/missing"
		hotel.Values.SetWorking(values)
		run := fixture.run(t, "run_chain")
		if states(run) != "done,failed,pending" || run.entries[1].Reason != "The request returned the status 404." || fixture.lastRun().Restart != "hotel search" {
			t.Fatalf("states = %s, run = %+v", states(run), fixture.lastRun())
		}
		values.URL = "/hotels"
		hotel.Values.SetWorking(values)
		region := run.views[0]
		run = fixture.run(t, "restart_chain")
		if states(run) != "done,done,done" || run.views[0] != region {
			t.Errorf("states after restart = %s", states(run))
		}
		if offer := run.views[2].view.Body; !strings.Contains(offer, "hotelCode=H1") {
			t.Errorf("offer search received %s", offer)
		}
	})

	t.Run("CHN-007/a request that fails or an action that cannot be applied stops the run", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		fixture.setAction("", actionState{From: string(fixture.hotel), To: string(fixture.offer), Source: model.SourceBody,
			SourceExpression: "$.missing", Target: model.TargetQuery, TargetExpression: "x"})
		run := fixture.run(t, "run_chain")
		if states(run) != "done,done,failed" || !strings.Contains(run.entries[2].Reason, "The path $.missing selects no value in the response.") {
			t.Errorf("states = %s, reason = %q", states(run), run.entries[2].Reason)
		}
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: "http://127.0.0.1:1"})
		run = fixture.run(t, "run_chain")
		if states(run) != "failed,pending,pending" || run.entries[0].Reason == "" {
			t.Errorf("states = %s, reason = %q", states(run), run.entries[0].Reason)
		}
	})

	t.Run("HTTP-026/a request marked warn before execute is confirmed within a run", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		hotel := fixture.presenter.workspace.Request(fixture.hotel)
		values := hotel.Values.Working()
		values.WarnBeforeExecute = true
		hotel.Values.SetWorking(values)
		fixture.screen.answer = false
		run := fixture.run(t, "run_chain")
		if states(run) != "done,failed,pending" || run.entries[1].Reason != "The request was not confirmed." || len(fixture.screen.questions) != 1 {
			t.Errorf("states = %s, questions = %q", states(run), fixture.screen.questions)
		}
		fixture.screen.answer = true
		if run = fixture.run(t, "run_chain"); states(run) != "done,done,done" {
			t.Errorf("states after confirming = %s", states(run))
		}
	})

	t.Run("HTTP-009/cancelling stops the run", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		fixture.presenter.Command(`{"command":"run_chain","id":"` + string(fixture.chain.ID) + `"}`)
		fixture.presenter.Cancel()
		run := fixture.presenter.runs[fixture.chain.ID]
		pump(t, fixture.screen, func() bool { return !run.running })
		if states(run) != "failed,pending,pending" || run.entries[0].Reason != "The run was cancelled." {
			t.Errorf("states = %s, reason = %q", states(run), run.entries[0].Reason)
		}
	})

	t.Run("CHN-013/a chain with invalid actions or without requests is not run", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		fixture.presenter.Command(`{"command":"move","id":"` + referenceID(fixture.chain.ID, fixture.region) + `","parent":"` + string(fixture.chain.ID) + `","position":2}`)
		fixture.presenter.Command(`{"command":"run_chain","id":"` + string(fixture.chain.ID) + `"}`)
		if fixture.presenter.runs[fixture.chain.ID] != nil || !strings.Contains(fixture.screen.messages[len(fixture.screen.messages)-1], "invalid actions") {
			t.Errorf("messages = %q", fixture.screen.messages)
		}
		fixture.presenter.Command(`{"command":"new_chain","name":"Empty","id":"` + string(fixture.api.ID) + `"}`)
		empty := fixture.presenter.selected
		fixture.presenter.Command(`{"command":"run_chain","id":"` + string(empty) + `"}`)
		if fixture.presenter.runs[empty] != nil || fixture.screen.messages[len(fixture.screen.messages)-1] != "The chain Empty contains no requests." {
			t.Errorf("messages = %q", fixture.screen.messages)
		}
	})

	t.Run("CHN-009/the run list is shown with the chain and selects the shown response", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		run := fixture.run(t, "run_chain")
		fixture.presenter.Command(`{"command":"select_run_entry","position":0}`)
		if last := fixture.screen.views[len(fixture.screen.views)-1]; last.Body != run.views[0].view.Body || fixture.lastRun().Selected != 0 {
			t.Errorf("shown = %q", last.Body)
		}
		shown := len(fixture.screen.runs)
		fixture.presenter.Command(`{"command":"select_run_entry","position":7}`)
		fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.hotel) + `"}`)
		if len(fixture.screen.runs) != shown+1 || len(fixture.lastRun().Entries) != 0 {
			t.Errorf("the run list was not hidden: %+v", fixture.screen.runs[shown:])
		}
		fixture.presenter.Command(`{"command":"select_run_entry","position":0}`)
		fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.offer) + `"}`)
		if len(fixture.screen.runs) != shown+1 {
			t.Error("the hidden run list was hidden again")
		}
		fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.chain.ID) + `"}`)
		if len(fixture.lastRun().Entries) != 3 {
			t.Errorf("the run list was not shown again: %+v", fixture.lastRun())
		}
	})

	t.Run("CHN-009/a run continues while another element is selected, without showing its list", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		fixture.presenter.Command(`{"command":"run_chain","id":"` + string(fixture.chain.ID) + `"}`)
		fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.hotel) + `"}`)
		shown := len(fixture.screen.runs)
		run := fixture.presenter.runs[fixture.chain.ID]
		pump(t, fixture.screen, func() bool { return !run.running })
		if states(run) != "done,done,done" || len(fixture.screen.runs) != shown {
			t.Errorf("states = %s, runs shown %d, before %d", states(run), len(fixture.screen.runs), shown)
		}
	})

	t.Run("CHN-009/a request without response of a run shows no response", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		hotel := fixture.presenter.workspace.Request(fixture.hotel)
		values := hotel.Values.Working()
		values.URL = "/missing"
		hotel.Values.SetWorking(values)
		fixture.run(t, "run_chain")
		fixture.presenter.Command(`{"command":"select_run_entry","position":2}`)
		if last := fixture.screen.views[len(fixture.screen.views)-1]; last.State != stateNone {
			t.Errorf("shown = %+v", last)
		}
	})

	t.Run("CHN-005/run commands without workspace, for unknown chains, while sending or without failure are ignored", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		fixture.presenter.Command(`{"command":"run_chain","id":"` + string(fixture.hotel) + `"}`)
		fixture.presenter.Command(`{"command":"restart_chain","id":"` + string(fixture.chain.ID) + `"}`)
		if len(fixture.presenter.runs) != 0 {
			t.Errorf("runs = %v", fixture.presenter.runs)
		}
		run := fixture.run(t, "run_chain")
		fixture.presenter.Command(`{"command":"restart_chain","id":"` + string(fixture.chain.ID) + `"}`)
		if run.running {
			t.Error("a complete run was restarted")
		}
		fixture.presenter.Command(`{"command":"run_chain","id":"` + string(fixture.chain.ID) + `"}`)
		fixture.presenter.Command(`{"command":"run_chain","id":"` + string(fixture.chain.ID) + `"}`)
		running := fixture.presenter.runs[fixture.chain.ID]
		pump(t, fixture.screen, func() bool { return !running.running })
		presenter, _ := newTestPresenter(t)
		presenter.Command(`{"command":"run_chain","id":"x"}`)
		presenter.Command(`{"command":"restart_chain","id":"x"}`)
		presenter.Command(`{"command":"select_run_entry","position":0}`)
	})
}
