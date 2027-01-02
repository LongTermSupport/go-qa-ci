# go-qa-ci

<img src="assets/favicon/qa-favicon.png" alt="" width="96">

One QA entry point for any Go module, built for the Defence Before Fix (DBF) method
(https://defence-before-fix.github.io/): bespoke rules on Go's type information and syntax,
blocking enforcement through a single command, offline rule documentation, a project record for
every exception, and an enumerable list of active defences. It is a generic toolchain: it knows
nothing of the projects that use it, and a project adapts it through `qa/go-qa.toml`, a project
record, its own analyzers and ast-grep rules, and its own stages.

Status: early. go-qa-ci **does not claim conformance** to the DBF Tooling Specification. The two
levels of TOOLING-SPEC 9.1 (the project, and the Toolchain it ships) are graded separately in
[docs/CONFORMANCE.md](docs/CONFORMANCE.md), clause by clause against method 1.1.0, detector 1.0.0
and toolchain 0.2.0, and every known gap is recorded in the machine-readable declaration
[defence-before-fix.toml](defence-before-fix.toml) (TOOLING-SPEC 9.2); a test keeps the two in
step. The repository is private until the checklist in
[docs/PUBLICATION-CHECKLIST.md](docs/PUBLICATION-CHECKLIST.md) has been run. Licence: MIT
([LICENSE](LICENSE)).

## What it runs

`go-qa run` executes three phases in a fixed order. Every detector runs so one invocation reports
all static findings; any format or detector failure stops the run before the first runner. A tool
that is switched off does not run (`go-qa tools` shows it as disabled) and a step with no engine
fails as not implemented; neither counts as a pass. Within a phase the built-in tools run first, then the project's own stages (see
"Project stages").

| Phase     | Tool (`-t` name) | What                                                                                                                                                                                |
| --------- | ---------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| format    | `fmt`            | the formatters of the golangci-lint configuration (`gofumpt`, `goimports`); fixes locally, `--no-fix` checks                                                                        |
| detectors | `record`         | project record validation and anti-bloat policy (`gqaci.record.invalid`, `.budget`, `.ratchet`, `.expired`, `.stale`)                                                               |
|           | `suppression`    | every route that silences a defence without a record entry (`gqaci.suppression.unrecorded`), and every golangci-lint exclusion rule (`gqaci.suppression.exclusion-rule`) |
|           | `summary`        | agent summary freshness (`gqaci.summary.stale`)                                                                                                                                     |
|           | `docs`           | every listed identifier resolves to documentation (`gqaci.docs.dangling`), every page documents a listed identifier (`gqaci.docs.orphan`)                                           |
|           | `ci`             | the project's CI workflows: a setup-go cache keyed on no file (`gqaci.ci.setup-go-cache`), a place naming another go-qa-ci commit (`gqaci.ci.pin-sites`)                            |
|           | `ast-grep`       | syntactic rules: the project's `sgconfig.yml` rules, then the bundled `gqaci.ast.*` pack; every project rule has an id (`gqaci.rules.unnamed`) and a proof (`gqaci.rules.untested`) |
|           | `golangci`       | golangci-lint over a strict bundled baseline; every finding prints its linter (and check code)                                                                                      |
|           | `analyzers`      | `go/analysis` analyzers through `go vet -vettool`: the 9 bundled analyzers (docs/analyzers.md) and the project's own driver; every finding prints its analyzer name                 |
|           | `deadcode`       | functions unreachable from every `main` function and test (modules with a `main` package)                                                                                           |
|           | `go-deps`        | off by default: every module `go.mod` requires is on a dependency allowlist with its reason (`gqaci.godeps.unlisted`, `.pseudo`, `.replace`, `.stale`, `.keepout`, `.invalid`; docs/go-deps.md) |
|           | `bash-limits`    | off by default: every bash file is held to small-helper limits (60 code lines, 90 statements, 4 functions, no associative arrays, no interactive UI, no data parsing past one `jq`) with a ratchet allowlist that only shrinks; `gqaci.bashlimits.*`, docs/bash-limits.md |
| runners   | `vuln`           | govulncheck, symbol-level                                                                                                                                                           |
|           | `mod`            | `go mod tidy -diff`, `vendor/` against `go mod vendor`, then `go mod verify`                                                                                                        |
|           | `build`          | `go build -o /dev/null ./...`: every package, for the host GOOS/GOARCH and default tags, compiled without its tests     |
|           | `test`           | `go test -race ./...`; a local run is answered from Go's test cache where nothing changed; a CI run (`--ci`), `--no-cache` or `test.cache = false` adds `-shuffle=on -count=1` (docs/runners.md) |
|           | `coverage`       | statement coverage with a threshold                                                                                                                                                 |
|           | `mutants`        | gremlins (`off`, `diff` against a base, or `full`)                                                                                                                                  |

