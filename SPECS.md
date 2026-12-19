# Alviss – Specification

## 1. Introduction

### 1.1 Scope

This document specifies the behavior of Alviss, a native desktop client for REST and RESTful APIs. It is the authoritative source for what Alviss does. How Alviss is built is described in `docs/ARCHITECTURE.md`. Deliberately excluded and deferred functionality is listed in `docs/NON_GOALS.md`.

### 1.2 Conventions

- Requirements are written in EARS notation using the following patterns:
  - *Ubiquitous:* "The client shall …"
  - *Event-driven:* "When …, the client shall …"
  - *State-driven:* "While …, the client shall …"
  - *Unwanted behavior:* "If …, then the client shall …"
  - *Optional feature:* "Where …, the client shall …"
- "The client" denotes Alviss.
- "shall" is mandatory, "should" is recommended, "may" is optional.
- Requirement IDs have the form `<AREA>-<NNN>`. An ID is never reused. A withdrawn requirement keeps its ID and is marked *withdrawn*.
- Terms in *italics* are defined in `docs/GLOSSARY.md`.
- Appendices A to D are normative.

## 2. Requirements

### 2.1 WS – Workspace

- **WS-001** The client shall store a *workspace* in exactly one *workspace file*.
- **WS-002** The client shall encode the workspace file as UTF-8 JSON conforming to Appendix A.
- **WS-003** The client shall serialize the workspace deterministically, such that identical workspace content produces a byte-identical file.
- **WS-004** *(withdrawn, replaced by WS-024)* When the user makes a *structural change* to an API, group, request or environment, the client shall save the workspace.
- **WS-005** When the user modifies a value of an element, the client shall mark the element as *modified* without saving it.
- **WS-006** The client shall visibly mark every modified element in the *workspace tree* and in its editor.
- **WS-007** When the user invokes the save command, the client shall save all modified elements.
- **WS-008** When the client saves the workspace because of a structural change, the client shall persist the last saved values of modified elements and keep them marked as modified.
- **WS-009** When the user sends a modified request, the client shall send its current, unsaved values.
- **WS-010** When the user closes the workspace or the application while elements are modified, the client shall offer to save, discard or cancel.
- **WS-011** The client shall save the workspace by writing to a temporary file in the same directory, flushing it to stable storage and atomically replacing the workspace file.
- **WS-012** When the client replaces the workspace file, the client shall preserve the file permissions of the replaced file.
- **WS-013** When the client opens a workspace, the client shall acquire an exclusive lock on it.
- **WS-014** If the workspace is locked by another process, then the client shall open it read-only and inform the user.
- **WS-015** While a workspace is open, the client shall detect modifications of the workspace file by other processes.
- **WS-016** If the workspace file is modified externally while no element is modified, then the client shall reload the workspace.
- **WS-017** If the workspace file is modified externally while elements are modified, then the client shall let the user choose between reloading and keeping the local changes.
- **WS-018** The client shall record the schema version in the workspace file.
- **WS-019** When the client opens a workspace with an older schema version, the client shall migrate it to the current version and keep a backup of the original file.
- **WS-020** If the workspace file declares a newer schema version than supported, then the client shall refuse to open it and inform the user.
- **WS-021** If the workspace file does not conform to Appendix A, then the client shall refuse to open it and report the location and cause of the first error.
- **WS-022** When the client starts, the client shall reopen the workspace that was open when the client was last closed.
- **WS-023** If the workspace to reopen cannot be opened, then the client shall start without workspace and inform the user.
- **WS-024** When the user makes a *structural change* to an API, *chain*, request or environment, the client shall save the workspace.

### 2.2 ORG – Organization

- **ORG-001** *(withdrawn, replaced by ORG-013)* The client shall organize a workspace into *APIs*. An API contains *groups* and *requests*, and a group in turn contains groups and requests.
- **ORG-002** *(withdrawn, replaced by ORG-013)* The client shall support nesting groups to arbitrary depth.
- **ORG-003** *(withdrawn, replaced by ORG-017)* The client shall assign every API, group, request, *environment*, *variable*, *secret* and *extraction* an *identifier* that is unique within the workspace.
- **ORG-004** The client shall keep an element's identifier unchanged when the element is renamed or moved.
- **ORG-005** The client shall store references between elements by identifier and display them by name.
- **ORG-006** The client shall require API names to be unique within the workspace and request names to be unique within their API.
- **ORG-007** When the user moves a request within its API, the client shall keep all references to that request valid.
- **ORG-008** When the user moves a request to another API, the client shall inform the user which inherited settings change as a result.
- **ORG-009** The client shall preserve the user-defined order of elements within their parent.
- **ORG-010** When the user duplicates an element, the client shall assign new identifiers to the copy and all of its descendants.
- **ORG-011** When the user deletes an element that other elements reference, the client shall list the referencing elements and require confirmation.
- **ORG-012** The client shall declare variables and secrets per API and require their names to be unique within the API.
- **ORG-013** *(withdrawn, replaced by ORG-018)* The client shall organize a workspace into APIs. An API contains requests and *chains*, and a chain contains requests. Chains are not nested.
- **ORG-014** *(withdrawn, replaced by ORG-015 and ORG-016)* The client shall display no groups; it shall store a chain as a group of the workspace file format (Appendix A.6).
- **ORG-015** *(withdrawn, replaced by ORG-019)* The client shall store a chain as an element of its own kind in the workspace file (Appendix A.6). The workspace file contains no groups.
- **ORG-016** When the client migrates a workspace of schema version 1, the client shall dissolve every *group*, including nested groups, place its requests in tree order at the position of the group directly in the API, and transfer to each request the authentication, headers and suppressed headers it inherited from the dissolved groups, such that the requests are sent unchanged (Appendix A.10).
- **ORG-017** The client shall assign every API, chain, request, *action*, *environment*, *variable*, *secret* and *extraction* an *identifier* that is unique within the workspace.
- **ORG-018** The client shall organize a workspace into APIs. An API contains requests and *chains*. A chain refers to requests of its API in execution order, each at most once, without containing them; a request can be referred to by several chains. Chains are not nested.
- **ORG-019** The client shall store a chain as an element of its own kind with the identifiers of the requests it refers to (Appendix A.6). The workspace file contains no groups.

### 2.3 ENV – Environments

- **ENV-001** The client shall allow each API to have any number of environments.
- **ENV-002** The client shall provide each API with a *base environment* whose values apply to all environments of that API.
- **ENV-003** The client shall resolve a variable or secret from the *active environment* and, if the active environment supplies no value, from the base environment.
- **ENV-004** The client shall let each environment define a base URL that overrides the base URL of the base environment.
- **ENV-005** The client shall maintain exactly one active environment per API.
- **ENV-006** When the user switches the active environment of an API, the client shall use it for all subsequent requests of that API.
- **ENV-007** The client shall persist the active environment per API in the *state file*.
- **ENV-008** The client shall permanently display the active environment of the API that owns the selected request.
- **ENV-009** Where an environment is marked as *protected*, the client shall require confirmation before sending a request with a method other than GET, HEAD or OPTIONS.
- **ENV-010** The client shall let each environment define headers.
- **ENV-011** The client shall apply the headers of the base environment and of the active environment to all requests of the API, with headers of the active environment taking precedence over headers of the same name of the base environment.
- **ENV-012** *(withdrawn, replaced by ENV-018)* The client shall treat environment headers as inherited from outside the API, such that headers of the same name defined on API, group or request level take precedence and a request or group can suppress them according to HTTP-023.
- **ENV-013** The client shall give the base environment a name, by default "Base environment", and let the user rename it like any other environment.
- **ENV-014** The client shall prevent deleting the base environment.
- **ENV-015** When the user leaves the base URL field of an environment and its value is not empty, starts with no scheme and does not start with a template expression, the client shall prefix the value with `http://` if its host is a *local host* and with `https://` otherwise, and show the completed value in the field.
- **ENV-016** If the base URL of an environment starts with a scheme other than `http` or `https`, then the client shall mark the field and state that the base URL must start with `http://` or `https://`.
- **ENV-017** When the client displays an environment whose stored base URL violates ENV-015 or ENV-016, the client shall mark the field without changing the stored value.
- **ENV-018** *(withdrawn, replaced by ENV-019)* The client shall treat environment headers as inherited from outside the API, such that headers of the same name defined on API, chain or request level take precedence and a request or chain can suppress them according to HTTP-028.
- **ENV-019** The client shall treat environment headers as inherited from outside the API, such that headers of the same name defined on API or request level take precedence and a request can suppress them according to HTTP-030.

