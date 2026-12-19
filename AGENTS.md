# AGENTS.md

Instructions for AI coding agents working on this project. These rules are
mandatory and take precedence over general conventions.

## 1. Go code style

- Write idiomatic Go for all Go parts of this project: follow
  [Effective Go](https://go.dev/doc/effective_go), the
  [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments) and
  standard `gofmt`/`go vet` conventions.
- The only exceptions are the rules defined in this document (see especially
  section 3 on naming). Where this document conflicts with common Go
  conventions, this document wins.

## 2. Dependencies

- Use as few external dependencies as possible. Prefer the Go standard
  library.
- **Never add an external dependency without asking first.** Explain why it is
  needed and which alternatives (including a standard-library solution) were
  considered, then wait for explicit approval.
- If an external dependency is necessary, prefer packages from
  `golang.org/x/...` over third-party modules.

## 3. Variable naming

- Do **not** follow the usual Go habit of very short (often single-letter)
  variable names.
- Instead, use the **shortest name that is still clearly readable**.
- Examples:
  - `idx` instead of `i` for an index
  - `num` instead of `n` for a count/number
  - `err` remains fine (it is already readable)
  - `req` / `resp` instead of `r` / `w` where appropriate
  - `ctx` remains fine
- This applies to local variables, loop variables, function parameters and
  method receivers alike — avoid single-letter names in general.
- The rule covers self-defined names only. Names that Go idiom prescribes
  stay as they are, for example `t *testing.T`, `b *testing.B` and
  `m *testing.M`.

## 4. Git is off-limits

- **You must not perform any git operation that changes the repository or its
  remotes.** This includes, but is not limited to: `commit`, `add`, `rm`,
  `mv`, `checkout`, `switch`, `restore`, `reset`, `revert`, `merge`,
  `rebase`, `cherry-pick`, `stash`, `tag`, `branch` (create/delete/rename),
  `push`, `pull`, `fetch`, `clean`, and any change to git configuration or
  hooks.
- Allowed are **read-only** operations only, to inspect the current state of
  the repository and older versions, e.g. `git status`, `git log`,
  `git diff`, `git show`, `git reflog`.
- The same applies to any git hosting tools/integrations (e.g. creating
  branches, commits, pull requests or releases remotely): do not use them to
  change anything.

## 5. When to start implementing

- **Never start implementing on your own initiative.** Implementation begins
  only when the user explicitly says so.
- Until then, limit yourself to reading, analysing, discussing, answering
  questions and proposing plans.

## 6. File system and network access

- Access only the directories of this repository and the scratch directory
  `/tmp/claude`. Do not read or write anywhere else on the file system,
  including system directories, the home directory and other temporary
  directories.
- `/tmp/claude` may be created when needed and used freely for temporary
  files.
- Do not access the network.
- If a task seems to require anything outside this repository, ask first and
  name the exact source (local path or URL). Proceed only after explicit
  approval, and only for that source.
- **Before every single action, without exception, check whether it could
  change files outside this repository and `/tmp/claude`** on the local file
  system. This includes files the action changes through a program it
  starts, for example a test or Alviss itself writing the settings, state,
  log or retained responses of the user.
- If an action could change such files, do not perform it as it is. Either
  find an alternative that keeps the changes inside this repository and
  `/tmp/claude`, for example by pointing `HOME`, `XDG_CONFIG_HOME` and
  `XDG_STATE_HOME` to `/tmp/claude`, or ask the user first.
- Not affected are the caches and bookkeeping of the tools themselves, such
  as the Go build and module caches, and `~/.claude`. Remote services such as
  Gitea are not local files and are not covered by this rule.

## 7. Project rules

- The rules in [docs/RULES.md](docs/RULES.md) are mandatory as well. Read
  them before every implementation, in particular the rules on comments.
- Existing code is no precedent: where it contradicts these rules, follow
  the rules, also in the code you touch.
