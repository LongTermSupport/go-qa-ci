# gqaci.godeps.keepout

## What it flags

A package that `go list -deps` shows reaching a module an allowlist `keepout` row keeps out of it,
directly or through a shared package.

## Why

Some modules belong in one command and not another: a terminal UI library has no business in a
small daemon, a cgo module breaks a static build. A `keepout` row states the boundary, and the gate
holds it through every shared package, which a code review of one import cannot.

## How to fix correctly

Cut the import path: move the code that needs the module out of the shared package, or give the
package an interface its caller satisfies. Do not delete the keepout row to make the gate pass: that
is a change of the boundary, and a decision to record.

## Limits

The package is judged as `go list -deps` sees it for the host's build constraints.

## Suppression

Not suppressible. Fix the dependency path.
