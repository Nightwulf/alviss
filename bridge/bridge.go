// Package bridge is the flat C interface between the Go core and the Qt 6
// user interface. Run needs the main goroutine locked to the main OS thread by
// runtime.LockOSThread in an init function. Except Run, Dispatch and
// DecodeText, its functions must be called on the UI thread.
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
// regions on demand (RSP-015 to RSP-026). Lines count from 0.
type ResponseSource interface {
	// Size returns the length of the displayed text in bytes.
	Size(all bool) int64
	// LineCount returns the number of lines of the displayed text.
	LineCount(all bool) int64
	// Read returns about count bytes from offset, ending at a character boundary.
	Read(offset, count int64) []byte
	// FoldAt returns the last line and the fold level of the fold region
	// starting at line, or false if none starts there.
	FoldAt(line int64, all bool) (int64, int, bool)
	// FoldsOfLevel returns the first and the last line of every fold region
	// of level, one pair after the other.
	FoldsOfLevel(level int, all bool) []int64
}

// SearchResult provides the matches of a search on demand (SRCH-008 to
// SRCH-010). Columns count UTF-16 code units.
type SearchResult interface {
	// Segments returns the matches on the lines firstLine to lastLine as
	// quadruples of line, start, end (-1 for the line end) and match index.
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
	// TemplateSpans returns the highlighted spans of a template in display form,
	// see bridge_show_main_window in bridge.h.
	TemplateSpans func(text string) string
	// TemplateHover receives a template and a position in UTF-16 code units
	// and returns the text to show for the expression there, or "".
	TemplateHover func(text string, position int) string
	// TemplateCompletions returns the completions at the UTF-16 cursor position,
	// see bridge_show_main_window in bridge.h.
	TemplateCompletions func(text string, position int) string
}

// WindowState is the initial state of the main window; empty values select
// the defaults.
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
	// Splash is the splash screen image (PLAT-011, PLAT-013); AboutImage and
	// Version are shown in the About dialog (PLAT-014, PLAT-015).
	Splash     []byte
	ShowSplash bool
	AboutImage []byte
	Version    string
}

// Run creates the application with icon, shows the main window and returns
// the exit code once it closes. It must be called from the main goroutine.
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
// described at bridge_set_workspace in bridge.h.
func SetWorkspace(snapshot string) {
	C.bridge_set_workspace(stringData(snapshot), C.size_t(len(snapshot)))
}

// ShowRequest loads a request into the request editor, given as JSON as
// described at bridge_show_request in bridge.h.
func ShowRequest(request string) {
	C.bridge_show_request(stringData(request), C.size_t(len(request)))
}

// SetComposedURL shows the URL the edited request is sent to, read-only, and
// marks it unless complete (HTTP-025).
func SetComposedURL(address string, complete bool) {
	C.bridge_set_composed_url(stringData(address), C.size_t(len(address)), boolValue(complete))
}

// ShowAPI loads an API into the API editor, given as JSON as described at
// bridge_show_api in bridge.h.
func ShowAPI(api string) {
	C.bridge_show_api(stringData(api), C.size_t(len(api)))
}

// ShowChain loads a chain into the chain editor, given as JSON as described at
// bridge_show_chain in bridge.h.
func ShowChain(chain string) {
	C.bridge_show_chain(stringData(chain), C.size_t(len(chain)))
}

// SetChainRun shows the last run of the selected chain, given as JSON as
// described at bridge_set_chain_run in bridge.h.
func SetChainRun(run string) {
	C.bridge_set_chain_run(stringData(run), C.size_t(len(run)))
}

// SetActionPending shows text about the action being created with the context
// menus, or nothing if text is empty (CHN-012).
func SetActionPending(text string) {
	C.bridge_set_action_pending(stringData(text), C.size_t(len(text)))
}

