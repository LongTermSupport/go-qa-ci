# gqaci.bashlimits.masked

## What it flags

An assignment whose exit status does not carry the failure of a command substitution it contains:
`local x=$(cmd)`, `export x=$(cmd)`, `declare x=$(cmd)`, or one statement assigning several
substitutions, where bash reports only the last status (or the declaration's own).

## Why

`set -e`, `if` and `||` then see success after a failed read, and the script carries on with an empty
value. This is a defect rule, not a size limit: it judges every bash file that is not unjudged,
exempt or not, and has no allowlist.

## How to fix correctly

Give each substitution a plain assignment of its own, then declare or export separately:

```bash
x=$(cmd)
local x   # or: export x
```

## Suppression

Not suppressible.
