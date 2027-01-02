# gqaci.testreads.undeclared

## What it flags

A test file that writes out a relative path to a file or directory of the project outside its
package, `"../x"` or `filepath.Join("..", "x")`, with no `[[test.reads]]` declaration that covers
it; or that opens or walks a directory above its package (`os.DirFS`, `os.OpenRoot`,
`filepath.Walk`, `filepath.WalkDir`), with no declaration naming the package. Reported by the
`analyzers` step.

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
value the module gives: a constant, a variable (also one set in `init` or `TestMain`), or what a
function returns, in the package or in a package of the module it imports.

`os.DirFS`, `os.OpenRoot`, `filepath.Walk` and `filepath.WalkDir` on a directory above the
package, written out or on a followed base, read everything below it: the finding asks for a
declaration of that tree, `**` for the whole project. Any declaration naming the package answers
it, as it does for a base found at run time; one that does not cover the tree is a list kept by
hand, and the `note[testreads]` line names the package.

A base found while the test runs, from `os.Getwd`, `runtime.Caller`, `filepath.Abs(".")` or a
search built on one of them, cannot be followed. A function returning a string that calls or hands
on one of these, itself or through what it calls, gives such a base. `os.Getwd` after a change to a
temporary directory does not, where the function makes the change itself or calls a helper that
always makes it and changes nothing back before it returns (a restore in `t.Cleanup` runs later).
A change made in a subtest, a function written at the call of `Run` or held by a name given to
it and not also called by that name, counts only to the end of that subtest.
A closure's parameter is that closure's own: it holds what the closure assigns to it, and what a
call passes to it is not followed. A package whose tests build a path on such a base is
reported once, until a declaration names the package. The check cannot tell whether that
declaration is complete. Each package that rests on one is named, with its patterns, in a
`note[testreads]` line that fails nothing: by the `analyzers` step, and on a `run --changed` in
the run's summary. A package that reads anywhere in the module can declare
`files = ["**"]`.

Not seen: a base found while the test runs and passed to one of those four calls as it is, with
nothing joined to it; a change of the working directory into `testdata` or another directory of
the project, after which a relative directory is still read from the package's own; a change to
a temporary directory made in `TestMain`, which is taken into account in `TestMain` itself only,
so that one of those calls on a relative directory elsewhere is still reported;
a path from the environment, from a method or from a package outside the module, a read
inside a helper of another package or of a file that is not `_test.go`, a file a script reads in
turn, and a file of the package's own directory named in a literal without `..`.
Declare those by hand. A written path through a symbolic link is reported as the file or
directory it leads to; one leading out of the project or to what git ignores is not reported,
since no commit changes it, and a link inside a directory a test reads is not followed. The paths of a
test file that build tags exclude, and of a helper in a file that is not `_test.go`, are not seen. The summary of a `--changed` run names
the changed files that no package is known to read.

## Suppression

An exception in the project record with `covers = "findings"`.
