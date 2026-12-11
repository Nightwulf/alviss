#ifndef ALVISS_BRIDGE_H
#define ALVISS_BRIDGE_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

// bridge_init creates the application. It must be called exactly once, on the
// main OS thread, before any other bridge function. No values cross the
// bridge.
void bridge_init(void);

// bridge_set_window_icon sets the icon of all windows of the application.
// data holds length bytes of an image in a format Qt reads, such as PNG; it
// belongs to the caller and is copied. It must be called on the UI thread
// after bridge_init.
void bridge_set_window_icon(const char *data, size_t length);

// bridge_show_main_window creates and shows the main window with the menu bar
// and three columns separated by splitters: the workspace tree, the request
// editor and the response view. geometry and splitter_state hold the window
// geometry and the splitter state as last reported by bridgeWindowClosing, or
// are empty for the defaults; they belong to the caller and are copied. It
// must be called on the UI thread.
//
// When the user sends the request, the bridge calls bridgeSendRequested, and
// whenever the user changes the request editor, bridgeEditorChanged, both
// with the editor state as UTF-8 encoded JSON, templates in display form:
//   {"method": string, "url": string, "query": [row], "headers": [row],
//    "suppress_headers": [string],
//    "body": {"type": "none" | "json" | "xml" | "text" | "form_urlencoded" |
//                     "multipart" | "binary",
//             "text": string, "fields": [row], "parts": [part],
//             "path": string},
//    "auth": auth, "warn_before_execute": bool}
//   row:  {"name": string, "value": string, "enabled": bool}
//   auth: {"type": "inherit" | "none" | "basic" | "bearer" | "api_key" |
//                  "oauth2_client_credentials" | "chain",
//          "username", "password", "token", "name", "value",
//          "token_url", "client_id", "client_secret", "scope": string,
//          "in": "header" | "query", "client_auth": "basic" | "post",
//          "extra_params": [row], "expiry_margin_s": int,
//          "retry_on_401": bool, "chain": string, "source": string,
//          "apply": "bearer" | "header" | "query",
//          "chains": [{"id": string, "name": string}], "applied": string}
//     where "applied" describes the configuration that applies and
//     "chains" lists the chains of the API to choose from (AUTH-015); both
//     are only shown
//   part: {"name": string, "kind": "text" | "file", "value": string,
//          "content_type": string, "enabled": bool}
// where the value of a file part is its path. When the user cancels, the
// bridge calls bridgeCancelRequested. For every other command it calls
// bridgeCommand with UTF-8 encoded JSON:
//   {"command": "new_workspace" | "open_workspace", "path": string}
//   {"command": "save" | "close_workspace"}
//   {"command": "new_api" | "new_chain" | "new_request", "name": string,
//    "id": selected element or ""}
//   {"command": "rename", "id": string, "name": string}
//   {"command": "duplicate" | "delete" | "select", "id": string}
//   {"command": "move", "id": string, "parent": string, "position": int}
//     where parent "" denotes the workspace
//   {"command": "expansion", "ids": [string]}
//   {"command": "new_variable" | "new_environment", "id": API, "name": string}
//   {"command": "rename_variable" | "rename_environment", "id": string,
//    "name": string}
//   {"command": "delete_variable" | "delete_environment", "id": string}
//   {"command": "activate_environment", "id": API, "environment": string}
//   {"command": "edit_environment", "id": string,
//    "state": {"protected": bool, "base_url": string,
//              "values": [{"variable": string, "set": bool, "value": string}],
//              "headers": [row], "tls": tls}}
//     where tls is {"verify": bool, "ca_files": [string], "cert_file": string,
//     "key_file": string, "key_password_secret": string} (HTTP-012 to HTTP-014)
//   {"command": "leave_base_url", "id": environment}
//     when the user leaves the base URL field of the environment (ENV-015)
//   {"command": "edit_api", "id": string,
//    "state": {"headers": [row], "auth": auth, "settings": settings}}
//     where settings is {"timeout_ms": int, "follow_redirects": bool,
//     "max_redirects": int, "cookies": bool, "proxy": string}
//   {"command": "clear_cookies", "id": API}
//     discards the cookies of the API in its active environment (HTTP-018)
//   {"command": "set_action", "id": chain, "action": string, "state": action}
//     where action is empty for a new action, see bridge_show_chain
//   {"command": "delete_action", "id": chain, "action": string}
//   {"command": "run_chain", "id": chain}
//   {"command": "restart_chain", "id": chain}
//   {"command": "select_run_entry", "position": int}
//   {"command": "action_source", "line": int, "column": int}
//     from the context menu of the response view, with the position of the
//     click (CHN-012)
//   {"command": "action_target", "value": body text, "position": int}
//     from the context menu of a JSON request body, with the position of the
//     click in UTF-16 code units (CHN-012)
//   {"command": "discard_token", "id": selected element}
//   {"command": "choose_file", "target": "binary" | "part", "position": int,
//    "path": string}
//     where position is the index of the part
// Template editors ask Go synchronously for their highlighting, value
// previews and completions through bridgeTemplateSpans, bridgeTemplateHover
// and bridgeTemplateCompletions.
// The data passed to these functions belongs to the bridge and is valid only
// during the call. When the main window closes, the bridge calls
// bridgeWindowClosing with the window geometry and the splitter state, which
// belong to the bridge and are valid only during the call.
void bridge_show_main_window(const char *geometry, size_t geometry_length,
                             const char *splitter_state, size_t splitter_state_length);

