// Package ui contains the presenters that drive the views through the bridge.
package ui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"nightwulf.org/alviss/auth"
	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
	"nightwulf.org/alviss/secret"
	"nightwulf.org/alviss/state"
	"nightwulf.org/alviss/store"
	"nightwulf.org/alviss/transport"
)

// screen is the user interface as seen by the presenter.
type screen interface {
	Dispatch(task func())
	SetSending(sending bool)
	ShowResponse(view responseView, encodedView string, key int64)
	SetResponseCacheLimit(limit int64)
	ForgetResponses(keys []int64, all bool)
	SetResponsePath(path string)
	ShowSearch(summary string, result *searchResult)
	SetWorkspace(snapshot string)
	ShowRequest(request string)
	SetComposedURL(address string, complete bool)
	ShowAPI(api string)
	ShowChain(chain string)
	SetActionProblem(problem string)
	SetChainRun(run string)
	SetActionPending(text string)
	SetEnvironments(selector string)
	SetEditorTitle(name string, modified bool)
	SetEnvironmentModified(id string, modified bool)
	SetEnvironmentBaseURL(id, baseURL, problem string)
	SetSecretStates(states string)
	AskPassword(text string, create bool, answered func(password string, accepted bool))
	ShowSecretValue(environment, secret, value string)
	ShowMessage(text string)
	Confirm(question string, answered func(accepted bool))
	SetAppearance(mode string)
	SetHighlightLimit(limit int64)
	ShowPreferences(settings string)
	ShowImportPreview(preview string)
	AskNewWorkspace(proposed string)
}

// bridgeScreen implements screen through the bridge.
type bridgeScreen struct{}

// Presenter drives the user interface. It is used on the UI thread only;
// file access runs in goroutines.
type Presenter struct {
	screen screen
	client *transport.Client
	// cancel is set while a request or a chain run is running.
	cancel context.CancelFunc
	// runs holds the last run of every chain; runShown reports whether one is
	// shown (CHN-009).
	runs     map[model.ULID]*chainRun
	runShown bool
	// picked is the chosen action source, or nil (CHN-017).
	picked *pickedSource
	// selectedChain is the chain the selected request is selected below, or
	// empty (CHN-015).
	selectedChain model.ULID
	// log is the log file (PRIV-003).
	log *requestLog
	// jars holds the cookie jars per API and environment (HTTP-016).
	jars map[jarKey]*cookiejar.Jar
	// now returns the time for checking chain token expiry (AUTH-019).
	now func() time.Time
	// stores provides the secret store of a workspace; store is that of the open
	// workspace, or nil.
	stores SecretStores
	store  secret.Store
	// storeProblem explains why store cannot be used, or is empty.
	storeProblem string
	settings     state.Settings
	// tokens caches OAuth 2.0 access tokens, also for goroutines.
	tokens *auth.TokenCache
	// shown is the text of the response shown; shownGeneration and pathRequest
	// discard stale results.
	shown           *responseText
	shownBody       []byte
	shownGeneration int
	pathRequest     int
	// responses keeps the retained responses, or is nil; retainedRequest and
	// retainedFor track the retained response shown.
	responses       *state.Responses
	retainedRequest int
	retainedFor     string
	// displays identifies the last response of every request (RSP-033); kept
	// holds the views whose documents the bridge retains, by key (RSP-035).
	displays map[model.ULID]*responseDisplay
	kept     map[int64]*responseDisplay
	lastKey  int64
	// pendingImport is the import shown in the preview, or nil.
	pendingImport *importJob

	workspace *model.Workspace
	path      string
	readOnly  bool
	lock      *store.Lock
	watcher   *store.Watcher
	selected  model.ULID
	expanded  []string
	// generation discards results of file operations for older workspaces.
	generation int
	saves      *saver
	state      state.State
}

// NewPresenter returns a presenter sending with client, starting from saved
// and settings.
func NewPresenter(client *transport.Client, saved state.State, settings state.Settings) *Presenter {
	presenter := newPresenter(bridgeScreen{}, client, saved, nil)
	if responses, err := state.DefaultResponses(); err == nil {
		presenter.responses = responses
	}
	presenter.settings = settings.Normalized()
	presenter.stores = presenter.settingsStore
	if directory, err := state.StateDir(); err == nil {
		presenter.log.path = filepath.Join(directory, logFileName)
	}
	presenter.log.setDebug(presenter.settings.LogLevel == state.LogLevelDebug)
	return presenter
}

