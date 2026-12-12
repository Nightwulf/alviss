# Initial plan

This document is used once to create labels, milestones and issues in Gitea. After the import, Gitea is the source of truth for tickets and milestones, and this document is not maintained further.

## Import instructions

1. Create all labels listed under *Labels*.
2. Create all milestones listed under *Milestones*, with their descriptions.
3. Create one issue per ticket:
   - Title: the ticket title without the `T-nn` prefix.
   - Body: the first line reads `Plan ID: T-nn`, followed by *Description*, *Requirements* and *Acceptance criteria*.
   - Assign milestone and labels as listed.
4. After all issues exist, add the dependencies listed under *Depends on* as Gitea issue dependencies.
5. Change nothing else in the repository.

## Common acceptance criteria

These apply to every ticket in addition to its own criteria:

- Every listed requirement that can be tested automatically is covered by a test whose subtest name starts with the requirement ID.
- Requirements concerning only the user interface are verified manually by the maintainer.
- `gofmt` and `go vet` report nothing, and `go test ./...` passes.
- The rules in `docs/RULES.md` and the architecture in `docs/ARCHITECTURE.md` are followed.

## Labels

| Label | Meaning |
|---|---|
| `area/ws` | Workspace |
| `area/org` | Organization |
| `area/env` | Environments |
| `area/auth` | Authentication |
| `area/sec` | Secrets |
| `area/tpl` | Templates |
| `area/ext` | Extractions and chaining |
| `area/http` | Request execution |
| `area/met` | Metrics |
| `area/rsp` | Response view |
| `area/srch` | Search |
| `area/chn` | Chains |
| `area/xch` | Export and import |
| `area/priv` | Privacy |
| `area/plat` | Platforms |
| `area/bridge` | C++ bridge and threading |
| `area/build` | Build, CI and packaging |
| `type/feature` | Implements specified behavior |
| `type/infra` | Infrastructure without own requirements |
| `platform/macos` | Requires macOS for implementation and testing |

## Milestones

| Milestone | Description |
|---|---|
| M0 – Foundation | Repository, build of the Qt bridge, UI threading, CI. |
| M1 – First request | A single request can be edited, sent and its response inspected. |
| M2 – Response tree | JSON responses can be explored in a collapsible tree. Superseded by M5.5. |
| M2.5 – Usable baseline | After this milestone you can create a workspace, create APIs, groups and requests through menus and the context menu of the workspace tree, edit and send requests, inspect responses in the raw view and the response tree, save, close and reopen the workspace. From then on, every behavior can be verified against real APIs created in Alviss. |
| M2.6 – Dark appearance | After this milestone you can use Alviss entirely in a dark color scheme. |
| M3 – Schema migration | Workspace files of older schema versions are migrated. |
| M4 – Environments & templates | Environments, variables and templates work. |
| M5 – Secrets & authentication | Secrets are stored safely, all authentication types work. |
| M5.5 – Foldable response view | After this milestone you can read every JSON or XML response pretty-printed in a single response view and fold it: a left click on a fold marker collapses or expands one fold region, a right click collapses or expands all fold regions of the same level. Bodies above 10 MiB show their beginning, and *view all* shows them completely. The cursor position shows its JSONPath. |
| M6 – Extractions & chaining | Closed; chains moved to M8, extractions to M10. |
| M7 – Response view & search | Configurable size limit, binary bodies, JSONPath evaluator, search. |
| M7.5 – Ready for daily work | After this milestone you can install Alviss as a Debian or Arch package, see the last response of every request when you select it, also after a restart, import your collections from Insomnia, Bruno and OpenAPI, and see the splash screen and the About dialog. |
| M7.6 – Insomnia workspaces | After this milestone you can import a complete Insomnia workspace with its top-level folders as APIs, with base URLs separated from request paths, also when no workspace is open; OpenAPI documents can be imported without an open workspace as well. |
| M7.7 – Refinements from team testing | After this milestone imported Insomnia requests show their query parameters on the Query tab instead of in the path, and a running request shows a counter of the elapsed seconds over the response. |
| M7.8 – Refinements from daily work | After this milestone you can rename the base environment of every API; it stays the fallback and cannot be deleted. |
| M7.9 – Refinements from daily work | After this milestone a base URL entered without scheme is completed with `http://` or `https://` depending on the host, and requests without valid base URL are refused with a clear message instead of being sent to a bare path. |
| M8 – HTTP completeness & persistence | After this milestone you can build chains of requests in an API, in which values from a response fill later requests, run them as a whole, use a chain as authentication of other requests and mark requests as *warn before execute*; imports put all requests directly into their API, and existing groups are dissolved into their API. Chains refer to the requests of their API without containing them. Also TLS options, proxy, redirects, cookies, logging, and a stable layout on long error messages. |
| M9 – Export & platform integration | After this milestone you can export the whole workspace, an API, a chain or a request and import it again, and install Alviss on Linux on x86-64, arm64 and riscv64 and on macOS through Homebrew, with the native look and shortcuts of each platform and the Keychain on macOS. Also a clearer wording of chain authentication. |
| M10 – Extractions | After this milestone you can define named extractions per request from body, header and status, with sensitive marking and lifetime, and create one from the response view. |

---

## M0 – Foundation

### T-01 Repository skeleton

- **Milestone:** M0 – Foundation
- **Labels:** `area/build`, `type/infra`
- **Requirements:** –
- **Depends on:** –
- **Description:** Create the Go module (Go 1.27) with the module path provided by the maintainer, a minimal `main.go` in the repository root, `LICENSE` with the full text of the GPL-3.0, a `README.md` skeleton and a `.gitignore`.
- **Acceptance criteria:**
  - `go build` succeeds in the repository root.
  - `LICENSE` contains the unmodified GPL-3.0 text.

### T-02 Qt bridge build and main window

- **Milestone:** M0 – Foundation
- **Labels:** `area/bridge`, `area/build`, `type/infra`
- **Requirements:** –
- **Depends on:** T-01
- **Description:** Create package `bridge` with `bridge.h` and `bridge.cpp`, compiled by cgo with C++17 and Qt 6 located through `pkg-config: Qt6Widgets`. Lock the main goroutine to the main OS thread in `init`, create the `QApplication` and show an empty main window. No moc.
- **Acceptance criteria:**
  - `go build` succeeds on Arch Linux with `qt6-base` installed.
  - Starting the binary shows an empty main window. Closing it ends the process.
  - The bridge contains no `Q_OBJECT` class.

### T-03 UI thread dispatch

- **Milestone:** M0 – Foundation
- **Labels:** `area/bridge`, `type/infra`
- **Requirements:** –
- **Depends on:** T-02
- **Description:** Implement the mechanism that lets any goroutine schedule work on the UI thread through queued invocation, and the mechanism for C++ callbacks into Go through exported functions and `cgo.Handle`. Document the ownership of all values crossing the bridge.
- **Acceptance criteria:**
  - A goroutine can update a widget only through the dispatch mechanism.
  - A test triggers dispatches from many goroutines concurrently without data races (`go test -race`).
  - The concurrency rules of `docs/ARCHITECTURE.md` section 4 are followed.

### T-04 Translation function

- **Milestone:** M0 – Foundation
- **Labels:** `area/bridge`, `type/infra`
- **Requirements:** –
- **Depends on:** T-02
- **Description:** Create package `i18n` with the translation function that returns its input unchanged and supports placeholders. Establish the use of `QCoreApplication::translate` for strings in C++.
- **Acceptance criteria:**
  - Placeholders are substituted by position, so that word order can change.
  - The window title of the main window is produced through the translation mechanism.

### T-05 ULID generation

- **Milestone:** M0 – Foundation
- **Labels:** `area/org`, `type/infra`
- **Requirements:** –
- **Depends on:** T-01
- **Description:** Implement generation, parsing and validation of ULIDs (26 characters, Crockford Base32, upper case) without external dependencies.
- **Acceptance criteria:**
  - Generated ULIDs are valid according to the `ulid` rule in SPECS Appendix B.
  - ULIDs generated in sequence sort in generation order.
  - Invalid characters and lengths are rejected.

### T-06 CI workflow