### 2.4 AUTH – Authentication

- **AUTH-001** The client shall support the authentication types *none*, *Basic*, *Bearer token*, *API key* and *OAuth 2.0 Client Credentials*.
- **AUTH-002** *(withdrawn, replaced by AUTH-024)* The client shall allow an authentication configuration on API, group and request level.
- **AUTH-003** The client shall apply to a request the authentication configuration of the request itself or, if it defines none, of its nearest ancestor that defines one.
- **AUTH-004** *(withdrawn, replaced by AUTH-025)* Where a request or group is set to *no authentication*, the client shall not apply any inherited authentication to it.
- **AUTH-005** The client shall resolve the credential values of an authentication configuration through templates, so that each environment can supply its own credentials.
- **AUTH-006** Where API key authentication is configured, the client shall send the key as header or as query parameter, as configured.
- **AUTH-007** Where OAuth 2.0 Client Credentials is configured, the client shall obtain an access token from the configured token endpoint using client ID, client secret, scope and additional parameters.
- **AUTH-008** Where OAuth 2.0 Client Credentials is configured, the client shall support the client authentication methods `client_secret_basic` and `client_secret_post`.
- **AUTH-009** The client shall cache obtained access tokens per API and environment.
- **AUTH-010** When a cached access token expires according to its `expires_in` value minus a configurable safety margin, the client shall obtain a new token before sending the next request.
- **AUTH-011** If the token endpoint returns an error, then the client shall abort the request and display the token endpoint's response.
- **AUTH-012** Where retry on 401 is enabled, when a request receives status 401, the client shall obtain a new token and repeat the request once.
- **AUTH-013** When the user discards a cached token, the client shall obtain a new token for the next request.
- **AUTH-014** The client shall display which authentication configuration applies to a request and from which level it is inherited.
- **AUTH-015** The client shall additionally support the authentication type *chain*, which names a chain of the same API, a JSONPath into the response of the last request of that chain, by default `$.access_token`, and how the value is applied: as bearer token, as a named header or as a named query parameter.
- **AUTH-016** *(withdrawn, replaced by AUTH-019)* When sending a request with chain authentication, the client shall use the value from the retained response of the last request of the chain if that response is still valid according to AUTH-018.
- **AUTH-017** *(withdrawn, replaced by AUTH-020)* When sending a request with chain authentication and no valid response according to AUTH-016 exists, the client shall ask "Perform chain <name> to sync data first?", run the chain on confirmation and then send the request, and abort the send operation otherwise.
- **AUTH-018** *(withdrawn, replaced by AUTH-021 to AUTH-023)* The client shall determine the validity of the response of the last request of a chain used for authentication from, in this order, a field `expires_in` in seconds counted from receipt; a field `expires_at`, `expiry_date`, `expires_on`, `expiresAt`, `expiryDate` or `expiresOn` as ISO 8601 timestamp or Unix time; the claim `exp` of the applied value if it is a JWT. If none is present, the response is valid until the end of the session.
- **AUTH-019** When sending a request with chain authentication, the client shall use the value from the retained response of the last request of the chain if that response is valid according to AUTH-021.
- **AUTH-020** When sending a request with chain authentication while no retained response of the last request of the chain exists or the retained response has expired according to AUTH-021, the client shall ask "Perform chain <name> to sync data first?", run the chain on confirmation and then send the request, and abort the send operation otherwise.
- **AUTH-021** The client shall determine the expiry of the retained response of the last request of a chain used for authentication from, in this order, a field `expires_in` in seconds counted from receipt; a field `expires_at`, `expiry_date`, `expires_on`, `expiresAt`, `expiryDate` or `expiresOn` as ISO 8601 timestamp or Unix time; the claim `exp` of the applied value if it is a JWT. The response is valid until that expiry.
- **AUTH-022** Where the expiry of the retained response cannot be determined according to AUTH-021, the client shall run the chain without asking before every sending of a request with chain authentication, and then send the request.
- **AUTH-023** When the client has run the chain for the current send operation, the client shall apply the value from the response just received without checking its validity.
- **AUTH-024** *(withdrawn, replaced by AUTH-026)* The client shall allow an authentication configuration on API, chain and request level.
- **AUTH-025** *(withdrawn, replaced by AUTH-027)* Where a request or chain is set to *no authentication*, the client shall not apply any inherited authentication to it.
- **AUTH-026** The client shall allow an authentication configuration on API and request level. Chains have no authentication configuration.
- **AUTH-027** Where a request is set to *no authentication*, the client shall not apply any inherited authentication to it.

### 2.5 SEC – Secrets

- **SEC-001** The client shall store secret values only in a *secret store* and never in the workspace file, the state file, exports or logs.
- **SEC-002** The client shall store in the workspace file only the declarations of secrets.
- **SEC-003** The client shall address a secret value by workspace identifier, API identifier, environment identifier and secret identifier, as defined in Appendix C.
- **SEC-004** Where the operating system provides the Secret Service API (Linux) or the Keychain (macOS), the client shall use it as secret store.
- **SEC-005** Where the user selects the *vault*, the client shall store secret values in an encrypted vault file located next to the workspace file.
- **SEC-006** If neither an operating system secret store is available nor the vault is selected, then the client shall inform the user and shall not accept secret values.
- **SEC-007** The client shall derive the vault key from a master password using Argon2id and encrypt the vault using AES-256-GCM, with parameters as defined in Appendix C.
- **SEC-008** While the vault is locked, the client shall request the master password before resolving a secret.
- **SEC-009** When the vault has not been used for a configurable period, by default 15 minutes, the client shall lock it.
- **SEC-010** The client shall display secret values masked by default.
- **SEC-011** When the user reveals a secret value, the client shall display it until the user hides it again or leaves the field.
- **SEC-012** The client shall mask resolved secret values and *sensitive* extracted values in every displayed *effective request*.
- **SEC-013** The client shall hold access tokens and sensitive extracted values in memory only.
- **SEC-014** If a referenced secret has no value in the secret store, then the client shall refuse to send the request and name the missing secret.
- **SEC-015** When the user deletes a secret, environment or API, the client shall delete the corresponding secret store entries.
- **SEC-016** When the user imports a workspace, API or request, the client shall list all declared secrets that have no value yet.

### 2.6 TPL – Templates