Options: `-t <tool or stage>` (repeatable), `-p <path>` (repeatable; a file or a directory under
the root; one file is enough), `--ci` (also implied by a `CI` variable that is set and not `false`
or `0`: autofix, then fail if the working tree changed, and rerun every test uncached and shuffled,
since a CI run is the gate; local runs stay cached), `--no-fix` (only check formatting),
`--fail-fast` (stop at the first failure of any kind), `--changed [--base <ref>]` (diff mode, see
below), `--no-cache` (rerun every test, uncached and shuffled, for this local run, as a CI run
always does). An unknown `-t` name lists the known ones.
Exit codes: 0 success, 1 a defence or tool failed, 2 usage or configuration error. A pinned tool that cannot be
installed or found is an error, never a skipped check.

Global flags: `--root DIR` (default: the directory of the active `go.work`, else of the enclosing
`go.mod`) and `--config FILE` (default `qa/go-qa.toml`, relative to the root).

### Sharding the tests across CI jobs

A slow test step can be split over parallel jobs and its coverage judged once afterwards:

```sh
# in each of N parallel jobs (I from 1 to N), after the other steps have run elsewhere
go-qa run -t test --shard I/N --coverage-out cover/
# in a final job, with every shard's cover/ files downloaded into one directory
go-qa run -t coverage --merge-coverage cover/
```

`--shard I/N` tests every `N`th package of the sorted `go list ./...` starting at the `I`th, under
`-race`, and counts statements across the whole module so the profiles add up; it leaves
`<module>.<I>of<N>.cover` in `--coverage-out`. The coverage step is skipped in a shard.
`--merge-coverage DIR` skips the test step, merges the profiles of each module and judges
`coverage.fail_under_statements` over the merge; a missing shard, or profiles that disagree on `N`,
fail it. Packages are dealt by position, not by time, so a shard can be slower than another.
`--shard` needs `-t test` and `--merge-coverage` needs `-t coverage`. A shard deletes its own old profile before it runs, so a failed shard leaves none. Both run on the whole project: neither combines with `--changed` or `-p`.

### Diff mode

`go-qa run --changed [--base <ref>] [--also-packages <dir>,...]` is for fast local iteration. The
full run stays the gate: run it before every push, and in CI. `--changed` cannot be combined with
`-p`, and `--base` and `--also-packages` need `--changed`.

The changed set is the files changed against `HEAD` plus the untracked files that are not
ignored; with `--base <ref>` it is the files changed since the merge base of `<ref>` and `HEAD`,
plus the working tree (so a committed change on a branch is covered).

