# Runners and the deadcode detector

The runners execute code or audit dependencies, after every format and detector step has passed
(TOOLING-SPEC 4.5). They stop at the first failing runner, so a failing `test` keeps `coverage`
and `mutants` from running. Each runs once per Go module the configuration covers (the root module
and `modules`). `go-qa run` installs the pinned `govulncheck`, `deadcode` and `gremlins` it needs
(see "Installing" in the README) and runs those copies; a tool that cannot be installed or found is
an error, never a skipped check.

| Tool                  | Command                                                                                               | Fails when                                                                         |
| --------------------- | ----------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| `vuln`                | `govulncheck -format json -test ./...`                                                                | the code calls a vulnerable symbol the record does not license                     |
| `mod`                 | `go mod tidy -diff`, then `go mod verify`                                                             | `go.mod` or `go.sum` is not tidy, a dependency does not match its recorded hash, or `vendor/` is not what go writes; a listed module that a `go.work` uses may import its siblings without a `replace` |
| `build`               | `go build -o /dev/null ./...` (read-only, see below)                                                | a package does not compile without its test files (see below)                      |
| `test`                | `go test -race [-covermode=atomic -coverprofile] ./...` (cacheable; see "Test cache")                 | a test fails or the code does not build                                            |
| `coverage`            | the `test` run's own `-covermode=atomic -coverpkg=./... -coverprofile`, read by `go tool cover -func` | statement coverage is below `coverage.fail_under_statements`                       |
| `mutants`             | `gremlins unleash --config <generated>` (diff mode adds `--diff <base>`)                              | the tests kill fewer than `mutants.threshold_efficacy` percent of the mutants      |
| `deadcode` (detector) | `deadcode -test -json ./...`                                                                          | a function is unreachable from every `main` function and test                      |

## Build

`go vet`, `go test` and golangci-lint load a package together with its `_test.go` files, so a
production file that calls a helper defined only in a test file passes all three while
`go build ./...` fails. The `build` runner compiles every package without its tests and fails with
the compiler's own output (which names the package), printed as `error[build]: <module>: ...`. It
runs in the module directory under the caller's workspace and `GOFLAGS` (tags set with `go env -w`
count), as every other runner does. It compiles every package that builds for the host GOOS/GOARCH
and the default build tags; a file excluded by a constraint is not compiled, and non-main
packages are not linked. It judges and never changes: `-o /dev/null` leaves no binary of a `main`
package in the module, and any `-mod` flag of the caller's `GOFLAGS` is dropped, so the go command
uses `vendor/` when it exists (and fails a package missing from it) and `-mod=readonly`
otherwise: `go.mod` and `go.sum` are never rewritten and nothing is fetched. It runs once for the
root module and once for each module under `modules`.
A missing `go` binary is an error, never a skip.

In diff mode (`run --changed`) it builds the changed packages and their importers, like `test`,
because the importer is the package that stops compiling when a changed package loses an exported
symbol. A test-only package among them (one with no production file, which `go build` refuses
when it is named although `./...` skips it) is left out, since it has nothing to build and its test
files are compiled by `test`; a named package that does not load still fails. A change to `go.mod` widens the run to every package; with no changed Go package it is
skipped, saying so. Build output is cached by the Go build cache, so building everything would be
cheap too; the narrowed set keeps it consistent with the other per-package engines.

## Test cache

A test whose inputs did not change has nothing new to say, so `test` and `coverage` let Go's test
cache answer it instead of running it again. go reuses a passing result only when the test binary
is the same (the package, every dependency, the Go version, the build flags such as `-race` and
`-coverpkg`) and every flag is one it caches (`-coverprofile`, `-run`, `-short`, `-timeout`, `-v`
and a few more, listed by `go help test`); the coverage flags are among them, so a measured run is
cached too. A failing result is never cached.

**CI runs are forced; local runs are cached.** A CI run (`--ci`, or a `CI` variable that is set and
not `false` or `0`) reruns every test, uncached and in random order: `-shuffle=on -count=1`. It is
the gate a protected branch moves on, so it keeps random order, which finds a test that depends on
another's leftovers. go treats `-shuffle` as uncacheable, so a cached run cannot be shuffled: a
local run is cached and in source order. `--no-cache` (one run) or `test.cache = false` (every run)
forces a local run the same way, for a nightly or release run that wants a fresh verdict.

**A longer timeout for a heavy suite.** `go test` kills a package that runs past 10 minutes.
`test.timeout = "30m"` (a Go duration) is passed as `-timeout` to every `go test` invocation of the
test and coverage steps; empty keeps Go's default. A value that is not a positive duration is a
configuration error.

