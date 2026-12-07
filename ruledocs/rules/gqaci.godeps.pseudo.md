# gqaci.godeps.pseudo

## What it flags

A module `go.mod` requires at a pseudo-version (an untagged commit, `v0.0.0-<time>-<hash>`) that has
no `pseudo` row on the dependency allowlist.

## Why

A tag is a release its author stands behind and a proxy keeps. An untagged commit can move with the
branch it came from, has had no release review and gives no changelog to read. Requiring one is a
decision to say aloud.

## How to fix correctly

Require a tagged release (`go get example.com/lib@v1.2.3`, then `go mod tidy`). If no tag will do,
add a `pseudo` row beside the module's `module` row, saying why none will:

```
pseudo<TAB>example.com/lib<TAB>The fix we need is on main and not yet tagged; revisit at the next release.
```

## Limits

Only `go.mod` is read.

## Suppression

Not suppressible. Fix the requirement or give the row its reason.
