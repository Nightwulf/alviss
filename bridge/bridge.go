// Package bridge is the flat C interface between the Go core and the Qt 6
// user interface.
//
// The package requires that the main goroutine is locked to the main OS
// thread before Run is called. Every program using it, including test
// binaries, must call runtime.LockOSThread in an init function.
package bridge

// #cgo CXXFLAGS: -std=c++17
// #cgo pkg-config: Qt6Widgets
// #include <stdlib.h>
// #include "bridge.h"
import "C"

import (
	"image"
	"runtime/cgo"
	"strings"
	"sync/atomic"
	"unsafe"
)

var (
	started atomic.Bool
	// handlers is set by Run before the event loop starts and read only on
	// the UI thread afterwards.
	handlers Handlers
)

// ResponseSource provides the displayed text of a response body and its fold
// regions on demand, so that the text stays in Go (RSP-015 to RSP-026). Its
// methods are called on the UI thread and must return quickly. Lines are
// counted from 0. all tells whether view all is enabled.
type ResponseSource interface {
	// Size returns the length of the displayed text in bytes.
	Size(all bool) int64
	// LineCount returns the number of lines of the displayed text.
	LineCount(all bool) int64
	// Read returns at most about count bytes of the displayed text from
	// offset, ending at a character boundary and holding at least one
	// character.
	Read(offset, count int64) []byte
	// FoldAt returns the last line and the fold level of the fold region
	// starting at line, or false if none starts there.
	FoldAt(line int64, all bool) (int64, int, bool)
	// FoldsOfLevel returns the first and the last line of every fold region
	// of level, one pair after the other.
	FoldsOfLevel(level int, all bool) []int64
}

// SearchResult provides the matches of a search in the displayed text of a
// response body on demand (SRCH-008 to SRCH-010). Its methods are called on
// the UI thread and must return quickly. Lines are counted from 0, columns
// in UTF-16 code units.
type SearchResult interface {
	// Segments returns the parts of matches on the lines from firstLine to
	// lastLine as quadruples of line, start column, end column and match
	// index, sorted by line. An end column of -1 means the end of the line.
	Segments(firstLine, lastLine int64) []int64
	// Match returns the start and end of the match at index, or false if
	// there is none.
	Match(index int64) (line, column, endLine, endColumn int64, ok bool)
	// FoldsContaining returns the first lines of the fold regions that hide
	// the match at index.
	FoldsContaining(index int64, all bool) []int64
}

// Handlers receive the user's actions. They are called on the UI thread and
// must return immediately.
type Handlers struct {
	// SendRequested receives the editor state as JSON, as described at
	// bridge_show_main_window in bridge.h.
	SendRequested func(editorState string)
	// CancelRequested is called when the user cancels the running request.
	CancelRequested func()
	// EditorChanged receives the editor state as JSON whenever the user
	// changes it.
	EditorChanged func(editorState string)
	// Command receives a command of the user as JSON, as described at
	// bridge_show_main_window in bridge.h.
	Command func(command string)
	// WindowClosing receives the window geometry and the splitter state when
	// the main window closes.
	WindowClosing func(geometry, splitterState []byte)
	// Started is called once the main window is shown and the event loop
	// runs.
	Started func()
	// TemplateSpans receives a template in display form and returns its
	// highlighted spans as JSON array of
	// {"start": int, "length": int, "kind": "expression" | "undefined" |
	// "error", "message": string}, counted in UTF-16 code units.
	TemplateSpans func(text string) string
	// TemplateHover receives a template and a position in UTF-16 code units
	// and returns the text to show for the expression there, or "".
	TemplateHover func(text string, position int) string
	// TemplateCompletions receives a template and the cursor position in
	// UTF-16 code units and returns the completions as JSON
	// {"start": int, "items": [{"label": string, "text": string}]}; the
	// text of the chosen item replaces the text from start to the cursor.
	TemplateCompletions func(text string, position int) string
}

// WindowState is the initial state of the main window: its geometry and
// splitter state as produced by Handlers.WindowClosing and the appearance.
// Empty values select the defaults.
type WindowState struct {
	Geometry      []byte
	SplitterState []byte
	// Appearance is "dark", "light" or "system", see SetAppearance.
	Appearance string
	// HighlightLimit is the size in bytes up to which the response view
	// highlights a body, see SetHighlightLimit; zero keeps the default.
	HighlightLimit int64
	// ResponseCacheLimit is the size of the kept documents of responses,
	// see SetResponseCacheLimit; zero keeps the default.
	ResponseCacheLimit int64
	// Splash is the image of the splash screen, shown at start if ShowSplash
	// holds (PLAT-011, PLAT-013). AboutImage and Version are shown in the
	// About dialog (PLAT-014, PLAT-015).
	Splash     []byte
	ShowSplash bool
	AboutImage []byte
	Version    string
}

