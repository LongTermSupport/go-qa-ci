# gqaci.bashlimits.stale

## What it flags

An allowlist row that no longer matches its file: the file is gone, is now within every limit, is
under its record (so the record should be tightened), or is daemon-owned and so exempt.

## Why

A row above the file's real size lets the file grow back unnoticed; a row for a file that is gone or
within limits hides which entries still matter.

## How to fix correctly

Run `go-qa bash-limits --update` and commit the rewritten allowlist. It lowers each record to the
current measurement and drops rows whose file is gone or within limits.

## Suppression

Not suppressible.
