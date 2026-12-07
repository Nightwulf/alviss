![Alviss-Logo](media/alviss-logo.jpg)

# Alviss

A native desktop client for REST and RESTful APIs, built with Go and Qt 6. Alviss runs entirely on your machine: no account, no cloud, no subscription. A workspace is a single JSON file that you can keep under version control; secrets never go into it.

The name comes from Alvíss, the "all-wise" dwarf of the Old Norse poem *Alvíssmál*, who knows what everything is called in every world. Alviss, too, speaks to many worlds, one API at a time.

![Alviss with the DummyJSON API: a request using a chain as authentication, and its response](media/screenshot.png)

## Installation

Ready-made packages for Arch Linux and Debian/Ubuntu are attached to the [releases](https://github.com/nightwulf/alviss/releases). To build Alviss yourself, you need Go 1.27, a C++17 compiler, pkg-config and Qt 6 (Qt Widgets).

**Arch Linux**

```
git archive --prefix=alviss/ -o packaging/arch/alviss-1.0.0.tar.gz HEAD
cd packaging/arch
makepkg -si
```

The version in the file name must match `pkgver` in the PKGBUILD.

**Debian / Ubuntu**

In an Ubuntu 26.04 system with Go 1.27, `build-essential`, `pkg-config` and `qt6-base-dev`:

```
packaging/debian/build-deb.sh 1.0.0
sudo apt install ../alviss_1.0.0_amd64.deb
```

**macOS (Apple Silicon)**

```
brew install go qt pkgconf
go build -ldflags "-X main.version=1.0.0" .
./alviss
```

## Structure

A **workspace** contains **APIs**. An API contains **requests** and, where needed, **chains**. Values in requests can use templates: `{{env.name}}` for a variable of the active environment and `{{secret.name}}` for a secret, which Alviss keeps in the system's secret store (Secret Service or Keychain) or in an encrypted vault file, never in the workspace.

## Environments

Environments belong to an API, not to the whole workspace, so every API has its own set, such as *local*, *test* and *prod*. They are edited by selecting the API in the tree; the active one is chosen in the selector above the tree.

Every API has a **base environment**. Its values, headers and base URL apply wherever the active environment does not define its own.

A request only holds its **path**, such as `/users/42`. Alviss builds the URL from the base URL of the active environment and that path, so switching the environment sends the same request to another server. A complete URL in the path, such as one of a separate token server, is sent as it is. A base URL entered without scheme is completed with `http://` for local hosts and private addresses and with `https://` otherwise.

## Chains

A chain sends requests of an API one after another and carries values from the responses into later requests. It does not contain requests of its own; it refers to requests of its API, which stay usable on their own.

- Create a chain with *Workspace → New chain…* and drag requests from the API onto it. The order in the chain is the order of execution.
- An **action** takes one value from the response of a request (a JSONPath, a header or the status) and puts it into a later request (a JSONPath into its JSON body, a query parameter or a header), optionally through a template such as `Bearer {{value}}`.
- The quickest way to create an action: select a request below the chain (or in the list of a chain run) and send it, place the cursor on a value in its response and choose *Use as action source* from the context menu. Then select a later request below the same chain, place the cursor on the target value in its JSON body and choose *Use as action target*.
- *Run chain* sends all requests in order without changing the stored requests. It stops at the first error or status of 400 or higher and can be restarted from there.

A chain can also serve as **authentication**. Choose the type *Chain* in the *Auth* tab of a request or an API, select the chain and give the JSONPath of the token in the response of its last request (by default `$.access_token`). Send it as bearer token, as a header with any name or as a query parameter. Alviss runs the chain only when no valid token is available; it recognizes the expiry from fields such as `expires_in` or `expires_at` and from the claim `exp` of a JWT.

## Responses

JSON and XML responses are always shown formatted, with line numbers and fold markers in the margin:

- **Click** a fold marker to collapse or expand that object, array or element.
- **Right-click** a fold marker to collapse or expand all regions on the same level, for example every entry of a list at once. Right-click the outermost marker to collapse the whole response.

The status line below the response shows the **JSONPath** of the value at the cursor, in the form Alviss also accepts wherever it expects a JSONPath. Alviss supports a subset of JSONPath (RFC 9535) without filter expressions.

*Edit → Find…* searches the response as plain text, as regular expression or by JSONPath.

## Import

*File → Import* brings in existing collections, into the open workspace or, without one, into a new workspace:

- **Insomnia** v4 JSON exports: every top-level folder becomes an API.
- **OpenAPI** 3.0 and 3.1 documents in JSON or YAML: one API with a request per operation and an environment per server.
- **Bruno** collections in the OpenCollection YAML format, as single file or ZIP archive.

Whatever cannot be converted is listed after the import.

## License

GPL-3.0-only, see [LICENSE](LICENSE).