// Run creates the application, shows the main window and blocks until the
// last window is closed. icon, an image such as PNG, becomes the icon of all
// windows. It returns the exit code of the event loop. Run must be called
// from the main goroutine, which must have been locked to the main OS thread
// by calling runtime.LockOSThread in an init function.
func Run(eventHandlers Handlers, window WindowState, icon []byte) int {
	handlers = eventHandlers
	startApplication()
	if window.Appearance != "" {
		SetAppearance(window.Appearance)
	}
	if window.HighlightLimit > 0 {
		SetHighlightLimit(window.HighlightLimit)
	}
	if window.ResponseCacheLimit > 0 {
		SetResponseCacheLimit(window.ResponseCacheLimit)
	}
	C.bridge_set_window_icon(bytesData(icon), C.size_t(len(icon)))
	C.bridge_set_about(stringData(window.Version), C.size_t(len(window.Version)), bytesData(window.AboutImage), C.size_t(len(window.AboutImage)))
	C.bridge_show_main_window(
		bytesData(window.Geometry), C.size_t(len(window.Geometry)),
		bytesData(window.SplitterState), C.size_t(len(window.SplitterState)))
	if window.ShowSplash && len(window.Splash) > 0 {
		C.bridge_show_splash(bytesData(window.Splash), C.size_t(len(window.Splash)))
	}
	if handlers.Started != nil {
		Dispatch(handlers.Started)
	}
	return exec()
}

// SetWorkspace shows the workspace described by snapshot, given as JSON as
// described at bridge_set_workspace in bridge.h. It must be called on the UI
// thread.
func SetWorkspace(snapshot string) {
	C.bridge_set_workspace(stringData(snapshot), C.size_t(len(snapshot)))
}

// ShowRequest loads a request into the request editor, given as JSON as
// described at bridge_show_request in bridge.h. It must be called on the UI
// thread.
func ShowRequest(request string) {
	C.bridge_show_request(stringData(request), C.size_t(len(request)))
}

// SetComposedURL shows the URL the edited request is sent to, read-only, and
// marks it unless complete (HTTP-025). It must be called on the UI thread.
func SetComposedURL(address string, complete bool) {
	C.bridge_set_composed_url(stringData(address), C.size_t(len(address)), boolValue(complete))
}

// ShowAPI loads an API into the API editor, given as JSON as described at
// bridge_show_api in bridge.h. It must be called on the UI thread.
func ShowAPI(api string) {
	C.bridge_show_api(stringData(api), C.size_t(len(api)))
}

// ShowChain loads a chain into the chain editor, given as JSON as described
// at bridge_show_chain in bridge.h. It must be called on the UI thread.
func ShowChain(chain string) {
	C.bridge_show_chain(stringData(chain), C.size_t(len(chain)))
}

// SetChainRun shows the last run of the selected chain, given as JSON as
// described at bridge_set_chain_run in bridge.h. It must be called on the UI
// thread.
func SetChainRun(run string) {
	C.bridge_set_chain_run(stringData(run), C.size_t(len(run)))
}

// SetActionPending shows text about the action being created with the
// context menus, or nothing if text is empty (CHN-012). It must be called on
// the UI thread.
func SetActionPending(text string) {
	C.bridge_set_action_pending(stringData(text), C.size_t(len(text)))
}

// SetActionProblem closes the action dialog if problem is empty, and
// otherwise keeps it open and states problem (CHN-004). It must be called on
// the UI thread.
func SetActionProblem(problem string) {
	C.bridge_set_action_problem(stringData(problem), C.size_t(len(problem)))
}

// SetEnvironments shows the environments of an API in the environment
// selector, given as JSON as described at bridge_set_environments in
// bridge.h. It must be called on the UI thread.
func SetEnvironments(selector string) {
	C.bridge_set_environments(stringData(selector), C.size_t(len(selector)))
}

// SetSecretStates shows which secrets have values in which environment in
// the API editor, given as JSON as described at bridge_set_secret_states in
// bridge.h. It must be called on the UI thread.
func SetSecretStates(states string) {
	C.bridge_set_secret_states(stringData(states), C.size_t(len(states)))
}

// ShowSecretValue shows the value of a secret in an environment unmasked in
// the API editor until the user hides it or leaves it (SEC-011). It must be
// called on the UI thread.
func ShowSecretValue(environment, secret, value string) {
	C.bridge_show_secret_value(stringData(environment), C.size_t(len(environment)),
		stringData(secret), C.size_t(len(secret)), stringData(value), C.size_t(len(value)))
}

// SetEditorTitle shows the name of the edited element and whether it is
// modified. It must be called on the UI thread.
func SetEditorTitle(name string, modified bool) {
	C.bridge_set_editor_title(stringData(name), C.size_t(len(name)), boolValue(modified))
}

// SetEnvironmentModified marks the environment id in the API editor as
// modified or not. It must be called on the UI thread.
func SetEnvironmentModified(id string, modified bool) {
	C.bridge_set_environment_modified(stringData(id), C.size_t(len(id)), boolValue(modified))
}

// SetEnvironmentBaseURL shows baseURL as base URL of the environment id in
// the API editor and marks the field with problem unless it is empty
// (ENV-015, ENV-016). It must be called on the UI thread.
func SetEnvironmentBaseURL(id, baseURL, problem string) {
	C.bridge_set_environment_base_url(stringData(id), C.size_t(len(id)), stringData(baseURL), C.size_t(len(baseURL)),
		stringData(problem), C.size_t(len(problem)))
}

// ShowMessage informs the user with text. It returns immediately. It must be
// called on the UI thread.
func ShowMessage(text string) {
	C.bridge_show_message(stringData(text), C.size_t(len(text)))
}

// Confirm asks the user a yes-or-no question and returns immediately. The
// answer is passed to answered on the UI thread. It must be called on the UI
// thread.
func Confirm(question string, answered func(accepted bool)) {
	C.bridge_confirm(stringData(question), C.size_t(len(question)), C.uintptr_t(cgo.NewHandle(answered)))
}

