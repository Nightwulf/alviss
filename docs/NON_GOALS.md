# Non-goals and deferred functionality

Alviss exists because existing API clients drifted away from what their users needed or turned commercial. This document records what Alviss deliberately does not do, so that such decisions stay visible and are not mistaken for oversights.

## Non-goals

These will not be part of Alviss.

- **User accounts, cloud synchronization and hosted collaboration services.** All data stays local and under the user's control. Collaboration happens through the workspace file, for example in a version control system.
- **Telemetry or usage analytics of any kind.** Alviss contacts no one except the APIs the user works with (PRIV-001).
- **Automatic update checks or self-updating.** Alviss is distributed through package managers, which handle updates.
- **Plugin system or marketplace.** Extensibility through third-party code would weaken the guarantees around secrets and privacy and would invite the kind of drift Alviss is meant to avoid.
- **Import from Postman.** Insomnia and Bruno imports cover the intended migration paths.
- **Windows support.** Alviss targets Linux and macOS only.
- **Web technology wrappers such as Electron or Tauri.** Alviss is a native application.
- **macOS on Intel hardware.** Only current macOS platforms are supported.
- **Official support for Unix-like systems other than Linux and macOS.** Alviss may build and work on them, but they are not tested.
- **Content encodings other than gzip and deflate.** Brotli and zstd would require dependencies beyond the Go standard library and `golang.org/x`. Alviss advertises only supported encodings (HTTP-020), so servers do not send others.

## Deferred

These are planned for a later version. They are not part of the current specification.

- **Multi-step request chains**, such as region search → hotel search → offers → availability check → booking.
- **OAuth 2.0 flows with redirect**, in particular authorization code with PKCE.
- **HTTP/2.**
- **Import from OpenAPI and curl.**
- **Built-in template functions**, such as relative dates, UUIDs and timestamps.
- **GraphQL body type.**
- **Request and response history.** Version 1 retains only the last response per request.
- **JSONPath filter expressions and function extensions.**
- **Scripting** such as pre-request or test scripts. If ever added, it will be sandboxed and opt-in.
- **Further protocols:** WebSocket, Server-Sent Events, gRPC and SOAP.
- **Translations of the user interface.** The code is prepared for translation (see `docs/RULES.md`), but version 1 ships in English only.