- **TPL-001** The client shall evaluate *templates* in the URL, query parameters, headers, body and authentication values of a request.
- **TPL-002** The client shall parse every template according to Appendix B before evaluating it.
- **TPL-003** The client shall evaluate a template in a single pass and shall not interpret substituted values as templates.
- **TPL-004** The client shall percent-encode values substituted into URL path segments and query components.
- **TPL-005** Where the body type is JSON, the client shall JSON-escape values substituted inside string literals and insert values outside string literals verbatim.
- **TPL-006** Where the body type is form-urlencoded, the client shall form-encode substituted values.
- **TPL-007** If a substituted header value contains a CR or LF character, then the client shall refuse to send the request.
- **TPL-008** If a template contains a syntax error, then the client shall mark the error position in the editor and refuse to send the request.
- **TPL-009** If a template references an undefined variable, secret, request or extraction, then the client shall mark the reference in the editor and refuse to send the request.
- **TPL-010** The client shall store every *reference* in *storage form*, consisting of the current name and the identifier of the referenced element.
- **TPL-011** The client shall resolve references by identifier only and ignore the stored name.
- **TPL-012** When the client saves the workspace, the client shall update the names stored in references to the current names of the referenced elements.
- **TPL-013** If a reference in the workspace file lacks an identifier, then the client shall reject the file according to WS-021.
- **TPL-014** The client shall highlight template expressions in all editors.
- **TPL-015** When the user points at a template expression, the client shall display its resolved value, masked if the value is a secret or sensitive.
- **TPL-016** When the user types `{{`, the client shall offer completion of namespaces and names.

### 2.7 EXT – Extractions and chaining

- **EXT-001** The client shall allow each request to define any number of named extractions.
- **EXT-002** The client shall support the extraction sources response body via JSONPath (Appendix D), response header by name, and status code.
- **EXT-003** The client shall match header names case-insensitively.
- **EXT-004** If a header occurs more than once, then the client shall use its first occurrence.
- **EXT-005** If a JSONPath expression yields no node, then the client shall treat the extraction as failed.
- **EXT-006** Where an extraction yields a JSON string, the client shall use its content; otherwise the client shall use the compact JSON serialization of the node.
- **EXT-007** Where an extraction is marked as sensitive, the client shall treat its value according to SEC-012 and SEC-013.
- **EXT-008** Where an extraction defines a lifetime, either fixed or taken from a response field, the client shall consider the cached value expired when that lifetime has elapsed.
- **EXT-009** *(withdrawn, deferred to `TODO.md`)* The client shall cache extracted values separately per environment and per *resolution context*.
- **EXT-010** *(withdrawn, deferred to `TODO.md`)* When a template references an extraction without a valid cached value, the client shall execute the *producing request* first.
- **EXT-011** *(withdrawn, deferred to `TODO.md`)* The client shall execute each producing request at most once per *send operation*.
- **EXT-012** *(withdrawn, deferred to `TODO.md`)* Before executing a request, the client shall determine all transitive *dependencies*. If the dependencies contain a cycle, then the client shall refuse to send the request and display the cycle.
- **EXT-013** *(withdrawn, deferred to `TODO.md`)* The client shall treat a producing request as *auto-executable* if its method is GET, HEAD or OPTIONS or if the user has marked it as auto-executable.
- **EXT-014** *(withdrawn, deferred to `TODO.md`)* Where a producing request is not auto-executable, the client shall require confirmation before executing it automatically.
- **EXT-015** *(withdrawn, deferred to `TODO.md`)* If a producing request fails with a transport error, a status outside 2xx or a failed extraction, then the client shall abort the send operation and display the failing request and its response.
- **EXT-016** *(withdrawn, deferred to `TODO.md`)* When the user sends a request directly, the client shall update the cached values of its extractions from the response.
- **EXT-017** *(withdrawn, deferred to `TODO.md`)* When the user saves a modified producing request, the client shall discard the cached values of its extractions.
- **EXT-018** *(withdrawn, deferred to `TODO.md`)* When the user invalidates a request's cache, the client shall discard the cached values of its extractions.
- **EXT-019** *(withdrawn, deferred to `TODO.md`)* Where retry on 401 is enabled for an extraction, when a request referencing it receives status 401, the client shall discard the cached value, execute the producing request again and repeat the request once.
- **EXT-020** *(withdrawn, deferred to `TODO.md`)* The client shall display for each send operation the automatically executed requests with their status and duration.
- **EXT-021** *(withdrawn, deferred to `TODO.md`)* If a JSONPath expression yields more than one node during a send operation, then the client shall pause the send operation, display the matches and use the match the user selects.
- **EXT-022** *(withdrawn, deferred to `TODO.md`)* When the user cancels the selection, the client shall abort the send operation.
- **EXT-023** *(withdrawn, deferred to `TODO.md`)* The client shall cache a selected value like any other extracted value.

### 2.8 CHN – Chains

- **CHN-001** *(withdrawn, replaced by CHN-014 and CHN-015)* The client shall let the user create chains in an API next to its requests, and create, move and reorder requests inside a chain.
- **CHN-002** The client shall treat the order of the requests in a chain as its execution order.
- **CHN-003** *(withdrawn, replaced by CHN-016)* The client shall let the user define *actions* between two consecutive requests of a chain. An action has a source in the response of the preceding request (a JSONPath, a header name or the status), a target in the following request (a JSONPath into a JSON body, a query parameter name or a header name) and an optional value template in which `{{value}}` stands for the source value.
- **CHN-004** If the JSONPath of an action source can yield more than one value, then the client shall refuse to save the action and state that the path must select exactly one value, for example with an index.
- **CHN-005** When the user invokes *run chain*, the client shall send the requests of the chain in order with the active environment of the API, applying the actions to each following request at send time without changing the stored request.
- **CHN-006** When an action targets a JSONPath into a JSON body, the client shall replace the value at that path and keep the JSON type of the source value unless a value template is defined.
- **CHN-007** If a request of a chain run fails, returns a status of 400 or higher, or an action cannot be applied, then the client shall stop the chain run, show the reason and offer to restart the run from that request.
- **CHN-008** *(withdrawn)* While *step mode* is enabled, the client shall pause a chain run after each request until the user continues.
- **CHN-009** While and after a chain run, the client shall list the requests of the chain with their state, status and duration, and show the response and the effective request of the request selected in that list.
- **CHN-010** When a chain run sends a request, the client shall retain its response as for a request sent on its own (MET-007).
- **CHN-011** The client shall let the user send every request of a chain on its own with its stored values, without applying actions.
- **CHN-012** *(withdrawn, replaced by CHN-017)* When the user invokes *use as action source* on a value in the response view, and then *use as action target* on a value in the JSON body of the following request of the same chain, the client shall create an action with the JSONPaths of both values.
- **CHN-013** *(withdrawn, replaced by CHN-018)* When the order of a chain changes such that an action's source request no longer directly precedes its target request, the client shall mark the action as invalid and refuse to run the chain until the action is corrected or deleted.
- **CHN-014** The client shall let the user create chains in an API next to its requests, add a request of the API to a chain by dragging it onto the chain, reorder the requests of a chain and remove a request from a chain without deleting the request.
- **CHN-015** When the user selects a request in a chain, the client shall show the request read-only and let the user send it on its own according to CHN-011; the request is changed only where it lies in its API.
- **CHN-016** The client shall let the user define *actions* from a request of a chain to a later request of the same chain. An action has a source in the response of the earlier request (a JSONPath, a header name or the status), a target in the later request (a JSONPath into a JSON body, a query parameter name or a header name) and an optional value template in which `{{value}}` stands for the source value.
- **CHN-017** When the user invokes *use as action source* on a value in the response view, and then *use as action target* on a value in the JSON body of a later request of the same chain, the client shall create an action with the JSONPaths of both values.
- **CHN-018** When the order of a chain changes such that an action's source request no longer precedes its target request, or one of them is removed from the chain, the client shall mark the action as invalid and refuse to run the chain until the action is corrected or deleted.
- **CHN-019** The client shall apply the actions to a request after its authentication, including an obtained access token, so that values set by actions take precedence.
- **CHN-020** When an action sets the header `Authorization` or `Proxy-Authorization` whose value starts with an authentication scheme such as `Bearer` or `Basic`, the client shall replace only the credentials after the scheme and keep the scheme, unless the value set already starts with that scheme.
- **CHN-021** When the user deletes a request that chains refer to, the client shall list these chains according to ORG-011 and, after confirmation, remove the request together with the actions that refer to it from them.

