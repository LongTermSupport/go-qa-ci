# gqaci.testreads.stale

## What it flags

A `[[test.reads]]` declaration with a `files` pattern that matches no file of the project, or a
`packages` entry that names no package. A symbolic link git would publish counts as a file. Reported by the `analyzers` step on a run over the whole
project.

## Why

A declaration whose file or package has moved selects nothing, and says that it does.

## How to fix correctly

Change the entry to the file or package as it is named now, or delete it if no test reads the file any more.

## Suppression

An exception in the project record with `covers = "findings"`.
