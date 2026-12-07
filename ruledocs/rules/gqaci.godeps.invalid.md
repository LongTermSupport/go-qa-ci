# gqaci.godeps.invalid

## What it flags

The dependency allowlist is missing, cannot be parsed (a row that is not `kind<TAB>module<TAB>reason`,
an unknown kind, a duplicate row, a keepout with no module row or a bad package), or `go.mod` cannot
be read.

## Why

A gate that could not read its input has reached no verdict. It fails rather than passing a module it
did not judge.

## How to fix correctly

Create or repair the allowlist at the path `[go_deps] allowlist` names (default `go-deps.allowlist`
beside `go.mod`). One row per line, tab-separated, `#` for comments:

```
# kind<TAB>module<TAB>reason; keepout adds the package: keepout<TAB>module<TAB>./cmd/small<TAB>reason
module<TAB>example.com/lib<TAB>Why the project needs it.
```

The finding names the line of the row it could not read.

## Limits

Only the allowlist and `go.mod` of each module the configuration covers are read.

## Suppression

Not suppressible.