### 2.9 HTTP – Request execution

- **HTTP-001** The client shall support the methods GET, HEAD, POST, PUT, PATCH, DELETE and OPTIONS as well as custom method names.
- **HTTP-002** The client shall compose the request URL from the base URL resolved according to ENV-003 and ENV-004 and the request path, unless the request defines an absolute URL.
- **HTTP-003** The client shall manage query parameters and headers as ordered lists of name-value pairs, each of which can be individually enabled or disabled.
- **HTTP-004** The client shall support the body types *none*, JSON, XML, plain text, form-urlencoded, multipart form with text and file parts, and binary file.
- **HTTP-005** The client shall store file paths in request bodies relative to the directory of the workspace file.
- **HTTP-006** The client shall set the Content-Type header according to the body type, unless the request defines it explicitly.
- **HTTP-007** The client shall send requests using HTTP/1.1.
- **HTTP-008** The client shall execute requests without blocking the user interface.
- **HTTP-009** When the user cancels a running send operation, the client shall abort all requests belonging to it.
- **HTTP-010** The client shall apply a timeout to every request, configurable per request with a default per API.
- **HTTP-011** Where following redirects is enabled, the client shall follow redirects up to a configurable maximum and record every hop.
- **HTTP-012** The client shall verify TLS certificates against the system trust store and the additional CA certificates configured for the environment.
- **HTTP-013** Where TLS verification is disabled for an environment, the client shall skip certificate verification and permanently indicate this while the environment is active.
- **HTTP-014** Where a client certificate is configured for an environment, the client shall present it during the TLS handshake, taking the key password from the secret store.
- **HTTP-015** The client shall use the proxy configured for the API or, if none is configured, the proxy defined by the environment variables `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY`.
- **HTTP-016** The client shall maintain a separate cookie jar per API and environment.
- **HTTP-017** Where cookie handling is disabled for an API, the client shall neither store nor send cookies for that API.
- **HTTP-018** When the user clears a cookie jar, the client shall discard all cookies in it.
- **HTTP-019** The client shall decompress response bodies encoded with gzip or deflate.
- **HTTP-020** The client shall send an Accept-Encoding header that lists only supported encodings, unless the request defines it explicitly.
- **HTTP-021** The client shall send a User-Agent header of the form `Alviss/<version>`, unless the request defines it explicitly.
- **HTTP-022** *(withdrawn, replaced by HTTP-027)* The client shall apply headers defined on API and group level to all contained requests, with headers of the same name defined closer to the request taking precedence.
- **HTTP-023** *(withdrawn, replaced by HTTP-028)* Where a request or group suppresses an inherited header, the client shall not send it.
- **HTTP-024** If the URL composed according to HTTP-002 is not an absolute `http` or `https` URL, then the client shall refuse to send the request and name the environment whose base URL is missing or invalid.
- **HTTP-025** While the URL composed according to HTTP-002 is not an absolute `http` or `https` URL, the client shall mark the URL display as incomplete.
- **HTTP-026** Where a request is marked *warn before execute*, the client shall require confirmation before every sending of that request, including sending within a chain run.
- **HTTP-027** *(withdrawn, replaced by HTTP-029)* The client shall apply headers defined on API and chain level to all contained requests, with headers of the same name defined closer to the request taking precedence.
- **HTTP-028** *(withdrawn, replaced by HTTP-030)* Where a request or chain suppresses an inherited header, the client shall not send it.
- **HTTP-029** The client shall apply headers defined on API level to all its requests, with headers of the same name defined on the request taking precedence. Chains define no headers.
- **HTTP-030** Where a request suppresses an inherited header, the client shall not send it.
- **HTTP-031** While the body type of a request is JSON or XML and the body does not exceed the size of RSP-034, the client shall highlight the syntax of the body in the body editor, in addition to the template expressions it contains (TPL-014).

### 2.10 MET – Metrics

- **MET-001** The client shall record for every executed request the status code and reason phrase.
- **MET-002** The client shall record the total duration and the durations of DNS lookup, TCP connect, TLS handshake, time to first byte and content download.
- **MET-003** Where a request reuses an existing connection, the client shall indicate the reuse instead of connection phase durations.
- **MET-004** The client shall record the sizes of request and response, separately for headers and body, and the response body size both as transferred and as decoded.
- **MET-005** The client shall record the effective request as sent, including headers added by the client, masked according to SEC-012.
- **MET-006** Where redirects were followed, the client shall record the metrics of every hop.
- **MET-007** The client shall retain the last response of every request, including its metrics and the effective request.
- **MET-008** The client shall persist *retained responses* outside the workspace file in a per-user directory that only the user can read.
- **MET-009** Where a request defines a sensitive extraction, the client shall retain its last response in memory only.
- **MET-010** When the user deletes a request, the client shall delete its retained response.
- **MET-011** When the user selects a request that has a retained response, the client shall display the retained response.
- **MET-012** While the client displays a retained response, the client shall display the date and time the response was received.
- **MET-013** While a send operation runs longer than two seconds, the client shall display, centered over the response column in large type, the time elapsed since sending in seconds with one decimal, updated several times per second, together with a cancel button, and show the previous response dimmed beneath it.
- **MET-014** When a send operation completes, fails or is cancelled, the client shall remove the display of MET-013.

### 2.11 RSP – Response view