| Defences                                                                  | In diff mode                                                                                                                             |
| ------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| per-package engines: `golangci`, `analyzers`, `build`, `test`, `coverage` | run on the packages containing a changed `.go` file and on the packages that import them, directly or not, within the module (`go list`) |
| `deadcode`, `mutants` (whole-program)                                     | run as configured when any package is affected                                                                                           |
| file-scoped: `fmt`, `suppression`, `ast-grep`, stages that take `{files}` | run on the changed files only (`fmt` on the changed `.go` files)                                                                         |
| repo-wide: `record`, `docs`, `summary`                                    | always run, over the whole project                                                                                                       |
| `test`, `coverage` (narrowed)                                             | the changed packages run under `-race`; their importers' tests run without it, so an unchanged importer is answered from the test cache. A race only an importer's tests exercise is missed here and caught by the full or CI run |
| `coverage` (narrowed)                                                     | counts the statements of the changed packages only; importers are tested, not counted, so the result can differ from the full run's     |
| project stages with `when = "full"`                                       | never run (a cross-build, a vet per build tag); see docs/stages.md                                                                       |
| `vuln`, `mod` (whole-module)                                              | run as configured when any package is affected (a changed Go file can start calling a vulnerable function or import an unlisted module)  |

A changed file under a `testdata` directory runs the tests of the package that owns the directory
(not its importers); a changed file a package embeds (`go:embed`) runs that package and its
importers. Any other non-Go file selects no package.

A change the diff cannot see (a file outside the root that a package's tests read, such as a script
a parity test runs) is named by the caller: `--also-packages <dir>,...` (repeatable) runs those
packages and their importers as if they had changed. Each entry is a root-relative package
directory (`./` optional), or a directory ending in `/...` for every package at or below it; an
entry that names no package is a usage error, so a stale name never quietly runs nothing. Their
statements did not change, so coverage does not count them, and their tests run without `-race`.
The scope line counts them: `scope: 1 changed file, 2 named packages; packages: ...`.

A test that reads a file of another directory is declared once in the configuration, as
`[[test.reads]]` (Configuration): a changed file that matches runs its packages and their
importers. The `analyzers` step reports a relative path a test writes out that leaves its package
and is not declared (`gqaci.testreads.undeclared`), and a declaration that names nothing
(`gqaci.testreads.stale`). A path on a base the package gives a value is followed. Tests that build
a path on a base found at run time, such as the working directory, are reported once per package
until a declaration names it; `files = ["**"]` runs it on any change. A file a script reads in turn
is not seen: declare it by hand. The summary of a narrowed run names the
changed files that no package is known to read.

A change to `go.mod`, `go.sum`, `go.work`, the tool lock, a golangci configuration, the project
record, the configuration file or a rule source widens the run to everything, and the summary says
why. A rule source is whatever the configuration names: `sgconfig.yml`, its rule and test
directories, `docs_dir`, and the files the analyzer driver is built from (not its tests or fixtures). Nothing is widened by its directory name alone. So does a changed `.go` file whose package no longer exists. With no changed files the
run says so, skips what is scoped, runs the repo-wide defences and exits 0 if they pass. Because
the scope is narrower, the checks that need a whole-project view (a record exception that
licensed nothing is stale) do not speak in a narrowed run. The run summary opens with the mode
and the scope:

```text
go-qa summary:
mode: changed (files changed against HEAD, plus untracked files that are not ignored)
scope: 1 changed file; packages: ./leaf, ./mid
```

Diff mode makes no claim of conformance on its own: it narrows the work, and a green narrowed run
says nothing about the packages it did not run.

### Further modules

A repository may hold more than one Go module: list each one below the root, a `go.work` member too,
under `modules` in `qa/go-qa.toml` (a relative path holding a `go.mod`). The tools that work per module
(`golangci`, `analyzers`, `vuln`, `mod`, `build`, `test`, `coverage`, `mutants`) then run once for each.
A module with Go in it that is not listed fails the `mod` step
(`gqaci.mod.unlisted`); one that no step is to check goes under `modules_left_out` with its reason.

Other commands, none of which run a defence:

