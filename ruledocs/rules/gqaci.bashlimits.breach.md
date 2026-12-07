# gqaci.bashlimits.breach

## What it flags

A bash file over a small-helper limit that the ratchet allowlist does not hold: more than 60 code
lines, 90 statements or 4 functions, an associative array, an interactive UI (`fzf`, `select`, a
menu), or data parsing past one `jq` call. Test code, vendored code and the files `[bash_limits]`
exempts are not judged.

## Why

Bash that grows past a small helper becomes a program with no types, no unit tests and failures that
pass silently. The limits keep tooling in a language the gate can test.

## How to fix correctly

Write the tool in Go and delete the bash file. If it must stay bash, cut it back within every limit
the finding names: move logic into a Go command it calls, drop the data structure, drop the UI. Do
not add an allowlist entry for a new file: the allowlist only shrinks, and a new entry fails
`gqaci.bashlimits.ratchet`.

## Limits

Files exempted in `[[bash_limits.exempt]]` are not measured; each exemption states its reason in the
configuration.

## Suppression

Not suppressible. Port the file or bring it within the limits.
