# Architecture

## 1. Overview

Alviss runs as a single process. A Go core contains all logic: data model, persistence, templates, chaining, HTTP and secrets. The user interface is built with Qt 6 Widgets and connected to the core through a thin C++ bridge compiled by cgo. The core is testable without a user interface.

## 2. Repository layout

`main.go` lives in the repository root. Every package is a directory in the repository root.

| Package | Responsibility |
|---|---|
| `model` | Elements, ULIDs, saved and working state, modification tracking |
| `store` | Loading and saving, deterministic serialization, atomic write, lock, detection of external changes, schema migration |
| `template` | Parser (SPECS Appendix B), syntax tree, evaluation, context-aware encoding |
| `jsonpath` | JSONPath profile (SPECS Appendix D), including the path display form |
| `resolve` | Reference resolution and request preparation (URL, headers, body, template evaluation); later also dependency graph, extraction cache, resolution contexts and send operations (chaining, see `TODO.md`). |
| `auth` | Authentication types, OAuth 2.0 Client Credentials, token cache |
| `transport` | `net/http` clients per API and environment, `httptrace` metrics, cookie jars, TLS, proxy |
| `secret` | Secret store interface and the backends Secret Service, Keychain and vault |
| `dbus` | Minimal D-Bus client covering only what the Secret Service backend needs |
| `importer` | Importers for Insomnia v4 JSON, Bruno OpenCollection YAML (single file and ZIP) and OpenAPI 3.0/3.1 |
| `state` | State file and retained responses |
| `i18n` | Translation function |
| `ui` | Go-side presenters that drive the views through the bridge |
| `bridge` | cgo package containing `bridge.h` and `bridge.cpp`: the flat C interface to Qt |

## 3. Bridge

- **View level, not widget level.** The bridge exposes functions such as "show response" or "set workspace tree snapshot". It does not mirror individual widgets.
- **Calls from C++ into Go** run through exported Go functions. Objects crossing the boundary are referenced by `cgo.Handle`, never by Go pointer.
- **Strings** are copied on both sides immediately (`QString::fromUtf8` in C++, `C.GoStringN` in Go). No side keeps a pointer beyond the call.
- **No moc.** The bridge defines no own signals or slots, and connections use lambdas.
- **Response text** stays in Go. Go pretty-prints JSON and XML bodies, showing `\u` escapes in JSON strings as the characters they encode where the text stays valid JSON with the same values (RSP-040), and computes the fold regions (first line, last line, fold level) in the goroutine that prepares the response. The response view receives the fold regions and fetches the text from Go in portions while loading, so the UI thread never copies a whole body at once. The bridge retains the finished documents of displayed responses, with their highlighting, fold regions and scroll position, up to the size of the preferences, and switches back to one of them without loading it again (RSP-035 to RSP-037). The JSONPath at the cursor (RSP-027) is also computed in Go on request. Folding is implemented with Qt only, by hiding and showing text blocks and drawing an own margin for line numbers and fold markers; no KDE Frameworks are used.

## 4. Concurrency

- Qt runs on the main OS thread. The main goroutine is locked to it with `runtime.LockOSThread` in an `init` function, then `main` starts the Qt event loop.
- Every send operation runs in its own goroutine and is cancelled through `context.Context`.

Rules for the UI thread:

1. Callbacks from the UI thread into Go return immediately.
2. Everything that can block (network, files, secret store, locks) is handed over to a goroutine.
3. Results reach the UI thread exclusively through queued invocation (`QMetaObject::invokeMethod` with `Qt::QueuedConnection`). No goroutine ever touches a widget.
4. The UI thread never waits for a lock that a goroutine can hold.

## 5. Send operation

1. The `ui` presenter passes the request identifier and the current working values to `resolve`.
2. `resolve` parses all templates of the request, determines the transitive dependencies and checks for cycles (EXT-012).
3. Dependencies without a valid cached value are executed in dependency order, each at most once (EXT-011). Requests that are not auto-executable require confirmation (EXT-014). Multiple JSONPath matches pause the operation for a selection (EXT-021).
4. Authentication is applied according to inheritance. OAuth 2.0 tokens come from the token cache in `auth`.
5. Templates are evaluated in a single pass with context-aware encoding (TPL-003 to TPL-007).
6. `transport` executes the request and records the metrics.
7. Extractions of the executed requests update the cache. The result goes back to the UI thread through queued invocation.

## 6. Files and directories

| Purpose | Linux | macOS |
|---|---|---|
| Configuration | `$XDG_CONFIG_HOME/alviss` | `~/Library/Application Support/Alviss` |
| State file and retained responses | `$XDG_STATE_HOME/alviss` | `~/Library/Application Support/Alviss` |

Next to the workspace file:

- `<workspace file>.vault` – the vault (SPECS Appendix C).
- `<workspace file>.lock` – the lock file (WS-013).

Retained responses live in `responses/<workspace ULID>/` of the state directory: `<request ULID>.json` describes the response with status, headers, metrics, masked effective request and the time it was received, `<request ULID>.body` holds the body as received after content decoding. Directories holding retained responses are created with mode `0700`, files with mode `0600` (MET-008).

## 7. Build