// bridge_set_workspace shows a workspace in the workspace tree. data holds
// length bytes of UTF-8 encoded JSON:
//   {"open": bool, "title": string, "read_only": bool, "modified": bool,
//    "nodes": [{"id": string, "kind": "api" | "chain" | "request" | "reference",
//               "name": string, "modified": bool, "children": [node]}],
//    "expanded": [string], "reset_expansion": bool, "selected": string}
// A node of the kind "reference" is a request below a chain; its id is
// "<chain>/<request>" (CHN-014). Absent keys hold their zero value. With
// reset_expansion, exactly the nodes
// in expanded are expanded; otherwise the current expansion is kept. data
// belongs to the caller and is copied before the function returns. It must
// be called on the UI thread.
void bridge_set_workspace(const char *data, size_t length);

// bridge_show_request loads a request into the request editor and shows it in
// the middle column. data holds length bytes of UTF-8 encoded JSON:
//   {"id": string, "name": string, "modified": bool, "method": string,
//    "url": string, "composed_url": string, "composed_incomplete": bool,
//    "query": [row], "headers": [row],
//    "inherited": [{"name": string, "value": string, "from": string,
//                   "sent": bool}],
//    "body": body, "auth": auth, "warn_before_execute": bool, "chain": string}
// with rows and body as in the editor state. A request with chain is shown
// read-only below that chain and can only be sent (CHN-015). An empty id clears and disables
// the editor. data belongs to the caller and is copied before the function
// returns. It must be called on the UI thread.
void bridge_show_request(const char *data, size_t length);

// bridge_set_composed_url shows the URL the edited request is sent to: the
// base URL of the active environment joined with the request path, as
// composed by Go. The field is read-only; the path is edited separately.
// Unless complete, the URL is no absolute http or https URL and the field is
// marked (HTTP-025); composed_incomplete of bridge_show_request does the
// same. address holds length bytes of UTF-8, belongs to the caller and is
// copied. It must be called on the UI thread.
void bridge_set_composed_url(const char *address, size_t length, int complete);

// bridge_show_api loads an API into the API editor and shows it in the middle
// column. data holds length bytes of UTF-8 encoded JSON:
//   {"id": string, "name": string, "modified": bool,
//    "variables": [{"id": string, "name": string}],
//    "environments": [{"id": string, "name": string, "label": string,
//                      "base": bool,
//                      "modified": bool, "protected": bool,
//                      "base_url": string, "base_url_problem": string,
//                      "values": [{"variable": string, "name": string,
//                                  "set": bool, "value": string}],
//                      "headers": [row], "tls": tls}],
//    "secrets": [{"id": string, "name": string}],
//    "secrets_available": bool,
//    "headers": [row], "auth": auth, "settings": settings}
// with tls and settings as in the commands edit_environment and edit_api;
// tls additionally holds "own", false while the TLS settings of the base
// environment apply.
// data belongs to the caller and is copied before the function returns. It
// must be called on the UI thread. When the user enters, reveals or clears a
// secret value, the bridge calls bridgeCommand with
//   {"command": "set_secret", "id": secret, "environment": string,
//    "value": string}
//   {"command": "reveal_secret" | "clear_secret", "id": secret,
//    "environment": string}
// and for the secret declarations
//   {"command": "new_secret", "id": API, "name": string}
//   {"command": "rename_secret", "id": string, "name": string}
//   {"command": "delete_secret", "id": string}
void bridge_show_api(const char *data, size_t length);