// SetHighlightLimit sets the size in bytes of the displayed text up to which
// the response view highlights its syntax (RSP-003). It applies to the next
// response shown and must be called on the UI thread.
func SetHighlightLimit(limit int64) {
	C.bridge_set_highlight_limit(C.int64_t(limit))
}

// SetAppearance applies the appearance "dark", "light" or "system" without
// restart (PLAT-009, PLAT-010). It must be called on the UI thread.
func SetAppearance(mode string) {
	C.bridge_set_appearance(stringData(mode), C.size_t(len(mode)))
}

// ShowImportPreview shows the elements an import adds and the elements it
// could not convert, given as JSON as described at bridge_show_import_preview
// in bridge.h (XCH-003). It must be called on the UI thread.
func ShowImportPreview(preview string) {
	C.bridge_show_import_preview(stringData(preview), C.size_t(len(preview)))
}

// AskNewWorkspace asks for the file of a new workspace for an import,
// proposing the file name proposed, as described at bridge_ask_new_workspace
// in bridge.h (XCH-026). It must be called on the UI thread.
func AskNewWorkspace(proposed string) {
	C.bridge_ask_new_workspace(stringData(proposed), C.size_t(len(proposed)))
}

// ShowPreferences shows the preferences dialog with the settings, given as
// JSON as described at bridge_show_preferences in bridge.h. It must be called
// on the UI thread.
func ShowPreferences(settings string) {
	C.bridge_show_preferences(stringData(settings), C.size_t(len(settings)))
}

// AskPassword asks the user for the master password of the vault, a new one
// if create holds, and returns immediately. The password, or false if the
// user cancelled, is passed to answered on the UI thread. It must be called
// on the UI thread.
func AskPassword(text string, create bool, answered func(password string, accepted bool)) {
	C.bridge_ask_password(stringData(text), C.size_t(len(text)), boolValue(create), C.uintptr_t(cgo.NewHandle(answered)))
}

// Dispatch schedules task to run on the UI thread and returns immediately. It
// is the only way for a goroutine to reach the user interface and may be
// called from any goroutine. Tasks dispatched from one goroutine run in the
// order of dispatch. A task must return quickly and must not block. Dispatch
// panics if the application has not been created yet.
func Dispatch(task func()) {
	if !started.Load() {
		panic("bridge: Dispatch called before the application was created")
	}
	C.bridge_dispatch(C.uintptr_t(cgo.NewHandle(task)))
}

// SetSending switches the request editor between the idle and the sending
// state. It must be called on the UI thread.
func SetSending(sending bool) {
	value := C.int(0)
	if sending {
		value = 1
	}
	C.bridge_set_sending(value)
}

// ShowResponse shows a response, described as JSON as at bridge_show_response
// in bridge.h. source provides the displayed text, or is nil if the response
// has no body. key identifies the response, or is 0; the bridge shows the kept
// document of key again as the user left it instead of loading source
// (RSP-035, RSP-038), else the response expanded from its beginning (RSP-031,
// RSP-039). It must be called on the UI thread.
func ShowResponse(responseView string, source ResponseSource, key int64) {
	var handle C.uintptr_t
	if source != nil {
		handle = C.uintptr_t(cgo.NewHandle(source))
	}
	C.bridge_show_response(stringData(responseView), C.size_t(len(responseView)), handle, C.int64_t(key))
}

// SetResponseCacheLimit sets the total length in bytes of the displayed text
// of the responses whose documents the bridge keeps (RSP-036). It must be
// called on the UI thread.
func SetResponseCacheLimit(limit int64) {
	C.bridge_set_response_cache_limit(C.int64_t(limit))
}

// ForgetResponses lets the bridge discard the kept documents of the
// responses keys, or of all responses if all holds (RSP-037). It must be
// called on the UI thread.
func ForgetResponses(keys []int64, all bool) {
	var first *C.int64_t
	if len(keys) > 0 {
		first = (*C.int64_t)(unsafe.Pointer(&keys[0]))
	}
	C.bridge_forget_responses(first, C.size_t(len(keys)), boolValue(all))
}

// ShowSearch shows the result of a search in the response view, described by
// summary as in bridge_show_search in bridge.h. result may be nil. It must be
// called on the UI thread.
func ShowSearch(summary string, result SearchResult) {
	var handle C.uintptr_t
	if result != nil {
		handle = C.uintptr_t(cgo.NewHandle(result))
	}
	C.bridge_show_search(stringData(summary), C.size_t(len(summary)), handle)
}

// SetResponsePath shows the JSONPath at the cursor of the response view
// (RSP-027). It must be called on the UI thread.
func SetResponsePath(path string) {
	C.bridge_set_response_path(stringData(path), C.size_t(len(path)))
}

// DecodeText converts data from the named character set to UTF-8. It reports
// false if the character set is unknown. It may be called from any goroutine.
func DecodeText(charset string, data []byte) (string, bool) {
	name := C.CString(charset)
	defer C.free(unsafe.Pointer(name))
	var dataPointer *C.char
	if len(data) > 0 {
		dataPointer = (*C.char)(unsafe.Pointer(&data[0]))
	}
	var resultLength C.size_t
	result := C.bridge_decode_text(name, dataPointer, C.size_t(len(data)), &resultLength)
	if result == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(result))
	return C.GoStringN(result, C.int(resultLength)), true
}