- **Milestone:** M0 – Foundation
- **Labels:** `area/build`, `type/infra`
- **Requirements:** –
- **Depends on:** T-02
- **Description:** Create a Gitea Actions workflow under `.gitea/workflows/`, triggered on every push, running on `archlinux-base` with checkout through `builtin:checkout`. Steps: fail if `gofmt -l .` produces output, then `go build ./...`, `go vet ./...` and `go test ./...`.
- **Acceptance criteria:**
  - A push with unformatted code, a vet finding or a failing test makes the job fail.

---

## M1 – First request

### T-07 Request execution

- **Milestone:** M1 – First request
- **Labels:** `area/http`, `type/feature`
- **Requirements:** HTTP-001, HTTP-007, HTTP-008, HTTP-009, HTTP-010, HTTP-019, HTTP-020, HTTP-021
- **Depends on:** T-01
- **Description:** Create package `transport` that executes a request with `net/http` over HTTP/1.1 only, with timeout, cancellation through `context.Context`, the User-Agent `Alviss/<version>`, an Accept-Encoding header for gzip and deflate, and decompression of such responses.
- **Acceptance criteria:**
  - HTTP/2 is never negotiated.
  - A cancelled context aborts a running request.
  - Headers defined by the request override the default User-Agent and Accept-Encoding.

### T-08 Metrics

- **Milestone:** M1 – First request
- **Labels:** `area/met`, `type/feature`
- **Requirements:** MET-001, MET-002, MET-003, MET-004, MET-005
- **Depends on:** T-07
- **Description:** Record status, durations of all phases through `httptrace`, connection reuse, sizes and the effective request as actually written, including headers added by `net/http`.
- **Acceptance criteria:**
  - On a reused connection, connection phases are reported as reused, not as zero durations.
  - The effective request contains every header that was sent.

### T-09 Request editor

- **Milestone:** M1 – First request
- **Labels:** `area/http`, `type/feature`
- **Requirements:** HTTP-003
- **Depends on:** T-03, T-04, T-07
- **Description:** Build the request editor for a single, unsaved request: method (including custom methods), URL, ordered query parameter and header lists with enable switches, and a raw text body. Add send and cancel.
- **Acceptance criteria:**
  - The user interface stays responsive while a request runs.
  - Disabled query parameters and headers are not sent.

### T-10 Raw response view

- **Milestone:** M1 – First request
- **Labels:** `area/rsp`, `type/feature`
- **Requirements:** RSP-001 (raw view), RSP-002, RSP-003, RSP-007, RSP-008
- **Depends on:** T-08, T-09
- **Description:** Show the response body in a raw view with pretty-printing and syntax highlighting for JSON and XML, switchable to the original form. Show response headers and metrics.
- **Acceptance criteria:**
  - Pretty-printing never changes the content, only whitespace.
  - Bodies with a declared charset other than UTF-8 are decoded correctly.

---

## M2 – Response tree

Superseded by M5.5: the response tree is removed and replaced by the foldable response view (T-56).

### T-11 Response tree

- **Milestone:** M2 – Response tree
- **Labels:** `area/rsp`, `type/feature`
- **Requirements:** RSP-001 (response tree), RSP-004, RSP-005, RSP-006, RSP-011, RSP-012
- **Depends on:** T-10
- **Description:** Show JSON bodies additionally in a response tree implemented as `QAbstractItemModel` without moc. Nodes are created on demand from data held in Go. Provide collapse all, expand to level 1, expand to level 2 and expand all. Show the JSONPath of the selected node; implement the path display form of SPECS Appendix D.2 in package `jsonpath`.
- **Acceptance criteria:**
  - A response of 50 MiB opens without freezing the user interface.
  - Expand to level 2 expands exactly two levels and collapses everything deeper.
  - Displayed paths follow Appendix D.2.

---

## M2.5 – Usable baseline

Order of work: T-12, T-13, T-14, T-16, T-17, T-52, T-18.

### T-12 Element model

- **Milestone:** M2.5 – Usable baseline
- **Labels:** `area/org`, `type/feature`
- **Requirements:** ORG-001, ORG-002, ORG-003
- **Depends on:** T-05
- **Description:** Create package `model` with all element types of SPECS Appendix A, identifiers, a saved and a working state per element, and modification tracking.
- **Acceptance criteria:**
  - Every element type carries an identifier and a name.
  - An element is reported as modified exactly when working and saved state differ.

### T-13 Serialization and validation

- **Milestone:** M2.5 – Usable baseline
- **Labels:** `area/ws`, `type/feature`
- **Requirements:** WS-001, WS-002, WS-003, WS-018, WS-021, WS-022, WS-023 (WS-022 and WS-023 added during implementation)
- **Depends on:** T-12
- **Description:** Read and write the workspace file according to SPECS Appendix A, including the serialization rules of A.2. Report the location and cause of the first error for invalid files.
- **Acceptance criteria:**
  - Golden files verify byte-identical output.
  - Reading and writing the example of Appendix A.9 reproduces it byte for byte.

### T-14 Atomic save, lock and external changes

- **Milestone:** M2.5 – Usable baseline
- **Labels:** `area/ws`, `type/feature`
- **Requirements:** WS-011, WS-012, WS-013, WS-014, WS-015, WS-016, WS-017
- **Depends on:** T-13
- **Description:** Save atomically through a temporary file, flush and rename, preserving permissions. Lock the workspace through `<workspace file>.lock`. Detect external modifications and handle them as specified.
- **Acceptance criteria:**
  - An interrupted save never leaves a truncated workspace file.
  - A second instance opens the same workspace read-only.

### T-16 State file and platform directories

- **Milestone:** M2.5 – Usable baseline
- **Labels:** `area/plat`, `type/feature`
- **Requirements:** PLAT-006
- **Depends on:** T-01
- **Description:** Create package `state` with the per-user state file in the directories listed in `docs/ARCHITECTURE.md` section 6. Store window geometry and expanded nodes of the workspace tree.
- **Acceptance criteria:**
  - `XDG_CONFIG_HOME` and `XDG_STATE_HOME` are respected, with the standard fallbacks when unset.

### T-17 Workspace tree

- **Milestone:** M2.5 – Usable baseline
- **Labels:** `area/org`, `type/feature`
- **Requirements:** ORG-004, ORG-005, ORG-006, ORG-007, ORG-008, ORG-009, ORG-010, ORG-011
- **Depends on:** T-03, T-12
- **Description:** Show APIs, groups and requests in the workspace tree. Support creating, renaming, moving (including drag and drop), reordering, duplicating and deleting, with the checks and confirmations specified.
- **Acceptance criteria:**
  - Duplicates receive new identifiers for all descendants.
  - Deleting a referenced element lists all referencing elements before confirmation.

### T-18 Save semantics

- **Milestone:** M2.5 – Usable baseline
- **Labels:** `area/ws`, `type/feature`
- **Requirements:** WS-004, WS-005, WS-006, WS-007, WS-008, WS-009, WS-010
- **Depends on:** T-09, T-14, T-17
- **Description:** Connect the request editor to the requests of the workspace. Save automatically on structural changes, persisting only saved values of modified elements. Mark modified elements, provide the save command with the platform shortcut, and the prompt on closing.
- **Acceptance criteria:**
  - A structural change never writes unsaved values of another element to the file.
  - Sending a modified request uses its unsaved values.

### T-52 Menus and commands

- **Milestone:** M2.5 – Usable baseline
- **Labels:** `area/org`, `area/plat`, `type/feature`
- **Requirements:** PLAT-007
- **Depends on:** T-17
- **Description:** Implement the menu bar and the context menu of the workspace tree as defined in `docs/ARCHITECTURE.md` section 11.1, with platform-conventional keyboard shortcuts. Entries whose function does not exist yet are not shown.
- **Acceptance criteria:**
  - APIs, groups and requests can be created, renamed, duplicated and deleted both through the menu bar and through the context menu.
  - New workspace, Open workspace, Save, Close workspace and Quit work as specified in WS-004 to WS-010.
  - Every entry has a keyboard shortcut following the platform conventions.

---

## M2.6 – Dark appearance

### T-54 Dark appearance