// bridge_show_chain loads a chain into the chain editor and shows it in the
// middle column: the requests it refers to as cards with the actions from
// each into later requests below them. data holds length bytes of UTF-8 encoded
// JSON:
//   {"id": string, "name": string, "modified": bool,
//    "requests": [{"id": string, "name": string, "method": string,
//                  "warn": bool}],
//    "actions": [{"id": string, "label": string, "invalid": bool} + action]}
// where action is {"from": string, "to": string, "source": "body" |
// "header" | "status", "source_expression": string, "target": "body" |
// "query" | "header", "target_expression": string, "template": string}.
// data belongs to the caller and is copied before the function returns. It
// must be called on the UI thread.
void bridge_show_chain(const char *data, size_t length);

// bridge_set_action_problem closes the action dialog if problem is empty,
// and otherwise keeps it open and states problem (CHN-004). problem holds
// length bytes of UTF-8, belongs to the caller and is copied. It must be
// called on the UI thread.
void bridge_set_action_problem(const char *problem, size_t length);

// bridge_set_chain_run shows the last run of the selected chain above the
// response view (CHN-009), or hides it if there are no entries. data holds
// length bytes of UTF-8 encoded JSON:
//   {"chain": string,
//    "entries": [{"request": string, "name": string,
//                 "state": "pending" | "running" | "done" | "failed",
//                 "status": int, "duration_us": int, "reason": string}],
//    "selected": int, "running": bool, "restart": string}
// where restart names the request the run can be restarted from (CHN-007).
// Selecting an entry sends {"command": "select_run_entry", "position": int},
// the restart button {"command": "restart_chain", "id": chain}. data belongs
// to the caller and is copied. It must be called on the UI thread.
void bridge_set_chain_run(const char *data, size_t length);

// bridge_set_action_pending shows text about the action being created with
// the context menus in the status bar, or clears it if text is empty
// (CHN-012). text holds length bytes of UTF-8, belongs to the caller and is
// copied. It must be called on the UI thread.
void bridge_set_action_pending(const char *text, size_t length);

// bridge_set_environments shows the environments of the API owning the
// selected element in the environment selector above the workspace tree.
// data holds length bytes of UTF-8 encoded JSON:
//   {"api": string, "environments": [{"id": string, "label": string}],
//    "active": string, "insecure": bool}
// An empty api disables the selector. insecure shows that TLS verification
// is disabled in the active environment (HTTP-013). data belongs to the caller and is
// copied before the function returns. It must be called on the UI thread.
void bridge_set_environments(const char *data, size_t length);

// bridge_set_secret_states shows in the API editor which secrets have values.
// data holds length bytes of UTF-8 encoded JSON:
//   {"api": string, "states": {environment: {secret: bool}}, "error": string}
// States of another API than the one shown are ignored. data belongs to the
// caller and is copied before the function returns. It must be called on the
// UI thread.
void bridge_set_secret_states(const char *data, size_t length);

// bridge_show_secret_value shows the value of the secret in the environment,
// both given by their identifiers, unmasked in the API editor until the user
// hides it or leaves it. All three arguments hold the given number of bytes
// of UTF-8, belong to the caller and are copied; the value is not kept after
// it is hidden. It must be called on the UI thread.
void bridge_show_secret_value(const char *environment, size_t environment_length, const char *secret, size_t secret_length,
                              const char *value, size_t value_length);

// bridge_set_editor_title shows the name of the edited element and whether
// it is modified. name holds length bytes of UTF-8 and belongs to the caller,
// which keeps it; it is copied. It must be called on the UI thread.
void bridge_set_editor_title(const char *name, size_t length, int modified);

// bridge_set_environment_modified marks the environment whose identifier id
// holds length bytes of UTF-8 as modified or not in the API editor. id
// belongs to the caller and is copied. It must be called on the UI thread.
void bridge_set_environment_modified(const char *id, size_t length, int modified);

// bridge_set_environment_base_url shows base_url as base URL of the
// environment id in the API editor, as completed by Go when the user left the
// field (ENV-015), and marks the field with problem unless it is empty
// (ENV-016). All strings hold the given number of bytes of UTF-8, belong to
// the caller and are copied. It must be called on the UI thread.
void bridge_set_environment_base_url(const char *id, size_t id_length, const char *base_url, size_t base_url_length,
                                     const char *problem, size_t problem_length);

