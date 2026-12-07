# gqaci.bashlimits.invalid

## What it flags

The bash-limits gate could not reach a verdict: the allowlist is missing, malformed or written by
another measurer, git could not be read, the base ref does not resolve or has no allowlist while the
list has entries, or the `[bash_limits]` configuration is invalid.

## Why

A gate that cannot judge never passes: silence would read as success.

## How to fix correctly

Read the message. A missing allowlist: run `go-qa bash-limits --seed` once and commit it. A measurer
mismatch: run `go-qa bash-limits --remeasure` in the commit that changes the measurer. A base without
an allowlist: the base must be a commit that already has one (an empty allowlist passes against a base
that lacks it, so the commit introducing the file works). An unresolved base: set `bash_limits.base`
to a ref that exists, and fetch enough history.

## Suppression

Not suppressible.