- **Milestone:** M2.6 – Dark appearance
- **Labels:** `area/plat`, `type/feature`
- **Requirements:** PLAT-008
- **Depends on:** T-11, T-52
- **Description:** Apply a dark color scheme to the entire user interface: windows, dialogs, menus, workspace tree, tables, editors, the raw view including its syntax highlighting colors, and the response tree. Keep the configured widget style. There is no setting yet; dark is fixed until T-55.
- **Acceptance criteria:**
  - Every visible part of the application is dark, with readable contrast.
  - Syntax highlighting colors of the raw view are adapted to the dark background.
  - The configured widget style (e.g. Oxygen or Breeze) stays in use; no Qt style is forced.

---

## M3 – Schema migration

### T-15 Schema migration framework

- **Milestone:** M3 – Schema migration
- **Labels:** `area/ws`, `type/feature`
- **Requirements:** WS-019, WS-020
- **Depends on:** T-13
- **Description:** Provide the framework for migrations between schema versions, including the backup of the original file, and the refusal of newer versions.
- **Acceptance criteria:**
  - A test migration from a synthetic version 0 to version 1 runs and keeps a backup.
  - A file with version 2 is refused.

---

## M4 – Environments & templates

### T-19 Environments

- **Milestone:** M4 – Environments & templates
- **Labels:** `area/env`, `type/feature`
- **Requirements:** ENV-001, ENV-002, ENV-003, ENV-004, ENV-005, ENV-006, ENV-007, ENV-008, ENV-009, ENV-010, ENV-011, ORG-012, HTTP-002 (ENV-010 and ENV-011 added during implementation)
- **Depends on:** T-16, T-18
- **Description:** Implement variable declarations per API, the base environment, named environments with values and base URL, switching and display of the active environment, its persistence in the state file, and protected environments. Compose request URLs from base URL and path.
- **Acceptance criteria:**
  - A value missing in the active environment is taken from the base environment.
  - Switching the active environment does not modify the workspace file.

### T-20 Template parser

- **Milestone:** M4 – Environments & templates
- **Labels:** `area/tpl`, `type/feature`
- **Requirements:** TPL-002, TPL-008, TPL-010, TPL-011, TPL-012, TPL-013
- **Depends on:** T-12
- **Description:** Create package `template` with a parser for SPECS Appendix B, a syntax tree, conversion between display form and storage form, and error positions.
- **Acceptance criteria:**
  - All rules of Appendix B.4 are covered by tests.
  - Storage form round-trips byte for byte.
  - Renaming an element updates the stored names on the next save.

### T-21 Template evaluation

- **Milestone:** M4 – Environments & templates
- **Labels:** `area/tpl`, `type/feature`
- **Requirements:** TPL-001, TPL-003, TPL-004, TPL-005, TPL-006, TPL-007, TPL-009
- **Depends on:** T-19, T-20
- **Description:** Evaluate templates in a single pass with context-aware encoding for URL path segments, query components, JSON string literals and form fields. Reject CR and LF in header values and undefined references.
- **Acceptance criteria:**
  - A value containing `{{…}}` is inserted literally.
  - A value containing `"` inside a JSON string literal produces valid JSON.

### T-22 Template editor support

- **Milestone:** M4 – Environments & templates
- **Labels:** `area/tpl`, `type/feature`
- **Requirements:** TPL-014, TPL-015, TPL-016
- **Depends on:** T-21
- **Description:** Highlight template expressions in all editors, show resolved values when pointing at an expression, and complete namespaces and names after `{{`.
- **Acceptance criteria:**
  - Secret values are shown masked in the value preview.

### T-23 Body types

- **Milestone:** M4 – Environments & templates
- **Labels:** `area/http`, `type/feature`
- **Requirements:** HTTP-004, HTTP-005, HTTP-006
- **Depends on:** T-21
- **Description:** Support the body types none, JSON, XML, text, form-urlencoded, multipart with text and file parts, and binary file, with file paths relative to the workspace file and the Content-Type set by body type.
- **Acceptance criteria:**
  - Moving the workspace directory together with referenced files keeps the requests working.
  - An explicit Content-Type header of the request is not overwritten.

### T-24 Header inheritance

- **Milestone:** M4 – Environments & templates
- **Labels:** `area/http`, `type/feature`
- **Requirements:** HTTP-022, HTTP-023
- **Depends on:** T-18
- **Description:** Apply headers defined on API and group level to all contained requests, with precedence for the level closest to the request, and support suppressing inherited headers.
- **Acceptance criteria:**
  - Header names are compared case-insensitively when merging.

---

## M5 – Secrets & authentication

### T-25 Secret store interface and secret handling

- **Milestone:** M5 – Secrets & authentication
- **Labels:** `area/sec`, `type/feature`
- **Requirements:** SEC-001, SEC-002, SEC-003, SEC-006, SEC-010, SEC-011, SEC-012, SEC-013, SEC-014, SEC-015, SEC-016
- **Depends on:** T-19
- **Description:** Create package `secret` with the secret store interface and addressing according to SPECS Appendix C.1. Implement secret declarations, masked display and reveal, masking in effective requests, missing-secret handling and cleanup on deletion. Use an in-memory backend for tests.
- **Acceptance criteria:**
  - No secret value ever appears in the workspace file, the state file or logs.
  - Without an available backend, secret values cannot be entered.

### T-26 Vault

- **Milestone:** M5 – Secrets & authentication
- **Labels:** `area/sec`, `type/feature`
- **Requirements:** SEC-005, SEC-007, SEC-008, SEC-009
- **Depends on:** T-25
- **Description:** Implement the vault backend according to SPECS Appendix C.4 with Argon2id from `golang.org/x/crypto` and AES-256-GCM, the master password prompt and automatic locking after 15 minutes by default.
- **Acceptance criteria:**
  - Every write uses a fresh nonce.
  - A wrong master password is reported as such and never corrupts the vault.
  - The key is overwritten when the vault locks.

### T-27 Minimal D-Bus client

- **Milestone:** M5 – Secrets & authentication
- **Labels:** `area/sec`, `type/infra`
- **Requirements:** –
- **Depends on:** T-01
- **Description:** Create package `dbus`: connect to the session bus, authenticate with SASL EXTERNAL, marshal and unmarshal the types required by the Secret Service API, call methods and receive signals.
- **Acceptance criteria:**
  - Covers exactly the types and calls required by T-28, nothing more.
  - Marshalling is tested against reference byte sequences.

### T-28 Secret Service backend

- **Milestone:** M5 – Secrets & authentication
- **Labels:** `area/sec`, `type/feature`
- **Requirements:** SEC-004 (Linux)
- **Depends on:** T-25, T-27
- **Description:** Implement the Secret Service backend according to SPECS Appendix C.2, including session negotiation, unlocking through prompts, and creating, finding and deleting items.
- **Acceptance criteria:**
  - Works with KWallet and GNOME Keyring.
  - A locked collection is unlocked through the system prompt.

### T-29 Keychain backend

- **Milestone:** M9 – Export & platform integration (deferred from M5)
- **Labels:** `area/sec`, `type/feature`, `platform/macos`
- **Requirements:** SEC-004 (macOS)
- **Depends on:** T-25
- **Description:** Implement the Keychain backend according to SPECS Appendix C.3 through the Security framework (`SecItem` API) via cgo. The backend was written in M5 without access to macOS; it is built and verified on a Mac together with the macOS bundle (T-51).
- **Acceptance criteria:**
  - Items can be created, read and deleted on macOS.
  - The Linux build is not affected.

### T-30 Basic, Bearer and API key authentication

- **Milestone:** M5 – Secrets & authentication
- **Labels:** `area/auth`, `type/feature`
- **Requirements:** AUTH-001, AUTH-002, AUTH-003, AUTH-004, AUTH-005, AUTH-006, AUTH-014
- **Depends on:** T-21, T-25
- **Description:** Implement the authentication configuration on API, group and request level with inheritance and opt-out, the types none, Basic, Bearer and API key, and the display of the applied configuration.
- **Acceptance criteria:**
  - Credentials differ per environment through templates.
  - The display names the level the configuration is inherited from.

### T-31 OAuth 2.0 Client Credentials

