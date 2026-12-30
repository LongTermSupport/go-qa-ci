# gqaci.mod.unlisted

## What it flags

A `go.mod` below the root, in a module holding Go, that is not listed under `modules`, not used by
a `go.work` and not left out under `modules_left_out`, whether or not the file parses. Submodules
and other checkouts inside the project are not judged.

## Why

No per-module step reads such a module: it is not linted, vetted, built, tested or checked for
vulnerabilities, and the run passes all the same.

## How to fix correctly

List the module's directory under `modules` in `qa/go-qa.toml`. Only where no step is to check it,
such as projects the tests build, add a `[[modules_left_out]]` entry with a `path` glob and the
`reason`.

## Suppression

Not suppressible in the record. Leave the module out in the configuration, with its reason.