// bridge_show_message informs the user with text and returns immediately.
// text holds length bytes of UTF-8 and belongs to the caller; it is copied.
// It must be called on the UI thread.
void bridge_show_message(const char *text, size_t length);

// bridge_confirm asks the user the question in text and returns immediately.
// text holds length bytes of UTF-8 and belongs to the caller; it is copied.
// Ownership of handle passes to the bridge, which hands it back exactly once
// through bridgeConfirmed with the answer on the UI thread. It must be called
// on the UI thread.
void bridge_confirm(const char *text, size_t length, uintptr_t handle);

// bridge_measure_main_window creates a main window of width by height pixels,
// shows it, stores the widths of its first count columns in sizes and their
// minimum widths in minimums and destroys it again. It exists for tests only
// and replaces the state of the main window's views, so it must not be used
// while the main window is shown. It must be called on the UI thread. width,
// height and count are copied; sizes and minimums belong to the caller and
// must hold count values each.
void bridge_measure_main_window(int width, int height, int *sizes, int *minimums, int count);

// bridge_exec runs the event loop until it is quit or the last window is
// closed, and returns the exit code of the event loop. It must be called on
// the UI thread. The returned value is copied.
int bridge_exec(void);

// bridge_quit ends the event loop with exit_code. It must be called on the UI
// thread. exit_code is copied.
void bridge_quit(int exit_code);

// bridge_on_ui_thread reports whether the calling thread is the UI thread. It
// may be called from any thread after bridge_init. The returned value is
// copied.
int bridge_on_ui_thread(void);

// bridge_dispatch schedules the Go task referenced by handle to run on the UI
// thread through queued invocation and returns immediately. It may be called
// from any thread after bridge_init. Ownership of handle passes to the bridge,
// which hands it back to Go exactly once through bridgeRunTask on the UI
// thread. The caller must not use handle afterwards.
void bridge_dispatch(uintptr_t handle);

// bridge_set_sending switches the request editor between the idle and the
// sending state. While sending lasts longer than two seconds, an overlay
// over the response column counts the elapsed seconds and offers Cancel
// (MET-013, MET-014). It must be called on the UI thread. sending is copied.
void bridge_set_sending(int sending);

// bridge_show_response shows a response in the response view. view holds
// view_length bytes of UTF-8 encoded JSON:
//   {"state": "ok" | "error" | "cancelled" | "none", "error": string,
//    "status": int, "reason": string,
//    "headers": [{"name": string, "value": string}],
//    "metrics": {"total_us", "dns_us", "connect_us", "tls_us", "ttfb_us",
//                "download_us": int, "reused": bool,
//                "request_header_bytes", "request_body_bytes",
//                "response_header_bytes", "response_body_transferred_bytes",
//                "response_body_decoded_bytes": int,
//                "hops": [{"url": string, "status": int, "reason": string,
//                          "metrics": metrics}]},
//      where hops are the redirects followed before the response (MET-006)
//    "effective_request": string, "language": "json" | "xml" | "text",
//    "notice": string, "truncated": bool, "paths": bool, "has_body": bool,
//    "received_at": string,
//    "binary": bool, "media_type": string, "body_size": int}
// Absent keys hold their zero value. truncated tells whether the body is
// longer than its displayed beginning, so that view all is offered; paths
// tells whether the JSONPath at the cursor is available. has_body enables
// saving the body, which the bridge requests with
//   {"command": "save_body", "path": string}
// binary marks a body that is not text; it is described by media_type and
// body_size instead of being shown. received_at, in RFC 3339 format, is the
// time the response was received (MET-012); "none" shows no response. view
// belongs to the caller and is copied before the function returns.
//
// source references the Go response source with the displayed text and its
// fold regions, or is 0 if the response has no body. The text stays in Go:
// the response view asks for its size and number of lines through
// bridgeResponseSize and bridgeResponseLineCount, loads it in
// portions through the event loop with bridgeResponseRead and asks for fold
// regions through bridgeResponseFoldAt and bridgeResponseFoldsOfLevel.
// Ownership of source passes to the bridge, which hands it back exactly once
// through bridgeResponseRelease when the response is replaced. While paths is
// set, the bridge reports the cursor position with
//   {"command": "response_path", "line": int, "column": int}
// where column counts UTF-16 code units.
//
// restore holds restore_length bytes of JSON as returned by
// bridge_response_state, or is empty. Empty shows the response from its
// beginning with all fold regions expanded and view all disabled (RSP-031,
// RSP-025). Otherwise the bridge enables view all as restored where the body
// is truncated, and collapses the fold regions and scrolls to the top line
// once the text is loaded; a search does not expand these fold regions until
// the user changes it (RSP-032). restore belongs to the caller and is
// copied.
//
// key identifies the response, or is 0 for a view without identity. The
// bridge keeps the finished documents of responses shown before, up to the
// size set with bridge_set_response_cache_limit (RSP-035, RSP-036). If it
// still holds the document of key, it shows that document as the user left
// it, ignores restore and releases source at once. Whenever the bridge
// discards the document of a response, it reports
//   {"command": "response_discarded", "key": int}
// through the event loop. It must be called on the UI thread.
void bridge_show_response(const char *view, size_t view_length, uintptr_t source, const char *restore, size_t restore_length, int64_t key);