- **Milestone:** M5 – Secrets & authentication
- **Labels:** `area/auth`, `type/feature`
- **Requirements:** AUTH-007, AUTH-008, AUTH-009, AUTH-010, AUTH-011, AUTH-012, AUTH-013
- **Depends on:** T-30
- **Description:** Implement OAuth 2.0 Client Credentials with both client authentication methods, the token cache per API and environment, renewal before expiry, error display, retry on 401 and discarding tokens.
- **Acceptance criteria:**
  - Integration tests against `httptest.Server` cover expiry, renewal, errors and retry.
  - A retry on 401 happens at most once per request.

### T-55 Preferences dialog

- **Milestone:** M5 – Secrets & authentication
- **Labels:** `area/plat`, `type/feature`
- **Requirements:** PLAT-009, PLAT-010
- **Depends on:** T-26, T-54
- **Description:** Create the preferences dialog, reachable as Edit → Preferences on Linux and through the application menu on macOS. It contains the appearance setting (light, dark, system; default dark) and the vault lock period (SEC-009, default 15 minutes). Settings are stored in the configuration directory. Later milestones add their configurable values to this dialog.
- **Acceptance criteria:**
  - Changing the appearance takes effect immediately, without restart.
  - With appearance set to system, a change of the system color scheme is followed while the client runs.
  - Settings survive a restart and are never written to the workspace file.

---

## M5.5 – Foldable response view

### T-56 Foldable response view

- **Milestone:** M5.5 – Foldable response view
- **Labels:** `area/rsp`, `area/bridge`, `type/feature`
- **Requirements:** RSP-003, RSP-015, RSP-016, RSP-017, RSP-018, RSP-019, RSP-020, RSP-021, RSP-022, RSP-023 (fixed size of 10 MiB), RSP-024, RSP-025, RSP-026, RSP-027
- **Depends on:** T-10, T-11
- **Description:** Replace the raw view and the response tree by a single response view. Remove the response tree completely: the `QAbstractItemModel` subclass in the bridge, the tree source in Go and the switch between original and pretty-printed form. Go pretty-prints JSON and XML bodies and computes the fold regions in the goroutine that prepares the response; other bodies stay unchanged and get no fold regions. The text stays in Go, and the response view fetches it in portions while loading (ARCHITECTURE §3). The bridge draws a margin with line numbers and fold markers and hides and shows text blocks; Qt only, no KDE Frameworks. Bodies whose displayed text exceeds 10 MiB show their beginning, and the *view all* checkbox shows them completely; T-37 makes the size configurable. A status line below the view shows the JSONPath of the innermost value at the cursor, computed in Go.
- **Acceptance criteria:**
  - Pretty-printing never changes the content, only whitespace.
  - A right click on the fold marker of a level-2 fold region collapses every level-2 fold region of the body and leaves levels 0 and 1 expanded; a right click on the marker of the outermost region collapses the whole body to one line.
  - Invalid JSON is shown unchanged and without fold markers.
  - Showing a 50 MiB JSON response never blocks the UI thread for more than 250 ms, neither with nor without view all, also on the CI machine.
  - Manual verification: send a request against a real API with a nested JSON response, fold with left and right clicks, place the cursor on a value and read its JSONPath in the status line.

---

## M6 – Extractions & chaining

Closed. Chains came with M8; its tickets T-33 and T-38 moved to M10; the former automatic chaining (T-34, T-35, T-36) stays deferred, see `TODO.md`.

---

## M7 – Response view & search

### T-32 JSONPath evaluator

- **Milestone:** M7 – Response view & search
- **Labels:** `area/ext`, `type/feature`
- **Requirements:** EXT-002 (JSONPath part)
- **Depends on:** T-11
- **Description:** Implement parser and evaluator for the JSONPath profile of SPECS Appendix D.1 in package `jsonpath`, with error positions for invalid expressions.
- **Acceptance criteria:**
  - Filter selectors and function extensions are rejected as invalid.
  - The RFC 9535 compliance test cases for the supported constructs pass.

### T-37 Large and binary bodies

- **Milestone:** M7 – Response view & search
- **Labels:** `area/rsp`, `type/feature`
- **Requirements:** RSP-009, RSP-014, RSP-023 (configurable size)
- **Depends on:** T-55, T-56
- **Description:** Make the size above which the response view shows only the beginning of a body configurable in the preferences dialog (default 10 MiB), show size and media type of non-text bodies, and allow saving any body to a file.
- **Acceptance criteria:**
  - A saved body is byte-identical to the received (decoded) body.

### T-39 Search

- **Milestone:** M7 – Response view & search
- **Labels:** `area/srch`, `type/feature`
- **Requirements:** SRCH-001, SRCH-002, SRCH-003, SRCH-004, SRCH-008, SRCH-009, SRCH-010, SRCH-011
- **Depends on:** T-32, T-56
- **Description:** Implement search in plain text, regular expression and JSONPath mode in the response view, with match count and navigation. Plain text and regular expressions search the displayed text; JSONPath is evaluated against the complete body.
- **Acceptance criteria:**
  - Invalid expressions are marked at the error position.
  - Every fold region containing a match is expanded.
  - With a shortened body, JSONPath mode shows the matches within the displayed text and the total number.

---

## M7.5 – Ready for daily work

Order of work: T-59, T-43, T-46, T-47, T-57, T-48, T-58. After this milestone the maintainer tags version v1.0.0.

### T-59 Debian and Arch packages

- **Milestone:** M7.5 – Ready for daily work
- **Labels:** `area/build`, `area/plat`, `type/feature`
- **Requirements:** PLAT-015
- **Depends on:** —
- **Description:** Set the version from `git describe --tags` at build time (ARCHITECTURE §7). Create a desktop file and install the existing icon `media/alviss.png`. Create a PKGBUILD for Arch Linux that clones the repository and derives `pkgver` from `git describe --tags`. Create a script that builds a `.deb` for Ubuntu 26.04 on amd64 when run manually in an Ubuntu 26.04 system with Go 1.27 and the Qt 6 development packages installed; the package depends on the Qt 6 runtime packages of Ubuntu. Both live under `packaging/`. Only amd64 is built; the full platform matrix stays in T-50.
- **Acceptance criteria:**
  - Both packages install, start and uninstall cleanly; Alviss appears in the application menu with its icon.
  - The version shown by the client matches `git describe --tags` of the built commit.

### T-43 Retained responses

- **Milestone:** M7.5 – Ready for daily work
- **Labels:** `area/met`, `type/feature`
- **Requirements:** MET-007, MET-008, MET-010, MET-011, MET-012 (MET-009 follows with the extractions in M10)
- **Depends on:** T-16, T-18
- **Description:** Retain the last response of every request with metrics and effective request, persist it in the state directory with restrictive permissions, and delete retained responses of deleted requests. When a request is selected, show its retained response together with the date and time it was received.
- **Acceptance criteria:**
  - Retained responses survive a restart.
  - Manual verification: send a request, select another request, select the first one again and see its last response; restart Alviss, select it and see the response with its date and time of receipt.
  - Files are created with mode `0600` in directories with mode `0700`.

### T-46 Import preview and conflicts

- **Milestone:** M7.5 – Ready for daily work
- **Labels:** `area/xch`, `type/feature`
- **Requirements:** XCH-003, XCH-005 (XCH-004 follows with T-45, because identifier conflicts arise only when importing Alviss files)
- **Depends on:** T-13
- **Description:** Preview imported elements and require renaming when an imported API has the same name as an existing one.
- **Acceptance criteria:**
  - Importing the same collection twice asks for a new API name; both APIs can be used afterwards.

### T-47 Insomnia importer

- **Milestone:** M7.5 – Ready for daily work
- **Labels:** `area/xch`, `type/feature`
- **Requirements:** XCH-008, XCH-009, XCH-010
- **Depends on:** T-25, T-46
- **Description:** Import Insomnia v4 JSON exports, as written by Insomnia 2023.5.8, with the specified mapping, convert template expressions, report unconvertible elements and let the user mark variables as secrets.
- **Acceptance criteria:**
  - Test fixtures cover folders, sub environments and unconvertible elements.
  - Manual verification: import a v4 JSON export of the maintainer's Insomnia 2023.5.8 installation and send an imported request.

### T-57 Splash screen and About

