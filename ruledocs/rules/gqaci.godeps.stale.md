# gqaci.godeps.stale

## What it flags

A dependency allowlist row (`module`, `pseudo` or `replace`) whose module `go.mod` no longer requires,
or no longer requires at a pseudo-version, or no longer replaces.

## Why

An allowlist that keeps rows nothing needs stops being a record of decisions: it licenses a dependency
that can come back unreviewed, and hides which rows still matter.

## How to fix correctly

Delete the row. After removing a dependency, run `go mod tidy` and delete its rows, including the
`pseudo` and `replace` rows that went with it.

## Limits

A `keepout` row is not judged for staleness: it must stay while its module row stays.

## Suppression

Not suppressible. Delete the row.