- **RSP-001** *(withdrawn, replaced by RSP-015)* The client shall display the response body in a raw view and, where the body is JSON, additionally in a *response tree*.
- **RSP-002** *(withdrawn, replaced by RSP-016 and RSP-017)* The client shall pretty-print JSON and XML bodies in the raw view and allow switching to the original form.
- **RSP-003** *(withdrawn, replaced by RSP-034)* The client shall highlight the syntax of JSON and XML bodies in the response view.
- **RSP-004** *(withdrawn, replaced by RSP-019 to RSP-021)* When the user invokes *collapse all*, the client shall collapse all nodes of the response tree.
- **RSP-005** *(withdrawn, replaced by RSP-019 to RSP-021)* When the user invokes *expand to level n* for n of 1 or 2, the client shall expand all nodes of the response tree up to depth n and collapse all deeper nodes.
- **RSP-006** *(withdrawn, replaced by RSP-019 to RSP-021)* When the user invokes *expand all*, the client shall expand all nodes of the response tree.
- **RSP-007** The client shall display the response headers and the metrics of the response.
- **RSP-008** The client shall decode text bodies according to the declared charset, and as UTF-8 where a JSON body declares none.
- **RSP-009** Where the response body is not text, the client shall display its size and media type and offer to save it to a file.
- **RSP-010** *(withdrawn, replaced by RSP-023 to RSP-026)* Where the response body exceeds a configurable size, by default 10 MiB, the client shall display only its beginning in the raw view.
- **RSP-011** *(withdrawn, no response tree since RSP-015)* The client shall create the nodes of the response tree on demand when they are expanded.
- **RSP-012** *(withdrawn, replaced by RSP-027)* When the user selects a node in the response tree, the client shall display the node's JSONPath in the form defined in Appendix D.
- **RSP-013** *(withdrawn, replaced by RSP-028)* When the user invokes *create extraction* on a node of the response tree, the client shall create an extraction with the node's JSONPath in the producing request and copy a reference to it to the clipboard.
- **RSP-014** When the user invokes *save body*, the client shall save the response body to a file chosen by the user.
- **RSP-015** The client shall display the response body in a single *response view*.
- **RSP-016** Where the response body is valid JSON or XML, the client shall display it pretty-printed and divide it into *fold regions*.
- **RSP-017** Where the response body is neither valid JSON nor valid XML, the client shall display it unchanged and without fold regions.
- **RSP-018** The client shall display line numbers and, at the first line of every fold region, a *fold marker* in the margin of the response view.
- **RSP-019** When the user clicks a fold marker with the left mouse button, the client shall collapse the fold region if it is expanded and expand it if it is collapsed.
- **RSP-020** When the user clicks the fold marker of an expanded fold region with the right mouse button, the client shall collapse all fold regions of the same *fold level*.
- **RSP-021** When the user clicks the fold marker of a collapsed fold region with the right mouse button, the client shall expand all fold regions of the same fold level.
- **RSP-022** *(withdrawn, replaced by RSP-031 to RSP-033)* When the client displays a new response, the client shall show all fold regions expanded.
- **RSP-023** Where the displayed text of the response body exceeds a configurable size, by default 10 MiB, the client shall display only its beginning in the response view, unless *view all* is enabled.
- **RSP-024** While view all is enabled, the client shall display the complete response body.
- **RSP-025** When the client displays a new response, the client shall disable view all.
- **RSP-026** Where a fold region begins in the displayed beginning of a body and ends beyond it, the client shall treat the end of the displayed text as the end of the fold region.
- **RSP-027** While the cursor of the response view is placed in a JSON body, the client shall display the JSONPath of the innermost value at the cursor in the form defined in Appendix D.
- **RSP-028** When the user invokes *create extraction* in the context menu of the response view on a JSON body, the client shall create an extraction with the JSONPath of the innermost value at the cursor in the producing request and copy a reference to it to the clipboard.
- **RSP-029** When a send operation fails, the client shall display the error message in the response column in at most two lines within the column width, shortened with "…" at the end if it is longer.
- **RSP-030** When the user clicks a displayed error message, the client shall show the complete message in a popup from which it can be selected and copied.
- **RSP-031** When the client displays a response for the first time in a session, the client shall show all fold regions expanded and the beginning of the response.
- **RSP-032** *(withdrawn, replaced by RSP-038 and RSP-039)* When the client displays again a response that it has displayed before while the same workspace is open, the client shall restore the fold regions, the scroll position and the view all setting as the user left them. A response is the same as long as its request has not been sent again; a new send operation produces a new response.
- **RSP-033** The client shall not keep fold states, scroll positions or view all settings beyond closing the workspace or the end of the session.
- **RSP-034** Where the displayed text of a JSON or XML response body does not exceed a configurable size, by default 2 MiB, the client shall highlight its syntax in the response view.
- **RSP-035** When the client displays again a response whose view it still retains, the client shall show the retained view with its fold regions, scroll position, view all setting and highlighting without loading the text of the response again.
- **RSP-036** The client shall retain the views of displayed responses up to a total size of displayed text configurable in the preferences, by default 32 MiB, and shall discard the least recently displayed views first when the size is exceeded.
- **RSP-037** When a request receives a new response or is deleted, or the workspace is closed, the client shall discard the retained views of its responses.
- **RSP-038** When the client displays again a response whose view it still retains (RSP-035), the client shall show it with the fold regions, the scroll position and the view all setting as the user left them.
- **RSP-039** When the client discards the retained view of a response, the client shall also discard its fold regions, scroll position and view all setting, so that the response is displayed again as described in RSP-031.
- **RSP-040** Where a JSON body that the client displays pretty-printed (RSP-016) contains `\u` escape sequences, the client shall display the characters they encode instead of the escape sequences, except for the quotation mark, the reverse solidus, control characters, the line separator U+2028, the paragraph separator U+2029 and unpaired surrogates, which keep their escaped form.

### 2.12 SRCH – Search

- **SRCH-001** The client shall provide the search modes plain text, regular expression and JSONPath.
- **SRCH-002** In plain text mode, the client shall search case-insensitively unless the user enables case sensitivity.
- **SRCH-003** In regular expression mode, the client shall use RE2 syntax.
- **SRCH-004** If a regular expression or JSONPath expression is invalid, then the client shall mark the error position in the search field.
- **SRCH-005** *(withdrawn, replaced by SRCH-009)* While the raw view is active, the client shall highlight all plain text and regular expression matches in it.
- **SRCH-006** *(withdrawn, replaced by SRCH-009)* While the response tree is active, the client shall match plain text and regular expressions against keys and scalar values, expand the tree to every matching node and highlight it.
- **SRCH-007** *(withdrawn, replaced by SRCH-010 and SRCH-011)* In JSONPath mode, the client shall evaluate the expression against the response body, expand the response tree to every resulting node and highlight it.
- **SRCH-008** The client shall display the number of matches and allow navigating to the next and previous match.
- **SRCH-009** In plain text and regular expression mode, the client shall highlight all matches in the displayed text of the response view and expand every fold region that contains a match, except fold regions restored according to RSP-038 until the user changes the search.
- **SRCH-010** In JSONPath mode, the client shall evaluate the expression against the complete response body, highlight every resulting value within the displayed text and expand every fold region that contains one, except fold regions restored according to RSP-038 until the user changes the search.
- **SRCH-011** Where the response view displays only the beginning of the body, in JSONPath mode the client shall display the number of resulting values within the displayed text together with their total number.

### 2.13 XCH – Export and import

