#ifndef ALVISS_BRIDGE_H
#define ALVISS_BRIDGE_H

#ifdef __cplusplus
extern "C" {
#endif

// bridge_run creates the application, shows the main window and runs the
// event loop until the last window is closed. It returns the exit code of
// the event loop. It must be called on the main OS thread. No values cross
// the bridge.
int bridge_run(void);

#ifdef __cplusplus
}
#endif

#endif