func newPresenter(view screen, client *transport.Client, saved state.State, stores SecretStores) *Presenter {
	if saved.ExpandedNodes == nil {
		saved.ExpandedNodes = map[string][]string{}
	}
	return &Presenter{screen: view, client: client, saves: newSaver(), state: saved, stores: stores, settings: state.DefaultSettings(), tokens: auth.NewTokenCache(),
		runs: map[model.ULID]*chainRun{}, now: time.Now, jars: map[jarKey]*cookiejar.Jar{}, log: &requestLog{},
		displays: map[model.ULID]*responseDisplay{}, kept: map[int64]*responseDisplay{}}
}

// Handlers returns the handlers that connect the bridge to the presenter.
func (presenter *Presenter) Handlers() bridge.Handlers {
	return bridge.Handlers{
		SendRequested:       presenter.Send,
		CancelRequested:     presenter.Cancel,
		EditorChanged:       presenter.EditorChanged,
		Command:             presenter.Command,
		WindowClosing:       presenter.WindowClosing,
		Started:             presenter.Started,
		TemplateSpans:       presenter.TemplateSpans,
		TemplateHover:       presenter.TemplateHover,
		TemplateCompletions: presenter.TemplateCompletions,
	}
}

// WindowState returns the initial state of the main window.
func (presenter *Presenter) WindowState() bridge.WindowState {
	return bridge.WindowState{Geometry: presenter.state.WindowGeometry, SplitterState: presenter.state.SplitterState, Appearance: presenter.settings.Appearance,
		ShowSplash: presenter.settings.ShowSplash, HighlightLimit: int64(presenter.settings.HighlightLimitMiB) << 20,
		ResponseCacheLimit: int64(presenter.settings.ResponseCacheMiB) << 20}
}

// Started reopens the last workspace (WS-022, WS-023).
func (presenter *Presenter) Started() {
	if path := presenter.state.LastWorkspace; path != "" && presenter.workspace == nil {
		presenter.openWorkspace(path)
	}
}

// WindowClosing records the state of the main window.
func (presenter *Presenter) WindowClosing(geometry, splitterState []byte) {
	presenter.state.WindowGeometry = geometry
	presenter.state.SplitterState = splitterState
}

// Shutdown finishes pending saves, releases the workspace and returns the
// state to persist.
func (presenter *Presenter) Shutdown() state.State {
	presenter.releaseWorkspace()
	presenter.saves.stop()
	return presenter.state
}

// Send sends the selected request with the editor state in JSON, after a
// confirmation if needed (WS-009, HTTP-026, ENV-009).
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
	question := presenter.confirmation(request, api)
	if question == "" {
		presenter.start(request, api)
		return
	}
	workspace := presenter.workspace
	presenter.screen.Confirm(question,
		func(accepted bool) {
			if accepted && workspace == presenter.workspace && presenter.cancel == nil {
				presenter.start(request, api)
			}
		})
}

// confirmation returns the question to confirm before sending request, or ""
// (HTTP-026, ENV-009).
func (presenter *Presenter) confirmation(request *model.Request, api *model.API) string {
	values := request.Values.Working()
	var reasons []string
	if values.WarnBeforeExecute {
		reasons = append(reasons, i18n.Tr("The request %1 is marked warn before execute.", request.Name))
	}
	environment := presenter.activeEnvironment(api)
	if environment != api.BaseEnvironment && environment.Values.Working().Protected && !resolve.SafeMethod(values.Method) {
		reasons = append(reasons, i18n.Tr("The environment %1 is protected.", environment.Name))
	}
	if len(reasons) == 0 {
		return ""
	}
	return strings.Join(append(reasons, i18n.Tr("Send the %1 request %2 anyway?", values.Method, request.Name)), " ")
}

// Cancel aborts the running request, if any.
func (presenter *Presenter) Cancel() {
	if presenter.cancel != nil {
		presenter.cancel()
	}
}

