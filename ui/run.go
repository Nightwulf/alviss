package ui

import (
	"context"
	"errors"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
	"nightwulf.org/alviss/transport"
)

// States of the requests of a chain run (CHN-009).
const (
	runPending = "pending"
	runRunning = "running"
	runDone    = "done"
	runFailed  = "failed"
)

// chainRun is the last run of a chain in this session (CHN-005 to CHN-010).
type chainRun struct {
	chain *model.Chain
	api   *model.API
	// requests are the requests of the chain when the run started.
	requests []*model.Request
	entries  []runEntry
	// views are the responses received, by entry; nil while none.
	views    []*shownView
	sources  map[model.ULID]resolve.ActionSource
	selected int
	running  bool
	// failed is the index of the request that stopped the run, or -1.
	failed int
}

// shownView is a response view with its encoding.
type shownView struct {
	view    responseView
	encoded string
}

// runEntry is a request of a chain run as listed by the bridge, see
// bridge_set_chain_run in bridge.h.
type runEntry struct {
	Request    string `json:"request"`
	Name       string `json:"name"`
	State      string `json:"state"`
	Status     int    `json:"status,omitempty"`
	DurationUS int64  `json:"duration_us,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// chainRunView is a chain run as shown by the bridge, see
// bridge_set_chain_run in bridge.h. It is empty while no run is shown.
type chainRunView struct {
	Chain    string     `json:"chain,omitempty"`
	Entries  []runEntry `json:"entries,omitempty"`
	Selected int        `json:"selected,omitempty"`
	Running  bool       `json:"running,omitempty"`
	// Restart names the request the run can be restarted from (CHN-007).
	Restart string `json:"restart,omitempty"`
}

// runChain runs the chain id from its first request (CHN-005).
func (presenter *Presenter) runChain(id model.ULID) {
	if presenter.workspace == nil || presenter.cancel != nil {
		return
	}
	chain, api := presenter.workspace.Chain(id)
	if chain == nil {
		return
	}
	if len(chain.InvalidActions()) > 0 {
		presenter.screen.ShowMessage(i18n.Tr("The chain %1 has invalid actions. Correct or delete them before running the chain.", chain.Name))
		return
	}
	run := &chainRun{chain: chain, api: api, sources: map[model.ULID]resolve.ActionSource{}, failed: -1}
	for _, id := range chain.Requests {
		request := presenter.workspace.Request(id)
		run.requests = append(run.requests, request)
		run.entries = append(run.entries, runEntry{Request: string(request.ID), Name: request.Name, State: runPending})
		run.views = append(run.views, nil)
	}
	if len(run.requests) == 0 {
		presenter.screen.ShowMessage(i18n.Tr("The chain %1 contains no requests.", chain.Name))
		return
	}
	presenter.runs[id] = run
	presenter.begin(run, 0)
}

// restartChain runs the chain id again from the request that stopped its
// last run (CHN-007).
func (presenter *Presenter) restartChain(id model.ULID) {
	run := presenter.runs[id]
	if run == nil || run.failed < 0 || presenter.cancel != nil || presenter.workspace == nil {
		return
	}
	for idx := run.failed; idx < len(run.entries); idx++ {
		run.entries[idx] = runEntry{Request: run.entries[idx].Request, Name: run.entries[idx].Name, State: runPending}
		run.views[idx] = nil
	}
	presenter.begin(run, run.failed)
}

// begin starts run at the request index as one send operation that can be
// cancelled as a whole (HTTP-009).
func (presenter *Presenter) begin(run *chainRun, index int) {
	ctx, cancel := context.WithCancel(context.Background())
	presenter.cancel = cancel
	presenter.screen.SetSending(true)
	run.running, run.failed = true, -1
	presenter.step(run, ctx, index)
}

// step sends the request index of run, after confirmation where required
// (HTTP-026, ENV-009), or ends the run after the last request.
func (presenter *Presenter) step(run *chainRun, ctx context.Context, index int) {
	if index == len(run.requests) {
		presenter.end(run, -1, "")
		return
	}
	request := run.requests[index]
	send := func() {
		run.entries[index].State = runRunning
		run.selected = index
		presenter.showRun(run)
		values := request.Values.Working()
		actions := run.chain.Values.Working().Actions
		presenter.chainToken(ctx, request, run.api, func(value string, err error) {
			switch {
			case ctx.Err() != nil:
				presenter.end(run, index, i18n.Tr("The run was cancelled."))
			case errors.Is(err, errNotConfirmed):
				presenter.end(run, index, i18n.Tr("The request was not confirmed."))
			case err != nil:
				presenter.end(run, index, err.Error())
			default:
				presenter.startJob(sendJob{request: request, api: run.api, ctx: ctx, chain: run.chain.Name,
					adjust: tokenAdjust(value, func(prepared *resolve.Outgoing) error {
						return resolve.ApplyActions(prepared, actions, request.ID, values.Body.Type, run.sources)
					}),
					done: func(view responseView, encoded string, response *transport.Response) {
						presenter.received(run, ctx, index, &shownView{view: view, encoded: encoded}, response)
					}})
			}
		})
	}
	question := presenter.confirmation(request, run.api)
	if question == "" {
		send()
		return
	}
	presenter.screen.Confirm(question, func(accepted bool) {
		if accepted && ctx.Err() == nil {
			send()
			return
		}
		presenter.end(run, index, i18n.Tr("The request was not confirmed."))
	})
}

// received records the response of the request index of run and continues
// with the next request, or stops the run if the request failed or returned
// a status of 400 or higher (CHN-007).
func (presenter *Presenter) received(run *chainRun, ctx context.Context, index int, shown *shownView, response *transport.Response) {
	run.views[index] = shown
	entry := &run.entries[index]
	entry.Status = shown.view.Status
	if shown.view.Metrics != nil {
		entry.DurationUS = shown.view.Metrics.TotalMicros
	}
	switch {
	case shown.view.State == stateCancelled:
		presenter.end(run, index, i18n.Tr("The run was cancelled."))
	case response == nil:
		presenter.end(run, index, shown.view.Error)
	case response.StatusCode >= 400:
		presenter.end(run, index, i18n.Tr("The request returned the status %1.", response.StatusCode))
	default:
		entry.State = runDone
		run.sources[run.requests[index].ID] = resolve.ActionSource{Status: response.StatusCode, Headers: response.Headers, Body: response.Body}
		presenter.step(run, ctx, index+1)
	}
}

// end ends run, which stopped at the request failed for reason, or ran
// completely if failed is -1.
func (presenter *Presenter) end(run *chainRun, failed int, reason string) {
	if failed >= 0 {
		run.entries[failed].State, run.entries[failed].Reason = runFailed, reason
		run.selected = failed
	}
	run.running, run.failed = false, failed
	presenter.cancel()
	presenter.cancel = nil
	presenter.screen.SetSending(false)
	presenter.showRun(run)
}

// showRun shows run in the response column while its chain is selected,
// together with the response of the selected request (CHN-009).
func (presenter *Presenter) showRun(run *chainRun) {
	if presenter.selected != run.chain.ID {
		return
	}
	view := chainRunView{Chain: string(run.chain.ID), Entries: run.entries, Selected: run.selected, Running: run.running}
	if run.failed >= 0 {
		view.Restart = run.entries[run.failed].Name
	}
	presenter.runShown = true
	presenter.screen.SetChainRun(encodeJSON(view))
	if shown := run.views[run.selected]; shown != nil {
		presenter.show(shown.view, shown.encoded)
		return
	}
	none := responseView{State: stateNone}
	presenter.show(none, encodeView(none))
}

// selectRunEntry shows the response of the request index of the run of the
// selected chain (CHN-009).
func (presenter *Presenter) selectRunEntry(index int) {
	run := presenter.runs[presenter.selected]
	if run == nil || index < 0 || index >= len(run.entries) {
		return
	}
	run.selected = index
	presenter.showRun(run)
}