- **XCH-001** *(withdrawn, replaced by XCH-032)* The client shall export the whole workspace, an API, a group or a request to a file conforming to Appendix A.
- **XCH-002** *(withdrawn, replaced by XCH-033)* When exporting a group or request, the client shall include the enclosing API with its declarations, environments and authentication configuration as well as all requests the exported elements transitively reference.
- **XCH-003** When the user imports a file, the client shall display a preview of the elements to be imported.
- **XCH-004** If an imported element has the same identifier as an existing element, then the client shall let the user choose between replacing the existing element and importing a copy with new identifiers.
- **XCH-005** If an imported API has the same name as an existing API, then the client shall require the user to rename one of them.
- **XCH-006** *(withdrawn, replaced by XCH-010)* The client shall import Insomnia v4 JSON exports, mapping workspaces to APIs, folders to groups, and base and sub environments to base environment and environments.
- **XCH-007** *(withdrawn, replaced by XCH-011 and XCH-012)* The client shall import Bruno JSON collection exports, mapping collections to APIs, folders to groups, and environments to environments.
- **XCH-008** When importing a foreign format, the client shall convert template expressions where an equivalent exists and report every element it could not convert.
- **XCH-009** When importing a foreign format, the client shall let the user mark imported variables as secrets and store their values in the secret store.
- **XCH-010** *(withdrawn, replaced by XCH-021 to XCH-025)* The client shall import Insomnia v4 JSON exports, mapping workspaces to APIs, folders to groups, and base and sub environments to base environment and environments.
- **XCH-011** *(withdrawn, replaced by XCH-034)* The client shall import Bruno collection exports in the OpenCollection YAML format, both as a single YAML file and as a ZIP archive, mapping collections to APIs, folders to groups, and environments to environments.
- **XCH-012** If a Bruno ZIP archive contains a collection in the `.bru` format, then the client shall refuse the import and report that the format is not supported.
- **XCH-013** The client shall create an API with its requests from an OpenAPI 3.0 or 3.1 document in JSON or YAML.
- **XCH-014** When creating an API from an OpenAPI document, the client shall create one environment with the base URL for every entry of `servers`, replacing server variables with their default values.
- **XCH-015** *(withdrawn, replaced by XCH-031)* When creating an API from an OpenAPI document, the client shall create one group per tag and one request per operation, placing an operation with several tags in the group of its first tag and an operation without tag directly in the API.
- **XCH-016** When creating a request from an OpenAPI operation, the client shall declare an API variable for every path parameter and reference it in the request path.
- **XCH-017** When creating a request from an OpenAPI operation, the client shall add every query and header parameter as a disabled entry, with its example or default value as value.
- **XCH-018** When creating a request from an OpenAPI operation with a request body, the client shall use the example of its first media type as body.
- **XCH-019** When creating an API from an OpenAPI document, the client shall convert the security schemes HTTP Bearer, HTTP Basic, API key in header or query, and OAuth 2.0 client credentials into authentication configurations, and report every other security scheme as not converted.
- **XCH-020** If an OpenAPI document contains a reference to another document or is a Swagger 2.0 document, then the client shall refuse the import and report the reason.
- **XCH-021** *(withdrawn, replaced by XCH-030)* The client shall import Insomnia v4 JSON exports, mapping the Insomnia workspace to the workspace, every top-level folder to an API, deeper folders to groups, and requests outside any folder to an additional API named after the Insomnia workspace.
- **XCH-022** When importing an Insomnia workspace, the client shall copy its base environment and sub environments into the base environment and environments of every created API, and add the environment variables of a top-level folder to the base environment of its API, where they take precedence over copied variables of the same name.
- **XCH-023** Where all request URLs of a created API begin with the same Insomnia variable, the client shall use the value of that variable in each environment as the base URL of that environment and the remainder of each URL as the request path.
- **XCH-024** Where all request URLs of a created API are literal and share scheme, host and port, the client shall use them as the base URL of the base environment and the remainder of each URL as the request path.
- **XCH-025** Where neither XCH-023 nor XCH-024 applies to a created API, the client shall keep each complete URL as the request path and report the API as having no base URL.
- **XCH-026** When the user invokes the import of an Insomnia export or an OpenAPI document while no workspace is open, the client shall create a new workspace as with *New workspace*, proposing the name of the Insomnia workspace or the title of the OpenAPI document, and import into it.
- **XCH-027** When the user invokes the import of an Insomnia export or an OpenAPI document while a workspace is open, the client shall add the created APIs to that workspace.
- **XCH-029** When importing an Insomnia workspace, the client shall use the name of its base environment as the name of the base environment of every created API.
- **XCH-030** The client shall import Insomnia v4 JSON exports, mapping the Insomnia workspace to the workspace, every top-level folder to an API, and every request inside it, including requests in deeper folders, to a request directly in that API; requests outside any folder go to an additional API named after the Insomnia workspace.
- **XCH-031** When creating an API from an OpenAPI document, the client shall create one request per operation directly in the API and ignore tags.
- **XCH-028** When importing an Insomnia request whose URL contains a query, the client shall remove the query from the request path and add each of its parameters as an enabled query entry with percent-encoding decoded and template expressions converted, before the entries from the Insomnia parameter list; a parameter without value becomes an entry with an empty value.
- **XCH-032** The client shall export the whole workspace, an API, a chain or a request to a file conforming to Appendix A.
- **XCH-033** When exporting a chain or request, the client shall include the enclosing API with its declarations, environments and authentication configuration as well as all requests the exported elements transitively reference.
- **XCH-034** The client shall import Bruno collection exports in the OpenCollection YAML format, both as a single YAML file and as a ZIP archive, mapping collections to APIs, every request, including requests in folders at any depth, to a request directly in its API, and environments to environments.

### 2.14 PRIV – Privacy

- **PRIV-001** The client shall establish network connections only for requests the user initiates and the requests needed to execute them, namely dependencies, token requests and redirects.
- **PRIV-002** The client shall provide all of its functions without an account or online service.
- **PRIV-003** The client shall write request and response content to log files only while the user has enabled debug logging, and then masked according to SEC-012.

### 2.15 PLAT – Platforms

- **PLAT-001** The client shall run on Linux with KDE Plasma and GNOME, under both Wayland and X11.
- **PLAT-002** The client shall run on Linux on x86-64, arm64 and riscv64.
- **PLAT-003** The client shall run on the two most recent major versions of macOS on arm64.
- **PLAT-004** The client shall use the native widget style of the platform.
- **PLAT-005** *(withdrawn, replaced by PLAT-008 to PLAT-010)* The client shall follow the light or dark color scheme of the system.
- **PLAT-006** The client shall store configuration, state and retained responses in the platform's standard directories.
- **PLAT-007** The client shall use the platform's keyboard shortcut conventions.
- **PLAT-008** The client shall use a dark color scheme for its entire user interface by default, while keeping the configured widget style.
- **PLAT-009** The client shall offer the appearance settings light, dark and system, and apply a change without restart.
- **PLAT-010** Where the appearance is set to system, the client shall follow the light or dark color scheme of the system.
- **PLAT-011** When the client starts, the client shall display a splash screen with the Alviss image until the main window is ready, for at least 1.5 seconds.
- **PLAT-012** When the user clicks the splash screen, the client shall close it.
- **PLAT-013** Where the splash screen is disabled in the preferences, the client shall start without it.
- **PLAT-014** When the user invokes *About Alviss*, the client shall display the Alviss image, the name, the version, the license GPL-3.0-only and a link to the repository.
- **PLAT-015** The client shall report as its version the output of `git describe --tags` for the commit it was built from.
- **PLAT-016** The client shall change the widths of the columns of the main window only when the user moves a splitter or resizes the window, and never because of the length of displayed content.
- **PLAT-017** The main window shall show a status bar along its whole width below the three columns.
- **PLAT-018** The status bar shall show the number of retained response views and the total size of their displayed text against the size configured for RSP-036, and shall update them whenever the retained views change.
- **PLAT-019** Where the platform reports the resident memory of the process, the status bar shall show it and update it about every two seconds.
- **PLAT-020** The main window shall show, from top to bottom and without overlap, the menu bar, a band of the same height in all three columns with the environment selector, the title of the selected element and the summary of the response, and below it the contents of the three columns, beginning at the same height.

---

## Appendix A – Workspace file format

### A.1 General rules

- The workspace file is a UTF-8 encoded JSON document without byte order mark.
- Collections of elements are JSON arrays. Their order is the user-defined order (ORG-009).
- Every element carries `id` and `name`. Processing relies on `id` only.
- Identifiers are ULIDs: 26 characters of Crockford Base32 in upper case.
- A reference to another element inside a JSON field (not inside a template) uses the storage form `name@id` defined in Appendix B.
- Optional fields are omitted when they hold their default value. Fields marked *inherit* are omitted to inherit the setting from the enclosing level.
- All string fields marked *template* may contain template expressions (Appendix B).

### A.2 Serialization

To satisfy WS-003, the client serializes as follows:

- Object keys appear in the order listed in the tables of this appendix.
- Indentation is two spaces. Line endings are LF. The file ends with a single LF.
- Characters `<`, `>` and `&` are not escaped. Non-ASCII characters are written as UTF-8, not as `\u` escapes.

### A.3 Workspace (top level)

| Key | Type | Description |
|---|---|---|
| `schema_version` | integer | Version of this format. Currently `2`. Files of version `1` are migrated according to A.10. |
| `id` | ULID | Workspace identifier. |
| `name` | string | Workspace name. |
| `apis` | array of API | The APIs of the workspace. |

### A.4 API

| Key | Type | Description |
|---|---|---|
| `id` | ULID | |
| `name` | string | Unique within the workspace. |
| `settings` | Settings | Optional. |
| `auth` | Auth | Optional, *inherit* has no effect at API level; absent means *none*. |
| `headers` | array of Header | Optional. Inherited by all requests of the API (HTTP-029). |
| `variables` | array of Declaration | Variable declarations of this API. |
| `secrets` | array of Declaration | Secret declarations of this API. |
| `base_environment` | Environment | The base environment. Its `name` field is optional; if it is missing, the name is "Base environment" (ENV-013). |
| `environments` | array of Environment | |
| `items` | array of Chain or Request | |