- **Milestone:** M7.5 – Ready for daily work
- **Labels:** `area/plat`, `type/feature`
- **Requirements:** PLAT-011, PLAT-012, PLAT-013, PLAT-014
- **Depends on:** T-55, T-59
- **Description:** Show a splash screen with `media/splash.png` (1024 × 1024 px, shown at 512 × 512 logical pixels, transparent corners) at start until the main window is ready, for at least 1.5 seconds; a click closes it. Add a setting to the preferences dialog that disables it (default enabled). Add the menu Help with About Alviss and About Qt (on macOS, About Alviss goes to the application menu). The About dialog shows `media/about.png` (256 × 256 px, shown at 128 × 128 logical pixels), the name, the version, the license GPL-3.0-only and a link to https://github.com/nightwulf/alviss. Both images are embedded with `go:embed` and provided by the maintainer.
- **Acceptance criteria:**
  - The splash screen closes on click and never stays after the main window is ready and 1.5 seconds have passed.
  - With the setting disabled, Alviss starts without splash screen.

### T-48 Bruno importer

- **Milestone:** M7.5 – Ready for daily work
- **Labels:** `area/xch`, `type/feature`
- **Requirements:** XCH-008, XCH-009, XCH-011, XCH-012
- **Depends on:** T-25, T-46
- **Description:** Import Bruno collection exports in the OpenCollection YAML format, as single YAML file and as ZIP archive, using `go.yaml.in/yaml/v3`, with the specified mapping, convert template expressions, report unconvertible elements such as scripts and let the user mark variables as secrets.
- **Acceptance criteria:**
  - Test fixtures cover folders, environments and scripts, as single file and as ZIP archive.
  - A ZIP archive with a `.bru` collection is refused with a message.
  - Manual verification: import a collection exported from a current Bruno version and send an imported request.

### T-58 OpenAPI import

- **Milestone:** M7.5 – Ready for daily work
- **Labels:** `area/xch`, `type/feature`
- **Requirements:** XCH-008, XCH-009, XCH-013, XCH-014, XCH-015, XCH-016, XCH-017, XCH-018, XCH-019, XCH-020
- **Depends on:** T-46
- **Description:** Create an API with groups, requests, environments and authentication configurations from an OpenAPI 3.0 or 3.1 document in JSON or YAML, using `go.yaml.in/yaml/v3`. References are resolved only within the document. The creation is one-time; there is no later synchronization.
- **Acceptance criteria:**
  - Test fixtures cover tags, operations without tag, path, query and header parameters, request body examples, servers with variables and every supported security scheme.
  - A Swagger 2.0 document and a document with an external reference are refused with a message.
  - Manual verification: import the OpenAPI document of a real API, select the generated environment and send a generated request.

---

## M7.6 – Insomnia workspaces

### T-60 Insomnia workspaces and import without open workspace

- **Milestone:** M7.6 – Insomnia workspaces
- **Labels:** `area/xch`, `type/feature`
- **Requirements:** XCH-021, XCH-022, XCH-023, XCH-024, XCH-025, XCH-026, XCH-027
- **Depends on:** T-47, T-58
- **Description:** Change the Insomnia importer of T-47 to the mapping of XCH-021: the Insomnia workspace becomes the workspace, top-level folders become APIs, deeper folders groups, and requests outside any folder an additional API named after the Insomnia workspace. Copy the workspace environments into every API and add the variables of top-level folders to the base environment of their API. Derive base URL and request path per API as specified; report APIs without base URL. Enable Import → Insomnia… and Import → OpenAPI… also without an open workspace: then create a new workspace as with New workspace, proposing the name of the Insomnia workspace or the OpenAPI title, and import into it. Import → Bruno… stays as it is until the Bruno import has been tested.
- **Acceptance criteria:**
  - Test fixtures cover several top-level folders, nested folders, requests outside folders, folder variables, URLs beginning with a common variable, literal URLs with a common host and URLs with different hosts.
  - Manual verification: import the maintainer's Insomnia workspace without an open workspace; every top-level folder appears as an API, and requests are sent with base URL and path separated.

---

## M7.7 – Refinements from team testing

### T-61 Query strings in imported Insomnia URLs

- **Milestone:** M7.7 – Refinements from team testing
- **Labels:** `area/xch`, `type/feature`
- **Requirements:** XCH-028
- **Depends on:** T-60
- **Description:** Split the query of imported Insomnia request URLs into query entries, as specified. The Bruno importer stays unchanged until the Bruno import has been tested; pasting URLs into the path field is not affected.
- **Acceptance criteria:**
  - Test fixtures cover several parameters, repeated names, percent-encoded values, template expressions in names and values, a parameter without value, and a URL query combined with the Insomnia parameter list.
  - Manual verification: import the maintainer's Insomnia workspace; requests with query strings show their parameters on the Query tab and are sent unchanged.

### T-62 Elapsed time while sending

- **Milestone:** M7.7 – Refinements from team testing
- **Labels:** `area/met`, `area/rsp`, `type/feature`
- **Requirements:** MET-013, MET-014
- **Depends on:** T-16
- **Description:** While a send operation runs longer than two seconds, show an overlay centered over the response column with "Sending… 12.4 s" in large type, counting from the moment of sending with one decimal and updated several times per second, and a Cancel button that acts like Cancel in the request row (HTTP-009). The delay keeps fast requests from making the overlay flash. The previous response stays visible, dimmed, beneath the overlay. The overlay disappears when the response arrives, the request fails or is cancelled. The counter runs on the UI thread's timer and never blocks it.
- **Acceptance criteria:**
  - The counter runs visibly during a slow request and the UI stays usable.
  - Cancel in the overlay aborts the send operation like Cancel in the request row.
  - Manual verification: send a request to an endpoint that answers slowly, watch the counter, and cancel a second attempt from the overlay.

---

## M7.8 – Refinements from daily work

### T-63 Renamable base environment

- **Milestone:** M7.8 – Refinements from daily work
- **Labels:** `area/env`, `area/xch`, `type/feature`
- **Requirements:** ENV-013, ENV-014, XCH-029
- **Depends on:** T-60
- **Description:** Give the base environment a name that the user can rename like any other environment and that appears in the environment selector. Disable deleting the base environment. In the workspace format, `name` is optional for the base environment; a missing name means "Base environment", so existing workspace files load unchanged without schema migration. The Insomnia importer takes over the name of the Insomnia base environment. The role of the base environment as fallback (ENV-002 to ENV-004, ENV-011) is unchanged.
- **Acceptance criteria:**
  - A workspace file without base environment name loads with the name "Base environment"; after renaming and saving, the name is stored and loaded again.
  - The base environment cannot be deleted; all other environments can.
  - Manual verification: rename the base environment of an API, see the new name in the environment selector, restart Alviss and see it again.

---

## M7.9 – Refinements from daily work

### T-64 Base URL completion and validation

- **Milestone:** M7.9 – Refinements from daily work
- **Labels:** `area/env`, `area/http`, `type/feature`
- **Requirements:** ENV-015, ENV-016, ENV-017, HTTP-024, HTTP-025
- **Depends on:** T-63
- **Description:** When the user leaves the base URL field of an environment, complete a value without scheme with `http://` for local hosts and `https://` otherwise, as defined in the glossary; use `net/netip` (`IsLoopback`, `IsPrivate`, `IsLinkLocalUnicast`) for addresses, including IPv6 addresses in brackets. Values that are empty, already have a scheme or start with a template expression are left as they are. Mark a base URL with a scheme other than `http` or `https`. Mark invalid stored base URLs when an environment is displayed, without changing them. Before sending, refuse a request whose composed URL is not absolute and name the responsible environment; mark the URL display as incomplete in that case. Base URLs beginning with a template expression are checked after resolution, when sending.
- **Acceptance criteria:**
  - Tests cover `localhost`, `api.localhost`, `nas.local`, `127.0.0.1`, `192.168.1.4:8100`, `10.0.0.1`, `172.20.0.1`, `[::1]`, `[fd00::1]:8080`, `[fe80::1%25eth0]`, a public host name, a public IPv4 address, a global IPv6 address, a value with port and path, a value starting with a template expression and `ftp://host`.
  - A workspace with a stored base URL without scheme loads unchanged; the field is marked and sending is refused with a message naming the environment.
  - Manual verification: create an API, enter `192.168.1.4:8100` and a public host name as base URLs of two environments, see them completed with `http://` and `https://`, and send a request in both.