// bridge_set_response_cache_limit sets the total length in bytes of the
// displayed text of the responses whose documents the bridge keeps, not
// counting the response shown, and discards the least recently shown
// documents at once if they exceed it (RSP-036). It must be called on the
// UI thread.
void bridge_set_response_cache_limit(int64_t limit);

// bridge_forget_responses discards the kept documents of the count
// responses keys, or of all responses if all is not 0 (RSP-037). The
// document of a response shown is discarded once another one is shown.
// keys belongs to the caller. It must be called on the UI thread.
void bridge_forget_responses(const int64_t *keys, size_t count, int all);

// bridge_response_state returns how the user left the response shown, as
// JSON {"all": bool, "collapsed": [int], "top": int}: view all, the first
// lines of the collapsed fold regions and the line at the top of the view,
// counted from 0. While loading, it returns the state still to be restored.
// It is empty while no text is shown. The length is stored in length; the
// result, allocated with malloc, belongs to the caller, who must release it
// with free. It must be called on the UI thread.
char *bridge_response_state(size_t *length);

// bridge_set_response_path shows the JSONPath at the cursor of the response
// view below it (RSP-027). path holds length bytes of UTF-8, belongs to the
// caller and is copied. It must be called on the UI thread.
void bridge_set_response_path(const char *path, size_t length);

// bridge_show_import_preview shows the elements an import adds to the
// workspace and the elements it could not convert (XCH-003, XCH-008). preview
// holds length bytes of JSON
//   {"apis": [{"name": string, "conflict": bool, "items": [item],
//              "environments": [string], "variables": [string]}],
//    "problems": [{"element": string, "reason": string}]}
// where item is {"kind": "chain" | "request", "name": string,
// "method": string, "items": [item]}. conflict marks an API name that is
// empty or already in use; the user renames it in the preview (XCH-005). The
// bridge answers with
//   {"command": "import_accept", "state": {"names": [string],
//    "secrets": [{"api": int, "name": string}]}}
// holding the names of the APIs in their order and the variables the user
// marked as secrets (XCH-009), by position of their API, or
//   {"command": "import_cancel"}
// preview belongs to the caller and is copied. It must be called on the UI
// thread.
void bridge_show_import_preview(const char *preview, size_t length);

// bridge_ask_new_workspace asks for the file of a new workspace for an
// import while no workspace is open, proposing the file name name, length
// bytes of UTF-8 (XCH-026). The bridge answers with
//   {"command": "import_workspace", "path": string}
// or, if the user cancels,
//   {"command": "import_cancel"}
// name belongs to the caller and is copied. It must be called on the UI
// thread.
void bridge_ask_new_workspace(const char *name, size_t length);

// bridge_show_search shows the result of a search in the response view
// (SRCH-001 to SRCH-011). summary holds view_length bytes of JSON
//   {"serial": int, "count": int, "total": int, "error": string,
//    "error_offset": int, "folds": [int]}
// where serial is the one of the search command, count the number of
// matches in the displayed text, total the number of JSONPath results in the
// complete body if it differs, error_offset the position of an error in
// UTF-16 code units of the expression and folds the first lines of the fold
// regions to expand. The bridge requests searches with
//   {"command": "search", "state": {"mode": "text" | "regexp" | "jsonpath",
//    "expression": string, "case_sensitive": bool, "all": bool,
//    "serial": int}}
// and ignores results whose serial is not the one of its latest search.
// source, which may be 0, provides the matches through bridgeSearchSegments,
// bridgeSearchMatch and bridgeSearchFolds; its ownership passes to the
// bridge, which hands it back exactly once through bridgeSearchRelease. It
// must be called on the UI thread.
void bridge_show_search(const char *summary, size_t length, uintptr_t source);

