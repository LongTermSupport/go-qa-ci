# gqaci.godeps.replace

## What it flags

A `replace` directive in `go.mod` whose module has no `replace` row on the dependency allowlist.

## Why

A replace sends a dependency to code the module proxy and `go.sum` do not vouch for, and a replace
to a local path breaks every other module that requires this one. It is sometimes right (a fork
carrying a fix, a local checkout during a split) and must say so.

## How to fix correctly

Remove the directive and require the real module version. If the replacement is intended, add a
`replace` row saying why and when it goes:

```
replace<TAB>example.com/lib<TAB>Our fork carries the fix until upstream tags it.
```

## Limits

Only `go.mod` is read. A `replace` in a `go.work` file is not.

## Suppression

Not suppressible. Remove the directive or give the row its reason.