---

## M8 – HTTP completeness & persistence

### T-40 TLS options

- **Milestone:** M8 – HTTP completeness & persistence
- **Labels:** `area/http`, `type/feature`
- **Requirements:** HTTP-012, HTTP-013, HTTP-014
- **Depends on:** T-19, T-25
- **Description:** Support additional CA files, disabling verification with a permanent indicator, and client certificates with the key password from the secret store, all per environment.
- **Acceptance criteria:**
  - Integration tests cover a server with a private CA and a server requiring a client certificate.

### T-41 Proxy and redirects

- **Milestone:** M8 – HTTP completeness & persistence
- **Labels:** `area/http`, `area/met`, `type/feature`
- **Requirements:** HTTP-011, HTTP-015, MET-006
- **Depends on:** T-08
- **Description:** Support a proxy per API with fallback to the environment variables, and following redirects up to the configured maximum with metrics per hop.
- **Acceptance criteria:**
  - Every hop of a redirect chain is recorded with its metrics.

### T-42 Cookie jars

- **Milestone:** M8 – HTTP completeness & persistence
- **Labels:** `area/http`, `type/feature`
- **Requirements:** HTTP-016, HTTP-017, HTTP-018
- **Depends on:** T-19
- **Description:** Maintain a cookie jar per API and environment, allow disabling cookies per API and clearing a jar.
- **Acceptance criteria:**
  - Cookies of one environment are never sent in another.

### T-44 Logging and network policy

- **Milestone:** M8 – HTTP completeness & persistence
- **Labels:** `area/priv`, `type/feature`
- **Requirements:** PRIV-001, PRIV-002, PRIV-003
- **Depends on:** T-25
- **Description:** Implement logging with an opt-in debug level that masks secrets and sensitive values. Verify that the client makes no network connections beyond those caused by user-initiated requests.
- **Acceptance criteria:**
  - Without debug logging, no request or response content appears in logs.
  - Starting the client and working without sending requests produces no network traffic.

### T-66 Chains

- **Milestone:** M8 – HTTP completeness & persistence
- **Labels:** `area/chn`, `area/http`, `type/feature`
- **Requirements:** ORG-016, ORG-017, ORG-018, ORG-019, WS-024, ENV-019, AUTH-026, AUTH-027, HTTP-029, HTTP-030, CHN-002, CHN-004, CHN-005, CHN-006, CHN-007, CHN-009, CHN-010, CHN-011, CHN-014, CHN-015, CHN-016, CHN-017, CHN-018, CHN-019, CHN-020, CHN-021, HTTP-026
- **Depends on:** T-43, T-56
- **Description:** Replace groups by chains. Requests always lie directly in their API; a chain is a named, ordered list of references to requests of its API, each at most once, with actions, and defines no authentication or headers. Chains are stored as elements of the kind `chain` with the identifiers of their requests and an `actions` array (Appendix A.6) in schema version 2. Opening a workspace of schema version 1 migrates it as for every schema change (WS-019): all groups, including nested ones, are dissolved, their requests are placed directly in the API in tree order, and each request receives the authentication, headers and suppressed headers it inherited from its former groups, so that it is sent unchanged (Appendix A.10). Dragging a request onto a chain in the workspace tree adds a reference; references are reordered there and removed without deleting the request. A request selected below a chain is shown read-only and can be sent on its own with its stored values. When a chain is selected, the middle column shows its requests as cards with the actions below them and the button Run chain (ARCHITECTURE §11). Actions take exactly one value from the response of a request (JSONPath, header or status) and put it into a later request of the chain (JSONPath into a JSON body, query parameter or header), optionally through a value template with `{{value}}`; a source JSONPath that can yield several values is refused when the action is saved. Actions are applied after the authentication of the request, including an access token; in the headers `Authorization` and `Proxy-Authorization` they replace only the credentials after the scheme, such as `Bearer`. A run applies the actions at send time without changing stored requests, stops on errors, statuses of 400 or higher and inapplicable actions, and can restart from the failed request. The right column lists the requests of the run with state, status and duration. Actions can be created through Use as action source in the response view and Use as action target in a JSON request body. Requests can be marked warn before execute; they require confirmation before every sending, also within a chain run.
- **Acceptance criteria:**
  - A chain of three requests carries a value from the first response into a JSON body field and a header of the second, and from the second into a query parameter of the third; the stored requests stay unchanged.
  - A chain of a token request and two further requests sets the token of the first response into the header `Authorization` of both, keeping the scheme `Bearer` of their authentication.
  - Dragging a request onto a chain adds a reference; the request stays in its API, cannot be changed below the chain and can be sent from there. Removing the reference keeps the request; deleting the request removes its references and actions after confirmation.
  - A source JSONPath such as `$.hotels[*].code` is refused when saving the action, `$.hotels[0].code` is accepted.
  - Reordering a chain so that an action's source no longer precedes its target marks it as invalid and prevents running the chain.
  - A failing request stops the run and the run can be restarted from it.
  - A workspace of schema version 1 with nested groups is migrated with a backup; afterwards the API contains its requests in tree order without groups, and every request is sent with the same authentication and headers as before.
  - Manual verification: open a workspace with groups and see its requests directly in their APIs; build the chain region search, hotel search, offer search against a real API by dragging the requests onto the chain, create the actions through the context menus, and run it; build a chain of a token request and a request whose token comes from the first response, and run it.

### T-67 Chain authentication

- **Milestone:** M8 – HTTP completeness & persistence
- **Labels:** `area/auth`, `area/chn`, `type/feature`
- **Requirements:** AUTH-015, AUTH-019, AUTH-020, AUTH-021, AUTH-022, AUTH-023
- **Depends on:** T-66
- **Description:** Add the authentication type chain: a chain of the same API, a JSONPath into the response of its last request (default `$.access_token`) and how the value is applied (bearer token, named header or query parameter). Before sending, use the retained response of the last request of the chain until its expiry. The expiry comes from `expires_in`, absolute expiry fields or the JWT claim `exp`, as specified. If no retained response exists or it has expired, ask "Perform chain <name> to sync data first?", run the chain on confirmation and then send, or abort. If no expiry can be determined, run the chain before every send without asking. A response just obtained by running the chain is applied without checking its validity.
- **Acceptance criteria:**
  - Tests cover each expiry pattern, ISO 8601 and Unix time, a JWT with `exp`, and a response without expiry.
  - While the chain response is valid, requests are sent without running the chain; after expiry, the question appears.
  - Without determinable expiry, the chain runs before every send without a question.
  - Manual verification: configure a token chain whose response contains `expires_in` as authentication of a request of a real API, send it twice, and see the chain run only for the first send after confirmation.

### T-68 Imports without groups

- **Milestone:** M8 – HTTP completeness & persistence
- **Labels:** `area/xch`, `type/feature`
- **Requirements:** XCH-030, XCH-031, XCH-034
- **Depends on:** T-60, T-58, T-48
- **Description:** The Insomnia importer puts all requests of a top-level folder, including those in deeper folders, directly into its API; the OpenAPI importer creates all requests directly in the API and ignores tags; the Bruno importer puts all requests of a collection, including those in folders at any depth, directly into its API. Imports no longer create groups.
- **Acceptance criteria:**
  - Test fixtures with nested Insomnia folders, with OpenAPI tags and with nested Bruno folders produce APIs without groups.

### T-65 Error messages resize the window layout

- **Milestone:** M8 – HTTP completeness & persistence
- **Labels:** `area/rsp`, `area/plat`, `type/feature`
- **Requirements:** PLAT-016, RSP-029, RSP-030
- **Depends on:** T-16
- **Description:** If an error occurs, the Alviss window parts resize according to the length of the error message. The expected behaviour is to keep the window layout and display the error message in two lines or shortened with "…" at the end. A click on the message opens a popup with the complete message, which can be selected and copied. No other displayed content, such as long URLs or request names, may change the column widths either.
- **Acceptance criteria:**
  - A failed request with a very long error message leaves the column widths unchanged; the message takes at most two lines and ends with "…" if it is longer.
  - A click on the message shows the complete text in a popup; it can be copied.
  - Manual verification: send a request to a port without server, see the shortened message, open and copy the complete message, and compare the column widths before and after.