// bridgeRunTask runs and releases the task referenced by handle. The bridge
// calls it on the UI thread exactly once for every handle passed to
// bridge_dispatch, which transfers ownership of handle back to Go.
//
//export bridgeRunTask
func bridgeRunTask(handle C.uintptr_t) {
	taskHandle := cgo.Handle(handle)
	task := taskHandle.Value().(func())
	taskHandle.Delete()
	task()
}

// bridgeSendRequested copies the editor state, which belongs to the bridge,
// and passes it to the SendRequested handler. It is called on the UI thread.
//
//export bridgeSendRequested
func bridgeSendRequested(data *C.char, length C.size_t) {
	editorState := C.GoStringN(data, C.int(length))
	if handlers.SendRequested != nil {
		handlers.SendRequested(editorState)
	}
}

// bridgeCancelRequested passes the cancellation to the CancelRequested
// handler. It is called on the UI thread.
//
//export bridgeCancelRequested
func bridgeCancelRequested() {
	if handlers.CancelRequested != nil {
		handlers.CancelRequested()
	}
}

// bridgeEditorChanged copies the editor state, which belongs to the bridge,
// and passes it to the EditorChanged handler. It is called on the UI thread.
//
//export bridgeEditorChanged
func bridgeEditorChanged(data *C.char, length C.size_t) {
	editorState := C.GoStringN(data, C.int(length))
	if handlers.EditorChanged != nil {
		handlers.EditorChanged(editorState)
	}
}

// bridgeCommand copies the command, which belongs to the bridge, and passes
// it to the Command handler. It is called on the UI thread.
//
//export bridgeCommand
func bridgeCommand(data *C.char, length C.size_t) {
	command := C.GoStringN(data, C.int(length))
	if handlers.Command != nil {
		handlers.Command(command)
	}
}

// bridgeWindowClosing copies the window geometry and the splitter state,
// which belong to the bridge, and passes them to the WindowClosing handler.
// It is called on the UI thread.
//
//export bridgeWindowClosing
func bridgeWindowClosing(geometry *C.char, geometryLength C.size_t, splitter *C.char, splitterLength C.size_t) {
	geometryData := C.GoBytes(unsafe.Pointer(geometry), C.int(geometryLength))
	splitterData := C.GoBytes(unsafe.Pointer(splitter), C.int(splitterLength))
	if handlers.WindowClosing != nil {
		handlers.WindowClosing(geometryData, splitterData)
	}
}

// bridgeTemplateSpans copies the template, which belongs to the bridge, and
// returns the result of the TemplateSpans handler, storing its length in
// length. Ownership of the returned buffer, allocated with malloc, passes to
// the bridge, which must release it with free. It is called on the UI
// thread.
//
//export bridgeTemplateSpans
func bridgeTemplateSpans(data *C.char, dataLength C.size_t, length *C.size_t) *C.char {
	result := "[]"
	if handlers.TemplateSpans != nil {
		result = handlers.TemplateSpans(C.GoStringN(data, C.int(dataLength)))
	}
	return allocate([]byte(result), length)
}

// bridgeTemplateHover copies the template, which belongs to the bridge, and
// returns the result of the TemplateHover handler for position, storing its
// length in length. Ownership of the returned buffer, allocated with malloc,
// passes to the bridge, which must release it with free. It is called on the
// UI thread.
//
//export bridgeTemplateHover
func bridgeTemplateHover(data *C.char, dataLength C.size_t, position C.int, length *C.size_t) *C.char {
	result := ""
	if handlers.TemplateHover != nil {
		result = handlers.TemplateHover(C.GoStringN(data, C.int(dataLength)), int(position))
	}
	return allocate([]byte(result), length)
}

// bridgeTemplateCompletions copies the template, which belongs to the bridge,
// and returns the result of the TemplateCompletions handler for position,
// storing its length in length. Ownership of the returned buffer, allocated
// with malloc, passes to the bridge, which must release it with free. It is
// called on the UI thread.
//
//export bridgeTemplateCompletions
func bridgeTemplateCompletions(data *C.char, dataLength C.size_t, position C.int, length *C.size_t) *C.char {
	result := `{"start":0,"items":[]}`
	if handlers.TemplateCompletions != nil {
		result = handlers.TemplateCompletions(C.GoStringN(data, C.int(dataLength)), int(position))
	}
	return allocate([]byte(result), length)
}

// bridgeConfirmed passes the answer to the question asked with the callback
// referenced by handle and releases the handle. The bridge calls it on the UI
// thread exactly once for every handle passed to bridge_confirm, which
// transfers ownership of handle back to Go.
//
//export bridgeConfirmed
func bridgeConfirmed(handle C.uintptr_t, accepted C.int) {
	callbackHandle := cgo.Handle(handle)
	answered := callbackHandle.Value().(func(bool))
	callbackHandle.Delete()
	answered(accepted != 0)
}

// bridgePasswordEntered passes the password entered, which belongs to the
// bridge and is copied, to the callback referenced by handle and releases the
// handle. The bridge calls it on the UI thread exactly once for every handle
// passed to bridge_ask_password, which transfers ownership of handle back to
// Go.
//
//export bridgePasswordEntered
func bridgePasswordEntered(handle C.uintptr_t, data *C.char, length C.size_t, accepted C.int) {
	callbackHandle := cgo.Handle(handle)
	answered := callbackHandle.Value().(func(string, bool))
	callbackHandle.Delete()
	answered(C.GoStringN(data, C.int(length)), accepted != 0)
}