**Fewer packages at once on a loaded machine.** `test.package_parallelism = 4` is passed as `-p 4`
and `test.test_parallelism` as `-parallel`, to every `go test` invocation of the test and coverage
steps and each shard. 0 keeps Go's default (GOMAXPROCS). They are on the command line, so they win
over a `-p` in `GOFLAGS`. A negative value is a configuration error. Changing `package_parallelism`
keeps cached results; changing `test_parallelism` reruns once, because go keys its cache on
`-parallel`.

**A package near the limit.** A package whose tests take a large share of the `go test` limit passes
on a fast machine and panics on a slow or loaded one, and the panic names only the test that was
running, not the package's total. The test and coverage steps compare each package's time, the one
the slowest-packages report already prints, with a third of the limit in effect (`test.timeout`,
else Go's 600 s) and name each package over it: `note[test]: <package> took 241.5s, 40% of the 600s
limit (go's default): over a third of it`. A third, because the same package ran in 132 s and 241 s
alone and hit 600 s inside a loaded gate: the share leaves room for a load factor of about 2.5.
`test.slow_packages = "report"` (the default) only prints; `"block"` fails the run, naming the
package, the number and the two ways out: split the package, or raise `test.timeout` with the
reason beside it. Wall time moves with load, so read the number over several runs before blocking.
Any other value is a configuration error. A `-timeout` set only in `GOFLAGS` or the environment is
not read, so set `test.timeout` for the share to follow the limit `go test` really uses.
When the limit does run out, the failure names the package and says that the limit covers all its
tests together, not only the one `go test` names.

A cached run fails, naming the flag, when `GOFLAGS` (including what `go env -w` set) holds `-count`
or `-shuffle`: the run would claim the cache and silently not use it.

Every run, forced or not, fails the same way when `GOFLAGS` holds a flag that leaves tests unrun
while `go test` still passes: `-run`, `-skip`, `-short`, `-list`, `-n`, `-c`, `-exec` or
`-overlay`. The
`build` and analyzer runs pass `-n=false`, so a `-n` there cannot make them do nothing.

What the cache sees, and what it cannot:

- It sees the files a test opens with the `os` package inside the module, and the environment
  variables it reads with `os.Getenv` and its kin: when one changes, the test runs again.
- It does not see a file outside the module, a network service, the clock, a program the test
  starts (its own inputs), or anything read in a way go does not record (a file opened by a child
  process, a value read by cgo). A test whose result can change through one of those is not
  cacheable as written.

A test makes itself cacheable by keeping its inputs where go looks: fixtures under `testdata/`,
configuration through environment variables, a fake clock, a fake in place of the network. A test
that cannot (an integration test against a live service) belongs in a project stage with
`when = "full"` that runs it with `-count=1`, so it reruns in full runs and stays out of diff mode
(docs/stages.md).

A test that guards the tree's shape (it lists directories of other packages and fails for a file
missing from a table) can pass from the cache while a clean runner fails it. The built-in `test`
step keeps the cache, so put such a test in a project stage with `cache = false`: go-qa adds
`-count=1` itself and the stage runs in every mode (docs/stages.md).

In a narrowed diff-mode run the race detector is spent on the changed packages only: their
importers' tests run too, since a change can break them, but without `-race`, which would rebuild
every importer for the race detector even where its result is cached. Coverage still counts what
the importers' tests reach in the changed packages. A full or widened run tests every package under
`-race`.

What a narrowed run gives up for that: a data race that only an importer's tests exercise is not
reported. That covers a race in the importer's own code, and a race in the changed code that the
changed package's own tests never reach but an importer's tests do. Those tests still run and must
pass; only the race detector is off for them. The full run, and every CI run, test every package
under `-race` and catch such a race; a green `--changed` run says nothing about it.

## Identifiers

- `vuln` prints each finding under the advisory identifier (`GO-YYYY-NNNN`). Scanning is at symbol
  level: a vulnerability in a dependency, or in an imported but never called package, is not a
  finding, because reachability decides. The location is the call site in the module, and an
  advisory reached from two files is two findings, so a record exception (`covers = "findings"`)
  scoped to one file licenses the advisory in that file only; on a run over the whole
  project an exception for an advisory that is no longer reported fails as `gqaci.record.stale`.
- `deadcode` prints findings under `deadcode` and the record licenses them by that name and path.
  It applies only to a module that has a `main` package; for a library it is skipped, saying so,
  and the `unused` linter in the golangci baseline is the defence there.
- `mod`, `build`, `test`, `coverage` and `mutants` print `error[mod]`, `error[build]`, `error[test]`, `error[coverage]` and
  `error[mutants]` with the module and the tool's own output. They are verdicts on a whole module,
  not findings in a file, so the project record has no exception for them.

## Mutation testing

`mutants.mode` is `off` (the default: the step is skipped, saying so), `diff` or `full`. The
`gremlins unleash` flags used are `--diff <ref>` (verified against gremlins v0.6.0, whose help
reads "diff branch or commit") and `--config <file>`. Without a threshold gremlins exits 0
whatever survives, so `threshold_efficacy` (default 100: every mutant that was run must be killed)
is what makes the step able to fail.

The threshold is passed in a generated configuration file, not as `--threshold-efficacy`:
gremlins v0.6.0 ignores that flag (its flag value reaches the comparison as a string and reads as
0, so no gate applies and a run with 0% efficacy exits 0), but honours `unleash.threshold.efficacy`
from a configuration file. gremlins fails when efficacy is at or below the threshold and treats 0
as no gate, so the file holds `threshold_efficacy` less 0.0001: a run at exactly the threshold
passes, one below it fails. A test with a real gremlins run (it fails when gremlins is not
installed, as every test needing a pinned tool does) proves the gate; the fakes in the other tests only prove the exit code is honoured.

`mutants.workers` bounds how many mutants gremlins tests at once, written as `unleash.workers` in
the same file (0, the default, writes nothing and leaves gremlins' own default of one worker per
CPU). On a small or loaded machine a lower value keeps mutants from timing out, which gremlins
counts as not killed. There is no upper bound: a very large value makes that many workers. It is
the only bound gremlins offers: it has no setting for the `-p` of the `go test` it starts, and its
`test-cpu` setting is passed to `go test` as the single argument `-cpu N`. Do not use it: in a
real v0.6.0 run it made every mutant read as killed, even with a test that asserts nothing (issue
86).

## Recorded gaps (TOOLING-SPEC 9.2)

- Advisory identifiers and `deadcode` have no bundled page, so `go-qa rule-doc GO-...` and
  `go-qa rule-doc deadcode` report them as dangling until their explain routes join the
  resolution order (see `docs/defences.md`).
- `vuln` does not reach a call into a module that only tests in the package they test import:
  `govulncheck -test` drops those test files' imports
  ([golang/go#80601](https://github.com/golang/go/issues/80601)), and reports nothing for the
  module. A module that the package itself or an external `_test` package imports too is reached,
  as is the standard library. `internal/runners/vuln_govulncheck_test.go` holds this with the pinned
  `govulncheck`, so a fix upstream turns it red.
- `govulncheck` fetches the vulnerability database over the network, so `vuln` cannot run offline;
  an unreachable database is an error, never a pass.
- `govulncheck`, `deadcode` and `gremlins` are pinned in `tools.lock` and installed by
  `go-qa install-tools`, which CI calls through `scripts/install-tools.sh`. The self-gate still keeps `mutants` off: no mutation
  run of this repository has been held to a threshold.
- The identifiers `error[mod]`, `error[build]`, `error[test]`, `error[coverage]` and `error[mutants]` name a runner,
  not a defence, and resolve to no page: `go-qa rule-doc coverage` reports it as dangling. Whether a
  runner verdict is a Defence in the sense of TOOLING-SPEC 4.2 is not settled here, so the gap is
  recorded rather than papered over with pages.
- `--diff <base>` is passed to gremlins as given. gremlins documents it as "diff branch or commit";
  whether it compares with the tip of the ref or with the merge base was not verified, so the
  README does not promise a merge base for `mutants.base`.
- In a `--changed` run, `coverage` tests the changed packages and their importers, whose tests may
  reach the changed code, but `-coverpkg` names only the changed packages, so the module-wide
  `fail_under_statements` threshold judges the code that changed and not the gaps of importers it
  never touched. A test-only package has no statements and is not counted; a module that holds only
  importers is not judged. A narrowed result can still differ from the full run's.
- `coverage.per_package = true` also runs the measured packages once more, each on its own tests and
  its own statements, and fails every package below `fail_under_statements`, naming it with the
  whole-suite figure beside it. A package with statements and no test is at 0.0 and fails; a package
  with no statement has no figure and is not judged. It applies in full and `--changed` runs (the
  changed packages); over merged shard profiles it is not judged and a note says so. Default off.
- In any run, a scope whose counted packages hold no coverable statement at all (a package of
  tests and a doc file, say) has nothing to judge: `go tool cover` reports its total as 0.0%,
  which measures nothing, so `coverage` passes it. Only the zero count is exempt: a scope with
  any statement is judged against the threshold as usual, and its tests still run, so a failing
  test still fails `coverage`.
- The `licences` runner of the design brief is not built.