---

## M9 – Export & platform integration

### T-45 Export

- **Milestone:** M9 – Export & platform integration
- **Labels:** `area/xch`, `type/feature`
- **Requirements:** XCH-032, XCH-033, XCH-004
- **Depends on:** T-13, T-46
- **Description:** Export the whole workspace, an API, a chain or a request, including the enclosing API context and all transitively referenced requests. Import exported files through File → Import → Alviss…, letting the user replace existing elements with the same identifier or import a copy with new identifiers.
- **Acceptance criteria:**
  - An exported chain can be imported into an empty workspace and its requests can be sent.
  - Importing a copy assigns new identifiers and rewrites all references among the imported elements.

### T-69 Clearer wording of chain authentication

- **Milestone:** M9 – Export & platform integration
- **Labels:** `area/auth`, `area/chn`, `type/feature`
- **Requirements:** AUTH-015
- **Depends on:** T-67
- **Description:** The tooltip of the field Value of the authentication type chain says "JSONPath of the value in the response of the last request of the chain", which suggests that the token request has to come last in a sequence. Replace it with: "JSONPath of the token in the response of the chain. The chain runs before this request; if it has several requests, the value is taken from the last one."
- **Acceptance criteria:**
  - The tooltip shows the new text.

### T-49 Native look and shortcuts

- **Milestone:** M9 – Export & platform integration
- **Labels:** `area/plat`, `type/feature`
- **Requirements:** PLAT-004, PLAT-007
- **Depends on:** T-02
- **Description:** Verify the use of the configured widget style and platform keyboard shortcut conventions across all views.
- **Acceptance criteria:**
  - All views use the configured widget style and platform-conventional shortcuts.

### T-50 Linux packaging

- **Milestone:** M9 – Export & platform integration
- **Labels:** `area/build`, `area/plat`, `type/feature`
- **Requirements:** PLAT-001, PLAT-002
- **Depends on:** T-49, T-59
- **Description:** Extend the packages of T-59 to arm64 and riscv64. Verify the client on KDE Plasma and GNOME, Wayland and X11, and on x86-64, arm64 and riscv64.
- **Acceptance criteria:**
  - Both packages install, start and uninstall cleanly.

### T-51 macOS bundle and Homebrew formula

- **Milestone:** M9 – Export & platform integration
- **Labels:** `area/build`, `area/plat`, `type/feature`, `platform/macos`
- **Requirements:** PLAT-003
- **Depends on:** T-49
- **Description:** Scope as defined by the maintainer:
  - A GitHub workflow `.github/workflows/ci.yml` analogous to `.gitea/workflows/ci.yml` (gofmt check, build, vet, test), with one job for Linux and one additional job for the macOS build on Apple Silicon. Gitea keeps using `.gitea/workflows/` only.
  - A Homebrew formula `Formula/alviss.rb` in the Alviss repository itself, no separate tap repository. It builds Alviss from the source of a tagged release and creates the application bundle with bundle identifier `org.nightwulf.alviss`. The maintainer updates URL and checksum by hand for each release.
  - `README.md` contains only instructions for building and installing on Arch Linux (PKGBUILD), Debian/Ubuntu (`packaging/debian/build-deb.sh`) and macOS (`brew tap` with the repository URL, then `brew install alviss`).
  - Open questions, to be settled when M9 starts: whether the macOS job also builds the formula, for example on tags only; and whether the README shows how to link the bundle into `/Applications`.
- **Acceptance criteria:**
  - `brew install` from the formula produces a working application on the two most recent major versions of macOS on arm64.
  - Both jobs of the GitHub workflow pass on the GitHub-hosted runners.

---

## M10 – Extractions

### T-33 Extraction definitions

- **Milestone:** M10 – Extractions
- **Labels:** `area/ext`, `type/feature`
- **Requirements:** EXT-001, EXT-002, EXT-003, EXT-004, EXT-005, EXT-006, EXT-007, EXT-008
- **Depends on:** T-18, T-32
- **Description:** Implement extractions per request with the sources body, header and status, the sensitive marking and lifetimes, and an editor for them.
- **Acceptance criteria:**
  - A lifetime taken from a response field is honored.
  - Sensitive values are masked wherever they are displayed.

### T-38 Create extraction from the response view

- **Milestone:** M10 – Extractions
- **Labels:** `area/rsp`, `type/feature`
- **Requirements:** RSP-028
- **Depends on:** T-33, T-56
- **Description:** Offer *create extraction* in the context menu of the response view on JSON bodies. Create the extraction with the JSONPath of the innermost value at the cursor in the producing request and copy a reference in display form to the clipboard.
- **Acceptance criteria:**
  - The created extraction yields exactly the value at the cursor.

---

## Issues without milestone

### T-70 Keep folding while switching between responses

- **Milestone:** —
- **Labels:** `area/rsp`, `type/feature`
- **Requirements:** RSP-031, RSP-032, RSP-033, SRCH-009, SRCH-010
- **Depends on:** T-56, T-43
- **Description:** When working with the responses of two requests and folding parts of them, switching between the requests shows each response fully expanded again, so the user spends more time folding than comparing. Remember, in memory only, the fold regions, the scroll position and the view all setting of every displayed response, and restore them when the same response is displayed again, for responses of single requests as well as of chain runs. A response stays the same until its request is sent again; a new send operation, also within a new chain run, shows the new response fully expanded from its beginning. Nothing of this is persisted, and it is forgotten when the workspace is closed or another one is opened: afterwards, and after a restart, every response is displayed expanded again. While a search is active, showing a response again keeps its restored fold regions; only changing the search expands the fold regions containing matches (SRCH-009, SRCH-010).
- **Acceptance criteria:**
  - Folding parts of the responses of two requests and switching between them several times keeps both fold states and scroll positions.
  - Sending one of the requests again shows its new response fully expanded; the other one keeps its state.
  - After a restart, retained responses are shown fully expanded.
  - Manual verification: compare two responses of a real API by switching between the requests with partly collapsed regions.

### T-71 Syntax highlighting of request bodies

- **Milestone:** —
- **Labels:** `area/http`, `area/rsp`, `area/bridge`, `type/feature`
- **Requirements:** HTTP-031, RSP-034
- **Depends on:** T-22, T-56
- **Description:** Only the response view highlights JSON and XML; the body editor of a request highlights template expressions only, whatever the body type. Highlight the body in the body editor according to its body type: JSON and XML in the colors of the response view, plain text unchanged. Changing the body type changes the highlighting at once. Template expressions keep their own highlighting on top, also inside JSON strings, so the body editor uses one highlighter that applies the syntax colors first and the template expressions over them; two highlighters on the same document would overwrite each other. Request and response are independent: an XML request body is highlighted as XML while its response is highlighted according to its own `Content-Type`. Bodies above the size limit of the preferences (RSP-034), which also applies to the response view, are shown without syntax colors, but with highlighted template expressions. The same applies to the read-only request shown below a chain. The effective request stays without highlighting.
- **Acceptance criteria:**
  - A JSON body and an XML body are highlighted in the body editor; template expressions in them, also inside JSON strings, keep their highlighting.
  - Switching the body type between JSON, XML and text changes the highlighting at once.
  - A JSON body above the size limit is shown without syntax colors, its template expressions stay highlighted.
  - Manual verification: edit an XML request body whose response is JSON and see both highlighted correctly, in the light and the dark appearance.

### T-72 Split bridge.cpp

- **Milestone:** —
- **Labels:** `area/bridge`, `type/infra`
- **Requirements:** —
- **Depends on:** —
- **Description:** `bridge/bridge.cpp` has grown to more than 5400 lines. Split it by areas of the user interface into several `.cpp` files in `bridge/`. This is a pure reorganization; the behavior does not change. Each file includes only the Qt headers it needs itself. Declarations used by several files, that is classes, structures and helper functions, live in an internal header; `bridge.h` stays the only interface to Go and does not change. What several files need moves from the anonymous namespace into a named internal namespace; what only one file needs stays in an anonymous namespace there. Code is only moved, not rewritten: no style changes, no renaming, no cleanup on the side; the diff is limited to moving code, includes and namespaces. No file with another extension than `.cpp` or `.h`, and no `#include` of a `.cpp` file.
- **Acceptance criteria:**
  - `go vet` and `go test ./...` pass unchanged, and no test is removed.
  - `bridge.h` is unchanged.
  - Every `.cpp` file in `bridge/` includes only the Qt headers it uses.
  - The diff of the code consists of moved code, includes and namespaces only.

