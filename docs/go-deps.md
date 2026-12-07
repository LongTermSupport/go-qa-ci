# The go-deps detector

The `go-deps` tool holds each Go module's `go.mod` to a dependency allowlist: every module it requires
is named in a file the project keeps, with the reason the project needs it. A new dependency is then a
decision someone wrote down in the same change, not a side effect of an import.

The tool is **off by default**, because a gate that fails every repository without an allowlist cannot
be on for all of them. Switch it on with `go_deps = true` under `[tools]`; `go-qa run -t go-deps` runs
it without that.

## Configuration

```toml
[tools]
go_deps = true

[go_deps]
allowlist = "go-deps.allowlist"   # relative to each Go module's directory
```

The allowlist is read from beside each module's `go.mod` (the root module and every entry of
`modules`), so a repository with several modules keeps one list per module. A missing or unreadable
file is `gqaci.godeps.invalid`, never a pass.

## The allowlist

One row per line, fields separated by a tab; `#` starts a comment line and blank lines are ignored.

```
module	golang.org/x/mod	Parses go.mod and judges pseudo-versions.
pseudo	example.com/forked	Pinned to a commit: upstream has no tag with the fix (issue 123).
replace	example.com/lib	Replaced by ../lib while both change together.
keepout	example.com/heavy	./internal/core	Nothing under ./internal/core may reach it.
```

| Kind      | Fields                              | Licenses                                                              |
| --------- | ----------------------------------- | --------------------------------------------------------------------- |
| `module`  | module, reason                      | a required module (direct or indirect)                                |
| `pseudo`  | module, reason                      | a requirement at a pseudo-version (a commit, not a tag)               |
| `replace` | module, reason                      | a `replace` directive for the module                                  |
| `keepout` | module, package `./dir`, reason     | nothing: it forbids the package's dependency closure from reaching it |

A `keepout` row needs a `module` row for the same module, and its package is a directory of the
module (`./dir`). The reason is required on every row.

## The findings

| Identifier                | Meaning                                                                                  |
| ------------------------- | ---------------------------------------------------------------------------------------- |
| `gqaci.godeps.unlisted`   | `go.mod` requires a module no `module` row names                                         |
| `gqaci.godeps.pseudo`     | a requirement is a pseudo-version and no `pseudo` row names the module                   |
| `gqaci.godeps.replace`    | `go.mod` replaces a module and no `replace` row names it                                 |
| `gqaci.godeps.stale`      | an allowlist row names a module `go.mod` no longer requires (printed at the row's line)  |
| `gqaci.godeps.keepout`    | the package's dependency closure (`go list -deps`) reaches a module a `keepout` row bars |
| `gqaci.godeps.invalid`    | the allowlist is missing, unreadable or does not parse, or `go.mod` cannot be judged     |

None of these can be licensed by a record exception: the allowlist is the record of the decision, and
a row without a reason does not parse. Each finding's page says how to fix it correctly
(`go-qa rule-doc gqaci.godeps.unlisted`).

## Diff mode

`go.mod` and its allowlist belong to the project, not to a package, so `go-qa run --changed` does not
narrow the tool to changed packages; it judges each module a changed path falls in.