// bridgeResponseSize returns the length of the displayed text of the
// response source referenced by handle. It is called on the UI thread.
//
//export bridgeResponseSize
func bridgeResponseSize(handle C.uintptr_t, all C.int) C.int64_t {
	return C.int64_t(responseSource(handle).Size(all != 0))
}

// bridgeResponseLineCount returns the number of lines of the displayed text
// of the response source referenced by handle. It is called on the UI thread.
//
//export bridgeResponseLineCount
func bridgeResponseLineCount(handle C.uintptr_t, all C.int) C.int64_t {
	return C.int64_t(responseSource(handle).LineCount(all != 0))
}

// bridgeResponseRead returns a portion of the displayed text of the response
// source referenced by handle and stores its length in length. Ownership of
// the returned buffer, allocated with malloc, passes to the bridge, which
// must release it with free. It is called on the UI thread.
//
//export bridgeResponseRead
func bridgeResponseRead(handle C.uintptr_t, offset, count C.int64_t, length *C.size_t) *C.char {
	return allocate(responseSource(handle).Read(int64(offset), int64(count)), length)
}

// bridgeResponseFoldAt reports whether a fold region starts at line in the
// response source referenced by handle and stores its last line and its fold
// level. It is called on the UI thread.
//
//export bridgeResponseFoldAt
func bridgeResponseFoldAt(handle C.uintptr_t, line C.int64_t, all C.int, last *C.int64_t, level *C.int) C.int {
	end, depth, ok := responseSource(handle).FoldAt(int64(line), all != 0)
	if !ok {
		return 0
	}
	*last, *level = C.int64_t(end), C.int(depth)
	return 1
}

// bridgeResponseFoldsOfLevel returns the first and last lines of all fold
// regions of level in the response source referenced by handle as array of
// int64 pairs and stores the number of lines in count. Ownership of the
// returned buffer, allocated with malloc, passes to the bridge, which must
// release it with free. It is called on the UI thread.
//
//export bridgeResponseFoldsOfLevel
func bridgeResponseFoldsOfLevel(handle C.uintptr_t, level C.int, all C.int, count *C.size_t) *C.int64_t {
	return int64Buffer(responseSource(handle).FoldsOfLevel(int(level), all != 0), count)
}

// bridgeResponseRelease releases the response source referenced by handle.
// The bridge calls it exactly once for every handle passed to
// bridge_show_response, which transfers ownership of handle back to Go. It is
// called on the UI thread.
//
//export bridgeResponseRelease
func bridgeResponseRelease(handle C.uintptr_t) {
	cgo.Handle(handle).Delete()
}

// bridgeSearchSegments returns the match segments on the lines from first to
// last of the search result referenced by handle as array of int64
// quadruples and stores the number of values in count. Ownership of the
// returned buffer, allocated with malloc, passes to the bridge, which must
// release it with free. It is called on the UI thread.
//
//export bridgeSearchSegments
func bridgeSearchSegments(handle C.uintptr_t, first, last C.int64_t, count *C.size_t) *C.int64_t {
	return int64Buffer(searchResult(handle).Segments(int64(first), int64(last)), count)
}

// bridgeSearchMatch stores the start and end of the match at index of the
// search result referenced by handle. It returns 0 if there is none. It is
// called on the UI thread.
//
//export bridgeSearchMatch
func bridgeSearchMatch(handle C.uintptr_t, index C.int64_t, line, column, endLine, endColumn *C.int64_t) C.int {
	startLine, startColumn, lastLine, lastColumn, ok := searchResult(handle).Match(int64(index))
	if !ok {
		return 0
	}
	*line, *column, *endLine, *endColumn = C.int64_t(startLine), C.int64_t(startColumn), C.int64_t(lastLine), C.int64_t(lastColumn)
	return 1
}

// bridgeSearchFolds returns the first lines of the fold regions hiding the
// match at index of the search result referenced by handle, like
// bridgeSearchSegments. It is called on the UI thread.
//
//export bridgeSearchFolds
func bridgeSearchFolds(handle C.uintptr_t, index C.int64_t, all C.int, count *C.size_t) *C.int64_t {
	return int64Buffer(searchResult(handle).FoldsContaining(int64(index), all != 0), count)
}

// bridgeSearchRelease releases the search result referenced by handle. The
// bridge calls it exactly once for every handle passed to bridge_show_search.
// It is called on the UI thread.
//
//export bridgeSearchRelease
func bridgeSearchRelease(handle C.uintptr_t) {
	cgo.Handle(handle).Delete()
}

func startApplication() {
	C.bridge_init()
	started.Store(true)
}

func exec() int {
	return int(C.bridge_exec())
}

func quit(exitCode int) {
	// not testable: the tests end the event loop with quit only after the
	// coverage of the test run has been written.
	C.bridge_quit(C.int(exitCode))
}

func onUIThread() bool {
	return C.bridge_on_ui_thread() != 0
}