// bridge_search sets the search bar as if the user typed expression in mode
// and searches. It exists for tests only. It must be called on the UI thread.
void bridge_search(const char *mode, const char *expression, int case_sensitive);

// bridge_search_count returns the number of matches shown, or -1 while a
// search is running. It exists for tests only. It must be called on the UI
// thread.
int bridge_search_count(void);

// bridge_sending_overlay copies the text of the overlay shown while sending
// into text, at most size bytes including the terminating NUL, size at least
// 1, stores in waiting whether the delay before it appears is running and in
// counting whether its counter is updated, and returns whether the overlay
// is shown and covers the response column. bridge_sending_overlay_expire
// lets the delay pass at once, bridge_sending_overlay_show_elapsed shows the
// label for milliseconds elapsed, and bridge_sending_overlay_cancel clicks
// its Cancel button. They exist for tests only, which so never depend on
// timing. They must be called on the UI thread.
int bridge_sending_overlay(char *text, size_t size, int *waiting, int *counting);

// bridge_leave_base_url lets the base URL field of the API editor gain the
// focus and lose it again, for reason 0 by Tab, 1 to a completion popup and
// 2 to another window. bridge_confirm_base_url presses Enter in the field.
// bridge_base_url_field copies the text of the field
// into text and the problem shown below it into problem, at most the given
// sizes including the terminating NUL, and returns whether the field is
// marked. bridge_composed_url_marked returns whether the composed URL is
// marked as incomplete. They exist for tests only and must be called on the
// UI thread.
void bridge_leave_base_url(int reason);
void bridge_confirm_base_url(void);
int bridge_base_url_field(char *text, size_t size, char *problem, size_t problem_size);
int bridge_composed_url_marked(void);

// bridge_environment_list_height returns the height of the environment list
// of the API editor after pending layout changes. It exists for tests only
// and must be called on the UI thread.
int bridge_environment_list_height(void);

// bridge_column_widths resizes the main window to width × height if needed,
// lets pending layout changes take effect and stores the widths of its
// columns in sizes, at most count of them. It exists for tests only and must
// be called on the UI thread.
void bridge_column_widths(int width, int height, int *sizes, int count);

// Test helpers of the chain editor. bridge_chain_steps copies the texts of
// the cards and actions, joined by LF, into text, at most size bytes
// including the terminating NUL, and returns their number.
// bridge_select_chain_step selects a row. bridge_click_chain_button clicks
// Add action (0), Edit action (1) or Delete action (2) and returns whether
// it was enabled. bridge_fill_action_dialog sets the fields of the action
// dialog from length bytes of JSON {"from": index, "source": string, ...}.
// bridge_action_dialog clicks OK if accept is set, copies the problem shown
// into problem and returns whether the dialog is open.
// bridge_close_action_dialog cancels it. They exist for tests only and must
// be called on the UI thread.
int bridge_chain_steps(char *text, size_t size);
void bridge_select_chain_step(int row);
int bridge_click_chain_button(int button);
void bridge_fill_action_dialog(const char *data, size_t length);
int bridge_action_dialog(char *problem, size_t size, int accept);
void bridge_close_action_dialog(void);

// bridge_click_warn_before_execute clicks the checkbox Warn before execute of
// the request editor. It exists for tests only and must be called on the UI
// thread.
void bridge_click_warn_before_execute(void);

// bridge_request_editable copies the editor title into title, at most size
// bytes including the terminating NUL, and returns which parts of the
// request editor accept input: 1 method, 2 path, 4 body, 8 query, 16 send.
// bridge_workspace_actions returns which entries of the workspace menu are
// enabled: 1 rename, 2 duplicate, 4 delete. They exist for tests only and
// must be called on the UI thread.
int bridge_request_editable(char *title, size_t size);
int bridge_workspace_actions(void);

// bridge_emit_editor_states sends the state of the API editor and of its
// environment as when the user changes them. bridge_click_clear_cookies
// clicks Clear cookies. bridge_insecure_shown returns whether the indicator
// of disabled TLS verification is shown. They exist for tests only and must
// be called on the UI thread.
void bridge_emit_editor_states(void);
void bridge_click_clear_cookies(void);
int bridge_insecure_shown(void);