**Settings**

| Key | Type | Default | Description |
|---|---|---|---|
| `timeout_ms` | integer | `30000` | Default request timeout. |
| `follow_redirects` | boolean | `true` | |
| `max_redirects` | integer | `10` | |
| `cookies` | boolean | `true` | Cookie handling (HTTP-017). |
| `proxy` | string | – | Proxy URL. Absent means environment variables (HTTP-015). |

**Declaration**

| Key | Type | Description |
|---|---|---|
| `id` | ULID | |
| `name` | string | Unique among the variables, respectively secrets, of the API. |

### A.5 Environment

| Key | Type | Description |
|---|---|---|
| `id` | ULID | |
| `name` | string | Optional for the base environment (ENV-013). |
| `protected` | boolean | Optional, default `false` (ENV-009). Not used for the base environment. |
| `base_url` | string, *template* | Optional. |
| `values` | array of Value | Values for declared variables. |
| `headers` | array of Header | Optional (ENV-010). Headers of a named environment replace headers of the same name of the base environment (ENV-011). |
| `tls` | TLS | Optional. An environment's `tls` replaces the base environment's `tls` as a whole. |

**Value**

| Key | Type | Description |
|---|---|---|
| `variable` | reference `name@id` | The declared variable. |
| `value` | string | The value. Not a template (TPL-003). |

**TLS**

| Key | Type | Default | Description |
|---|---|---|---|
| `verify` | boolean | `true` | HTTP-013. |
| `ca_files` | array of string | `[]` | Paths relative to the workspace file directory. |
| `client_cert` | Client certificate | – | HTTP-014. |

**Client certificate**

| Key | Type | Description |
|---|---|---|
| `cert_file` | string | Path relative to the workspace file directory. |
| `key_file` | string | Path relative to the workspace file directory. |
| `key_password_secret` | reference `name@id` | Optional. The declared secret holding the key password. |

### A.6 Chain

| Key | Type | Description |
|---|---|---|
| `kind` | `"chain"` | |
| `id` | ULID | |
| `name` | string | Unique among the chains of the API. |
| `requests` | array of ULID | The requests of the API the chain refers to, in execution order, each at most once (ORG-018, CHN-002). |
| `actions` | array of Action | Optional. The actions of the chain (CHN-016). |

**Action**

| Key | Type | Description |
|---|---|---|
| `id` | ULID | |
| `from` | ULID | The request whose response is the source. |
| `to` | ULID | The request that receives the value; it must come after `from` in the chain (CHN-018). |
| `source` | string | `body`, `header` or `status`. |
| `source_expression` | string | For `body`: JSONPath (Appendix D) selecting exactly one value. For `header`: the header name. Omitted for `status`. |
| `target` | string | `body`, `query` or `header`. |
| `target_expression` | string | For `body`: JSONPath into the JSON body. For `query` and `header`: the name. |
| `template` | string | Optional. Value template; `{{value}}` stands for the source value. |

### A.7 Request

| Key | Type | Description |
|---|---|---|
| `kind` | `"request"` | |
| `id` | ULID | |
| `name` | string | Unique within the API. |
| `method` | string | |
| `url` | string, *template* | Path relative to the base URL, or an absolute URL. |
| `query` | array of Header | Optional. Query parameters, same structure as headers. |
| `headers` | array of Header | Optional. |
| `suppress_headers` | array of string | Optional. |
| `auth` | Auth | Optional, *inherit*. |
| `body` | Body | Optional, default type `none`. |
| `timeout_ms` | integer | Optional. Overrides the API default. |
| `auto_execute` | boolean | Optional, default `false`. Reserved for the deferred automatic chaining (withdrawn EXT-013, see `TODO.md`); currently without effect. |
| `warn_before_execute` | boolean | Optional, default `false` (HTTP-026). |
| `extractions` | array of Extraction | Optional. |

**Header** (also used for query parameters and form fields)

| Key | Type | Default | Description |
|---|---|---|---|
| `name` | string | | |
| `value` | string, *template* | | |
| `enabled` | boolean | `true` | |

**Body**

| Key | Type | Description |
|---|---|---|
| `type` | string | `none`, `json`, `xml`, `text`, `form_urlencoded`, `multipart` or `binary`. |
| `lines` | array of string, *template* | For `json`, `xml` and `text`: the body split at LF, one array element per line. |
| `fields` | array of Header | For `form_urlencoded`. |
| `parts` | array of Part | For `multipart`. |
| `path` | string | For `binary`: path relative to the workspace file directory. |

**Part**

| Key | Type | Default | Description |
|---|---|---|---|
| `name` | string | | |
| `kind` | string | | `text` or `file`. |
| `value` | string, *template* | | For `text`. |
| `path` | string | | For `file`: path relative to the workspace file directory. |
| `content_type` | string | – | Optional. |
| `enabled` | boolean | `true` | |

**Extraction**

| Key | Type | Description |
|---|---|---|
| `id` | ULID | |
| `name` | string | Unique within the request. |
| `source` | string | `body`, `header` or `status`. |
| `expression` | string | For `body`: JSONPath (Appendix D). For `header`: the header name. Omitted for `status`. |
| `sensitive` | boolean | Optional, default `false`. |
| `lifetime` | Lifetime | Optional. Absent means no expiry. |
| `retry_on_401` | boolean | Optional, default `false`. Reserved for the deferred automatic chaining (withdrawn EXT-019, see `TODO.md`); currently without effect. |

**Lifetime**: exactly one of the following keys.

| Key | Type | Description |
|---|---|---|
| `seconds` | integer | Fixed lifetime. |
| `field` | string | JSONPath into the response body yielding the lifetime in seconds. |

### A.8 Auth

| `type` | Further keys (all *template* unless noted) |
|---|---|
| `none` | – |
| `basic` | `username`, `password` |
| `bearer` | `token` |
| `api_key` | `name`, `value`, `in` (`header` or `query`, not a template) |
| `chain` | `chain` (ULID of the chain, not a template), `source` (JSONPath, default `$.access_token`, not a template), `apply` (`bearer`, `header` or `query`, not a template), `name` (for `header` and `query`) |
| `oauth2_client_credentials` | `token_url`, `client_id`, `client_secret`, `scope`, `extra_params` (array of Header), `client_auth` (`basic` or `post`, not a template), `expiry_margin_s` (integer, default `30`), `retry_on_401` (boolean, default `false`) |

### A.9 Example

```json
{
  "schema_version": 2,
  "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AB",
  "name": "Example workspace",
  "apis": [
    {
      "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AC",
      "name": "ExampleAPI",
      "auth": {
        "type": "bearer",
        "token": "{{ref.getToken@01JDX3K7Q4N9V8R2T6W5Y1Z0AJ.token@01JDX3K7Q4N9V8R2T6W5Y1Z0AK}}"
      },
      "headers": [
        { "name": "Accept", "value": "application/json" }
      ],
      "variables": [
        { "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AD", "name": "api_version" }
      ],
      "secrets": [
        { "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AE", "name": "client_secret" }
      ],
      "base_environment": {
        "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AF",
        "values": [
          { "variable": "api_version@01JDX3K7Q4N9V8R2T6W5Y1Z0AD", "value": "v1" }
        ]
      },
      "environments": [
        {
          "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AG",
          "name": "staging",
          "base_url": "https://staging.api.example.org",
          "values": []
        }
      ],
      "items": [
        {
          "kind": "request",
          "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AJ",
          "name": "getToken",
          "method": "POST",
          "url": "/{{env.api_version@01JDX3K7Q4N9V8R2T6W5Y1Z0AD}}/auth/token",
          "auth": { "type": "none" },
          "body": {
            "type": "json",
            "lines": [
              "{",
              "  \"secret\": \"{{secret.client_secret@01JDX3K7Q4N9V8R2T6W5Y1Z0AE}}\"",
              "}"
            ]
          },
          "auto_execute": true,
          "extractions": [
            {
              "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AK",
              "name": "token",
              "source": "body",
              "expression": "$.access_token",
              "sensitive": true,
              "lifetime": { "field": "$.expires_in" },
              "retry_on_401": true
            }
          ]
        },
        {
          "kind": "chain",
          "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AH",
          "name": "Authentication",
          "requests": [
            "01JDX3K7Q4N9V8R2T6W5Y1Z0AJ"
          ]
        }
      ]
    }
  ]
}
```

