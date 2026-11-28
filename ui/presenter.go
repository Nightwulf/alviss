// Package ui contains the presenters that drive the views through the bridge.
package ui

import (
	"context"
	"encoding/json"
	"errors"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/state"
	"nightwulf.org/alviss/store"
	"nightwulf.org/alviss/transport"
)

// screen is the user interface as seen by the presenter. The bridge
// implements it; tests replace it.
type screen interface {
	Dispatch(task func())
	SetSending(sending bool)
	ShowResponse(view responseView, encodedView string)
	SetWorkspace(snapshot string)
	ShowRequest(request string)
	ShowAPI(api string)
	ShowGroup(group string)
	SetEnvironments(selector string)
	SetEditorTitle(name string, modified bool)
	SetEnvironmentModified(id string, modified bool)
	ShowMessage(text string)
	Confirm(question string, answered func(accepted bool))
}

// bridgeScreen implements screen through the bridge.
type bridgeScreen struct{}

// Presenter drives the user interface: the workspace tree, the editors and
// sending requests. Its exported methods and all its fields are used on the
// UI thread only; file access runs in goroutines.
type Presenter struct {
	screen screen
	client *transport.Client
	// cancel is set while a request is running.
	cancel context.CancelFunc
	// secrets supplies the values of secrets.
	secrets secretSource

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
	return &Presenter{screen: view, client: client, saves: newSaver(), state: saved, secrets: noSecretStore}
}

// Handlers returns the handlers that connect the bridge to the presenter.
func (presenter *Presenter) Handlers() bridge.Handlers {
	return bridge.Handlers{
		SendRequested:       presenter.Send,
		CancelRequested:     presenter.Cancel,
		EditorChanged:       presenter.EditorChanged,
		Command:             presenter.Command,
		WindowClosing:       presenter.WindowClosing,
		TemplateSpans:       presenter.TemplateSpans,
		TemplateHover:       presenter.TemplateHover,
		TemplateCompletions: presenter.TemplateCompletions,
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

// Send starts sending the selected request with the editor state, given as
// JSON. It returns immediately and shows the response when it arrives. The
// current, unsaved values are sent (WS-009). Requests with other methods than
// GET, HEAD and OPTIONS require confirmation in a protected environment
// (ENV-009).
func (presenter *Presenter) Send(editorJSON string) {
	if presenter.cancel != nil || presenter.workspace == nil {
		return
	}
	presenter.EditorChanged(editorJSON)
	request := presenter.workspace.Request(presenter.selected)
	_, api := presenter.workspace.Item(presenter.selected)
	if request == nil || api == nil {
		return
	}
	environment := presenter.activeEnvironment(api)
	method := request.Values.Working().Method
	if environment == api.BaseEnvironment || !environment.Values.Working().Protected || safeMethod(method) {
		presenter.start(request, api)
		return
	}
	workspace := presenter.workspace
	presenter.screen.Confirm(i18n.Tr("The environment %1 is protected. Send the %2 request %3 anyway?", environment.Name, method, request.Name),
		func(accepted bool) {
			if accepted && workspace == presenter.workspace && presenter.cancel == nil {
				presenter.start(request, api)
			}
		})
}

// Cancel aborts the running request, if any.
func (presenter *Presenter) Cancel() {
	if presenter.cancel != nil {
		presenter.cancel()
	}
}

// start evaluates the request and sends it in a goroutine.
func (presenter *Presenter) start(request *model.Request, api *model.API) {
	refs := newReferences(presenter.workspace, api, presenter.activeEnvironment(api), presenter.secrets)
	prepared, err := prepare(presenter.workspace, request, refs, presenter.path)
	if err != nil {
		view := responseView{State: stateError, Error: i18n.Tr("The request cannot be sent: %1", err)}
		presenter.screen.ShowResponse(view, encodeView(view))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	presenter.cancel = cancel
	presenter.screen.SetSending(true)
	go func() {
		var response *transport.Response
		body, err := prepared.body()
		if err == nil {
			outgoing := prepared.request
			outgoing.Body = body
			response, err = presenter.client.Do(ctx, outgoing)
		} else {
			err = errors.New(i18n.Tr("The body cannot be read: %1", err))
		}
		view := buildView(response, err, bridge.DecodeText)
		encoded := encodeView(view)
		presenter.screen.Dispatch(func() { presenter.finish(view, encoded) })
	}()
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
func (bridgeScreen) ShowRequest(request string)      { bridge.ShowRequest(request) }
func (bridgeScreen) ShowAPI(api string)              { bridge.ShowAPI(api) }
func (bridgeScreen) ShowGroup(group string)          { bridge.ShowGroup(group) }
func (bridgeScreen) SetEnvironments(selector string) { bridge.SetEnvironments(selector) }
func (bridgeScreen) SetEditorTitle(name string, modified bool) {
	bridge.SetEditorTitle(name, modified)
}
func (bridgeScreen) SetEnvironmentModified(id string, modified bool) {
	bridge.SetEnvironmentModified(id, modified)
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

// noSecretStore is the secret source while no secret store exists.
func noSecretStore(*model.API, *model.Environment, *model.Declaration) (string, bool, error) {
	return "", false, errors.New(i18n.Tr("no secret store is available yet"))
}

// encodeJSON encodes a view for the bridge. Views are plain data whose
// encoding cannot fail.
func encodeJSON(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