// bridge_preferences_log_level selects the log level index of the open
// preferences dialog unless index is negative, copies the description shown
// into description, at most size bytes including the terminating NUL, clicks
// OK if accept is set and returns the index selected before, or -1 without
// open dialog. It exists for tests only and must be called on the UI thread.
int bridge_preferences_log_level(int index, char *description, size_t size, int accept);

// bridge_enter_highlight_limit enters length bytes of text as size limit of
// highlighting in the open preferences dialog and returns whether OK is
// enabled. bridge_response_highlighted returns whether the response view
// highlights its text. They exist for tests only and must be called on the
// UI thread.
int bridge_enter_highlight_limit(const char *text, size_t length);
int bridge_response_highlighted(void);

// bridge_request_body_color stores the color of the character at position of
// the request body in color and returns 1, or returns 0 if the character has
// no color of its own. bridge_select_body_type selects the body type type,
// length bytes of UTF-8. They exist for tests only and must be called on the
// UI thread.
int bridge_request_body_color(int position, unsigned int *color);
void bridge_select_body_type(const char *type, size_t length);

// bridge_view_all_checked returns whether view all is enabled. It exists for
// tests only and must be called on the UI thread.
int bridge_view_all_checked(void);

// Test helpers of chain runs. bridge_chain_run_state copies the rows of the
// run list, their columns joined by " | " and the selected row marked with
// " *", followed by the lines "reason: …" and "restart: …", joined by LF,
// into text, at most size bytes including the terminating NUL, and returns
// whether the run list is shown. bridge_click_run clicks Run chain of the
// chain editor (0), the restart button (1) or triggers the menu entry Run
// chain (2). bridge_select_run_row selects a row of the run list.
// bridge_run_chain_enabled returns whether the menu entry Run chain is
// enabled. They exist for tests only and must be called on the UI thread.
int bridge_chain_run_state(char *text, size_t size);
void bridge_click_run(int target);
void bridge_select_run_row(int row);
int bridge_run_chain_enabled(void);

// Test helpers of the context menus that create actions (CHN-012).
// bridge_response_menu builds the context menu of the response view for a
// click at line and column, bridge_body_menu that of the request body for a
// click at position; both return whether Use as action source, respectively
// target, is enabled and trigger it if trigger is set. bridge_status_message
// copies the message of the status bar into text, at most size bytes
// including the terminating NUL. They exist for tests only and must be called
// on the UI thread.
int bridge_response_menu(int line, int column, int trigger);
int bridge_body_menu(int position, int trigger);
void bridge_status_message(char *text, size_t size);

// bridge_status_lines copies the lines shown in the status of the response,
// joined by LF, into text, at most size bytes including the terminating NUL,
// and returns their number. bridge_click_status clicks the status, copies the
// text of the popup that opens into text and closes it; it returns 0 if no
// popup opened, 1 if the popup text is read-only and selectable and 2
// otherwise. They exist for tests only and must be called on the UI thread.
int bridge_status_lines(char *text, size_t size);
int bridge_click_status(char *text, size_t size);
void bridge_sending_overlay_expire(void);
void bridge_sending_overlay_show_elapsed(int64_t milliseconds);
void bridge_sending_overlay_cancel(void);

// bridge_search_status copies the text of the search status into status, at
// most size bytes including the terminating NUL. It exists for tests only.
// It must be called on the UI thread.
void bridge_search_status(char *status, size_t size);

// bridge_search_next moves to the next match, or the previous one if
// backwards is set, and returns the line of the match it moved to, or -1. It
// exists for tests only. It must be called on the UI thread.
int bridge_search_next(int backwards);

// bridge_set_about sets the version, version_length bytes of UTF-8, and the
// image, image_length bytes of an image such as PNG, shown in the About
// dialog (PLAT-014). The image is shown at 128 × 128 logical pixels whatever
// its size. Both belong to the caller and are copied. It must be called on
// the UI thread.
void bridge_set_about(const char *version, size_t version_length, const char *image, size_t image_length);

// bridge_show_splash shows the splash screen with the image, length bytes of
// an image such as PNG, centered over the main window at 512 × 512 logical
// pixels whatever its size, smaller if the main window is smaller. It stays
// until the main window is ready and at least 1.5 seconds have passed, or
// until the user clicks it (PLAT-011, PLAT-012). It is called after
// bridge_show_main_window. image belongs to the caller and is copied. It must
// be called on the UI thread.
void bridge_show_splash(const char *image, size_t length);