// start reads the secrets of request in a goroutine and sends it.
func (presenter *Presenter) start(request *model.Request, api *model.API) {
	ctx, cancel := context.WithCancel(context.Background())
	presenter.cancel = cancel
	presenter.screen.SetSending(true)
	presenter.chainToken(ctx, request, api, func(value string, err error) {
		if err != nil {
			view := responseView{State: stateError, Error: i18n.Tr("The request cannot be sent: %1", err)}
			if ctx.Err() != nil || errors.Is(err, errNotConfirmed) {
				view = responseView{State: stateCancelled}
			}
			presenter.finish(request.ID, view, encodeView(view))
			return
		}
		presenter.startJob(sendJob{request: request, api: api, ctx: ctx, adjust: tokenAdjust(value, nil)})
	})
}

// sendJob is one sending of a request, alone or in a chain run.
type sendJob struct {
	request *model.Request
	api     *model.API
	ctx     context.Context
	// adjust changes the prepared request, for example by actions (CHN-005).
	adjust func(prepared *resolve.Outgoing) error
	// chain names the chain of the request, for the log.
	chain string
	// done receives the result on the UI thread; nil finishes a single send.
	// response is nil on failure.
	done func(view responseView, encoded string, response *transport.Response)
}

// startJob reads the secrets of job in a goroutine and sends it.
func (presenter *Presenter) startJob(job sendJob) {
	addresses := presenter.secretAddresses(job.request, job.api)
	store := presenter.store
	workspace := presenter.workspace
	go func() {
		fetched := fetchSecrets(job.ctx, store, workspace.ID, addresses)
		presenter.screen.Dispatch(func() { presenter.send(workspace, job, fetched) })
	}()
}

// complete passes the result of job to done or finishes a single send.
func (presenter *Presenter) complete(job sendJob, view responseView, encoded string, response *transport.Response) {
	if job.done != nil {
		job.done(view, encoded, response)
		return
	}
	presenter.finish(job.request.ID, view, encoded)
}

// send sends the evaluated request in a goroutine, secrets masked (SEC-012).
func (presenter *Presenter) send(workspace *model.Workspace, job sendJob, fetched *fetchedSecrets) {
	ctx, request, api := job.ctx, job.request, job.api
	if ctx.Err() != nil || workspace != presenter.workspace {
		view := responseView{State: stateCancelled}
		presenter.complete(job, view, encodeView(view), nil)
		return
	}
	refs := resolve.NewReferences(presenter.workspace, api, presenter.activeEnvironment(api), fetched.source)
	prepared, err := resolve.Prepare(presenter.workspace, request, refs, presenter.path)
	if err == nil && job.adjust != nil {
		if err = job.adjust(&prepared); err != nil {
			err = errors.New(i18n.Tr("An action cannot be applied: %1", err))
		}
	}
	if err != nil {
		view := responseView{State: stateError, Error: i18n.Tr("The request cannot be sent: %1", err)}
		presenter.complete(job, view, encodeView(view), nil)
		return
	}
	if jar := presenter.cookieJar(api, refs.Environment); jar != nil {
		prepared.Request.Options.Jar = jar
	}
	limit := presenter.settings.DisplayLimitMiB << 20
	debug := presenter.log.debug()
	masked := append(fetched.used, prepared.Sensitive...)
	key := auth.TokenKey{API: api.ID, Environment: refs.Environment.ID}
	go func() {
		response, tokens, err := presenter.execute(ctx, prepared, key)
		masked = append(masked, tokens...)
		var view responseView
		var failedToken *auth.TokenError
		if errors.As(err, &failedToken) {
			view = buildView(failedToken.Response, nil, bridge.DecodeText, limit)
			view.State, view.Error = stateError, failedToken.Error()
		} else {
			view = buildView(response, err, bridge.DecodeText, limit)
		}
		view.display = &responseDisplay{request: request.ID}
		view.EffectiveRequest = maskSecrets(view.EffectiveRequest, masked, prepared.Replacements)
		view.Error = maskSecrets(view.Error, masked, prepared.Replacements)
		var retained *retainedResponse
		if failedToken == nil && err == nil {
			received := time.Now()
			view.ReceivedAt = received.Format(time.RFC3339)
			retained = newRetainedResponse(view, response, received)
		} else {
			response = nil
		}
		encoded := encodeView(view)
		entry := logEntry{api: api.Name, request: request.Name, environment: environmentName(api, refs.Environment), chain: job.chain,
			method: prepared.Request.Method, state: view.State, status: view.Status}
		if view.Metrics != nil {
			entry.durationUS = view.Metrics.TotalMicros
		}
		if debug {
			entry.effective = view.EffectiveRequest
			for _, header := range view.Headers {
				entry.headers = append(entry.headers, viewHeader{Name: header.Name, Value: maskSecrets(header.Value, masked, prepared.Replacements)})
			}
			entry.body = maskSecrets(view.Body, masked, prepared.Replacements)
		}
		presenter.screen.Dispatch(func() {
			presenter.log.write(entry)
			presenter.complete(job, view, encoded, response)
			if retained != nil {
				if workspace == presenter.workspace {
					presenter.displays[request.ID] = view.display
					presenter.forgetViews([]model.ULID{request.ID}, view.display)
				}
				presenter.retain(workspace.ID, request.ID, retained, response.Body)
			}
		})
	}()
}

