# gqaci.godeps.unlisted

## What it flags

A module `go.mod` requires, directly or indirectly, that the dependency allowlist (`go-deps.allowlist`
by default, `[go_deps] allowlist`) has no `module` row for.

## Why

Every dependency is code the project runs and trusts. An allowlist makes adding one a decision that
names its reason and who needs it, and shows up in review, instead of a `go get` that slips through.

## How to fix correctly

Decide whether the module is needed. If it is, add one row to the allowlist, tab-separated, saying why
and who needs it (a module pulled in by another one names the module that requires it):

```
module<TAB>example.com/lib<TAB>Parses the config files (the config package).
```

If it is not, drop the requirement and run `go mod tidy`. Do not list a module to make the gate pass.

## Limits

Only `go.mod` is read: the versions in `go.sum` and the build list are not. Use `go mod tidy` and the
`mod` tool for those.

## Suppression

Not licensed by a record entry for a module you can drop. List the module with its reason.