// SetActionProblem closes the action dialog if problem is empty, and otherwise
// keeps it open and states problem (CHN-004).
func SetActionProblem(problem string) {
	C.bridge_set_action_problem(stringData(problem), C.size_t(len(problem)))
}

// SetEnvironments shows the environments of an API in the environment selector,
// given as JSON as described at bridge_set_environments in bridge.h.
func SetEnvironments(selector string) {
	C.bridge_set_environments(stringData(selector), C.size_t(len(selector)))
}

// SetSecretStates shows which secrets have values, see
// bridge_set_secret_states in bridge.h.
func SetSecretStates(states string) {
	C.bridge_set_secret_states(stringData(states), C.size_t(len(states)))
}

// ShowSecretValue shows the value of a secret in an environment unmasked in the
// API editor until the user hides it or leaves it (SEC-011).
func ShowSecretValue(environment, secret, value string) {
	C.bridge_show_secret_value(stringData(environment), C.size_t(len(environment)),
		stringData(secret), C.size_t(len(secret)), stringData(value), C.size_t(len(value)))
}

// SetEditorTitle shows the name of the edited element and whether it is
// modified.
func SetEditorTitle(name string, modified bool) {
	C.bridge_set_editor_title(stringData(name), C.size_t(len(name)), boolValue(modified))
}

// SetEnvironmentModified marks the environment id in the API editor as modified
// or not.
func SetEnvironmentModified(id string, modified bool) {
	C.bridge_set_environment_modified(stringData(id), C.size_t(len(id)), boolValue(modified))
}

// SetEnvironmentBaseURL shows baseURL of the environment id, marked with
// problem unless empty (ENV-015, ENV-016).
func SetEnvironmentBaseURL(id, baseURL, problem string) {
	C.bridge_set_environment_base_url(stringData(id), C.size_t(len(id)), stringData(baseURL), C.size_t(len(baseURL)),
		stringData(problem), C.size_t(len(problem)))
}

// ShowMessage informs the user with text. It returns immediately.
func ShowMessage(text string) {
	C.bridge_show_message(stringData(text), C.size_t(len(text)))
}

// Confirm asks the user a yes-or-no question and returns immediately. The
// answer is passed to answered on the UI thread.
func Confirm(question string, answered func(accepted bool)) {
	C.bridge_confirm(stringData(question), C.size_t(len(question)), C.uintptr_t(cgo.NewHandle(answered)))
}

// SetHighlightLimit sets the size up to which the response view highlights
// (RSP-034).
func SetHighlightLimit(limit int64) {
	C.bridge_set_highlight_limit(C.int64_t(limit))
}

// SetAppearance applies the appearance "dark", "light" or "system" without
// restart (PLAT-009, PLAT-010).
func SetAppearance(mode string) {
	C.bridge_set_appearance(stringData(mode), C.size_t(len(mode)))
}

// ShowImportPreview shows an import, see bridge_show_import_preview in
// bridge.h (XCH-003).
func ShowImportPreview(preview string) {
	C.bridge_show_import_preview(stringData(preview), C.size_t(len(preview)))
}

// AskNewWorkspace asks for the file of a new workspace for an import, see
// bridge_ask_new_workspace in bridge.h (XCH-026).
func AskNewWorkspace(proposed string) {
	C.bridge_ask_new_workspace(stringData(proposed), C.size_t(len(proposed)))
}

// ShowPreferences shows the preferences dialog with the settings, given as JSON
// as described at bridge_show_preferences in bridge.h.
func ShowPreferences(settings string) {
	C.bridge_show_preferences(stringData(settings), C.size_t(len(settings)))
}

// AskPassword asks for the master password, a new one if create holds, and
// passes it to answered on the UI thread.
func AskPassword(text string, create bool, answered func(password string, accepted bool)) {
	C.bridge_ask_password(stringData(text), C.size_t(len(text)), boolValue(create), C.uintptr_t(cgo.NewHandle(answered)))
}

