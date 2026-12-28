# Project stages and resolvers

A project's own defences and runners belong to its Toolchain as much as the bundled ones
(TOOLING-SPEC 5.3): a command no built-in tool covers (another language's formatter or linter, a lint
library's own suite, a check that a generated file is fresh) is declared as a `[[stage]]` in
`qa/go-qa.toml` and runs in the phase it names. A stage is listed by `go-qa tools`, selected with
`-t <name>`, documented under its name, and, when it reports findings, subject to the project
record like any other defence.

```toml
[[stage]]
name = "shellcheck"                       # `-t` name and listed identifier
phase = "detectors"                       # format | detectors | runners
says = "ShellCheck over every shell script"
fix = "Quote expansions and check every status"
command = ["shellcheck", "{files}"]       # a whole run; {files} is one argument per file
files_command = ["shellcheck", "{files}"] # a subset run (-p); without it, command runs
files = ["**/*.sh"]                       # globs from the root choosing the files
shebangs = ["bash", "sh"]                 # or files whose #! line names one of these
exclude = ["vendor/**"]
dir = "web"                               # working directory, relative to the root
output = "findings"                       # status (the exit code) | findings (JSON on stdout)
rules = ["node", "scan.js", "--rules"]    # prints the rules the stage reports, as JSON
when = "full"                             # always (default) | full: never in a diff-mode run
docs_only = true                          # also runs, whole, when only documentation changed

[[resolver]]
matches = "SC[0-9]*"                      # a glob over identifiers
text = "See the ShellCheck wiki page for {id}."
```

`name`, `phase`, `says`, `fix` and `command` are required. Unknown keys are rejected. The name is an
identifier (letters, digits, `-`, `_`, `.`), unique, not the name of a built-in tool, and outside the
`gqaci.` namespace that belongs to the toolchain's own identifiers.

`command`, `files_command` and `rules` are argument vectors, started without a shell. The program
is the first element: a bare name is found on the search path, and a path (`./scripts/lint.sh`) is
taken relative to `dir`. A shell is a program like any other, so `["bash", "-c", "..."]` runs; the
command is the project's own committed configuration.

## Phases and order

Within a phase the built-in tools run first, in catalogue order, then the stages in declared order.
A failed format or detector stage stops the run before the first runner, like any other
(TOOLING-SPEC 4.5). A stage always runs on a default run, except a `when = "full"` stage in diff mode
(see "Full runs only"); there is no `[tools]` switch for it, and `-t <name>` runs only it.

## Full runs only

`when = "full"` keeps a stage out of every diff-mode run (`go-qa run --changed`, narrowed or
widened), where it is skipped and the summary says why; a full run, in CI or on a laptop, runs it
as usual. It is for the expensive stages that do not belong in fast local iteration: a build for
every target platform, a vet under each build tag, a forced test run. `-t <name>` with `--changed`
still skips it. The default, `when = "always"`, runs the stage in every run.

`docs_only = true` also runs the stage, whole, in a run for a change that touched only
documentation (`go-qa run --docs-only`, which adds the built-in documentation checks). That run has
no Go scope, so a `docs_only` stage takes no `{files}` and the configuration is refused naming the
stage if it does. `--docs-only` picks the tools itself and cannot be combined with `-t` or
`--changed`.

A stage whose `command` or `files_command` is `go test` with a flag that makes go rerun tests the
test cache already holds (`-count`, with any value, or `-shuffle`, also as `-test.count` or
`-test.shuffle` after `-args`) is rejected unless it says `when = "full"`: forcing a rerun is the
job of a full run, never of every iteration. The check reads `go test ...`, `go -C <dir> test ...`
and either behind `env NAME=value ...`, whose `GOFLAGS` it reads too. It reads the argument vector
only: `go test` started through a shell or a script is not seen. A `GOFLAGS` in go-qa's own
environment is judged by the `test` step itself (docs/runners.md).

## Uncached tests

`cache = false` makes go-qa add `-count=1` right after the `test` word of the stage's `go test`
command (`command` and `files_command` both), so the stage never passes from Go's test cache. Use it
for a test that guards the tree's shape: the cache can pass it after a file is added to a directory
it lists, and a clean runner then fails it. Unlike a raw `-count`, it keeps the stage in every mode,
diff runs included. It is a configuration error on a command that is not `go test` (read as above:
`go test ...`, `go -C <dir> test ...`, either behind `env NAME=value ...`). The raw `-count` and
`-shuffle` flags stay refused outside `when = "full"`. The default, `cache = true`, changes nothing.

## Files

`{files}` must be a whole argument; it expands to one argument per chosen file, relative to `dir`
when one is set. Files are chosen from the project root by the `files` globs (`**` matches any number
of directories) or by `shebangs` (the interpreter of the `#!` line, looking through `env`), minus
`exclude`. Inside a git work tree the candidates are the tracked and untracked files that
`.gitignore` does not ignore; elsewhere every file outside `.git`. Symbolic links are never chosen.
A stage whose command takes `{files}` and finds none is skipped, and the run summary says so; it
is never run with nothing to check. A stage that selects files is declared with `files` or
`shebangs`, or the configuration is rejected.

With `-p <path>` the run is limited to that scope: the chosen files are those inside it, and
`files_command` runs instead of `command` when the stage has one. A stage with no `files_command`
runs whole.

## What the built-in steps judge

Inside a git work tree a built-in step judges what git would publish, never a git-ignored
directory. A module with no ignored Go source runs as it always did (`./...`, the whole module).
Where some Go source is ignored (a downloaded Go distribution, scratch code):

- `fmt` is given the Go files git would publish, and `suppression` skips the ignored entries;
- `golangci`, `analyzers`, `build`, `test`, `coverage`, `deadcode` and `vuln` are given the module's
  packages without the ignored ones, so a directory that does not even compile cannot fail them; a
  sharded test run (`--shard`) deals out, and counts coverage over, the same packages;
- `mod` judges `go mod tidy` on a copy of the files git would publish, because `go mod tidy` takes
  no package patterns and would otherwise let an ignored directory's imports change `go.mod`.

Outside a git work tree every file counts. A missing `git` is an error, never a reason to judge the
ignored files.

## Output

- `status` (default): the exit code decides, and what the command printed is shown.
- `findings`: the command prints a JSON list on stdout and exits 0 or 1:
  `[{"file": "src/a.ts", "line": 4, "rule": "web-rule", "message": "...", "note": "..."}]`
  (`column` and `note` optional, `file` relative to `dir`, no other keys). go-qa applies the project
  record (`covers = "findings"` exceptions for the stage's rule ids and paths) and prints what remains
  compiler-style. A stage that exits with another code, prints text that is not that list, or exits 1
  while reporting nothing did not do its job and fails; none of these is a pass. On a run over the
  whole project, a findings exception for a rule the stage's `rules` command prints and that licensed
  nothing is `gqaci.record.stale`.

## Rules, documentation, resolvers

`rules` is a command printing `[{"id": "...", "description": "...", "doc": "..."}]` (`doc` optional)
for the rules the stage reports. The command failing, or printing something else, is an error, never
an empty list.

An identifier resolves, in order, to a project page in `docs_dir`, the stage of that name (its `says`,
`fix` and command), the `doc` a stage's rules command ships for that rule, a bundled page, the
documentation of a registered analyzer, and the first `[[resolver]]` whose glob matches, with `{id}`
replaced. `go-qa docs-check` and the `docs` detector require each stage name and each rule a stage
prints to resolve (`gqaci.docs.dangling`), and a page for either is not an orphan.

## Recorded gaps (TOOLING-SPEC 9.2)

- `go-qa rules` lists stages and their rules (`docs/enumeration.md`), but the docs detector still
  enumerates them itself rather than from the listing.
- A findings exception whose rule no defence reports is not yet rejected as invalid for stage rules;
  only the unused-exception check above applies.
- A `status` stage with no `files_command` and no `{files}` runs over the whole project under
  `-p`, and its output is shown unscoped: a subset run is not honoured for that stage
  (DETECTOR-SPEC 5.2, TOOLING-SPEC 4.4).
- A `findings` stage with no `rules` command never has its findings exceptions checked for
  staleness, because the list of rule ids is empty.
- A `findings` stage is judged with the record even when the record is invalid; the run still fails
  through the `record` tool, so this is not a pass.
- A `findings` file may leave the stage's `dir` (`../shared/b.ts`) as long as it stays inside the
  project root.
- Stage commands run with the environment go-qa was started in; a stage's `dir` selects the working
  directory only, and a per-directory toolchain is the stage's own business.