| Command                                                  | What                                                                                                                                                                        |
| -------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `go-qa tools`                                            | the tool catalogue in execution order, with phase and enabled or disabled                                                                                                   |
| `go-qa install-tools [--check] [--print-path] [tool...]` | install the pinned external tools (see "Installing"); needs no module                                                                                                       |
| `go-qa secret-scan [--range <revisions>\|--all]`         | scan commits for credentials before a push; exit 1 on a finding, 2 when the scan did not run (docs/secret-scan-range.md)                                                    |
| `go-qa bash-limits [--update]`                           | lower the bash-limits ratchet allowlist; `--seed` writes the first one, `--remeasure` rewrites it after a measurer change (docs/bash-limits.md) |
| `go-qa rules [--json]`                                   | every active defence, derived from the configuration, with its identifier, one-line statement and documentation route; also the record and its budget (docs/enumeration.md) |
| `go-qa rule-doc <id>`                                    | the page for an identifier, offline; exit 1 when it is dangling                                                                                                             |
| `go-qa docs-check`                                       | the docs detector: dangling identifiers, orphan pages, malformed bundled pages                                                                                              |
| `go-qa record check`                                     | validate the project record and its policy; findings are `gqaci.record.invalid`, `.budget`, `.expired` and `.ratchet`                                                       |
| `go-qa record prune <number>...`                         | remove the exceptions numbered as `record list` shows them, and lower the ratchet to what remains                                                                           |
| `go-qa record list [--json]`                             | every exception with its justification, enumerated like the defences                                                                                                        |
| `go-qa record explain <rule or number>`                  | one exception (or every exception for a rule) in full                                                                                                                       |
| `go-qa summary [--check]`                                | write the generated defence region into `[summary] file`; `--check` fails as `gqaci.summary.stale` when it is out of date                                                   |
| `go-qa --version`                                        | the version                                                                                                                                                                 |

## Writing rules

Write each rule against the richest layer that can express it, and give it an identifier, a page
and a red proof.

