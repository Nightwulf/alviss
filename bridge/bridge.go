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
	"encoding/json"
	"runtime/cgo"
	"sync/atomic"
	"unsafe"
)

// Kinds of tree nodes.
const (
	KindObject  = "object"
	KindArray   = "array"
	KindString  = "string"
	KindNumber  = "number"
	KindBoolean = "boolean"
	KindNull    = "null"
)

var (
	started atomic.Bool
	// handlers is set by Run before the event loop starts and read only on
	// the UI thread afterwards.
	handlers Handlers
)

// TreeSource provides the nodes of a response tree on demand. Its methods are
// called on the UI thread and must return quickly.
type TreeSource interface {
	// ChildCount returns the number of children of parent, where -1 denotes
	// the top level.
	ChildCount(parent int64) int64
	// Children returns at most count children of parent, starting with the
	// child at position first.
	Children(parent, first, count int64) []TreeNode
	// Path returns the path of node in display form.
	Path(node int64) string
}

// TreeNode describes a node of a response tree.
type TreeNode struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	// Value is the display text of a scalar. It is empty for containers.
	Value string `json:"value,omitempty"`
	Kind  string `json:"kind"`
	// Empty reports whether a container has no children.
	Empty bool `json:"empty,omitempty"`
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
	C.bridge_set_window_icon(bytesData(icon), C.size_t(len(icon)))
	C.bridge_show_main_window(
		bytesData(window.Geometry), C.size_t(len(window.Geometry)),
		bytesData(window.SplitterState), C.size_t(len(window.SplitterState)))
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

// SetComposedURL shows the URL the edited request is sent to, read-only. It
// must be called on the UI thread.
func SetComposedURL(address string) {
	C.bridge_set_composed_url(stringData(address), C.size_t(len(address)))
}

// ShowAPI loads an API into the API editor, given as JSON as described at
// bridge_show_api in bridge.h. It must be called on the UI thread.
func ShowAPI(api string) {
	C.bridge_show_api(stringData(api), C.size_t(len(api)))
}

// ShowGroup loads a group into the group editor, given as JSON as described
// at bridge_show_group in bridge.h. It must be called on the UI thread.
func ShowGroup(group string) {
	C.bridge_show_group(stringData(group), C.size_t(len(group)))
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

// SetAppearance applies the appearance "dark", "light" or "system" without
// restart (PLAT-009, PLAT-010). It must be called on the UI thread.
func SetAppearance(mode string) {
	C.bridge_set_appearance(stringData(mode), C.size_t(len(mode)))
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
// in bridge.h. body and prettyBody are the original and the pretty-printed
// body; prettyBody is empty if the body cannot be pretty-printed. tree
// provides the response tree, or is nil if the body is no JSON. It must be
// called on the UI thread.
func ShowResponse(responseView, body, prettyBody string, tree TreeSource) {
	var treeHandle C.uintptr_t
	if tree != nil {
		treeHandle = C.uintptr_t(cgo.NewHandle(tree))
	}
	C.bridge_show_response(
		stringData(responseView), C.size_t(len(responseView)),
		stringData(body), C.size_t(len(body)),
		stringData(prettyBody), C.size_t(len(prettyBody)),
		treeHandle)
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

// bridgeTreeChildCount returns the number of children of parent in the tree
// referenced by handle. It is called on the UI thread.
//
//export bridgeTreeChildCount
func bridgeTreeChildCount(handle C.uintptr_t, parent C.int64_t) C.int64_t {
	return C.int64_t(treeSource(handle).ChildCount(int64(parent)))
}

// bridgeTreeChildren returns children of parent in the tree referenced by
// handle as JSON array of TreeNode and stores its length in length. Ownership
// of the returned buffer, allocated with malloc, passes to the bridge, which
// must release it with free. It is called on the UI thread.
//
//export bridgeTreeChildren
func bridgeTreeChildren(handle C.uintptr_t, parent, first, count C.int64_t, length *C.size_t) *C.char {
	children := treeSource(handle).Children(int64(parent), int64(first), int64(count))
	encoded, err := json.Marshal(children)
	if err != nil {
		encoded = []byte("[]")
	}
	return allocate(encoded, length)
}

// bridgeTreePath returns the display path of node in the tree referenced by
// handle and stores its length in length. Ownership of the returned buffer,
// allocated with malloc, passes to the bridge, which must release it with
// free. It is called on the UI thread.
//
//export bridgeTreePath
func bridgeTreePath(handle C.uintptr_t, node C.int64_t, length *C.size_t) *C.char {
	return allocate([]byte(treeSource(handle).Path(int64(node))), length)
}

// bridgeTreeRelease releases the tree referenced by handle. The bridge calls
// it exactly once for every tree handle passed to bridge_show_response, which
// transfers ownership of handle back to Go. It is called on the UI thread.
//
//export bridgeTreeRelease
func bridgeTreeRelease(handle C.uintptr_t) {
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
	C.bridge_quit(C.int(exitCode))
}

func onUIThread() bool {
	return C.bridge_on_ui_thread() != 0
}

// measureMainWindow returns the column widths of a main window of the given
// size right after it has been shown. It must be called on the UI thread.
func measureMainWindow(width, height int) [3]int {
	var sizes [3]C.int
	C.bridge_measure_main_window(C.int(width), C.int(height), &sizes[0], C.int(len(sizes)))
	return [3]int{int(sizes[0]), int(sizes[1]), int(sizes[2])}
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

func treeSource(handle C.uintptr_t) TreeSource {
	return cgo.Handle(handle).Value().(TreeSource)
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