// Dispatch schedules task on the UI thread from any goroutine, in order per
// goroutine. A task must not block. It panics before the application exists.
func Dispatch(task func()) {
	if !started.Load() {
		panic("bridge: Dispatch called before the application was created")
	}
	C.bridge_dispatch(C.uintptr_t(cgo.NewHandle(task)))
}

// SetSending switches the request editor between the idle and the sending
// state.
func SetSending(sending bool) {
	value := C.int(0)
	if sending {
		value = 1
	}
	C.bridge_set_sending(value)
}

// ShowResponse shows a response, see bridge_show_response in bridge.h. source
// is nil without body (RSP-031, RSP-035, RSP-038, RSP-039).
func ShowResponse(responseView string, source ResponseSource, key int64) {
	var handle C.uintptr_t
	if source != nil {
		handle = C.uintptr_t(cgo.NewHandle(source))
	}
	C.bridge_show_response(stringData(responseView), C.size_t(len(responseView)), handle, C.int64_t(key))
}

// SetResponseCacheLimit sets the total length in bytes of the displayed text of
// the responses whose documents the bridge keeps (RSP-036).
func SetResponseCacheLimit(limit int64) {
	C.bridge_set_response_cache_limit(C.int64_t(limit))
}

// ForgetResponses lets the bridge discard the kept documents of the responses
// keys, or of all responses if all holds (RSP-037).
func ForgetResponses(keys []int64, all bool) {
	var first *C.int64_t
	if len(keys) > 0 {
		first = (*C.int64_t)(unsafe.Pointer(&keys[0]))
	}
	C.bridge_forget_responses(first, C.size_t(len(keys)), boolValue(all))
}

// ShowSearch shows the result of a search in the response view, described by
// summary as in bridge_show_search in bridge.h. result may be nil.
func ShowSearch(summary string, result SearchResult) {
	var handle C.uintptr_t
	if result != nil {
		handle = C.uintptr_t(cgo.NewHandle(result))
	}
	C.bridge_show_search(stringData(summary), C.size_t(len(summary)), handle)
}

// SetResponsePath shows the JSONPath at the cursor of the response view
// (RSP-027).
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

// bridgeRunTask runs and releases the task of handle from bridge_dispatch.
//
//export bridgeRunTask
func bridgeRunTask(handle C.uintptr_t) {
	taskHandle := cgo.Handle(handle)
	task := taskHandle.Value().(func())
	taskHandle.Delete()
	task()
}

// bridgeSendRequested passes a copy of the editor state to SendRequested.
//
//export bridgeSendRequested
func bridgeSendRequested(data *C.char, length C.size_t) {
	editorState := C.GoStringN(data, C.int(length))
	if handlers.SendRequested != nil {
		handlers.SendRequested(editorState)
	}
}

// bridgeCancelRequested calls CancelRequested.
//
//export bridgeCancelRequested
func bridgeCancelRequested() {
	if handlers.CancelRequested != nil {
		handlers.CancelRequested()
	}
}

// bridgeEditorChanged passes a copy of the editor state to EditorChanged.
//
//export bridgeEditorChanged
func bridgeEditorChanged(data *C.char, length C.size_t) {
	editorState := C.GoStringN(data, C.int(length))
	if handlers.EditorChanged != nil {
		handlers.EditorChanged(editorState)
	}
}

// bridgeCommand passes a copy of the command to Command.
//
//export bridgeCommand
func bridgeCommand(data *C.char, length C.size_t) {
	command := C.GoStringN(data, C.int(length))
	if handlers.Command != nil {
		handlers.Command(command)
	}
}

// bridgeWindowClosing passes copies of the window state to WindowClosing.
//
//export bridgeWindowClosing
func bridgeWindowClosing(geometry *C.char, geometryLength C.size_t, splitter *C.char, splitterLength C.size_t) {
	geometryData := C.GoBytes(unsafe.Pointer(geometry), C.int(geometryLength))
	splitterData := C.GoBytes(unsafe.Pointer(splitter), C.int(splitterLength))
	if handlers.WindowClosing != nil {
		handlers.WindowClosing(geometryData, splitterData)
	}
}