- Go 1.27 and Qt 6.
- A C++ compiler supporting C++17 and `pkg-config` are required. The `bridge` package locates Qt through `#cgo pkg-config: Qt6Widgets`.
- `go build` in the repository root builds the application. A `Makefile` exists only for packaging.
- The version is set with `-ldflags "-X main.version=$(git describe --tags)"` (PLAT-015). Builds without this flag report `dev`.
- Dependencies besides the Go standard library and `golang.org/x`: `go.yaml.in/yaml/v3` for the YAML-based import formats, approved by the maintainer.

## 8. Testing

- Core packages are covered by table-driven unit tests.
- Serialization is verified byte by byte against golden files (WS-003).
- HTTP execution, chaining and OAuth 2.0 are covered by integration tests against `httptest.Server`.
- The user interface has no automated tests in version 1.

## 9. Continuous integration

A Gitea Actions workflow under `.gitea/workflows/` runs on every push on the runner `archlinux-base`. It checks formatting with `gofmt`, then runs `go build ./...`, `go vet ./...` and `go test ./...`.

## 10. Packaging

- **Linux:** a PKGBUILD for Arch Linux and a `.deb` package, both with desktop file and icon. The PKGBUILD clones the repository and derives `pkgver` from `git describe --tags`. The `.deb` is built by a script run manually in an Ubuntu 26.04 system; automated builds may follow later.
- **macOS:** an application bundle with the bundle identifier `org.nightwulf.alviss`, distributed through a Homebrew formula that builds from source.

## 11. User interface layout

The main window follows the layout established by Insomnia and Bruno:

- **Column widths** change only through the splitters or the window size, never through the length of displayed content (PLAT-016).
- **Chains:** when a chain is selected, the middle column shows its requests in order as cards with the actions below them, and a button *Run chain*. The cards are shown only. A request is added to a chain by dragging it onto the chain in the workspace tree, where the requests of the chain are also reordered and removed. A request selected below a chain is shown read-only and can be sent on its own (CHN-015). During and after a run, the right column shows the list of the chain's requests with state, status and duration below the band and above the response tabs; they show the request selected in that list (CHN-009).
- **Bands:** below the menu bar, each column begins with a band of the same height, which holds the environment selector on the left, the title of the selected element in the middle and the summary of the response on the right; the contents of the columns begin below it at the same height (PLAT-020). Nothing else is placed in the band or between it and the contents.
- **Left column – workspace tree:** APIs with their requests and chains, below each chain the requests it refers to. In the band above the tree, the environment selector of the API owning the selected request (ENV-008).
- **Middle column – request:** method, the URL the request is sent to, send and cancel in one row; the URL takes all remaining width. The URL is shown read-only, composed from the base URL of the active environment and the request path with variables resolved and secrets masked (HTTP-002). Below it, the editable request path, then tabs for query, headers, body and authentication.
- **Right column – response:** status, the date and time the response was received, duration and size in the band; an error message of a failed send operation takes at most two lines there and opens the complete message in a popup on click (RSP-029, RSP-030); below it tabs for body, headers, metrics and effective request. The body tab holds at its top a notice where the body could not be decoded as declared, and the response view with line numbers and fold markers in its margin, the *view all* checkbox above it, shown only when the body exceeds the configured size, next to the *save body* button, between them and the response view the search bar with search mode, search field, *match case*, the number of matches and buttons for the previous and next match, and below the response view a status line with the JSONPath at the cursor. A body that is not text is described by its media type and size instead of the response view.
- **Status bar:** along the whole width below the three columns, like in IntelliJ; it shows the number of retained response views and the size of their displayed text against the configured size, and the resident memory of the process where the platform reports it (PLAT-017 to PLAT-019), and in red that TLS verification is disabled in the active environment, while it is (HTTP-013). Further indicators may be added later.

The three columns are separated by splitters with an initial ratio of 2:3:3 (25 % / 37.5 % / 37.5 %), implemented through stretch factors. Splitter positions are persisted in the state file.

The application uses the configured widget style and never forces a specific Qt style. Its colors follow the appearance setting, dark by default (PLAT-008 to PLAT-010).

### 11.1 Menus

| Menu | Entries |
|---|---|
| File | New workspace, Open workspace, Save, Close workspace, Import (Insomnia…, Bruno…, OpenAPI…; from M9 also Alviss…; Insomnia… and OpenAPI… also without an open workspace, XCH-026), Quit |
| Edit | Undo, Redo, Cut, Copy, Paste, Find, Find next, Find previous, Preferences |
| Workspace | New API, New chain, New request, Rename, Duplicate, Delete |
| Request | Send, Cancel, Save response body |
| Help | About Alviss, About Qt |

The context menu of the workspace tree offers New API, New chain, New request, Run chain, Rename, Duplicate and Delete, depending on the selected element. The context menu of the response view offers Copy and Select all, and with M8 Create extraction and Use as action source; the context menu of a JSON request body offers Use as action target. Run chain is also in the Request menu and in the chain view. All commands have platform-conventional keyboard shortcuts (PLAT-007). On macOS, About Alviss and Preferences appear in the application menu. Menu entries for environments, secrets and export are added in the milestones that introduce these functions. Folding is operated with the mouse on the fold markers: left click toggles one fold region, right click collapses or expands all fold regions of the same fold level (RSP-019 to RSP-021).

### 11.2 Manual verification

Every behavior the maintainer is asked to verify manually must be verifiable with the current state of the application, through its user interface and against real APIs created in Alviss. Every manual check names the action in Alviss and the expected result.
