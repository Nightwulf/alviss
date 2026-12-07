# Glossary

Terms used in `SPECS.md` and the documents under `docs/`.

## Workspace structure

- **Workspace** – The top-level unit of work, stored in exactly one workspace file. Contains APIs.
- **Workspace file** – The JSON file holding a workspace, as defined in SPECS Appendix A.
- **Workspace tree** – The navigation view showing the APIs, their requests and chains, and below each chain the requests it refers to.
- **State file** – A per-user file outside the workspace that holds UI state such as active environments, expanded nodes of the workspace tree and window geometry.
- **API** – A collection of chains and requests that represents one remote service and shares variable and secret declarations, environments, authentication, headers and settings.
- **Group** – No longer used; the container of schema version 1 of the workspace file, dissolved by the migration to version 2. Appears only in withdrawn requirements and in SPECS Appendix A.10.
- **Chain** – A named sequence of references to requests of an API, sent in order by *run chain*, with actions that carry values from the response of a request into a later one. A chain contains no requests and defines no authentication or headers; a request in a chain is shown read-only and changed only in its API.
- **Chain authentication** – The authentication type that obtains its value, typically a token, from a chain of the API. The chain runs before the request that uses it, unless its last response is still valid; the value is taken from the response of the last request of the chain, which is the token request if the chain has only one.
- **Action** – A rule of a chain that takes one value from the response of a request and puts it into a later request of the chain, optionally through a value template. For the header `Authorization`, an action replaces only the credentials after the authentication scheme.
- **Step mode** – No longer used. Appears only in withdrawn requirements.
- **Warn before execute** – A marking of a request that requires confirmation before every sending of it.
- **Request** – The definition of a single HTTP request.
- **Element** – Any API, chain, request, action, environment, variable, secret or extraction.
- **Identifier** – An immutable ULID that uniquely identifies an element within a workspace. Processing relies on identifiers only.
- **Name** – A human-readable label of an element. In stored references it serves readability only.
- **Inheritance** – The rule that a request uses the setting of the nearest level that defines it, in the order request, API.

## Environments and secrets

- **Environment** – A named set of base URL, variable values, secret values, headers and TLS settings within an API.
- **Base environment** – The environment of an API whose values apply wherever the active environment supplies none. It can be renamed but not deleted.
- **Active environment** – The environment currently used for all requests of an API.
- **Protected environment** – An environment that requires confirmation before requests with methods other than GET, HEAD or OPTIONS are sent.
- **Local host** – A host that normally serves without TLS: `localhost` and names ending in `.localhost`, `.local`, `.lan` or `.home.arpa`; IPv4 loopback and private addresses (`127.0.0.0/8`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`); IPv6 loopback, unique local and link-local addresses (`::1`, `fc00::/7`, `fe80::/10`). Other addresses, including global IPv6 addresses, are not local hosts.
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
- **Retained response** – The last response of a request, kept together with its metrics, its effective request and the time it was received.
- **Response view** – The single textual view of a response body. JSON and XML bodies are pretty-printed, highlighted and divided into fold regions.
- **Fold region** – A JSON object or array, or an XML element, that spans more than one line of the response view and can be collapsed to its first line.
- **Fold level** – The nesting depth of a fold region. The outermost fold region has level 0, each nested fold region has the level of its enclosing region plus one.
- **Fold marker** – The symbol in the margin of the response view at the first line of a fold region, showing whether the region is expanded or collapsed.
- **View all** – The switch that makes the response view display a body completely even though it exceeds the configured size.
- **Response tree** – No longer used; replaced by the response view. Appears only in withdrawn requirements.
- **Raw view** – No longer used; replaced by the response view. Appears only in withdrawn requirements.
