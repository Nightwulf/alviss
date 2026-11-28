# Glossary

Terms used in `SPECS.md` and the documents under `docs/`.

## Workspace structure

- **Workspace** – The top-level unit of work, stored in exactly one workspace file. Contains APIs.
- **Workspace file** – The JSON file holding a workspace, as defined in SPECS Appendix A.
- **Workspace tree** – The navigation view showing the APIs, groups and requests of a workspace.
- **State file** – A per-user file outside the workspace that holds UI state such as active environments, expanded nodes of the workspace tree and window geometry.
- **API** – A collection of groups and requests that represents one remote service and shares variable and secret declarations, environments, authentication, headers and settings.
- **Group** – A named container within an API that holds requests and further groups. A group can define authentication and headers that its contents inherit.
- **Request** – The definition of a single HTTP request.
- **Element** – Any API, group, request, environment, variable, secret or extraction.
- **Identifier** – An immutable ULID that uniquely identifies an element within a workspace. Processing relies on identifiers only.
- **Name** – A human-readable label of an element. In stored references it serves readability only.
- **Inheritance** – The rule that a request uses the setting of the nearest level that defines it, in the order request, enclosing groups from inner to outer, API.

## Environments and secrets

- **Environment** – A named set of base URL, variable values, secret values, headers and TLS settings within an API.
- **Base environment** – The unnamed environment of an API whose values apply wherever the active environment supplies none.
- **Active environment** – The environment currently used for all requests of an API.
- **Protected environment** – An environment that requires confirmation before requests with methods other than GET, HEAD or OPTIONS are sent.
- **Variable** – A named, non-confidential value. Declared once per API, valued per environment.
- **Secret** – A named credential. Declared once per API, valued per environment. Its values are kept only in the secret store.
- **Secret store** – The operating system keyring (Secret Service on Linux, Keychain on macOS) or the vault.
- **Vault** – An encrypted file next to the workspace file, used as secret store where no keyring is available or wanted.
- **Sensitive** – A marking for extracted values that are treated like secrets.

## Templates and chaining

- **Template** – Text that may contain template expressions.
- **Template expression** – A construct of the form `{{…}}` that is replaced by a value when a request is sent.
- **Reference** – A template expression or JSON field that points to another element by identifier.
- **Display form** – The representation of a reference that shows names only, as used in editors.
- **Storage form** – The representation of a reference as `name@identifier` for every target, as used in the workspace file.
- **Extraction** – A named rule that derives a value from a response by JSONPath, header name or status code.
- **Producing request** – The request that owns an extraction.
- **Dependency** – A producing request that must be executed before a request can be sent.
- **Auto-executable** – The property of a producing request that allows it to be executed automatically without confirmation.
- **Send operation** – A user-initiated sending of one request, including all dependencies and token requests it requires.
- **Resolution context** – The scope in which extracted values are cached. Version 1 has one context per session and environment.

## Editing and results

- **Modified** – The state of an element whose working values differ from its saved values.
- **Structural change** – Creating, deleting, renaming, moving, duplicating or reordering an element.
- **Effective request** – The request as actually transmitted, after template resolution and including headers added by the client.
- **Retained response** – The last response of a request, kept together with its metrics and effective request.
- **Response tree** – The structured view of a JSON response body, with collapsible nodes.
- **Raw view** – The textual view of a response body.
