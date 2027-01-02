# gqaci.testreads.undeclared

## What it flags

A test file that writes out a relative path to a file or directory of the project outside its
package, `"../x"` or `filepath.Join("..", "x")`, with no `[[test.reads]]` declaration that covers
it. Reported by the `analyzers` step.

## Why

`go-qa run --changed` selects packages from the files that changed. It cannot tell from the diff
that a test reads a file of another directory, so a change of that file alone would not run it.

## How to fix correctly

Add the declaration the finding names to the go-qa configuration, or move the file under the package's `testdata`.

```toml
[[test.reads]]
files = ["scripts/*.bash"]
packages = ["tests/scripts"]
```

A changed file that matches runs those packages and their importers. `files` are path patterns
from the project root (`**` for any depth); a directory is covered by a pattern ending `/**`.
`packages` are directories from the root, `/...` for every package below one.

## Limits

Only a path written out is seen. One built at run time, from a root the test looks for, from the
environment, or a script that reads further files, is not: declare those by hand. The summary of a
`--changed` run names the changed files that no package is known to read.

## Suppression

An exception in the project record with `covers = "findings"`.