// measureMainWindow returns the column widths of a main window of the given
// size right after it has been shown, and the minimum widths of the columns.
// It must be called on the UI thread.
func measureMainWindow(width, height int) (columns, minimums [3]int) {
	var sizes, least [3]C.int
	C.bridge_measure_main_window(C.int(width), C.int(height), &sizes[0], &least[0], C.int(len(sizes)))
	for idx := range sizes {
		columns[idx], minimums[idx] = int(sizes[idx]), int(least[idx])
	}
	return columns, minimums
}

// columnBand is the top band of a column of the main window and the top of
// the content below it, in window coordinates.
type columnBand struct {
	Top, Bottom, Content int
}

// measureBands returns the bands of the three columns of the main window
// (PLAT-020). It must be called on the UI thread.
func measureBands() [3]columnBand {
	var positions [9]C.int
	C.bridge_measure_bands(&positions[0], C.int(len(positions)/3))
	var bands [3]columnBand
	for idx := range bands {
		bands[idx] = columnBand{Top: int(positions[3*idx]), Bottom: int(positions[3*idx+1]), Content: int(positions[3*idx+2])}
	}
	return bands
}

// showMainWindow creates and shows a main window. It must be called on the UI
// thread.
func showMainWindow() {
	C.bridge_show_main_window(nil, 0, nil, 0)
}

func boolValue(value bool) C.int {
	if value {
		return 1
	}
	return 0
}

// bytesData returns a pointer to data for the duration of a C call. The C
// side must not keep it.
func bytesData(data []byte) *C.char {
	if len(data) == 0 {
		return nil
	}
	return (*C.char)(unsafe.Pointer(&data[0]))
}

// setViewAll enables or disables view all. It must be called on the UI thread.
func setViewAll(all bool) {
	C.bridge_response_set_view_all(boolValue(all))
}

// clickFold clicks the fold marker at line with the left or right mouse
// button and reports whether a fold region starts there. It must be called
// on the UI thread.
func clickFold(line int, right bool) bool {
	return C.bridge_response_click_fold(C.int(line), boolValue(right)) != 0
}

// lineVisible reports whether line of the response view is shown. It must be
// called on the UI thread.
func lineVisible(line int) bool {
	return C.bridge_response_line_visible(C.int(line)) != 0
}

// searchFor sets the search bar to mode and expression and searches. It
// must be called on the UI thread.
func searchFor(mode, expression string, caseSensitive bool) {
	modeText, expressionText := C.CString(mode), C.CString(expression)
	defer C.free(unsafe.Pointer(modeText))
	defer C.free(unsafe.Pointer(expressionText))
	C.bridge_search(modeText, expressionText, boolValue(caseSensitive))
}

// overlayState is the state of the overlay shown while sending.
type overlayState struct {
	// Visible reports whether it is shown and covers the response column.
	Visible bool
	// Waiting reports whether the delay before it appears is running.
	Waiting bool
	// Counting reports whether its counter is updated.
	Counting bool
	Text     string
}

// sendingOverlay returns the state of the overlay shown while sending. It
// must be called on the UI thread.
func sendingOverlay() overlayState {
	buffer := make([]byte, 256)
	var waiting, counting C.int
	visible := C.bridge_sending_overlay((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)), &waiting, &counting) != 0
	return overlayState{Visible: visible, Waiting: waiting != 0, Counting: counting != 0, Text: C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))}
}

// baseURLField describes the base URL field of the API editor.
type baseURLField struct {
	Text    string
	Problem string
	Marked  bool
}

// leaveBaseURL lets the base URL field gain and lose the focus; reason is 0
// for Tab, 1 for a completion popup and 2 for another window. It must be
// called on the UI thread.
func leaveBaseURL(reason int) {
	C.bridge_leave_base_url(C.int(reason))
}

// confirmBaseURL presses Enter in the base URL field. It must be called on
// the UI thread.
func confirmBaseURL() {
	C.bridge_confirm_base_url()
}

// baseURLFieldState returns the state of the base URL field. It must be
// called on the UI thread.
func baseURLFieldState() baseURLField {
	text, problem := make([]byte, 256), make([]byte, 256)
	marked := C.bridge_base_url_field((*C.char)(unsafe.Pointer(&text[0])), C.size_t(len(text)), (*C.char)(unsafe.Pointer(&problem[0])), C.size_t(len(problem))) != 0
	return baseURLField{Text: C.GoString((*C.char)(unsafe.Pointer(&text[0]))), Problem: C.GoString((*C.char)(unsafe.Pointer(&problem[0]))), Marked: marked}
}

// columnWidths resizes the main window to width × height if needed and
// returns the widths of its columns. It must be called on the UI thread.
func columnWidths(width, height int) [3]int {
	var sizes [3]C.int
	C.bridge_column_widths(C.int(width), C.int(height), &sizes[0], 3)
	return [3]int{int(sizes[0]), int(sizes[1]), int(sizes[2])}
}

// statusLines returns the lines shown in the status of the response. It must
// be called on the UI thread.
func statusLines() []string {
	buffer := make([]byte, 4096)
	count := C.bridge_status_lines((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)))
	if count == 0 {
		return nil
	}
	return strings.Split(C.GoString((*C.char)(unsafe.Pointer(&buffer[0]))), "\n")
}

// clickStatus clicks the status of the response and returns the text of the
// popup that opened, whether one opened and whether its text is read-only
// and selectable. It must be called on the UI thread.
func clickStatus() (text string, opened, selectable bool) {
	buffer := make([]byte, 8192)
	result := C.bridge_click_status((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)))
	return C.GoString((*C.char)(unsafe.Pointer(&buffer[0]))), result != 0, result == 1
}