1. A `golang.org/x/tools/go/analysis` analyzer, for anything that needs types, scope or flow. The
   project keeps its analyzers in a small `main` package (a driver) and names it in
   `[analyzers] driver` (and, when it lives in a nested module so that its dependencies stay out of
   the project's own `go.mod`, `[analyzers] module`); go-qa runs it through `go vet -vettool`, prints each finding under the
   analyzer name and applies the project record. Prove each analyzer with `analysistest` against a
   `testdata` fixture. See [docs/analyzers.md](docs/analyzers.md).
2. An ast-grep rule, for a cheap single-file syntactic check, in the project's `sgconfig.yml` rule
   directories. Every rule needs an `id` and a test case with `valid` and `invalid` code. See
   [docs/astgrep.md](docs/astgrep.md), including how to write a Go call pattern.
3. Configuration of golangci-lint, for a check an existing linter already makes. A check runs on
   all code, or is off for all code (a linter in `linters.disable`, or a rule in its linter's own
   switch-off list) with a one-line reason beside it; that needs no record entry. Do not switch a
   linter off in a comment: a suppression is a record entry (see "Project record"), and a path or
   text exclusion rule is never licensed.

Each identifier a defence prints resolves offline: `go-qa rule-doc <id>` prints the page for it,
and `go-qa docs-check` fails when a built-in, stage, stage rule or project ast-grep rule has no page,
or a page documents none of those, an analyzer of the project's own vet driver or a project record
rule. Golangci-lint linters and the bundled `gqaci.ast.*` rules are not enumerated by it (a recorded gap, 4.2). Project pages
live in `docs_dir` (default `docs/defences`, one `<identifier>.md` each) and must state the correct
construction, not only the prohibition. See [docs/defences.md](docs/defences.md).

## Project stages

A command no built-in tool covers (another language's linter, a check that a checked-in output is
fresh) is declared as a `[[stage]]` in `qa/go-qa.toml` and runs in the phase it names; it is listed
by `go-qa tools` and `go-qa rules`, selected with `-t <name>`, documented under its name, and
subject to the project record like any other defence. `[[resolver]]` maps a glob of identifiers to
documentation text. Both are empty by default; the fields, the `{files}` expansion and the
`status` and `findings` outputs are in [docs/stages.md](docs/stages.md).

## Project record

The project record, `qa/record.toml`, is the only place an exception to a defence is decided. go-qa
loads it itself. Every exception carries a written justification that names the hazard accepted and
the scope, and a generic one ("needed for now", "legacy", "TODO") is rejected by a documented
check; the check cannot verify the sentence is true, which is the Owner's judgement.
`go-qa record list` enumerates the record like the defences. An exception licenses either a
suppression written in the source or configuration (`covers = "suppressions"`) or the findings of
a detector at a path (`covers = "findings"`). The `suppression` tool fails the routes that
silence a defence without such an entry; the routes it does not see are recorded as gaps in
[docs/suppression.md](docs/suppression.md). The format, the exact justification rules and the
`gqaci.record.*` findings are in [docs/record.md](docs/record.md) and
[docs/suppression.md](docs/suppression.md).

### Anti-bloat controls

A record is kept small by policy: `max_total`, `max_per_rule`, `max_policy`, a review deadline
(`max_review_days`, tightened by the trust tier of whoever wrote the entry), a ratchet that fails
when the number of entries rises without a decider's signature, and `go-qa record prune`. The
defaults are in "Configuration" and the mechanics in [docs/record.md](docs/record.md).

## Configuration

`qa/go-qa.toml` (optional; unknown keys, and keys spelt in another case, are rejected with exit
code 2 and the key named; record caps and review horizons cannot be negative; `--config` may be
a path inside the root, relative or absolute). These are the defaults, and a test keeps this listing equal to the built-in values:

```toml
record = "qa/record.toml"    # shorthand for [record] path, with the defaults below
docs_dir = "docs/defences"
scan_exclude = []            # globs excluded from the source scans
modules = []                 # further Go modules (own go.mod), go.work members too
# [[modules_left_out]]       # modules no step is to check; any other unlisted module fails `mod`
# path = "fixtures/*"        # a glob on module directories
# reason = "projects the tests build"

[summary]
# file = "AGENTS.md"         # agent-loaded file that receives the generated region; unset = off
fix_headings = ["How to fix correctly"]

[tools]                      # explicit `-t` requests override these switches
fmt = true
record = true
suppression = true
summary = true
docs = true
ci = true
ast_grep = true
golangci = true
analyzers = true
deadcode = true
vuln = true
mod = true
build = true
test = true
coverage = true
mutants = true
go_deps = false              # opt in: see [go_deps] and docs/go-deps.md
bash_limits = false           # opt in: see [bash_limits] and docs/bash-limits.md

[ast_grep]
bundled = true               # run the bundled gqaci.ast.* pack beside the project's own rules

[go_deps]
allowlist = "go-deps.allowlist"  # the dependency allowlist, relative to each Go module's directory

[bash_limits]
allowlist = "qa/bash-limits.allowlist"  # the ratchet allowlist, relative to the root
base = ""                    # ref the allowlist is compared with; empty = merge-base with origin's default branch
# [[bash_limits.exempt]]     # kinds of file the limits do not judge
# pattern = "tests/"         # a path, or a directory when it ends in /
# reason = "test suites"
# tests = true               # test code: its allowlist row may be dropped where the file stands
# unjudged = false           # vendored or daemon-owned bash that no rule of the gate judges
# [[bash_limits.daemon_owned]]  # a file a hooks daemon overwrites on every upgrade; proven by an upgrade commit
# path = ".claude/init.sh"
# reason = "deployed by the hooks daemon"

[analyzers]
# driver = "./internal/qa/vetdriver"  # your analyzer driver package; unset = go-qa is the vet tool
# module = "qa"                       # the nested module (own go.mod) holding the driver; unset = the root module

[coverage]
fail_under_statements = 80   # percent of statements covered, 0 to 100
per_package = false          # true: also judge each package on its own tests against the same threshold (one more go test run)

[test]
cache = true                 # local runs: the test cache answers unchanged tests; false (or --no-cache, or --ci) reruns all, shuffled
timeout = ""                 # go test -timeout for the test and coverage steps, a Go duration ("30m"); empty keeps go's 10m
package_parallelism = 0      # go test -p (packages at once) for the test and coverage steps; 0 keeps go's default (GOMAXPROCS)
test_parallelism = 0         # go test -parallel (tests of one package at once); 0 keeps go's default
slow_packages = "report"     # a package whose tests take over a third of the go test limit: report prints it, block fails the run
# Files outside a package that its tests read, so that run --changed runs it when they change
# (Diff mode). One table for each group:
# [[test.reads]]
# files = ["scripts/*.bash"]      # path patterns from the root; ** for any depth
# packages = ["tests/scripts"]    # package directories from the root; /... for every package below

[mutants]
mode = "off"                 # off | diff | full
base = "origin/main"         # the ref diff mode hands to gremlins --diff
threshold_efficacy = 100     # percent of mutants the tests must kill, 0 to 100
workers = 0                  # mutants gremlins tests at once; 0 keeps its default, one per CPU
```

The record policy can be a `[record]` table instead of the `record = "..."` shorthand:

```toml
[record]
path = "qa/record.toml"
max_total = 10               # entries in the record
max_per_rule = 3             # entries for one rule id
max_policy = 0               # broad entries marked policy = true; at most max_per_rule
max_review_days = 180        # longest decided_on to review_by gap for any tier
deciders = []                # people who sign the ratchet, human entries and co-signs
history_base = "origin/main" # merge base for raise detection, besides HEAD

[record.trust]
models = {}                  # model id prefix -> high | medium | low

[record.trust.human]         # each tier: max_review_days and max_count; unset = record-wide cap
[record.trust.high]
max_review_days = 90
[record.trust.medium]
max_review_days = 30
max_count = 3
[record.trust.low]
max_review_days = 14
max_count = 1

# [[record.trust.cosign]]    # rule categories that need a configured decider below min_tier
# rules = ["errcheck::*"]
# min_tier = "high"
```

Paths in the file (`record`, `docs_dir`, `summary.file`, `modules`) must be relative and stay
inside the root; each `modules` entry must hold a `go.mod`; `analyzers.driver` is a package of the
module written like `./internal/qa/driver`, and `analyzers.module` (a relative directory holding a
`go.mod`) says which module that is when the rules live in a nested one. `[[stage]]` and `[[resolver]]` are described in
[docs/stages.md](docs/stages.md).

## Installing

Two commands are the whole setup. Pin an exact commit or tag of this repository (none is
published yet):

```bash
go install github.com/LongTermSupport/go-qa-ci/cmd/go-qa@<commit-or-tag>
go-qa run
```

go-qa carries the [tools.lock](tools.lock) it was built with: golangci-lint, ast-grep, gitleaks,
actionlint, deadcode, govulncheck and gremlins, each at an exact version. The first `go-qa run`
installs the pinned tools the selected steps need into a directory go-qa manages and runs them
from there; nothing is put on `PATH` by hand, and a copy of a tool found elsewhere on `PATH` is
never used in place of the pinned one (the pinned directories are put first on `PATH` for the run,
so the tests the gate starts find the same copies).

To have the tools ready before the first run, for example in a container image build (needs only
the go-qa binary, the Go toolchain for the three Go tools, and network access):

```bash
go-qa install-tools
```

`go-qa install-tools [--check] [--print-path] [tool...]` installs the named tools, or every pinned
tool; it fetches nothing for a tool that is already installed. `--check` installs nothing and exits
1 naming the tools that are missing. `--print-path` prints the directory of each tool, one per
line, for a CI step that must put them on `PATH` (`go-qa install-tools --print-path >> "$GITHUB_PATH"`).

The tools live under `$GOQA_TOOLS_DIR`, else `<user cache directory>/go-qa/tools`, as
`<name>/<version>+<os>-<arch>/<name>`, so two versions, or two architectures sharing one cache
directory, never overwrite each other. Every release archive
(golangci-lint, ast-grep, gitleaks, actionlint) is verified against the sha256 pinned in
`tools.lock` before it is unpacked, never against a checksum file published beside it, and a
release tool with no pinned sha256 is refused; the Go tools (deadcode, govulncheck, gremlins) are
built with `go install <package>@<version>`, verified by the Go checksum database. A tool is built
in a scratch directory and renamed into place, so a failed download, checksum, extraction or build
leaves nothing that looks installed. Release archives are pinned for linux/amd64 and linux/arm64 (a sha256 for each, in `[checksums]`
and `[checksums.linux_arm64]`); on another platform installing a release tool fails naming the
platforms. `go-qa install-tools` with no names, and a `go-qa run` whose steps need a release tool,
therefore fail there; a run whose steps need only Go tools works. The Go
toolchain itself is the one the project's `go.mod` requires.

This repository's CI installs its tools with `scripts/install-tools.sh`, a thin call of
`go-qa install-tools` built from the checkout, then runs `go-qa run --ci` over itself (job
`self-gate`).

## Adopting go-qa-ci in a new repository

A repository takes the whole pipeline (go-qa on amd64 and arm64, a cross build, public safety, a
signed release) by calling the reusable workflows of this repository
(`.github/workflows/reusable-*.yml`). [docs/consumer-starter.md](docs/consumer-starter.md) lists the
exact files to add. `.github/workflows/consumer-proof.yml` runs each gate green on a fixture
consumer and red on a planted defect.

## Public-safety guard

This repository must stay safe to publish. Two scans guard it:

- `scripts/public-safety-scan.sh` checks the tree, staged changes, commit messages, the whole history
  (diffs, messages, identities, tag messages, ref names) or arbitrary text against a denylist
  supplied from outside the repository (`GQACI_DENYLIST=/path` or `git config gqaci.denylist /path`).
  The format is in [docs/denylist.example](docs/denylist.example). Findings print a line number,
  never the term.
  - **History skip (off by default, owner-approved).** `GQACI_HISTORY_SKIP_COMMITS` (in the reusable
    workflow: the `history-skip-commits` input) lists full 40-hex shas, one `<sha> # why` per line,
    whose patch `--history` and `--range` do not read (so a branch that carries a listed old commit
    into its range passes on the list). Their messages and identities, and every other commit,
    are still scanned; no path, term or ref is ever exempted; the scan prints each skipped sha. A
    short or malformed line, a duplicate or a sha not in history fails the scan, and the list is
    refused for any mode but `--history` and `--range`. Feed the input from an Actions variable an admin sets,
    never from a file in the change under test. `history-skip-commits-file` may name a readable
    record of the list in the checkout; when that file exists it must match the list exactly, so
    editing the file alone cannot widen the exemption. The secret scan (`scripts/secret-scan.sh`)
    has no skip, so a listed commit that trips a secret rule still fails there. Limit: a change can still edit the caller
    workflow to feed another value, no weaker than dropping the scan, so protect the workflow
    files with branch protection and code owners.
- `scripts/secret-scan.sh` runs gitleaks over the history, staged changes or tree, with no
  suppression route. Scan your own unpushed range before the first push:
  [docs/secret-scan-range.md](docs/secret-scan-range.md).

Enable the hooks with `git config core.hooksPath .githooks`. The CI workflow
(`.github/workflows/public-safety.yml`) runs both scans. The denylist scan takes its list from the
`GQACI_DENYLIST` repository secret; without it the job warns and passes. The scan judges a change
by what it ADDS: the tree, and `scripts/public-safety-scan.sh --range BASE..HEAD` over the commits
a pull request adds (its commits not in the base) or a push adds (the pushed range), so an old leak
in another ref does not block unrelated work. A weekly (or manual) run audits every ref with
`--history`; red there is the report (in this repository it also opens one issue that points at the
run), and no change waits on it. The reusable workflow does the same for a consumer; add
`on: schedule` to the caller to get the weekly audit; without it an old leak elsewhere is never
reported, which is what choosing this mode means. A merge group is read as its base..head, and a
shallow checkout, or a push whose old tip is unknown and already inside the default branch, is
refused rather than read short. The secret scan still covers the whole history. `--history` remains
the pre-publication audit. The pre-publication audit is
[docs/PUBLICATION-CHECKLIST.md](docs/PUBLICATION-CHECKLIST.md).
