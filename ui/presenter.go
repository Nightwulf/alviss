// Package ui contains the presenters that drive the views through the bridge.
package ui

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/state"
	"nightwulf.org/alviss/store"
	"nightwulf.org/alviss/transport"
)

// editorState is the state of the request editor as sent by the bridge.
type editorState struct {
	Method  string      `json:"method"`
	URL     string      `json:"url"`
	Query   []editorRow `json:"query"`
	Headers []editorRow `json:"headers"`
	Body    string      `json:"body"`
}

type editorRow struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

// screen is the user interface as seen by the presenter. The bridge
// implements it; tests replace it.
type screen interface {
	Dispatch(task func())
	SetSending(sending bool)
	ShowResponse(view responseView, encodedView string)
	SetWorkspace(snapshot string)
	ShowRequest(request string)
	SetRequestTitle(name string, modified bool)
	ShowMessage(text string)
	Confirm(question string, answered func(accepted bool))
}

// bridgeScreen implements screen through the bridge.
type bridgeScreen struct{}

// Presenter drives the user interface: the workspace tree, the request editor
// and sending requests. Its exported methods and all its fields are used on
// the UI thread only; file access runs in goroutines.
type Presenter struct {
	screen screen
	client *transport.Client
	// cancel is set while a request is running.
	cancel context.CancelFunc

	workspace *model.Workspace
	path      string
	readOnly  bool
	lock      *store.Lock
	watcher   *store.Watcher
	selected  model.ULID
	expanded  []string
	// generation changes whenever another workspace is opened, so that
	// results of file operations for an older one are ignored.
	generation int
	saves      *saver
	state      state.State
}

// NewPresenter returns a presenter that executes requests with client and
// starts with the user interface state saved.
func NewPresenter(client *transport.Client, saved state.State) *Presenter {
	return newPresenter(bridgeScreen{}, client, saved)
}

func newPresenter(view screen, client *transport.Client, saved state.State) *Presenter {
	if saved.ExpandedNodes == nil {
		saved.ExpandedNodes = map[string][]string{}
	}
	return &Presenter{screen: view, client: client, saves: newSaver(), state: saved}
}

// Handlers returns the handlers that connect the bridge to the presenter.
func (presenter *Presenter) Handlers() bridge.Handlers {
	return bridge.Handlers{
		SendRequested:   presenter.Send,
		CancelRequested: presenter.Cancel,
		EditorChanged:   presenter.EditorChanged,
		Command:         presenter.Command,
		WindowClosing:   presenter.WindowClosing,
	}
}

// WindowState returns the saved state of the main window.
func (presenter *Presenter) WindowState() bridge.WindowState {
	return bridge.WindowState{Geometry: presenter.state.WindowGeometry, SplitterState: presenter.state.SplitterState}
}

// WindowClosing records the state of the main window.
func (presenter *Presenter) WindowClosing(geometry, splitterState []byte) {
	presenter.state.WindowGeometry = geometry
	presenter.state.SplitterState = splitterState
}

// Shutdown finishes all pending saves, releases the workspace and returns the
// user interface state to persist. It is called after the event loop ended.
func (presenter *Presenter) Shutdown() state.State {
	presenter.releaseWorkspace()
	presenter.saves.stop()
	return presenter.state
}

// Send starts sending the request described by the editor state, given as
// JSON. It returns immediately and shows the response when it arrives. The
// current, unsaved values of the editor are sent (WS-009).
func (presenter *Presenter) Send(editorJSON string) {
	if presenter.cancel != nil {
		return
	}
	var state editorState
	if err := json.Unmarshal([]byte(editorJSON), &state); err != nil {
		view := responseView{State: stateError, Error: err.Error()}
		presenter.screen.ShowResponse(view, encodeView(view))
		return
	}
	request, err := buildRequest(state)
	if err != nil {
		view := responseView{State: stateError, Error: err.Error()}
		presenter.screen.ShowResponse(view, encodeView(view))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	presenter.cancel = cancel
	presenter.screen.SetSending(true)
	go func() {
		response, err := presenter.client.Do(ctx, request)
		view := buildView(response, err, bridge.DecodeText)
		encoded := encodeView(view)
		presenter.screen.Dispatch(func() { presenter.finish(view, encoded) })
	}()
}

// Cancel aborts the running request, if any.
func (presenter *Presenter) Cancel() {
	if presenter.cancel != nil {
		presenter.cancel()
	}
}

func (presenter *Presenter) finish(view responseView, encodedView string) {
	presenter.cancel()
	presenter.cancel = nil
	presenter.screen.SetSending(false)
	presenter.screen.ShowResponse(view, encodedView)
}

func (bridgeScreen) Dispatch(task func())    { bridge.Dispatch(task) }
func (bridgeScreen) SetSending(sending bool) { bridge.SetSending(sending) }
func (bridgeScreen) SetWorkspace(snapshot string) {
	bridge.SetWorkspace(snapshot)
}
func (bridgeScreen) ShowRequest(request string) { bridge.ShowRequest(request) }
func (bridgeScreen) SetRequestTitle(name string, modified bool) {
	bridge.SetRequestTitle(name, modified)
}
func (bridgeScreen) ShowMessage(text string) { bridge.ShowMessage(text) }
func (bridgeScreen) Confirm(question string, answered func(bool)) {
	bridge.Confirm(question, answered)
}

// ShowResponse shows view, whose JSON description is encodedView.
func (bridgeScreen) ShowResponse(view responseView, encodedView string) {
	var tree bridge.TreeSource
	if view.Tree != nil {
		tree = view.Tree
	}
	bridge.ShowResponse(encodedView, view.Body, view.PrettyBody, tree)
}

// buildRequest converts the editor state into a request. Disabled query
// parameters and headers and rows without a name are left out.
func buildRequest(state editorState) (transport.Request, error) {
	if state.Method == "" {
		return transport.Request{}, errors.New(i18n.Tr("Enter a method."))
	}
	if state.URL == "" {
		return transport.Request{}, errors.New(i18n.Tr("Enter a URL."))
	}
	request := transport.Request{
		Method: state.Method,
		URL:    appendQuery(state.URL, state.Query),
	}
	for _, row := range state.Headers {
		if row.Enabled && row.Name != "" {
			request.Headers = append(request.Headers, transport.Header{Name: row.Name, Value: row.Value})
		}
	}
	if state.Body != "" {
		request.Body = []byte(state.Body)
	}
	return request, nil
}

// appendQuery appends the enabled query parameters to rawURL in their order.
// A fragment of rawURL is dropped, because it is never sent.
func appendQuery(rawURL string, rows []editorRow) string {
	base, _, _ := strings.Cut(rawURL, "#")
	var parameters []string
	for _, row := range rows {
		if row.Enabled && row.Name != "" {
			parameters = append(parameters, url.QueryEscape(row.Name)+"="+url.QueryEscape(row.Value))
		}
	}
	if len(parameters) == 0 {
		return base
	}
	separator := "?"
	if strings.Contains(base, "?") {
		separator = "&"
		if strings.HasSuffix(base, "?") || strings.HasSuffix(base, "&") {
			separator = ""
		}
	}
	return base + separator + strings.Join(parameters, "&")
}