// bridgeTemplateSpans returns the result of TemplateSpans in a malloc buffer
// that the bridge frees.
//
//export bridgeTemplateSpans
func bridgeTemplateSpans(data *C.char, dataLength C.size_t, length *C.size_t) *C.char {
	result := "[]"
	if handlers.TemplateSpans != nil {
		result = handlers.TemplateSpans(C.GoStringN(data, C.int(dataLength)))
	}
	return allocate([]byte(result), length)
}

// bridgeTemplateHover returns the result of TemplateHover in a malloc buffer
// that the bridge frees.
//
//export bridgeTemplateHover
func bridgeTemplateHover(data *C.char, dataLength C.size_t, position C.int, length *C.size_t) *C.char {
	result := ""
	if handlers.TemplateHover != nil {
		result = handlers.TemplateHover(C.GoStringN(data, C.int(dataLength)), int(position))
	}
	return allocate([]byte(result), length)
}

// bridgeTemplateCompletions returns the result of TemplateCompletions in a
// malloc buffer that the bridge frees.
//
//export bridgeTemplateCompletions
func bridgeTemplateCompletions(data *C.char, dataLength C.size_t, position C.int, length *C.size_t) *C.char {
	result := `{"start":0,"items":[]}`
	if handlers.TemplateCompletions != nil {
		result = handlers.TemplateCompletions(C.GoStringN(data, C.int(dataLength)), int(position))
	}
	return allocate([]byte(result), length)
}

// bridgeConfirmed passes the answer to the callback of handle from
// bridge_confirm and releases it.
//
//export bridgeConfirmed
func bridgeConfirmed(handle C.uintptr_t, accepted C.int) {
	callbackHandle := cgo.Handle(handle)
	answered := callbackHandle.Value().(func(bool))
	callbackHandle.Delete()
	answered(accepted != 0)
}

// bridgePasswordEntered passes a copy of the password to the callback of
// handle from bridge_ask_password and releases it.
//
//export bridgePasswordEntered
func bridgePasswordEntered(handle C.uintptr_t, data *C.char, length C.size_t, accepted C.int) {
	callbackHandle := cgo.Handle(handle)
	answered := callbackHandle.Value().(func(string, bool))
	callbackHandle.Delete()
	answered(C.GoStringN(data, C.int(length)), accepted != 0)
}

// bridgeResponseSize returns the length of the displayed text of handle.
//
//export bridgeResponseSize
func bridgeResponseSize(handle C.uintptr_t, all C.int) C.int64_t {
	return C.int64_t(responseSource(handle).Size(all != 0))
}

// bridgeResponseLineCount returns the number of lines of handle.
//
//export bridgeResponseLineCount
func bridgeResponseLineCount(handle C.uintptr_t, all C.int) C.int64_t {
	return C.int64_t(responseSource(handle).LineCount(all != 0))
}

// bridgeResponseRead returns a portion of the text of handle in a malloc
// buffer that the bridge frees.
//
//export bridgeResponseRead
func bridgeResponseRead(handle C.uintptr_t, offset, count C.int64_t, length *C.size_t) *C.char {
	return allocate(responseSource(handle).Read(int64(offset), int64(count)), length)
}

// bridgeResponseFoldAt reports a fold region at line of handle and stores its
// last line and level.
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

// bridgeResponseFoldsOfLevel returns the line pairs of the fold regions of
// level in a malloc buffer that the bridge frees.
//
//export bridgeResponseFoldsOfLevel
func bridgeResponseFoldsOfLevel(handle C.uintptr_t, level C.int, all C.int, count *C.size_t) *C.int64_t {
	return int64Buffer(responseSource(handle).FoldsOfLevel(int(level), all != 0), count)
}

