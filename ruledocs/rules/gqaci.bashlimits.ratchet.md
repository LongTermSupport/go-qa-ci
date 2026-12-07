# gqaci.bashlimits.ratchet

## What it flags

The bash-limits allowlist grew against the base ref: a record raised, an entry added, an entry for a
file that lives on dropped without being ported, a measurement that went backwards, or an entry for an
exempt or non-bash file that cannot simply leave.

## Why

The allowlist is a ratchet: it holds the files already over a limit at the size they had, and only
ever moves down. A list that can grow is a list that licenses new debt.

## How to fix correctly

Cut the file back to its recorded size or below, or port it to Go and delete it. Then lower the record
with `go-qa bash-limits --update`, which lowers records and drops entries that are within limits or
whose file is gone, and never raises one. Keep an entry for a file that still exists; to retire an
entry, bring the file within the limits first.

## Limits

When the measurer changes (the gate's own version rises), `go-qa bash-limits --remeasure` rewrites
every record once, in the commit that changes it; that is the only time a record may rise.

## Suppression

Not suppressible.