// chainSteps returns the texts of the cards and actions of the chain editor.
// It must be called on the UI thread.
func chainSteps() []string {
	buffer := make([]byte, 8192)
	if C.bridge_chain_steps((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer))) == 0 {
		return nil
	}
	return strings.Split(C.GoString((*C.char)(unsafe.Pointer(&buffer[0]))), "\n")
}

// selectChainStep selects a row of the chain editor. It must be called on the
// UI thread.
func selectChainStep(row int) {
	C.bridge_select_chain_step(C.int(row))
}

// clickChainButton clicks Add action (0), Edit action (1) or Delete action
// (2) and reports whether it was enabled. It must be called on the UI thread.
func clickChainButton(button int) bool {
	return C.bridge_click_chain_button(C.int(button)) != 0
}

// fillActionDialog sets the fields of the action dialog, given as JSON. It
// must be called on the UI thread.
func fillActionDialog(state string) {
	C.bridge_fill_action_dialog(stringData(state), C.size_t(len(state)))
}

// actionDialog clicks OK if accept holds and returns whether the action
// dialog is open and the problem it shows. It must be called on the UI
// thread.
func actionDialog(accept bool) (open bool, problem string) {
	buffer := make([]byte, 1024)
	open = C.bridge_action_dialog((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)), boolValue(accept)) != 0
	return open, C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

// chainRunState returns the lines of the run list as described at
// bridge_chain_run_state in bridge.h and whether it is shown. It must be
// called on the UI thread.
func chainRunState() ([]string, bool) {
	buffer := make([]byte, 4096)
	shown := C.bridge_chain_run_state((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer))) != 0
	return strings.Split(C.GoString((*C.char)(unsafe.Pointer(&buffer[0]))), "\n"), shown
}

// clickRun clicks Run chain (0), Restart (1) or triggers the menu entry Run
// chain (2). It must be called on the UI thread.
func clickRun(target int) {
	C.bridge_click_run(C.int(target))
}

// selectRunRow selects a row of the run list. It must be called on the UI
// thread.
func selectRunRow(row int) {
	C.bridge_select_run_row(C.int(row))
}

// runChainEnabled reports whether the menu entry Run chain is enabled. It
// must be called on the UI thread.
func runChainEnabled() bool {
	return C.bridge_run_chain_enabled() != 0
}

// responseMenu builds the context menu of the response view for a click at
// line and column and reports whether Use as action source is enabled; it
// triggers the entry if trigger holds. It must be called on the UI thread.
func responseMenu(line, column int, trigger bool) bool {
	return C.bridge_response_menu(C.int(line), C.int(column), boolValue(trigger)) != 0
}

// bodyMenu builds the context menu of the request body for a click at
// position and reports whether Use as action target is enabled; it triggers
// the entry if trigger holds. It must be called on the UI thread.
func bodyMenu(position int, trigger bool) bool {
	return C.bridge_body_menu(C.int(position), boolValue(trigger)) != 0
}

// statusMessage returns the message of the status bar. It must be called on
// the UI thread.
func statusMessage() string {
	buffer := make([]byte, 1024)
	C.bridge_status_message((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)))
	return C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

// requestEditable returns the editor title and which parts of the request
// editor accept input, as described at bridge_request_editable in bridge.h.
// It must be called on the UI thread.
func requestEditable() (string, int) {
	buffer := make([]byte, 512)
	state := C.bridge_request_editable((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)))
	return C.GoString((*C.char)(unsafe.Pointer(&buffer[0]))), int(state)
}

// workspaceActions returns which entries rename (1), duplicate (2) and delete
// (4) of the workspace menu are enabled. It must be called on the UI thread.
func workspaceActions() int {
	return int(C.bridge_workspace_actions())
}

// emitEditorStates sends the states of the API editor and its environment.
// It must be called on the UI thread.
func emitEditorStates() {
	C.bridge_emit_editor_states()
}

// clickClearCookies clicks Clear cookies. It must be called on the UI
// thread.
func clickClearCookies() {
	C.bridge_click_clear_cookies()
}

// insecureShown reports whether the indicator of disabled TLS verification
// is shown. It must be called on the UI thread.
func insecureShown() bool {
	return C.bridge_insecure_shown() != 0
}

// preferencesLogLevel selects the log level index of the open preferences
// dialog unless index is negative, clicks OK if accept holds, and returns the
// index selected before and the description shown. It must be called on the
// UI thread.
func preferencesLogLevel(index int, accept bool) (int, string) {
	buffer := make([]byte, 1024)
	before := C.bridge_preferences_log_level(C.int(index), (*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)), boolValue(accept))
	return int(before), C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

// enterHighlightLimit enters text as size limit of highlighting in the open
// preferences dialog and reports whether OK is enabled. It must be called on
// the UI thread.
func enterHighlightLimit(text string) bool {
	return C.bridge_enter_highlight_limit(stringData(text), C.size_t(len(text))) != 0
}

// responseHighlighted reports whether the response view highlights its
// text. It must be called on the UI thread.
func responseHighlighted() bool {
	return C.bridge_response_highlighted() != 0
}