### A.10 Migration from schema version 1

Schema version 1 has no chains. Instead, `items` of an API may contain groups, which in turn contain groups and requests:

| Key | Type | Description |
|---|---|---|
| `kind` | `"group"` | |
| `id` | ULID | |
| `name` | string | |
| `auth` | Auth | Optional, *inherit*. |
| `headers` | array of Header | Optional. |
| `suppress_headers` | array of string | Optional. |
| `items` | array of Group or Request | |

The migration to version 2 (ORG-016) replaces every group of an API by its requests, taken in tree order, at the position of the group, so that the API contains requests only. Each moved request receives what it inherited from its former groups:

- If the request inherits its authentication, it receives the authentication of its nearest former group that defines one; if no former group defines one, it keeps inheriting from the API.
- It receives every header of its former groups that reached it, with headers of inner groups replacing those of outer groups, unless the request defines a header of the same name itself.
- Its `suppress_headers` receive the suppressed names of its former groups that apply to headers it still inherits from the API or the environment.

Identifiers of requests are kept; identifiers of groups disappear.

---

## Appendix B – Template syntax

### B.1 Overview

A template is text that may contain template expressions of the form `{{ … }}`. Three namespaces exist:

| Expression (display form) | Meaning |
|---|---|
| `{{env.api_version}}` | Variable, resolved according to ENV-003. |
| `{{secret.client_secret}}` | Secret, resolved according to ENV-003 from the secret store. |
| `{{ref.getToken.token}}` | Extraction `token` of request `getToken` in the same API. |
| `{{ref.OtherAPI.getToken.token}}` | Extraction of a request in another API. |

The number of targets in a `ref` expression determines its meaning: two targets refer to the same API, three targets name the API first.

### B.2 Display form and storage form

- In editors, references appear in *display form*: names only.
- In the workspace file, references appear in *storage form*: every target is written as `name@identifier`. The name serves readability only (TPL-011).

Example in storage form: `{{ref.getToken@01JDX3K7Q4N9V8R2T6W5Y1Z0AJ.token@01JDX3K7Q4N9V8R2T6W5Y1Z0AK}}`

### B.3 Grammar

ABNF according to RFC 5234. `ALPHA`, `DIGIT`, `DQUOTE`, `SP` and `HTAB` are the core rules of RFC 5234.

```abnf
template        = *( text / escaped-open / expression )
escaped-open    = "\{{"
expression      = "{{" ows reference ows "}}"
reference       = env-ref / secret-ref / extract-ref
env-ref         = "env" "." target
secret-ref      = "secret" "." target
extract-ref     = "ref" "." target "." target [ "." target ]
target          = display-target / storage-target
display-target  = name
storage-target  = name "@" ulid
name            = ident / quoted
ident           = ( ALPHA / "_" ) *( ALPHA / DIGIT / "_" / "-" )
quoted          = DQUOTE *( qchar / "\" DQUOTE / "\\" ) DQUOTE
qchar           = %x20-21 / %x23-5B / %x5D-10FFFF
ulid            = 26ulid-char
ulid-char       = DIGIT / %x41-48 / %x4A-4B / %x4D-4E / %x50-54 / %x56-5A
ows             = *( SP / HTAB )
text            = 1*char
char            = %x00-10FFFF
```

### B.4 Disambiguation rules

The grammar is ambiguous between `text` and the other alternatives. The following rules resolve this:

1. A `{{` that is not immediately preceded by `\` always starts an expression. If no valid expression follows, the template contains a syntax error (TPL-008).
2. The sequence `\{{` produces the literal text `{{`.
3. A `\` that is not immediately followed by `{{` is literal text.
4. In the workspace file every target is a `storage-target`. In editors every target is a `display-target`.
5. Values substituted for expressions are never parsed as templates (TPL-003).

---

## Appendix C – Secret addressing and vault

### C.1 Address

A secret value is identified by the tuple (workspace identifier, API identifier, environment identifier, secret identifier). The environment identifier is that of the base environment or of a named environment. The textual form of an address is the four identifiers joined by `/`:

```
<workspace-id>/<api-id>/<environment-id>/<secret-id>
```

### C.2 Secret Service (Linux)

- Items are stored in the default collection.
- Item attributes: `application` = `alviss`, `workspace`, `api`, `environment` and `secret`, each holding the respective identifier.
- Item label: `Alviss: <workspace name>/<API name>/<environment name>/<secret name>`. The label is informational only.

### C.3 Keychain (macOS)

- Item class: generic password.
- Service: `alviss`.
- Account: the textual address (C.1).
- Label: as in C.2, informational only.

### C.4 Vault

The vault file is located in the directory of the workspace file and named after it with the suffix `.vault` appended (e.g. `apis.json.vault`). It is a JSON document:

| Key | Type | Description |
|---|---|---|
| `format` | integer | Currently `1`. |
| `kdf` | object | Key derivation parameters, see below. |
| `cipher` | string | `aes-256-gcm`. |
| `nonce` | string | Base64 (standard alphabet, padded) encoded 12-byte nonce. |
| `ciphertext` | string | Base64 encoded ciphertext including the GCM tag. |

`kdf` object:

| Key | Value |
|---|---|
| `algorithm` | `argon2id` |
| `time` | `3` |
| `memory_kib` | `65536` |
| `parallelism` | `4` |
| `salt` | Base64 encoded 16-byte random salt |
| `key_length` | `32` |

Rules:

- The salt is generated once when the vault is created.
- A fresh random nonce is generated for every write.
- The plaintext is a JSON object that maps textual addresses (C.1) to secret values.
- The additional authenticated data is the ASCII string `alviss-vault-1`.
- The KDF parameters are read from the file, so that later versions can raise them without breaking existing vaults.
- While the vault is unlocked, the derived key is held in memory. On locking (SEC-009), the key is overwritten and released.

---

## Appendix D – JSONPath profile

### D.1 Supported subset

Alviss implements the following subset of RFC 9535:

| Construct | Example |
|---|---|
| Root identifier | `$` |
| Name selector, shorthand | `$.offers` |
| Name selector, bracketed | `$['offer id']`, `$["offer id"]` |
| Wildcard selector | `$.offers[*]`, `$.offers.*` |
| Index selector, including negative indices | `$.offers[0]`, `$.offers[-1]` |
| Array slice selector | `$.offers[1:5:2]` |
| Multiple selectors in one segment | `$.offers[0,2]`, `$['a','b']` |
| Descendant segment | `$..id` |

Not supported: filter selectors (`[?…]`) and function extensions. An expression using them is invalid (SRCH-004).

### D.2 Path display form

Paths displayed by the client (RSP-027, RSP-028) are normalized paths with the following simplifications:

- A member name matching `[A-Za-z_][A-Za-z0-9_]*` is written in shorthand: `.name`.
- Any other member name is written bracketed with single quotes: `['offer id']`.
- Array elements are written as non-negative indices: `[0]`.

Example: `$.offers[0]['room type'].price`
