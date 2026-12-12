# TODO

Topics deferred for later. Each entry is turned into requirements in `SPECS.md` and tickets before it is implemented.

## Chaining

Chains (CHN, M8) now cover sequences of requests and the token case through chain authentication (AUTH-015 to AUTH-018). The automatic resolution of references with dependency execution described below stays deferred.

Deferred from M6. Requests are executed automatically as dependencies, so that templates can use values extracted from the responses of other requests. Extractions themselves (EXT-001 to EXT-008, T-33) and creating them from the response view (T-38) moved to M10; the JSONPath evaluator (T-32) was moved to M7 and is done.

### Requirements

Withdrawn from `SPECS.md` with their IDs; they are taken over again when chaining is planned.

- **EXT-009** The client shall cache extracted values separately per environment and per *resolution context*.
- **EXT-010** When a template references an extraction without a valid cached value, the client shall execute the *producing request* first.
- **EXT-011** The client shall execute each producing request at most once per *send operation*.
- **EXT-012** Before executing a request, the client shall determine all transitive *dependencies*. If the dependencies contain a cycle, then the client shall refuse to send the request and display the cycle.
- **EXT-013** The client shall treat a producing request as *auto-executable* if its method is GET, HEAD or OPTIONS or if the user has marked it as auto-executable.
- **EXT-014** Where a producing request is not auto-executable, the client shall require confirmation before executing it automatically.
- **EXT-015** If a producing request fails with a transport error, a status outside 2xx or a failed extraction, then the client shall abort the send operation and display the failing request and its response.
- **EXT-016** When the user sends a request directly, the client shall update the cached values of its extractions from the response.
- **EXT-017** When the user saves a modified producing request, the client shall discard the cached values of its extractions.
- **EXT-018** When the user invalidates a request's cache, the client shall discard the cached values of its extractions.
- **EXT-019** Where retry on 401 is enabled for an extraction, when a request referencing it receives status 401, the client shall discard the cached value, execute the producing request again and repeat the request once.
- **EXT-020** The client shall display for each send operation the automatically executed requests with their status and duration.
- **EXT-021** If a JSONPath expression yields more than one node during a send operation, then the client shall pause the send operation, display the matches and use the match the user selects.
- **EXT-022** When the user cancels the selection, the client shall abort the send operation.
- **EXT-023** The client shall cache a selected value like any other extracted value.

### Tickets

Removed from the M6 milestone in Gitea: #34, #35, #36.

#### T-34 Resolver

- **Milestone:** M6 – Extractions & chaining
- **Labels:** `area/ext`, `type/feature`
- **Requirements:** EXT-009, EXT-010, EXT-011, EXT-012, EXT-013, EXT-014, EXT-015, EXT-016, EXT-017, EXT-018
- **Depends on:** T-21, T-33
- **Description:** Create package `resolve`: dependency graph, cycle detection, execution of producing requests at most once per send operation, auto-execution rules with confirmation, abort on failure, the cache per environment and resolution context, and its invalidation.
- **Acceptance criteria:**
  - In a diamond-shaped dependency, the shared producing request runs once.
  - A cycle is reported with all participating requests.
  - Values cached for one environment are never used in another.

#### T-35 Selection of multiple matches

- **Milestone:** M6 – Extractions & chaining
- **Labels:** `area/ext`, `type/feature`
- **Requirements:** EXT-021, EXT-022, EXT-023
- **Depends on:** T-34
- **Description:** When an extraction yields several nodes during a send operation, pause the operation, show the matches, continue with the selected value and cache it.
- **Acceptance criteria:**
  - Cancelling the selection aborts the send operation without side effects on the cache.

#### T-36 Retry on 401 and chain display

- **Milestone:** M6 – Extractions & chaining
- **Labels:** `area/ext`, `type/feature`
- **Requirements:** EXT-019, EXT-020
- **Depends on:** T-31, T-34
- **Description:** Implement retry on 401 for extractions and the display of the automatically executed requests of each send operation.
- **Acceptance criteria:**
  - The display lists every automatically executed request with status and duration.

### Open questions

- Where the automatically executed requests of a send operation are displayed (EXT-020), for example as its own tab next to body, headers, metrics and effective request, or as a compact list below the status line.
- Whether cycles (EXT-012) are detected in the whole dependency graph or only in the part that has to be executed because no valid value is cached.
- How retry on 401 for OAuth 2.0 (AUTH-012) and for extractions (EXT-019) work together, so that a request is repeated at most once.
- Until chaining exists, a template referencing an extraction cannot be resolved, and sending refuses it with a message.

## Packaging version

For now, `packaging/arch/PKGBUILD` and `packaging/debian/build-deb.sh` take the version by hand (the PKGBUILD as `pkgver`, the script as argument), at the maintainer's request. The goal stays as documented: the version comes from `git describe --tags` (PLAT-015, ARCHITECTURE §7 and §10, T-59). Both files still have to be switched over; SPECS and ARCHITECTURE are not to be adapted to the interim state.