// bridgeResponseRelease releases the response source of handle from
// bridge_show_response.
//
//export bridgeResponseRelease
func bridgeResponseRelease(handle C.uintptr_t) {
	cgo.Handle(handle).Delete()
}

// bridgeSearchSegments returns the segments from first to last of handle in a
// malloc buffer that the bridge frees.
//
//export bridgeSearchSegments
func bridgeSearchSegments(handle C.uintptr_t, first, last C.int64_t, count *C.size_t) *C.int64_t {
	return int64Buffer(searchResult(handle).Segments(int64(first), int64(last)), count)
}

// bridgeSearchMatch stores the match at index of handle, or returns 0.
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

// bridgeSearchFolds returns the fold regions hiding the match at index like
// bridgeSearchSegments.
//
//export bridgeSearchFolds
func bridgeSearchFolds(handle C.uintptr_t, index C.int64_t, all C.int, count *C.size_t) *C.int64_t {
	return int64Buffer(searchResult(handle).FoldsContaining(int64(index), all != 0), count)
}

// bridgeSearchRelease releases the search result of handle from
// bridge_show_search.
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
// (PLAT-020).
func measureBands() [3]columnBand {
	var positions [9]C.int
	C.bridge_measure_bands(&positions[0], C.int(len(positions)/3))
	var bands [3]columnBand
	for idx := range bands {
		bands[idx] = columnBand{Top: int(positions[3*idx]), Bottom: int(positions[3*idx+1]), Content: int(positions[3*idx+2])}
	}
	return bands
}

// showMainWindow creates and shows a main window.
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

// setViewAll enables or disables view all.
func setViewAll(all bool) {
	C.bridge_response_set_view_all(boolValue(all))
}

// clickFold clicks the fold marker at line with the left or right mouse button
// and reports whether a fold region starts there.
func clickFold(line int, right bool) bool {
	return C.bridge_response_click_fold(C.int(line), boolValue(right)) != 0
}

// lineVisible reports whether line of the response view is shown.
func lineVisible(line int) bool {
	return C.bridge_response_line_visible(C.int(line)) != 0
}

// searchFor sets the search bar to mode and expression and searches.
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

// sendingOverlay returns the state of the overlay shown while sending.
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

// leaveBaseURL lets the base URL field gain and lose the focus; reason is 0 for
// Tab, 1 for a completion popup and 2 for another window.
func leaveBaseURL(reason int) {
	C.bridge_leave_base_url(C.int(reason))
}

// confirmBaseURL presses Enter in the base URL field.
func confirmBaseURL() {
	C.bridge_confirm_base_url()
}

// baseURLFieldState returns the state of the base URL field.
func baseURLFieldState() baseURLField {
	text, problem := make([]byte, 256), make([]byte, 256)
	marked := C.bridge_base_url_field((*C.char)(unsafe.Pointer(&text[0])), C.size_t(len(text)), (*C.char)(unsafe.Pointer(&problem[0])), C.size_t(len(problem))) != 0
	return baseURLField{Text: C.GoString((*C.char)(unsafe.Pointer(&text[0]))), Problem: C.GoString((*C.char)(unsafe.Pointer(&problem[0]))), Marked: marked}
}

// columnWidths resizes the main window to width × height if needed and returns
// the widths of its columns.
func columnWidths(width, height int) [3]int {
	var sizes [3]C.int
	C.bridge_column_widths(C.int(width), C.int(height), &sizes[0], 3)
	return [3]int{int(sizes[0]), int(sizes[1]), int(sizes[2])}
}

// statusLines returns the lines shown in the status of the response.
func statusLines() []string {
	buffer := make([]byte, 4096)
	count := C.bridge_status_lines((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)))
	if count == 0 {
		return nil
	}
	return strings.Split(C.GoString((*C.char)(unsafe.Pointer(&buffer[0]))), "\n")
}