// finish ends sending request and shows view if it is still selected.
func (presenter *Presenter) finish(request model.ULID, view responseView, encodedView string) {
	presenter.cancel()
	presenter.cancel = nil
	presenter.screen.SetSending(false)
	if presenter.selected != request {
		return
	}
	presenter.show(view, encodedView)
	presenter.retainedFor = retainedKey(presenter.workspace, request)
}

// show shows view with the key of its response (RSP-035, RSP-038).
func (presenter *Presenter) show(view responseView, encodedView string) {
	presenter.retainedRequest++
	presenter.retainedFor = ""
	var key int64
	if display := view.display; display != nil {
		if display.key == 0 {
			presenter.lastKey++
			display.key = presenter.lastKey
		}
		key = display.key
		kept := view
		display.view, display.encoded = &kept, encodedView
		presenter.kept[key] = display
	}
	presenter.shown = view.text
	presenter.shownBody = view.received
	presenter.shownGeneration++
	presenter.screen.ShowResponse(view, encodedView, key)
}

// forgetViews releases the kept views of requests except keep (RSP-037).
func (presenter *Presenter) forgetViews(requests []model.ULID, keep *responseDisplay) {
	var keys []int64
	for key, display := range presenter.kept {
		if display != keep && slices.Contains(requests, display.request) {
			display.view, display.encoded = nil, ""
			delete(presenter.kept, key)
			keys = append(keys, key)
		}
	}
	if len(keys) > 0 {
		slices.Sort(keys)
		presenter.screen.ForgetResponses(keys, false)
	}
}

// responseDiscarded releases the kept view of the response key (RSP-036).
func (presenter *Presenter) responseDiscarded(key int64) {
	if display := presenter.kept[key]; display != nil {
		display.view, display.encoded = nil, ""
		delete(presenter.kept, key)
	}
}

// saveBody writes the body of the shown response as received to path
// (RSP-014).
func (presenter *Presenter) saveBody(path string) {
	body := presenter.shownBody
	if body == nil || path == "" {
		return
	}
	go func() {
		if err := os.WriteFile(path, body, 0o644); err != nil {
			presenter.screen.Dispatch(func() {
				presenter.screen.ShowMessage(i18n.Tr("The body cannot be saved: %1", err))
			})
		}
	}()
}

// search searches the shown response in a goroutine (SRCH-001 to SRCH-011).
func (presenter *Presenter) search(state json.RawMessage) {
	var query searchQuery
	if err := json.Unmarshal(state, &query); err != nil {
		return
	}
	text := presenter.shown
	if text == nil || query.Expression == "" {
		presenter.screen.ShowSearch(encodeJSON(searchSummary{Serial: query.Serial}), nil)
		return
	}
	go func() {
		result, summary := text.search(query)
		presenter.screen.Dispatch(func() {
			presenter.screen.ShowSearch(encodeJSON(summary), result)
		})
	}()
}

// responsePath shows the JSONPath at a position of the shown response
// (RSP-027).
func (presenter *Presenter) responsePath(line, column int) {
	text := presenter.shown
	if text == nil {
		return
	}
	presenter.pathRequest++
	request, shown := presenter.pathRequest, presenter.shownGeneration
	go func() {
		path, ok := text.pathAt(line, column)
		presenter.screen.Dispatch(func() {
			if ok && request == presenter.pathRequest && shown == presenter.shownGeneration {
				presenter.screen.SetResponsePath(path)
			}
		})
	}()
}