### T-73 Fast switching between retained responses

- **Milestone:** —
- **Labels:** `area/rsp`, `area/bridge`, `type/feature`
- **Requirements:** RSP-035, RSP-036, RSP-037
- **Depends on:** T-70, T-72
- **Description:** Since T-70, switching between requests restores the fold regions and the scroll position of a response, but every switch rebuilds the view: the retained response is read from disk and prepared in Go again, the text is loaded into a new document in portions starting at the initial portion size, highlighted again, and the fold regions and the scroll position are applied only after loading, so the view jumps. For responses of 1 to 2 MB this takes about 1.5 s. Keep the finished document of every displayed response, with its highlighter, its fold regions and its scroll position, in a cache of the bridge and switch back to it without loading it again. The cache is bounded by the total size of displayed text, configurable in the preferences with a default of 32 MiB; the displayed response does not count, and the least recently displayed documents are discarded first. Sending a request again or deleting it discards its documents, closing the workspace discards all of them; a change of the highlighting limit (RSP-034) or of the appearance discards them as well. In Go, keep the prepared view of a response as long as its document is retained, and do not route switching through the save queue, so a running save does not delay it. When a document has been discarded, loading it again applies the fold regions while loading, shows the view only once the scroll position is set, and keeps the portion size reached by the previous load.
- **Acceptance criteria:**
  - Switching between two requests with responses of 1 to 2 MB and partly collapsed regions shows each response at once, with its fold regions, scroll position and highlighting.
  - Sending one of the requests again shows its new response fully expanded; the other one keeps its state.
  - Lowering the size in the preferences below the size of the retained responses discards the least recently displayed ones; displaying them again restores their state without a visible jump.
  - Manual verification: compare two large responses of a real API by switching between the requests several times.

### T-74 Discard the fold state together with the retained view

- **Milestone:** —
- **Labels:** `area/rsp`, `area/bridge`, `type/feature`
- **Requirements:** RSP-031, RSP-038, RSP-039
- **Depends on:** T-73
- **Description:** Since T-73, the fold regions, the scroll position and the view all setting of a response outlive its retained view: when the cache discards the document of a response, displaying the response again loads its text and restores the state remembered in Go. The fold state belongs to the retained view and goes with it. When the bridge discards the document of a response, for whatever reason, its fold state is gone as well, and the response is displayed again like for the first time: fully expanded from its beginning, without view all (RSP-031). Remove the restoring of a remembered state while loading together with everything that only serves it: the state remembered in Go per response, `collapseLoaded`, the concealed loading and the pending restore. A search keeps the fold regions of a view shown again until the user changes it (SRCH-009, SRCH-010).
- **Acceptance criteria:**
  - Switching between requests whose views are retained keeps their fold regions, scroll positions and view all settings.
  - A response whose view was discarded, for example after lowering the size in the preferences, is displayed fully expanded from its beginning.
  - Manual verification: collapse parts of a large response, lower the size in the preferences so that its view is discarded, and display it again.

### T-75 Status bar with memory usage

- **Milestone:** —
- **Labels:** `area/plat`, `area/bridge`, `type/feature`
- **Requirements:** PLAT-017, PLAT-018, PLAT-019
- **Depends on:** T-73
- **Description:** Whether the retained response views come near the configured size, and what that costs, is not visible. Add a status bar along the whole width of the main window below the three columns, like in IntelliJ. It shows the number of retained response views and the total size of their displayed text against the size configured in the preferences, for example `Responses: 7 kept, 11.4 / 32 MiB`, updated whenever the cache changes, and the resident memory of the whole process, updated about every two seconds. Where the platform does not report the resident memory, that part is not shown. Discarding a view shows no message, only the numbers change. The status bar is built so that further indicators can be added later; for now it shows only these. The JSONPath line below the response view stays where it is. The background of the status bar is slightly lighter than the window color, in both appearances. So that the status bar does not cut off the middle column in a window of the height of the screen, the tabs Environments of the API editor and Auth of the request and API editor scroll when they do not fit, and the middle column has no margins, like the other columns.
- **Acceptance criteria:**
  - Displaying responses increases the number and size of retained views; lowering the size in the preferences reduces them at once.
  - Sending a request again, deleting it or closing the workspace updates the numbers.
  - The resident memory follows the memory usage of the process.
  - Manual verification: switch between several large responses and watch the status bar.

### T-76 Bands of the main window

- **Milestone:** —
- **Labels:** `area/plat`, `area/bridge`, `type/feature`
- **Requirements:** PLAT-020, HTTP-013
- **Depends on:** T-75
- **Description:** The tops of the three columns are not level: the environment selector, the title of the selected element and the summary of the response have different heights, and the warning about disabled TLS verification below the environment selector, the notice about the decoding of the body below the summary and the run list of a chain move the contents below them. Give each column a top band of the same height, which fits the environment selector as well as an error message of two lines (RSP-029), with its content centered vertically, so that the menu bar, the band and the contents of the columns lie one below the other without overlap and the contents begin at the same height. Move the warning about disabled TLS verification into the status bar, in red as before, and the notice about the decoding of the body to the top of the body tab. The run list of a chain lies below the band, above the response tabs.
- **Acceptance criteria:**
  - Environment selector, title and summary of the response are level, also with an error message of two lines, a notice about the body, disabled TLS verification and the run list of a chain.
  - Manual verification: select an API, a request with an error response and a chain, and compare the tops of the three columns.

### T-77 Highlighting limit applies to the response shown

- **Milestone:** —
- **Labels:** `area/rsp`, `area/bridge`, `type/feature`
- **Requirements:** RSP-034
- **Depends on:** T-73
- **Description:** Since T-73 every document of the response view has a highlighter of its own, whose use is decided only while the text is loaded. Raising the size limit of highlighting in the preferences therefore leaves a response shown before without highlighting until it is loaded again, and lowering it leaves it highlighted. Apply a changed limit to the response shown at once.
- **Acceptance criteria:**
  - Raising the limit above the size of the response shown highlights it at once; lowering it below removes the highlighting at once.
  - Manual verification: show a response above the limit, raise the limit in the preferences and see it highlighted when the dialog closes.

### T-78 Highlighting again is no change

- **Milestone:** —
- **Labels:** `area/ws`, `area/bridge`, `type/feature`
- **Requirements:** WS-006
- **Depends on:** T-71
- **Description:** Selecting a request whose body contains `\r\n`, a non-breaking space or U+2028 marks it modified, although nothing was changed. Selecting it sets the environments of its API, which highlights all template editors again, and the size limit of highlighting and the appearance do the same. Qt reports highlighting again as a change of the text, so the request editor sends its state, and the text it returns differs from the stored one in exactly these characters. Highlighting again changes formats only and must not report a change of the text.
- **Acceptance criteria:**
  - A change of the environments, of the size limit of highlighting or of the appearance reports no change of the request shown.
  - Manual verification: select an imported request with a body and see that it is not marked modified.

### T-79 Tests leave the files of the user untouched

- **Milestone:** —
- **Labels:** `area/build`, `type/infra`
- **Requirements:** —
- **Depends on:** T-73
- **Description:** Two tests of the package `ui` accept the preferences through the presenter, which saves them in the settings file of the user: one with a size of retained views of 8 MiB, the other with debug logging and back, both with default values for everything else. Every test run therefore resets the settings of the maintainer, for example the size limit of highlighting to 2 MiB. Run the tests of the package `ui` with a home, configuration and state directory of their own, so that no test reads or changes the settings, the state, the log or the retained responses of the user.
- **Acceptance criteria:**
  - A test run with `XDG_CONFIG_HOME` and `XDG_STATE_HOME` pointing to empty directories leaves them without files of Alviss.
