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

// screen is the user interface as seen by the presenter. The bridge
// implements it; tests replace it.
type screen interface {
	Dispatch(task func())
	SetSending(sending bool)
	ShowResponse(view responseView, encodedView, restore string, key int64)
	ResponseState() string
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

// Presenter drives the user interface: the workspace tree, the editors and
// sending requests. Its exported methods and all its fields are used on the
// UI thread only; file access runs in goroutines.
type Presenter struct {
	screen screen
	client *transport.Client
	// cancel is set while a request or a chain run is running.
	cancel context.CancelFunc
	// runs holds the last run of every chain in this session; runShown
	// reports whether the bridge shows a run (CHN-009).
	runs     map[model.ULID]*chainRun
	runShown bool
	// picked is the source chosen with use as action source, or nil
	// (CHN-017).
	picked *pickedSource
	// selectedChain is the chain below which the selected request is
	// selected, or empty (CHN-015).
	selectedChain model.ULID
	// log is the log file (PRIV-003).
	log *requestLog
	// jars holds the cookie jars per API and environment of this session
	// (HTTP-016).
	jars map[jarKey]*cookiejar.Jar
	// now returns the current time, against which the expiry of the value
	// of a chain authentication is checked (AUTH-019).
	now func() time.Time
	// stores provides the secret store of a workspace; store is the one of
	// the open workspace, or nil if none is available.
	stores SecretStores
	store  secret.Store
	// storeProblem explains why the secret store of the open workspace
	// cannot be used, or is empty.
	storeProblem string
	settings     state.Settings
	// tokens caches OAuth 2.0 access tokens; it is used by goroutines too.
	tokens *auth.TokenCache
	// shown is the text of the response shown; shownGeneration changes with
	// every response and pathRequest with every request for a path.
	shown           *responseText
	shownBody       []byte
	shownGeneration int
	pathRequest     int
	// responses keeps the retained responses, or is nil if they cannot be
	// kept; retainedRequest changes with every request selected, and
	// retainedFor names the workspace and request whose retained response
	// is shown.
	responses       *state.Responses
	retainedRequest int
	retainedFor     string
	// display is how the response shown was left, or nil; displays holds
	// that of the last response of every request of the open workspace
	// (RSP-032, RSP-033). kept holds the responses whose views are kept
	// while the bridge keeps their documents, by key; lastKey is the key
	// given last (RSP-035).
	display  *responseDisplay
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
	// generation changes whenever another workspace is opened, so that
	// results of file operations for an older one are ignored.
	generation int
	saves      *saver
	state      state.State
}

// NewPresenter returns a presenter that executes requests with client and
// starts with the user interface state saved and the settings of the user.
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

// Started reopens the workspace that was open when the client was last
// closed (WS-022). If it cannot be opened, the client stays without
// workspace and the user is informed (WS-023).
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

// Shutdown finishes all pending saves, releases the workspace and returns the
// user interface state to persist. It is called after the event loop ended.
func (presenter *Presenter) Shutdown() state.State {
	presenter.releaseWorkspace()
	presenter.saves.stop()
	return presenter.state
}

// Send starts sending the selected request with the editor state, given as
// JSON. It returns immediately and shows the response when it arrives. The
// current, unsaved values are sent (WS-009). Requests marked warn before
// execute and requests with other methods than GET, HEAD and OPTIONS in a
// protected environment require confirmation (HTTP-026, ENV-009).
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
// if it can be sent without: a request marked warn before execute (HTTP-026)
// and a request with another method than GET, HEAD and OPTIONS in a protected
// environment (ENV-009) require confirmation, both in one question.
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

// start reads the secret values the request needs in a goroutine, because
// the secret store may block, and then sends the request.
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

// sendJob is one sending of a request, on its own or as a step of a chain
// run.
type sendJob struct {
	request *model.Request
	api     *model.API
	ctx     context.Context
	// adjust changes the prepared request before it is sent, such as by the
	// actions of a chain (CHN-005); nil changes nothing.
	adjust func(prepared *resolve.Outgoing) error
	// chain names the chain the request is sent in, for the log.
	chain string
	// done receives the result on the UI thread; nil finishes a send
	// operation of the request on its own. response is nil if the request
	// failed.
	done func(view responseView, encoded string, response *transport.Response)
}

// startJob reads the secret values job needs in a goroutine and then sends
// it.
func (presenter *Presenter) startJob(job sendJob) {
	addresses := presenter.secretAddresses(job.request, job.api)
	store := presenter.store
	workspace := presenter.workspace
	go func() {
		fetched := fetchSecrets(job.ctx, store, workspace.ID, addresses)
		presenter.screen.Dispatch(func() { presenter.send(workspace, job, fetched) })
	}()
}

// complete passes the result of job to its done function, or finishes the
// send operation of a request on its own.
func (presenter *Presenter) complete(job sendJob, view responseView, encoded string, response *transport.Response) {
	if job.done != nil {
		job.done(view, encoded, response)
		return
	}
	presenter.finish(job.request.ID, view, encoded)
}

// send evaluates the request with the secret values read and sends it in a
// goroutine. Secret values are masked in the effective request (SEC-012).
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
			// The response of the token endpoint is shown (AUTH-011).
			view = buildView(failedToken.Response, nil, bridge.DecodeText, limit)
			view.State, view.Error = stateError, failedToken.Error()
		} else {
			view = buildView(response, err, bridge.DecodeText, limit)
		}
		// Every send operation produces a new response (RSP-032).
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
			// Content is logged only with debug logging, masked (PRIV-003).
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
					// The views of the former responses are discarded
					// (RSP-037).
					presenter.forgetViews([]model.ULID{request.ID}, view.display)
				}
				presenter.retain(workspace.ID, request.ID, retained, response.Body)
			}
		})
	}()
}