// clickStatus clicks the response status and returns the popup text, whether
// it opened and whether it is selectable.
func clickStatus() (text string, opened, selectable bool) {
	buffer := make([]byte, 8192)
	result := C.bridge_click_status((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)))
	return C.GoString((*C.char)(unsafe.Pointer(&buffer[0]))), result != 0, result == 1
}

// chainSteps returns the texts of the cards and actions of the chain editor.
func chainSteps() []string {
	buffer := make([]byte, 8192)
	if C.bridge_chain_steps((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer))) == 0 {
		return nil
	}
	return strings.Split(C.GoString((*C.char)(unsafe.Pointer(&buffer[0]))), "\n")
}

// selectChainStep selects a row of the chain editor.
func selectChainStep(row int) {
	C.bridge_select_chain_step(C.int(row))
}

// clickChainButton clicks Add action (0), Edit action (1) or Delete action (2)
// and reports whether it was enabled.
func clickChainButton(button int) bool {
	return C.bridge_click_chain_button(C.int(button)) != 0
}

// fillActionDialog sets the fields of the action dialog, given as JSON.
func fillActionDialog(state string) {
	C.bridge_fill_action_dialog(stringData(state), C.size_t(len(state)))
}

// actionDialog clicks OK if accept holds and returns whether the action dialog
// is open and the problem it shows.
func actionDialog(accept bool) (open bool, problem string) {
	buffer := make([]byte, 1024)
	open = C.bridge_action_dialog((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)), boolValue(accept)) != 0
	return open, C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

// chainRunState returns the lines of the run list as described at
// bridge_chain_run_state in bridge.h and whether it is shown.
func chainRunState() ([]string, bool) {
	buffer := make([]byte, 4096)
	shown := C.bridge_chain_run_state((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer))) != 0
	return strings.Split(C.GoString((*C.char)(unsafe.Pointer(&buffer[0]))), "\n"), shown
}

// clickRun clicks Run chain (0), Restart (1) or triggers the menu entry Run
// chain (2).
func clickRun(target int) {
	C.bridge_click_run(C.int(target))
}

// selectRunRow selects a row of the run list.
func selectRunRow(row int) {
	C.bridge_select_run_row(C.int(row))
}

// runChainEnabled reports whether the menu entry Run chain is enabled.
func runChainEnabled() bool {
	return C.bridge_run_chain_enabled() != 0
}

// responseMenu reports whether Use as action source is enabled at line and
// column, triggering it if trigger holds.
func responseMenu(line, column int, trigger bool) bool {
	return C.bridge_response_menu(C.int(line), C.int(column), boolValue(trigger)) != 0
}

// bodyMenu reports whether Use as action target is enabled at position,
// triggering it if trigger holds.
func bodyMenu(position int, trigger bool) bool {
	return C.bridge_body_menu(C.int(position), boolValue(trigger)) != 0
}

// statusMessage returns the message of the status bar.
func statusMessage() string {
	buffer := make([]byte, 1024)
	C.bridge_status_message((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)))
	return C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

// requestEditable returns the editor title and which parts of the request
// editor accept input, as described at bridge_request_editable in bridge.h.
func requestEditable() (string, int) {
	buffer := make([]byte, 512)
	state := C.bridge_request_editable((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)))
	return C.GoString((*C.char)(unsafe.Pointer(&buffer[0]))), int(state)
}

// workspaceActions returns which entries rename (1), duplicate (2) and delete
// (4) of the workspace menu are enabled.
func workspaceActions() int {
	return int(C.bridge_workspace_actions())
}

// emitEditorStates sends the states of the API editor and its environment.
func emitEditorStates() {
	C.bridge_emit_editor_states()
}

// clickClearCookies clicks Clear cookies.
func clickClearCookies() {
	C.bridge_click_clear_cookies()
}

// insecureShown reports whether the indicator of disabled TLS verification is
// shown.
func insecureShown() bool {
	return C.bridge_insecure_shown() != 0
}

