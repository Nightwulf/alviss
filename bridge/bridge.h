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

// bridge_show_main_window creates and shows the main window with three
// columns separated by splitters: the workspace tree, the request editor and
// the response view. It must be called on the UI thread. No values cross the
// bridge.
//
// When the user sends the request, the bridge calls bridgeSendRequested with
// the editor state as UTF-8 encoded JSON:
//   {"method": string, "url": string,
//    "query": [{"name": string, "value": string, "enabled": bool}],
//    "headers": [{"name": string, "value": string, "enabled": bool}],
//    "body": string}
// The data belongs to the bridge and is valid only during the call. When the
// user cancels, the bridge calls bridgeCancelRequested.
void bridge_show_main_window(void);

// bridge_measure_main_window creates a main window of width by height pixels,
// shows it, stores the widths of its first count columns in sizes and
// destroys it again. It exists for tests only and replaces the state of the
// main window's views, so it must not be used while the main window is
// shown. It must be called on the UI thread. width, height and count are
// copied; sizes belongs to the caller and must hold count values.
void bridge_measure_main_window(int width, int height, int *sizes, int count);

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
// sending state. It must be called on the UI thread. sending is copied.
void bridge_set_sending(int sending);

// bridge_show_response shows a response in the response view. data holds
// length bytes of UTF-8 encoded JSON:
//   {"state": "ok" | "error" | "cancelled", "error": string,
//    "status": int, "reason": string,
//    "headers": [{"name": string, "value": string}],
//    "metrics": {"total_us", "dns_us", "connect_us", "tls_us", "ttfb_us",
//                "download_us": int, "reused": bool,
//                "request_header_bytes", "request_body_bytes",
//                "response_header_bytes", "response_body_transferred_bytes",
//                "response_body_decoded_bytes": int},
//    "effective_request": string, "language": "json" | "xml" | "text",
//    "body": string, "pretty_body": string, "notice": string}
// Absent keys hold their zero value. It must be called on the UI thread. The
// data belongs to the caller and is copied before the function returns.
void bridge_show_response(const char *data, size_t length);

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
