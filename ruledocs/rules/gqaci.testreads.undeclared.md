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

Only a path written out from the package's directory is seen: `"../x"`, or a `Join` whose leading
arguments are string literals starting `".."`. `filepath.Join(root, "x")` is not seen, whether
`root` is a variable or a constant, nor is a path from the environment, a file a script reads in
turn, or a file of the package's own directory named without `..`: declare those by hand. A written path that is a symbolic link is not reported, nor are the paths of a test file that build
tags exclude or of a helper in a file that is not `_test.go`. The summary of a `--changed` run names
the changed files that no package is known to read.

## Suppression

An exception in the project record with `covers = "findings"`.
