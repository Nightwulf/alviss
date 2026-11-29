# Rules

Rules for everyone working on Alviss, human or agent.

## 0. Precedence

- Where the maintainer provides instructions for agents, those instructions take precedence over this document.
- If a conflict cannot reasonably be resolved, ask the maintainer.

## 1. Language

- All repository content is written in English: code, comments, documentation and tickets.

## 2. Specification

- `SPECS.md` is authoritative. A change in behavior requires a change of `SPECS.md` first.
- Requirement IDs are never reused. A withdrawn requirement keeps its ID and is marked *withdrawn*.
- Tickets and tests reference requirement IDs.
- Tests reference IDs through subtest names, not through comments, for example `t.Run("TPL-003/substituted value is not re-evaluated", …)`.

## 3. Go code

**Layout**
- `main.go` lives in the repository root. There is no `cmd/` directory.
- Packages are directories directly in the repository root. There is no `internal/` directory.

**Comments**
- Doc comments follow godoc conventions: the package comment above the `package` line, doc comments directly at the declaration, starting with the identifier, written in full sentences.
- Comments are concise. Code is not explained in prose.
- When patching code, existing comments are left unchanged.
- Tests need no comments.

**Declaration order**
- In code files: consts and vars, structs, `New…` functions, methods, functions.
- In test files: consts and vars, test functions, helpers.

**Errors**
- Errors are compared with `errors.Is`, never with `==`.

**Dependencies**
- Only the Go standard library and `golang.org/x/…` are used. Any other dependency requires the maintainer's explicit approval. Approved so far: `go.yaml.in/yaml/v3`.

**Checks**
- `gofmt` and `go vet` report nothing, and `go test ./...` passes.

## 4. C++ bridge

- The bridge contains no domain logic, only view code.
- The bridge defines no own signals or slots, so no moc is required. Connections use lambdas.
- Ownership of every value crossing the bridge is documented at the function declaration.
- The threading rules in `docs/ARCHITECTURE.md` are mandatory.

## 5. Security

- The repository never contains real credentials, tokens or personal data. Test fixtures use obviously fake values.

## 6. Workflow

- Every change starts from a ticket.
- Commits, branches and merges are made exclusively by the maintainer.
- Diffs are minimal and contain only the changes the ticket requires.

## 7. Rules for agents

In addition to all rules above:

- Read `SPECS.md`, `docs/ARCHITECTURE.md`, `docs/GLOSSARY.md` and this document before starting work.
- If context is missing, ask instead of guessing or using placeholders.
- Never commit, push, create branches or open pull requests. Leave all changes uncommitted in the working tree for review.
- Never modify `SPECS.md`, `docs/NON_GOALS.md` or this document without an explicit instruction.
- Never add dependencies.
- Access only this repository.

## 8. Licensing

- The project is licensed under GPL-3.0-only, as stated in `LICENSE` in the repository root, which covers all source code and other material in the repository.
- Source files carry no license headers.

## 9. User interface text

- The user interface is in English.
- Every user-visible string in C++ is wrapped in `QCoreApplication::translate("<context>", "…")`, so that it can later be extracted with `lupdate`.
- Every user-visible string in Go passes through the translation function of package `i18n`. For now it returns the text unchanged.
- User-visible text is never built by concatenation. Placeholders are used instead, so that translations can change the word order.

## 10. Definition of done

A ticket is done when all of the following hold:

- The acceptance criteria of the ticket are met.
- Every listed requirement that can be tested automatically is covered by a test whose subtest name starts with the requirement ID (section 2).
- Requirements concerning only the user interface have been verified manually by the maintainer.
- `gofmt` and `go vet` report nothing, and `go test ./...` passes (section 3).
- The CI run of the resulting commit succeeds.
- The changes follow this document, `docs/ARCHITECTURE.md` and `SPECS.md`, and contain only what the ticket requires (section 6).