// finish ends sending request and shows view, unless another element was
// selected meanwhile.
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

// show shows view in the response view, as the user left it if it was shown
// before (RSP-032). Retained responses still being read are no longer shown.
func (presenter *Presenter) show(view responseView, encodedView string) {
	presenter.retainedRequest++
	presenter.retainedFor = ""
	if presenter.display != nil {
		presenter.display.state = presenter.screen.ResponseState()
	}
	presenter.display = view.display
	restore := ""
	var key int64
	if display := view.display; display != nil {
		restore = display.state
		// The view is kept while the bridge keeps the document of the
		// response, so that showing it again needs neither the retained
		// response nor preparing it again (RSP-035).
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
	presenter.screen.ShowResponse(view, encodedView, restore, key)
}

// forgetViews releases the kept views of the responses of requests but
// keep and lets the bridge discard their documents, also those of chain
// runs (RSP-037).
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

// responseDiscarded releases the kept view of the response key, whose
// document the bridge discarded (RSP-036).
func (presenter *Presenter) responseDiscarded(key int64) {
	if display := presenter.kept[key]; display != nil {
		display.view, display.encoded = nil, ""
		delete(presenter.kept, key)
	}
}

// saveBody writes the body of the shown response as received, after content
// decoding, to path in a goroutine (RSP-014).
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

// search searches the shown response in a goroutine (SRCH-001 to
// SRCH-011). The bridge ignores results of searches it no longer waits for.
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

// responsePath computes the JSONPath of the innermost value at a position of
// the shown response in a goroutine, because it scans the text, and shows it
// (RSP-027). Results for an older position or response are ignored.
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

// ShowResponse shows view, whose JSON description is encodedView, as restore
// describes, or the kept document of the response key.
func (bridgeScreen) ShowResponse(view responseView, encodedView, restore string, key int64) {
	// not testable: forwards to the bridge, see above.
	var source bridge.ResponseSource
	if view.text != nil {
		source = view.text
	}
	bridge.ShowResponse(encodedView, source, restore, key)
}

func (bridgeScreen) SetResponseCacheLimit(limit int64) {
	// not testable: forwards to the bridge, see above.
	bridge.SetResponseCacheLimit(limit)
}

func (bridgeScreen) ForgetResponses(keys []int64, all bool) {
	// not testable: forwards to the bridge, see above.
	bridge.ForgetResponses(keys, all)
}

func (bridgeScreen) ResponseState() string {
	// not testable: forwards to the bridge, see above.
	return bridge.ResponseState()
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

// encodeJSON encodes a view for the bridge. Views are plain data whose
// encoding cannot fail.
func encodeJSON(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
