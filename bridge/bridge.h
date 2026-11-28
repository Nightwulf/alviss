#ifndef ALVISS_BRIDGE_H
#define ALVISS_BRIDGE_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

// bridge_init creates the application. It must be called exactly once, on the
// main OS thread, before any other bridge function. No values cross the
// bridge.
void bridge_init(void);

// bridge_show_main_window creates and shows the main window. It must be called
// on the UI thread. No values cross the bridge.
void bridge_show_main_window(void);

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

#ifdef __cplusplus
}
#endif

#endif