// not testable: the methods of bridgeScreen only forward to the bridge, which
// needs a running Qt application; the bridge is tested in its own package.

func (bridgeScreen) Dispatch(task func())    { bridge.Dispatch(task) }
func (bridgeScreen) SetSending(sending bool) { bridge.SetSending(sending) }
func (bridgeScreen) SetWorkspace(snapshot string) {
	bridge.SetWorkspace(snapshot)
}
func (bridgeScreen) ShowRequest(request string) { bridge.ShowRequest(request) }
func (bridgeScreen) SetComposedURL(address string, complete bool) {
	bridge.SetComposedURL(address, complete)
}
func (bridgeScreen) ShowAPI(api string)              { bridge.ShowAPI(api) }
func (bridgeScreen) ShowChain(chain string)          { bridge.ShowChain(chain) }
func (bridgeScreen) SetActionProblem(problem string) { bridge.SetActionProblem(problem) }
func (bridgeScreen) SetChainRun(run string)          { bridge.SetChainRun(run) }
func (bridgeScreen) SetActionPending(text string)    { bridge.SetActionPending(text) }
func (bridgeScreen) SetEnvironments(selector string) { bridge.SetEnvironments(selector) }
func (bridgeScreen) SetEditorTitle(name string, modified bool) {
	bridge.SetEditorTitle(name, modified)
}
func (bridgeScreen) SetEnvironmentModified(id string, modified bool) {
	bridge.SetEnvironmentModified(id, modified)
}
func (bridgeScreen) SetEnvironmentBaseURL(id, baseURL, problem string) {
	bridge.SetEnvironmentBaseURL(id, baseURL, problem)
}
func (bridgeScreen) SetSecretStates(states string) { bridge.SetSecretStates(states) }
func (bridgeScreen) AskPassword(text string, create bool, answered func(string, bool)) {
	bridge.AskPassword(text, create, answered)
}
func (bridgeScreen) ShowSecretValue(environment, secret, value string) {
	bridge.ShowSecretValue(environment, secret, value)
}
func (bridgeScreen) ShowMessage(text string)          { bridge.ShowMessage(text) }
func (bridgeScreen) SetAppearance(mode string)        { bridge.SetAppearance(mode) }
func (bridgeScreen) SetHighlightLimit(limit int64)    { bridge.SetHighlightLimit(limit) }
func (bridgeScreen) ShowPreferences(settings string)  { bridge.ShowPreferences(settings) }
func (bridgeScreen) ShowImportPreview(preview string) { bridge.ShowImportPreview(preview) }
func (bridgeScreen) AskNewWorkspace(proposed string)  { bridge.AskNewWorkspace(proposed) }
func (bridgeScreen) Confirm(question string, answered func(bool)) {
	bridge.Confirm(question, answered)
}

// ShowResponse shows view or the kept document of the response key.
func (bridgeScreen) ShowResponse(view responseView, encodedView string, key int64) {
	// not testable: forwards to the bridge, see above.
	var source bridge.ResponseSource
	if view.text != nil {
		source = view.text
	}
	bridge.ShowResponse(encodedView, source, key)
}

func (bridgeScreen) SetResponseCacheLimit(limit int64) {
	// not testable: forwards to the bridge, see above.
	bridge.SetResponseCacheLimit(limit)
}

func (bridgeScreen) ForgetResponses(keys []int64, all bool) {
	// not testable: forwards to the bridge, see above.
	bridge.ForgetResponses(keys, all)
}

func (bridgeScreen) SetResponsePath(path string) {
	// not testable: forwards to the bridge, see above.
	bridge.SetResponsePath(path)
}

// ShowSearch shows a search result, whose JSON description is summary.
func (bridgeScreen) ShowSearch(summary string, result *searchResult) {
	// not testable: forwards to the bridge, see above.
	var source bridge.SearchResult
	if result != nil {
		source = result
	}
	bridge.ShowSearch(summary, source)
}

// encodeJSON encodes a view for the bridge.
func encodeJSON(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