// requestBodyColor returns the color of the character at position of the
// request body and whether it has a color of its own. It must be called on
// the UI thread.
func requestBodyColor(position int) (uint32, bool) {
	var color C.uint
	ok := C.bridge_request_body_color(C.int(position), &color) != 0
	return uint32(color), ok
}

// selectBodyType selects the body type of the request editor. It must be
// called on the UI thread.
func selectBodyType(kind string) {
	C.bridge_select_body_type(stringData(kind), C.size_t(len(kind)))
}

// viewAllChecked reports whether view all is enabled. It must be called on
// the UI thread.
func viewAllChecked() bool {
	return C.bridge_view_all_checked() != 0
}

// clickWarnBeforeExecute clicks the checkbox Warn before execute. It must be
// called on the UI thread.
func clickWarnBeforeExecute() {
	C.bridge_click_warn_before_execute()
}

// closeActionDialog cancels the action dialog. It must be called on the UI
// thread.
func closeActionDialog() {
	C.bridge_close_action_dialog()
}

// environmentListHeight returns the height of the environment list of the
// API editor. It must be called on the UI thread.
func environmentListHeight() int {
	return int(C.bridge_environment_list_height())
}

// composedURLMarked reports whether the composed URL is marked as
// incomplete. It must be called on the UI thread.
func composedURLMarked() bool {
	return C.bridge_composed_url_marked() != 0
}

// expireSendingOverlay lets the delay before the overlay appears pass at
// once. It must be called on the UI thread.
func expireSendingOverlay() {
	C.bridge_sending_overlay_expire()
}

// showSendingOverlayElapsed shows the overlay label for milliseconds
// elapsed. It must be called on the UI thread.
func showSendingOverlayElapsed(milliseconds int64) {
	C.bridge_sending_overlay_show_elapsed(C.int64_t(milliseconds))
}

// cancelSendingOverlay clicks the Cancel button of the overlay shown while
// sending. It must be called on the UI thread.
func cancelSendingOverlay() {
	C.bridge_sending_overlay_cancel()
}

// searchState returns the number of matches shown, -1 while searching, and
// the search status. It must be called on the UI thread.
func searchState() (int, string) {
	buffer := make([]byte, 256)
	C.bridge_search_status((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)))
	return int(C.bridge_search_count()), C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

// searchNext moves to the next or previous match and returns its line, or
// -1. It must be called on the UI thread.
func searchNext(backwards bool) int {
	return int(C.bridge_search_next(boolValue(backwards)))
}

// renderResponse paints the response view into an image. It must be called
// on the UI thread.
func renderResponse() {
	C.bridge_response_render()
}

// splashVisible reports whether the splash screen is shown. It must be called
// on the UI thread.
func splashVisible() bool {
	return C.bridge_splash_visible() != 0
}

// showSplash shows the splash screen with image. It must be called on the UI
// thread.
func showSplash(image []byte) {
	C.bridge_show_splash(bytesData(image), C.size_t(len(image)))
}

// clickSplash clicks the splash screen. It must be called on the UI thread.
func clickSplash() {
	C.bridge_splash_click()
}

// splashGeometry resizes the main window to width × height and returns its
// actual size and the position and size of the splash screen within it, then
// restores the size of the main window. It must be called on the UI thread.
func splashGeometry(width, height int) (window, area image.Rectangle) {
	var values [6]C.int
	C.bridge_splash_geometry(C.int(width), C.int(height), &values[0])
	window = image.Rect(0, 0, int(values[0]), int(values[1]))
	area = image.Rect(int(values[2]), int(values[3]), int(values[2]+values[4]), int(values[3]+values[5]))
	return window, area
}

// responseLoading reports whether the response view is still loading a body.
// It must be called on the UI thread.
func responseLoading() bool {
	return C.bridge_response_loading() != 0
}

// appearance returns the colors reported by bridge_appearance and the name of
// the widget style. It must be called on the UI thread.
func appearance() ([]uint32, string) {
	var colors [17]C.uint
	var name [64]C.char
	C.bridge_appearance(&colors[0], C.int(len(colors)), &name[0], C.size_t(len(name)))
	result := make([]uint32, len(colors))
	for idx, color := range colors {
		result[idx] = uint32(color)
	}
	return result, C.GoString(&name[0])
}

func responseSource(handle C.uintptr_t) ResponseSource {
	return cgo.Handle(handle).Value().(ResponseSource)
}

func searchResult(handle C.uintptr_t) SearchResult {
	return cgo.Handle(handle).Value().(SearchResult)
}

// int64Buffer copies values into a buffer allocated with malloc, or returns
// nil if there are none, and stores their number in count.
func int64Buffer(values []int64, count *C.size_t) *C.int64_t {
	*count = C.size_t(len(values))
	if len(values) == 0 {
		return nil
	}
	buffer := (*C.int64_t)(C.malloc(C.size_t(len(values)) * 8))
	copy(unsafe.Slice((*int64)(unsafe.Pointer(buffer)), len(values)), values)
	return buffer
}

// allocate copies data into a buffer allocated with malloc and stores its
// length in length.
func allocate(data []byte, length *C.size_t) *C.char {
	*length = C.size_t(len(data))
	return (*C.char)(C.CBytes(data))
}

// stringData returns a pointer to the bytes of text for the duration of a C
// call. The C side must not keep it.
func stringData(text string) *C.char {
	if len(text) == 0 {
		return nil
	}
	return (*C.char)(unsafe.Pointer(unsafe.StringData(text)))
}