// preferencesLogLevel selects index unless negative, accepts if accept holds
// and returns the previous index and its description.
func preferencesLogLevel(index int, accept bool) (int, string) {
	buffer := make([]byte, 1024)
	before := C.bridge_preferences_log_level(C.int(index), (*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)), boolValue(accept))
	return int(before), C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

// enterHighlightLimit enters text as size limit of highlighting in the open
// preferences dialog and reports whether OK is enabled.
func enterHighlightLimit(text string) bool {
	return C.bridge_enter_highlight_limit(stringData(text), C.size_t(len(text))) != 0
}

// responseHighlighted reports whether the response view highlights its text.
func responseHighlighted() bool {
	return C.bridge_response_highlighted() != 0
}

// requestBodyColor returns the color of the character at position of the
// request body and whether it has a color of its own.
func requestBodyColor(position int) (uint32, bool) {
	var color C.uint
	ok := C.bridge_request_body_color(C.int(position), &color) != 0
	return uint32(color), ok
}

// selectBodyType selects the body type of the request editor.
func selectBodyType(kind string) {
	C.bridge_select_body_type(stringData(kind), C.size_t(len(kind)))
}

// viewAllChecked reports whether view all is enabled.
func viewAllChecked() bool {
	return C.bridge_view_all_checked() != 0
}

// clickWarnBeforeExecute clicks the checkbox Warn before execute.
func clickWarnBeforeExecute() {
	C.bridge_click_warn_before_execute()
}

// closeActionDialog cancels the action dialog.
func closeActionDialog() {
	C.bridge_close_action_dialog()
}

// environmentListHeight returns the height of the environment list of the API
// editor.
func environmentListHeight() int {
	return int(C.bridge_environment_list_height())
}

// composedURLMarked reports whether the composed URL is marked as incomplete.
func composedURLMarked() bool {
	return C.bridge_composed_url_marked() != 0
}

// expireSendingOverlay lets the delay before the overlay appears pass at once.
func expireSendingOverlay() {
	C.bridge_sending_overlay_expire()
}

// showSendingOverlayElapsed shows the overlay label for milliseconds elapsed.
func showSendingOverlayElapsed(milliseconds int64) {
	C.bridge_sending_overlay_show_elapsed(C.int64_t(milliseconds))
}

// cancelSendingOverlay clicks the Cancel button of the overlay shown while
// sending.
func cancelSendingOverlay() {
	C.bridge_sending_overlay_cancel()
}

// searchState returns the number of matches shown, -1 while searching, and the
// search status.
func searchState() (int, string) {
	buffer := make([]byte, 256)
	C.bridge_search_status((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)))
	return int(C.bridge_search_count()), C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

// searchNext moves to the next or previous match and returns its line, or -1.
func searchNext(backwards bool) int {
	return int(C.bridge_search_next(boolValue(backwards)))
}

// renderResponse paints the response view into an image.
func renderResponse() {
	C.bridge_response_render()
}

// splashVisible reports whether the splash screen is shown.
func splashVisible() bool {
	return C.bridge_splash_visible() != 0
}

// showSplash shows the splash screen with image.
func showSplash(image []byte) {
	C.bridge_show_splash(bytesData(image), C.size_t(len(image)))
}

// clickSplash clicks the splash screen.
func clickSplash() {
	C.bridge_splash_click()
}

// splashGeometry returns the window size and splash area at width × height.
func splashGeometry(width, height int) (window, area image.Rectangle) {
	var values [6]C.int
	C.bridge_splash_geometry(C.int(width), C.int(height), &values[0])
	window = image.Rect(0, 0, int(values[0]), int(values[1]))
	area = image.Rect(int(values[2]), int(values[3]), int(values[2]+values[4]), int(values[3]+values[5]))
	return window, area
}

// responseLoading reports whether the response view is still loading a body.
func responseLoading() bool {
	return C.bridge_response_loading() != 0
}

// appearance returns the colors reported by bridge_appearance and the name of
// the widget style.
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