// bridge_splash_visible reports whether the splash screen is shown, and
// bridge_splash_click clicks it. bridge_splash_geometry resizes the main
// window to width × height, stores its actual width and height and the x, y,
// width and height of the splash screen in geometry, six ints, and restores
// the size of the main window. They exist for tests only. They must be called
// on the UI thread.
int bridge_splash_visible(void);
void bridge_splash_click(void);
void bridge_splash_geometry(int width, int height, int *geometry);

// bridge_response_render paints the response view into an image. It exists
// for tests only. It must be called on the UI thread.
void bridge_response_render(void);

// bridge_response_set_view_all enables or disables view all, as if the user
// toggled it. It exists for tests only. It must be called on the UI thread.
void bridge_response_set_view_all(int all);

// bridge_response_click_fold clicks the fold marker at line with the left or,
// if right is not 0, the right mouse button. It reports whether a fold region
// starts at line. It exists for tests only. It must be called on the UI
// thread.
int bridge_response_click_fold(int line, int right);

// bridge_response_line_visible reports whether line of the response view is
// shown. It exists for tests only. It must be called on the UI thread.
int bridge_response_line_visible(int line);

// bridge_set_appearance applies the appearance mode, which holds length
// bytes of UTF-8: "dark", "light" or "system". With "system", the client
// follows the color scheme of the system, also when it changes. The widget
// style is kept. mode belongs to the caller and is copied. It must be called
// on the UI thread after bridge_init.
void bridge_set_appearance(const char *mode, size_t length);

// bridge_set_highlight_limit sets the size in bytes of the displayed text up
// to which the response view highlights its syntax; larger texts are shown
// without highlighting (RSP-003). It applies to the next response shown; a
// changed size discards the kept documents of responses (RSP-036). It must
// be called on the UI thread.
void bridge_set_highlight_limit(int64_t limit);

// bridge_show_preferences shows the preferences dialog and returns
// immediately. data holds length bytes of UTF-8 encoded JSON:
//   {"appearance": "dark" | "light" | "system", "secret_store": "system" |
//    "vault", "vault_lock_minutes": int, "display_limit_mib": int,
//    "show_splash": bool, "log_level": "info" | "debug",
//    "highlight_limit_mib": int, "response_cache_mib": int}
// When the user accepts, the bridge calls bridgeCommand with
//   {"command": "preferences", "state": settings as above}
// The menu entry calls bridgeCommand with {"command": "show_preferences"}.
// data belongs to the caller and is copied. It must be called on the UI
// thread.
void bridge_show_preferences(const char *data, size_t length);

// bridge_ask_password asks the user for the master password of the vault
// and returns immediately. text holds length bytes of UTF-8 explaining the
// request; it belongs to the caller and is copied. If create is not 0, the
// user enters a new password twice. Ownership of handle passes to the
// bridge, which hands it back exactly once through bridgePasswordEntered on
// the UI thread. It must be called on the UI thread.
void bridge_ask_password(const char *text, size_t length, int create, uintptr_t handle);

// bridge_appearance reports the colors of the user interface for tests:
// window, window text, base, text, button, button text, highlight,
// highlighted text, tool tip base, tool tip text, disabled text, placeholder
// text, followed by the syntax highlighting colors key, string, number,
// literal and comment, each as 0xRRGGBB. It stores up to count colors in
// colors and the name of the widget style, truncated to style_name_size bytes
// including the terminating zero, in style_name. Both buffers belong to the
// caller. It must be called on the UI thread.
void bridge_appearance(unsigned int *colors, int count, char *style_name, size_t style_name_size);

// bridge_response_loading reports whether the response view is still loading a
// body. It must be called on the UI thread. The returned value is copied.
int bridge_response_loading(void);

// bridge_decode_text converts length bytes of data from the character set
// named by charset to UTF-8. It may be called from any thread. charset and
// data belong to the caller and are only read during the call. On success it
// returns a buffer allocated with malloc and stores its length in
// result_length. Ownership of the buffer passes to the caller, which must
// release it with free. If the character set is unknown, it returns NULL.
char *bridge_decode_text(const char *charset, const char *data, size_t length, size_t *result_length);

#ifdef __cplusplus
}
#endif

#endif
