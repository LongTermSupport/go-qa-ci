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

A path is seen when it is written out from the package's directory (`"../x"`, or a `Join` whose
leading arguments are string literals starting `".."`), or built with `Join` or `+` on a base whose
value the package's test files give: a constant, a variable, or what a function returns.

A base found while the test runs, from `os.Getwd`, `runtime.Caller`, `filepath.Abs(".")` or a
search built on one of them, cannot be followed. A package whose tests build a path on one is
reported once, until a declaration names the package. The check cannot tell whether that
declaration is complete. A package that reads anywhere in the module can declare
`files = ["**"]`.

Not seen: a path from the environment or from a method or another package's function, a file a
script reads in turn, and a file of the package's own directory named in a literal without `..`.
Declare those by hand. A written path that is a symbolic link is not reported, nor are the paths of a test file that build
tags exclude or of a helper in a file that is not `_test.go`. The summary of a `--changed` run names
the changed files that no package is known to read.

## Suppression

An exception in the project record with `covers = "findings"`.
