# Changelog

Changes that alter what a consuming project sees. The version is the release tag.

## v0.33.0 (2027-01-02)

**Breaking:** `gqaci.testreads.undeclared` reports reads that passed before.

### Changed

- **A closure held by a local name and given to `t.Run` is a subtest,** like one written at the
  call: a change to a temporary directory made in it counts only to its end, so an `os.Getwd`
  after it in the parent test is reported. Not where the function also calls it by that name.
- **A package whose test files are all symbolic links gets the finding for a tree it walks or
  opens above itself.** It was treated as a package git ignores.

### Fixed

- A `[[test.reads]]` `files` pattern matches a symbolic link git would publish.
- The `note[testreads]` lines also name a package whose files are all links, and name a package
  only where git would publish something under it, or it is the project root.
- The finding for a file embedded by another package says so only for the package's own
  `testdata`.

## v0.32.0 (2027-01-02)

**Breaking:** `gqaci.testreads.undeclared` reports a tree opened above the package.

### Changed

- **`os.DirFS`, `os.OpenRoot`, `filepath.Walk` and `filepath.WalkDir` on a directory above the
  package read everything below it.** A package no `[[test.reads]]` entry names gets a finding
  asking for `files = ["dir/**"]`, `**` for the whole project. Any entry naming the package answers
  it, so a package that opens a directory above itself and declares nothing needs one.

### Added

- **A package resting on a declaration kept by hand is named,** with its patterns, in a
  `note[testreads]` line that fails nothing: by the `analyzers` step, and in the summary of a
  `run --changed`. It is one whose tests build a path on a base found at run time, or open a tree
  above the package that the patterns do not cover.

## v0.31.0 (2027-01-02)

**Breaking:** `gqaci.testreads.undeclared` reports reads that passed before.

### Changed

- **A written path through a symbolic link is reported** as the file or directory of the project it
  leads to. One leading out of the project or to what git ignores is not.
- **A testdata directory holding a file another package embeds is reported,** and the finding says
  which change the package does not run on.
- **`os.Getwd` is reported again after a helper that changes back,** or that changes to a temporary
  directory only in a subtest or a branch. A change made in a subtest counts to its end only.
- **A closure's parameter is the closure's own:** it no longer hides the base of the same name
  outside it, and what the closure assigns to it is followed. A path built in a closure on its
  parameter alone is no longer followed to the outer value of that name.
- **The test step heads a failed run "the test run did not pass in <module>",** since a
  slow-package block fails a run whose tests all passed.

## v0.30.1 (2027-01-02)

### Fixed

- **A function's own variable, parameter, field or method is not the helper it is named after,** so
  `gqaci.testreads.undeclared` no longer reports a package for it.
- **A change to a temporary directory made in a helper counts:** `os.Getwd` after it is not reported.
- **A closure's parameter no longer hides the base of the same name outside it,** where that base is
  set before the closure.
- **A bare return in a function with an empty result list no longer crashes the step.**

## v0.30.0 (2027-01-02)

A project that passed before can fail: `gqaci.testreads.undeclared` now follows a path base held by
name, and reports a package whose tests build a path on a base it cannot follow.

### Changed

- **A base given a value in the module is followed.** A constant, a variable or a function's result,
  in the package or in a package of the module it imports, gives paths that are checked like written
  ones.
- **A base found while the tests run is reported once per package,** such as the working directory
  or the caller's file. That finding lists no paths: declare what the tests read, or `files = ["**"]`
  to run the package on any change. A declaration naming the package answers it, and the check cannot
  tell whether the declaration is complete.
- **Still not seen:** a command run in the project root, and a root passed into code that reads from
  it. Declare what those read by hand.

## v0.29.1 (2027-01-02)

### Fixed

- **`gqaci.testreads.undeclared` reports less that a change already selects.** A package's own or an
  imported package's embedded and C files, and its own testdata other than Go files, written with
  `..` are no longer reported. A declaration added for one of them can stay.
- **An ignored link under a rule directory that is itself a link is passed over,** as in any other
  rule directory.

## v0.29.0 (2027-01-02)

A project that passed before can fail: the `analyzers` step now reports a test that writes out a
path leaving its package with no declaration for it.

### Added

- **`[[test.reads]]` declares the files a package's tests read outside its directory.** A changed
  match runs those packages and their importers in `run --changed`. The summary of a narrowed run
  names the changed files that no package is known to read.
- **`gqaci.testreads.undeclared` and `gqaci.testreads.stale`.** The first reports a relative path a
  test writes out that leaves its package with no declaration, and names the declaration to add. The
  second reports a declaration that names no file or no package; `run --changed` also fails on a
  `packages` entry that names none. Only a path written out from the package's directory is seen:
  declare by hand a path on a base held in a variable or a constant, or one built at run time.

## v0.28.0 (2027-01-02)

A project that passed before can fail: more symbolic links into what git ignores, into `.git` or out
of the project are now refused.

### Fixed

- **An import read through such a link is refused.** This covers a linked directory, a link under
  `testdata`, a vendor tree or a `scan_exclude` glob that an import reaches, and a `replace` or
  `go.work` directory that is a link out of the project. go read what the link led to, and the build
  and lint tools can quote it into the log. A link to files the project holds, and a link nothing
  imports, are not refused.
- **Such a link among the other files the tools read is refused.** This covers the other kinds go
  builds from (C, assembly, Fortran and the rest), `go.sum`, `go.work.sum`, `sgconfig.yml`, and the
  ast-grep rules, rule tests and utility rules it names, whether or not a Go package is beside them.
  A dangling or absolute link among them is refused too, as for Go files.

## v0.27.0 (2027-01-01)

A project that passed before can fail: a scanned file that is a link into `.git` is now refused.

### Added

- **`require-private-terms` on the reusable public-safety workflow** (default `false`, so nothing
  changes). With `true`, an empty or unset `PRIVATE_TERMS` secret fails the denylist job instead of
  warning. A pull request from a fork receives no secrets and still warns and passes, with its
  private names not checked. Dependabot's pull requests receive no Actions secrets and fail, unless
  the list is also set as a Dependabot secret. With the input on, a `go-qa-ci-ref` from before it
  fails the job.

### Fixed

- **A link into `.git` is not read.** A scanned file that is a link to a file below `.git`, however that is cased, was read
  by go and the linters, which can quote it into the log, and that directory can hold a credential.
  It is now refused like a link to a git-ignored file.

## v0.26.0 (2026-12-31)

A project that passed before can fail: `run` refuses a tree with a link the suppression scan will
not read, whichever tools are asked for.

### Fixed

- **`run` starts no tool over a tree with a link the suppression scan will not read.** A scanned
  file that is a link to a git-ignored file, or out of the project, was read by go and the linters,
  which can quote it into the log. The run now fails first, whichever tools were asked for, and a
  repository git refuses fails it there too. A project that passed can now fail: one with the
  `suppression` tool off, a run of a narrow `-t`, and one with an absolute link inside the project.
  This covers a linked `go.mod` or `go.work` below the root.

## v0.25.0 (2026-12-31)

A project that passed before can fail: a repository git refuses is now an error, and so is a module
named through a symbolic link.

### Fixed

- **A coverage run stopped by a slow-package block is no longer headed as failing tests.** The
  heading now reads "the run measuring coverage did not pass", with the cause in the output.
- **A repository git refuses fails the steps that ask it what is ignored.** A directory with a
  `.git` at or above it that git will not read (a broken configuration, an ownership it refuses)
  was taken for a project outside git, so nothing counted as ignored and, for one, a git-ignored
  `go.sum` passed the `ci` step's cache-key check. A `.git` file whose target is missing now errors
  too.
- **A module reached through a symbolic link is refused.** A `modules` or `analyzers.module` entry
  that is a link, or passes through one, was built and tested while the scans, which follow no
  link, did not read it. Name the module's own directory. The same holds for `analyzers.driver`,
  the driver package inside that module.

## v0.24.0 (2026-12-31)

The coverage step, `fmt`, `golangci`, `rules` and `summary` can fail where they passed before.

### Changed

- **The run that measures each package on its own judges slow packages too** and explains a
  package that hits the go test limit, as the test and coverage runs do. With
  `test.slow_packages = "block"` it can fail where it passed before.

### Fixed

- **A `.golangci.*` link to a file the project does not hold is refused:** one that is absolute,
  leads out of the project, or leads into `.git` or to a git-ignored file. golangci-lint quoted
  such a file into the log when it could not read it, so `fmt`, `golangci`, `rules` and `summary`
  now fail before running it.

## v0.23.0 (2026-12-31)

The mod, suppression, vuln and ci steps, and `run --changed`, can fail where they passed before.

### Changed

- **A package that runs out of test time is named:** `go test` names only the test running then,
  which reads as that test hanging. The test and coverage steps now add the package, the limit and
  that it covers all of the package's tests together.

### Fixed

- **A module nothing checks fails the `mod` step** (`gqaci.mod.unlisted`), so a project can fail
  where it passed before: a `go.mod` below the root, with Go in it, that is neither under
  `modules` nor left out, **a `go.work` member too**, as no step ran in one that was not listed.
  List it, or name it under the new `modules_left_out` setting with its reason. A `go.mod` that
  does not parse counts too where its directory holds Go. Submodules and other checkouts inside
  the project are passed over.
- **A listed `go.work` member may import another module of the workspace with no `replace`
  directive.** Its `go.mod` is then judged as `go mod tidy -e` would write it; before, the `mod`
  step failed on the import. The root module gets no such tolerance. A member that holds no Go
  needs no listing, and its `go.mod` is checked all the same; so does one whose every Go file needs
  the `tools` build tag.
- **The `mod` step checks the module `analyzers.module` names too.**
- **`go::unchecked-import` reports more code that nothing checks,** so the suppression step can
  fail where it passed before: a `replace` or link into a dot-directory or below a `vendor`
  directory, and the `replace` directives of a `go.work` module outside the project or named by an
  absolute path.
- **An edit under `vendor/` fails the `mod` step,** so a project can fail where it passed before:
  where a module has `vendor/modules.txt`, `vendor/` must hold exactly what `go mod vendor` (or
  `go work vendor`) writes. A `go.work` above its modules, in a directory that is no module, has
  its `vendor/` compared too.
- **`run --changed` no longer drops some changes,** so it can fail where it passed before: a `.go`
  file of a package whose directory is named `vendor`, and a change to only the assembly, C or
  header files of a package.
- **A narrowed run no longer skips a module listed as `./x` or `x/`** under `modules`.
- **The `ci` step judges only what git would hold:** an ignored `go.mod` no longer names a go-qa-ci
  release, and an ignored `go.sum` no longer counts as a `setup-go` cache key.
- **The `vuln` step scans external test packages (`package x_test`),** so it can fail where it
  passed before. Tests in the package they test are not scanned: `govulncheck -test` is reported
  to drop them ([golang/go#80601](https://github.com/golang/go/issues/80601)).

## v0.22.0 (2026-12-30)

The suppression, test and coverage steps can fail where they passed before.

### Fixed

- **`-overlay` in `GOFLAGS` no longer passes:** it can replace or remove a test file, so the test
  and coverage steps now refuse it.
- **Links are judged as go judges them:** the `suppression` step no longer reports a link named
  `.*.go` or `_*.go` (an editor's lock link), or a link to a directory named `*.go`.
- **An ignored file is not read through a link:** a link to a git-ignored file is now reported
  instead, so that the `suppression` step quotes nothing from it. Other steps can still read such
  a file.
- **`go::unchecked-import` follows where go looks:** an import that reaches a left-out directory
  through a `replace` directive, a `go.work` file or a symbolic link is now reported, and the
  imports of a file go ignores (`_*.go`, `.*.go`) no longer are.
- A `go.mod` or `go.work` file at the root that does not parse is now reported.

## v0.21.0 (2026-12-30)

The gates are stricter: the test, coverage and suppression steps can fail where they passed before.

### Fixed

- **An import of code no gate reads is reported:** a file that is not a test and imports a package
  of its own modules under `testdata` or a `_` directory compiled code that nothing linted,
  vetted, tested or counted. The `suppression` step now fails it as `go::unchecked-import`; move
  the package, or record the exception.
- **A suppression in Go code under `node_modules` is reported:** the suppression scan skipped the
  directory, while go builds, lints and tests a package there. A `node_modules` that git does not
  ignore is now scanned.
- **A suppression in a `vendor`-named package or a symlinked file is reported:** the scan skipped
  a package whose own directory is named `vendor`, and every `.go`, golangci-lint or staticcheck
  file that is a symbolic link, though go builds them. Both are now scanned, and a link that cannot
  be read, or leads to a file that does not parse, is reported. The message for a link that does
  not parse carries none of the parser's text. To leave such a path out, name it in
  `scan_exclude`.
- **A `GOFLAGS` that leaves tests unrun no longer passes:** with `-run`, `-skip`, `-short`,
  `-list`, `-n`, `-c` or `-exec` in `GOFLAGS` (or set with `go env -w`), the test and coverage
  steps passed having run some or none of the tests. They now fail, naming the flag. A `-n` there
  also made the `build` step and the analyzers do nothing and pass; they now run.

## v0.20.0 (2026-12-30)

The local scan is stricter again: `go-qa secret-scan` can report where it was clean before.

### Changed

- **`go-qa secret-scan` reads more of what a push publishes:** what a merge of more than two parents
  adds itself (it used to warn), the messages of annotated tags, and git notes. It can now report
  where it was clean.

## v0.19.2 (2026-12-30)

### Fixed

- **The denylist scan no longer reads clean where git hides content from it:** an external diff or
  textconv program, `log.showRoot=false`, `log.diffMerges=off`, a replaced commit or file. The
  scan now needs git 2.31 or later.
- **A `git replace` ref or a graft no longer takes changes out of scope.** `--base` and the record
  and bash-limits ratchets compare with the history a push sends.
- **`GIT_GLOB_PATHSPECS`, `GIT_LITERAL_PATHSPECS` and `GIT_NOGLOB_PATHSPECS` no longer leave Go
  files out.** Where a module held ignored Go, fmt could be given its top-level files alone.
- **`GIT_ICASE_PATHSPECS` and `GIT_GLOB_PATHSPECS` no longer stop the ratchets reading what was
  committed before.** Under the first, a raised `high_water` was only a note.

## v0.19.1 (2026-12-30)

### Fixed

- **`go-qa secret-scan` runs under `log.showSignature`.** It exited 2, the scan did not run, where
  git reported an error on a signature, as for SSH-signed commits with no allowed signers file.
- **`go-qa secret-scan` names a finding's commit in twelve characters under `log.abbrevCommit`.**

## v0.19.0 (2026-12-30)

The local scan is stricter: `go-qa secret-scan` can now report where CI's scan is clean.

### Added

- **`go-qa secret-scan` reads commit messages.** A credential in a message of a scanned commit is a
  finding, named `(commit message)` with its line and commit, never by value. CI's scan does not
  read messages, so this can report where CI is clean; with `--all` that includes messages already
  pushed.

### Fixed

- **`go-qa secret-scan` reads each commit as a push sends it.** It followed `git replace`, so a
  replaced commit was read as its replacement, or left out of the range. Grafts are not followed
  either.
- **`go-qa secret-scan` reads a first commit's files under `log.showRoot=false`.**
- **`go-qa secret-scan` names each finding's commit under `log.date` and `format.pretty`.**
- **`go-qa secret-scan` still reports what it found when a merge cannot be scanned alone.** It did
  not run, and said nothing of the finding.

## v0.18.0 (2026-12-30)

### Added

- **The `ci` check refuses a go-qa-ci release in `go.mod` that is not the commit the workflows
  name.** The finding is `gqaci.ci.pin-sites`, at the `require` line. A release the module cache
  records as fetched from another tag is refused too. A release whose commit the module cache does
  not give is printed as not compared, with the reason. A `go.mod` of the project that does not
  parse fails the check.
- **`go-qa secret-scan` scans commits for credentials before they are pushed.** It installs the
  pinned gitleaks, runs it as `scripts/secret-scan.sh` does (redacted, no ignore file,
  `gitleaks:allow` ignored, the placeholder allowlist), and names each finding by rule, file, line
  and commit, never by value. The default is what `HEAD` adds to origin's default branch;
  `--range <revisions>` names other commits and `--all` every ref. It exits 1 on a finding and 2
  when the scan did not run. Unlike the script it also reads the lines a merge commit itself adds,
  which needs git 2.36 or later, and the files git takes for binary. A scan in which git reports
  anything, is killed or fails has not run (exit 2).

## v0.17.0 (2026-12-29)

### Added

- **The `ci` check refuses workflow places that do not name one go-qa-ci commit.** Every `uses:`
  of a go-qa-ci workflow or action and every `go-qa-ci-ref` input must name the same full
  40-character commit: a branch, a tag, a short commit or a differing commit is the finding
  `gqaci.ci.pin-sites` ([its page](ruledocs/rules/gqaci.ci.pin-sites.md)), reported by the `ci`
  tool beside its cache check, and it cannot be suppressed. An expression in a `uses:`, a
  workflow of the project itself and the release named in `go.mod` are printed as not checked.

### Changed

- **An empty or unset private-terms secret warns and the scans do not run, instead of failing the
  job.** A mistyped secret name is therefore a warning, not a failure, and no private name is
  checked. A consumer run that expects a planted defect reports the plant as missed when the secret
  is empty.

## v0.16.0 (2026-12-28)

### Added

- **A stage can also run when only documentation changed.** A `[[stage]]` that says
  `docs_only = true` runs, whole, in a run for a documentation-only change, and
  `go-qa run --docs-only` runs those stages with the built-in documentation checks. A stage that
  takes `{files}` cannot be marked, and the flag cannot be combined with `-t` or `--changed`. A
  project that marks no stage sees no change. The reusable workflow calls the flag, so its
  version and the go-qa binary move together: raise the pin of both in one step.

## v0.15.0 (2026-12-26)

### Added

- **`coverage.per_package` judges each package on its own.** Off by default, so nothing changes
  unless a project turns it on. When on, the coverage step also fails every package whose own tests
  cover less than `fail_under_statements` of its own statements, naming it next to the whole-suite
  figure; a package that only passes because another package's tests reach it is now named.

## v0.14.0 (2026-12-25)

The ast-grep step now scans hidden folders and ignores the ignore files of folders above the
checkout, so it can report findings in places it never looked at before, and a run over the whole
project that scanned no file of a tree that holds source files now fails instead of passing. A
project with no such files, or with nothing wrong in them, sees no change.

### Changed

- **The ast-grep step reads the checkout's own tree and refuses a run that looked at nothing.**
  Hidden folders are scanned, the ignore files of folders above the checkout, the user's global
  ignore file and the clone's own exclude file are not applied, and the `.git` folder is left out;
  the ignore files inside the checkout still apply. A whole-project run that scanned no file of a
  tree that holds files of the rules' languages fails, naming the root and how many such files the
  tree holds with every ignore rule off; a tree with none passes, and a run limited to paths is not
  counted. The recorded gap in `docs/astgrep.md` is gone.

## v0.13.0 (2026-12-25)

The test and coverage steps may now print a `note[test]` line on stderr naming a package that took over
a third of the go test limit. It never fails a run: `test.slow_packages` defaults to `"report"`, and
`"block"` is opt-in and off everywhere. No gate's pass or fail changes for a project that leaves the key
alone.

### Added

- **`test.slow_packages` reports a package whose tests take over a third of the go test limit.** The
  test and coverage steps name each such package with its seconds, its percent of the limit and
  which limit it used (`test.timeout`, else Go's 600 s), as a `note[test]` line, and the default
  `"report"` never fails a run. `"block"` fails it, naming the package and the two ways out (split
  the package, or raise `test.timeout` with a reason). A value other than `report` or `block` is a
  configuration error. The share is a third because the same package ran in 132 s and 241 s alone
  and hit 600 s inside a loaded gate (issue 122). Nothing changes for a project that does not set
  the key, except the new `note[test]` line where a package is over the share.

## v0.12.0 (2026-12-24)

A consumer that runs `scripts/secret-scan.sh` must have go-qa-ci's whole tree beside it: the script now
reads `placeholders/gitleaks.toml` from there and exits 2 if it is missing. The reusable workflow
already checks out the whole tree. Nothing else here changes a gate's pass or fail for a project that
holds no ignored Go.

### Added

- **One list of clearly fake placeholder values: `placeholders`.** A fixture or a document that needs
  a token, an address or a host takes it from `placeholders/list.tsv` (read with
  `placeholders.Load`, `Match` and `Example`). A row is whole-value anchored and narrow: a token
  has the reserved `FAKE_` prefix, a bounded length and a fixed body alphabet; an address or a host
  is a short fixed set under a reserved domain, never a free local part. `secret-scan.sh` now gives
  gitleaks one `--config`, read by absolute path from go-qa-ci's own tree and generated from the
  list: its default rules, plus a per-rule allowlist of whole secrets for a row that names a rule it
  is proven to trip, and nothing else. No committed row names a rule today, so the scan allows
  nothing more than before. A consumer's own `.gitleaks.toml` is still refused. A row that names a
  rule needs a test that runs the real gitleaks. The check that no listed value holds a denylist
  term (`placeholders.ParseAgainst`) runs only where a caller hands it the terms, which are kept
  outside the repository; nothing in this module does yet.

### Changed

- **A local `fmt` run says which files it rewrote.** The stage still rewrites the tracked Go files
  and passes, but it now prints one `note[fmt]` line with the count and the paths when it changed
  any, so the rewrite is not seen only in `git status` (issue 101). CI is unchanged: it fails on the
  changed working tree. A run that changes nothing prints nothing, and `--no-fix` is unchanged. A
  local run that left the tree changed does not fail; that stricter shape is not taken.

### Fixed

- **`fmt` leaves `testdata`, `_`- and `.`-prefixed directories alone when it is given a file list.**
  In a tree that holds git-ignored Go, fmt is given the files git would publish instead of the
  module directory, and that list included fixture directories that Go itself leaves out of `./...`.
  A fixture written to be malformed was then rewritten by every local run, and a test that read it
  failed. The list now leaves those directories out, as the directory form always did.

## v0.11.0 (2026-12-22)

### Changed

- **A tool download that fails for a transient reason is retried.** The pinned tools' release
  archives are fetched up to 4 times (waiting 2, 4 then 6 seconds) after a network error, a 5xx, a
  408 or 429, a rate-limited 403 (one carrying `Retry-After` or `X-RateLimit-Remaining: 0`; the
  wait follows `Retry-After`, capped at 30 seconds) or a body cut short. Each attempt is bounded to
  5 minutes, replacing the one 15-minute bound over the whole fetch, and starts from an empty
  buffer, so a half archive never reaches the pinned sha256 check. A 404, a checksum mismatch, a
  certificate or redirect failure and a cancelled run still fail at once. A flaky download no
  longer fails the install step of a consumer's run.
- **The test and coverage steps run the tests of the nested analyzers module.** A project that
  keeps its own rules in a nested module (`analyzers.module`) had that module outside `./...`, so a
  broken rule or a drifted rule table passed the gate. The test and coverage steps now include it
  (whether or not it is also listed under `modules`); its coverage is reported as a note and not
  judged against `fail_under_statements`. Every other step is unchanged. A project whose nested
  module has failing tests will see the test step fail where it passed before.

### Added

- **A project stage can say `cache = false`.** go-qa then adds `-count=1` to the stage's `go test`
  command itself and runs the stage in every mode, diff runs included. It is for a test that
  guards the tree's shape (it lists directories of other packages): a cached pass of it can hide a
  new file that a clean CI runner fails (the local gate passed what CI failed). The raw `-count`
  and `-shuffle` flags stay refused outside `when = "full"`, and `cache = false` on a command that
  is not `go test` is a configuration error. A project with such a stage sets the key on it after
  taking this release; nothing changes for a stage that does not.
- **`mutants.workers` bounds how many mutants gremlins tests at once.** An integer, 0 (the default)
  or more, written as `unleash.workers` in the generated gremlins file; 0 writes nothing and keeps
  gremlins' own default of one worker per CPU. A negative value is a configuration error. On a
  small or loaded machine a lower value keeps mutants from timing out, which gremlins counts as not
  killed. There is no upper bound. The docs also say not to use gremlins' own `test-cpu` setting:
  in a real v0.6.0 run it made every mutant read as killed (issue 86).
- **`test.package_parallelism` and `test.test_parallelism` set go test's `-p` and `-parallel`.**
  Integers, 0 (the default) or more; 0 leaves Go's own default (GOMAXPROCS). A positive value is
  passed on the command line of every `go test` of the test and coverage steps and of each shard,
  so it wins over a `-p` in `GOFLAGS`; a negative value is a configuration error. Changing
  `package_parallelism` keeps cached test results; changing `test_parallelism` reruns once, because
  Go keys its cache on `-parallel`. For a loaded machine or a runner with few CPUs.

## v0.10.0 (2026-12-19)

### Added

- **The bash-limits gate is a new public package, `github.com/LongTermSupport/go-qa-ci/bashlimits`**
  (issue 80). It runs git through `os/exec` and imports the standard library and the bash parser
  `mvdan.cc/sh/v3` only (Go 1.26 or later). The exported surface is exactly `Run`, `Options`,
  `Policy` (with `Validate`, `ExemptionFor`, `IsDaemonOwned`, `IsTestCode`, so a repository can test
  its own table), `Mode` and its four values, `Result`, `Finding` and the `Kind*` constants,
  `Exemption`, `Git`, `OSGit`, `RefusedError`, `SeedRefusedError` (a seed that finds an allowlist),
  `MeasurerVersion`, the three limit constants and `MaskedRuleID`. The measurer lives in
  `internal/bashlimitscore`, and tests pin the exported names and members.
- **`.../bashlimits/cli` is the `qa-bash-limits` command's shell**: `App` (`Git`, `Out`, `Err`,
  `Policy`, `Program`, `DefaultAllowlist`, `Run`), the flags `--base --root --allowlist --update
  --remeasure --seed`, and the exit codes `ExitOK` 0, `ExitFailure` 1, `ExitCannotRun` 2 and
  `ExitUsage` 64, with `DefaultAllowlist` and `DefaultProgram`.
- **Import them from the nested QA module**, not a main module: the import adds go-qa-ci's
  requirements to the importing module's `go.mod`.

### Changed (what a consumer's own copy of this command will see when it switches)

- **A base with no allowlist fails closed**: only an empty list passes against it, and any other
  list is exit 2 ("has no allowlist at <ref>"), as the copies do. go-qa's own gate keeps the rule
  introduced in v0.7.0 (it judges against what `--seed` would write) by setting the new
  `bashlimits.Options.SeedBaseline`, so go-qa's behaviour is unchanged.
- **`--root` must be the git top level**; a subdirectory is exit 2. The copies did not check.
- Writing an allowlist creates its directory (mode 0750 before the umask); the copies failed on a
  missing directory.
- The header of a written allowlist and the texts that tell the reader what to run name the
  command's `Program`, not `go-qa bash-limits`; the message for a missing base names `--base`.

## v0.9.0 (2026-12-19)

### Changed

- **The reusable public-safety workflow's denylist scan blocks on the commits a change adds, not on
  every ref.** A pull request is judged by its commits not in the base, a merge group by its
  base..head, a push by the pushed range (`scripts/public-safety-scan.sh --range BASE..HEAD`, with
  `.github/scripts/new-commits-range.sh` placing each event). An old leak in another ref no longer
  blocks unrelated work. What it cannot place (a shallow checkout, a push to the default branch
  whose old tip is unknown) fails the scan instead of reading nothing. The full audit of every ref
  and tag message (`--history`) runs on a scheduled or manual run and gates nothing: add
  `on: schedule` to the calling workflow to get it, or an old leak elsewhere is never reported.
  The secret scan is unchanged. This is the new default for every consumer.

### Added

- **`history-skip-commits` and `history-skip-commits-file` inputs on the reusable public-safety
  workflow** (off by default). `history-skip-commits` is a list of full 40-hex commit shas, one
  `<sha> # why` per line, whose patch the denylist scan does not read (their messages and
  identities, and every other commit, are still scanned). Feed it from an Actions variable an admin
  sets, never from a file in the change under test; `history-skip-commits-file` may name a record
  of it in the checkout, which must equal the list exactly. A short, duplicate or malformed line,
  or a sha not in history, fails the scan. The list applies to `--history` and `--range`.

### Fixed

- The Go toolchain line moves to go1.26.12 (GO-2026-7049, GO-2026-7052, `net/http`); the `go`
  directive is unchanged, so a consumer's Go floor does not move.

## v0.8.0 (2026-12-09)

### Changed

- **The `fmt` stage prints the diff the formatters want when CI fails it.** In CI the stage rewrites
  the files and fails because the working tree changed; the log named the files and showed nothing
  of what the formatters wanted, so a seat without the formatters could not fix it. The diff is
  taken before the rewrite and printed with the failure, per file. The local run with `--no-fix`
  already printed it.
- **Every stage takes its scope from git, not from the directory tree** (a consumer's
  [issue 70](https://github.com/LongTermSupport/go-qa-ci/issues/70)). A git-ignored directory that
  holds Go source no commit contains (a downloaded Go distribution, scratch code) was judged like
  project code: `fmt` and `suppression` failed on its files, and `./...` broke `golangci`, the
  analyzers, `build`, `test`, `coverage`, `deadcode` and `vuln`, and its imports changed what `mod`
  said. They now leave it out: `fmt` is given the Go files git would publish, `suppression` skips the
  ignored entries, the package stages are given explicit packages without the ignored ones, and
  `mod` judges `go mod tidy` on a copy of the files git would publish. A module with no ignored Go
  source runs exactly as before. The scope comes from the new package `internal/gitscope`; a missing
  `git` is an error, never a reason to judge ignored files. `--shard` still lists `./...` (a CI-only
  path, where no ignored directory exists).

## v0.7.0 (2026-12-08)

### Changed

- **A repository with over-limit bash can adopt `bash-limits` in one commit**
  ([issue 63](https://github.com/LongTermSupport/go-qa-ci/issues/63)). A base with no allowlist is
  judged against what `go-qa bash-limits --seed` would write for the tree: the seeded list passes,
  and an entry the seed would not write, or a record above it, fails as an entry added or a record
  raised. The next commit has the allowlist at its base and is held to the ratchet as before. Before,
  only an empty list passed against a base with none (the other route, `daemon_owned`, needs upgrade
  commits that name the files). `docs/bash-limits.md` says which route to take.

## v0.6.0 (2026-12-08)

### Added

- **`reusable-public-safety.yml` fails a branch that adds an unsigned commit**: the new job
  `Signed commits (<runner>)` asks GitHub for the commits a pull request or push adds (the compare API,
  `contents: read`) and fails when any has no verified signature, a merge commit included, naming each
  one. A main that requires signed commits refused such a commit only at the push, after a full CI run
  (fedora-desktop lost an hour to one unsigned merge commit). The new input `require-signed-commits`
  defaults to `true`; `false` is the explicit opt-out, and the job then reports as skipped. **Required
  checks change**: a repository that requires signed commits adds `public-safety / Signed commits
  (ubuntu-24.04)` and `... (ubuntu-24.04-arm)`. The logic is `scripts/unsigned-commits.sh`, tested by
  `tests/ci`.

## v0.5.0 (2026-12-08)

### Added

- **`reusable-go-qa.yml` can install Python and apt packages for the test stage**
  ([issue 58](https://github.com/LongTermSupport/go-qa-ci/issues/58)): the new inputs `setup-python`
  (a version such as `3.13`, run through `actions/setup-python`) and `apt-packages` (separated by
  spaces, `apt-get install`ed) default to empty, so a caller that sets neither changes nothing. The
  steps run on every runner of the matrix, amd64 and arm64.

- **`test.timeout` in `qa/go-qa.toml` sets `go test -timeout`** for the test and coverage steps (a Go
  duration such as `"30m"`; empty keeps Go's 10 minutes; a value that is not a positive duration is a
  configuration error). A legitimately heavy suite that outruns 10 minutes on a small runner needs a
  longer limit, not fewer tests (asked by the lts-agentic-ccy seat).

## v0.4.0 (2026-12-08)

### Changed

- **The release workflow signs only binaries that every runner has run** ([issue 44](https://github.com/LongTermSupport/go-qa-ci/issues/44)).
  In v0.3.0 the amd64 job built, signed and published the arm64 binaries without waiting for the arm64
  job, so they were published unrun. It is now three jobs: `Build` (once, on amd64), `Smoke` (one job
  per runner, running that platform's binaries from the built artifact with `smoke-args`), and
  `Sign and publish`, which needs both and builds nothing. **Required checks change**: `release / Build`,
  `release / Smoke (linux/amd64)`, `... (linux/arm64)`, `release / Sign and publish`. A new input
  `artifact-name` (default `release-dist`) names the shared artifact; a run that calls the workflow more
  than once gives each call its own. `tests/ci` fails if publish stops waiting for smoke.

## v0.3.1 (2026-12-08)

### Fixed

- **A test file of the analyzer module no longer widens a `--changed` run.** The whole `analyzers.module`
  directory was a rule source, so a changed `_test.go` under it ran the whole project (40 minutes of race
  tests, in one consumer). Only the files the driver binary is built from widen it; the build closure is
  read with `go list -deps`, and an unlistable driver still widens the whole directory.

## v0.3.0 (2026-12-07)

### Changed

- **Every reusable workflow runs on arm64 as well as amd64 by default**, the same work on both
  (go-qa, cross build, public safety and release). A caller opts out only with the new input
  `arm64: false`, never by omission. The release workflow's arm64 job is a dry run: only the amd64
  job publishes. **Required checks change**: cross-build, public-safety and release job names gain a
  `(<runner>)` suffix (docs/consumer-starter.md lists them). `tests/ci` fails if the default ever
  stops including arm64.
- **The release workflow runs each binary before signing** ([issue 44](https://github.com/LongTermSupport/go-qa-ci/issues/44)):
  on the runner of its own platform, with the new input `smoke-args` (default `--version`, must exit 0;
  empty skips). consumer-proof.yml proves it on a planted command that fails.

## v0.2.1 (2026-12-07)

### Fixed

- **The reusable cross-build job checks out the full history.** Its scoped build runs
  `go-qa run -t build --changed --base <base>`, and a shallow clone has no base ref, so diff mode failed
  in every consumer that used it ([issue 39](https://github.com/LongTermSupport/go-qa-ci/issues/39)).
  `tests/ci` now fails any reusable job that runs `--changed` without `fetch-depth: 0`.

## v0.2.0 (2026-12-07)

### Added

- **`bash-limits` tool (off by default).** Keeps bash to very small helpers: every bash file is measured
  from its syntax tree (60 code lines, 90 statements, 4 functions, no associative arrays, no interactive
  UI, no data parsing past one `jq`) and fails unless it is held on a ratchet allowlist that only shrinks
  against the base ref. A file a hooks daemon overwrites can be exempt (`[[bash_limits.daemon_owned]]`),
  proven by an upgrade commit that names it. Findings `gqaci.bashlimits.breach`, `.ratchet`, `.stale`,
  `.unshipped`, `.masked` (an assignment that hides a command substitution's failure) and `.invalid`.
  `go-qa bash-limits --seed|--update|--remeasure` writes the allowlist. See docs/bash-limits.md.
- **`go-deps` tool (off by default).** Holds each module's `go.mod` to a dependency allowlist
  (`go-deps.allowlist`, one tab-separated `kind module reason` row per line): every required module, every
  pseudo-version, every `replace` is listed with its reason, a row for a module no longer required is
  stale, and a `keepout` row bars a module from a package's dependency closure. Findings:
  `gqaci.godeps.unlisted`, `.pseudo`, `.replace`, `.stale`, `.keepout`, `.invalid`. Switch it on with
  `go_deps = true`; the file name is `[go_deps] allowlist`. See docs/go-deps.md.

### Changed

- The consumer starter and this repository's CI pin actions-qa-ci v0.3.0 (`cedb67d172c093bdc27fcd36ea15de262910b244`), which judges the scope gate by what it does (skip polarity, a failed gate runs the job, `--no-renames`, merge-base), takes the QA and lint configuration and `tools.lock` as full-run files, and no longer asks a caller of reusable workflows for a gate of its own. This repository's own CI now starts with a scope gate: documentation alone runs only the self-gate's repository-wide stages, an ordinary change runs the self-gate over what it touches (`go-qa run --changed`), and the full suite runs on the named triggers. The push path filter is gone (the gate decides) and the actions-qa-ci job now runs on pushes as well as pull requests.

## v0.1.0 (2026-12-05)

The first release. A consumer pins the commit this tag points at (`go get -tool
github.com/LongTermSupport/go-qa-ci/cmd/go-qa@v0.1.0`) or the tag itself.

### Added

- **The reusable go-qa and cross-build workflows test only what changed.** A `scope` job reads the event
  and the diff: a docs-only change runs no test (the heavy jobs skip, so required checks still
  report), an ordinary push or pull request runs `go-qa run --changed --base <base>`, and the full
  suite runs on a `vX.Y.Z` tag, a pull request that cuts a release (a `release` branch or a `Release X.Y.Z` title),
  `workflow_dispatch`, a schedule, or a judge-change (a workflow, `qa/`, golangci configuration,
  `go.mod`, `go.sum` or `tools.lock`: a diff cannot bound its effect). New inputs `scope`,
  `judge-paths`, `docs-paths`, `release-branch-regex` and `release-title-regex`; job names are unchanged. The decision is
  `.github/scripts/ci-scope.sh`, run by `tests/ci` on every case. A branch push is measured from its
  merge base with the default branch, a docs-only change still runs the repo-wide defences, the
  cross build compiles the scoped set through `go-qa run -t build --changed`, and a failed scope
  job runs the full suite.

- **Reusable workflows for a consumer repository** (`.github/workflows/reusable-*.yml`, called with
  `workflow_call`): go-qa on amd64 and arm64, a `CGO_ENABLED=0` cross build for linux/amd64 and
  linux/arm64, public safety (gitleaks over the tree and history, and a denylist from a
  `PRIVATE_TERMS` secret; a run with no secret fails, a fork's pull request included), and a release
  on a `vX.Y.Z` tag (`-trimpath -buildvcs=false`, `sha256sums.txt`, an SSH signature, a GitHub
  release). `docs/consumer-starter.md` lists the files a new repository adds. `consumer-proof.yml`
  runs each gate on a clean fixture consumer and on a planted defect, which must fail.

- **go-qa runs on linux/arm64.** `tools.lock` pins a sha256 for the linux/arm64 archive of every
  release tool (golangci-lint, ast-grep, gitleaks, actionlint) in `[checksums.linux_arm64]`, beside
  the linux/amd64 ones in `[checksums]`, and `go-qa install-tools` and `go-qa run` fetch the archive
  of the machine's architecture and verify it against that pin. A platform with no pin is still
  refused, naming the section to add. Before this, a run on an arm64 runner or container failed at
  the first release tool (fedora-desktop issue 426).

- **`gqaci.ci.setup-go-cache`, the new `ci` tool (`[tools] ci`, on by default).** It reads
  `.github/workflows/*.yml` and fails any `actions/setup-go` step that caches (its default) on a key
  that matches no file: `cache-dependency-path` naming nothing, or no `go.sum` at the root for the
  default key, which is what a module in a subdirectory gets. setup-go then restores nothing and
  every run downloads and rebuilds from cold. `cache: false` and a key holding a `${{ }}`
  expression are not judged. A consumer with such a workflow now fails its gate; name the module's
  `go.sum` in `cache-dependency-path`.

- **Sharding the test step across CI jobs: `go-qa run -t test --shard I/N --coverage-out DIR`**
  runs shard `I` of `N` (from 1) of every module's packages: the sorted `go list ./...` dealt out in
  turn, so the shards are disjoint and together hold every package, whichever machine lists them.
  The shard counts statements across the whole module and leaves its profile in `DIR`
  (`<module>.<I>of<N>.cover`); the coverage step does not judge a shard. A final job downloads every
  shard's profile into one directory and runs `go-qa run -t coverage --merge-coverage DIR`, which
  merges them and judges the floor once; it fails when a shard's profile is missing, or the profiles
  disagree on `N`, rather than reading a missing shard as code no test reaches. `--shard` cannot be
  combined with `--changed`, `-p` or `--merge-coverage`.

- **`go-qa run --changed --also-packages <dir>,...`** runs the named packages and their importers
  as if they had changed, for a change the diff cannot see (a file outside the root that their tests
  read). An entry is a root-relative package directory or `<dir>/...`; one that names no package is
  a usage error. Named packages are tested (without `-race`) but not counted by coverage, and the
  scope line counts them.

- **Every step prints its start and end with its wall time.** `go-qa: test: start`, then
  `go-qa: test: passed in 41.2s`, on stderr as the run goes, and a `go-qa stage times:` table with
  the total at the end. A long CI run now shows where its time went.

- **The test step prints its 10 slowest packages and 10 slowest tests** to stderr after it has run,
  with their elapsed times, from `go test -json`. The tests' own output, and a failure's text, are
  rebuilt from the JSON and read as before.
- **Documented: what a diff run does.** `--changed` tests the changed packages and, transitively,
  every package of the module that imports one (`-race` on the changed ones only); a change to
  `go.mod`, `go.sum`, `go.work`, `tools.lock`, the golangci configuration, the project record, the
  go-qa configuration file or a configured rule source widens the run to every package. A
  `when = "full"` stage never runs when `--changed` is given, widened or not. `CI=true` alone does
  not select diff mode: without `--changed` a run is a full run and runs those stages.

### Fixed

- **A library can use the reusable release workflow.** `commands` is optional: with none, the release
  is the source archive of the tag, checksummed and signed like a binary. The starter now puts public
  safety in its own workflow (tag pushes need it), gives a push a concurrency group of its own (the
  run, not the commit), says to list only the go.sum files that exist, and explains why the branch
  that adopts the workflows runs in full.
- **The reusable workflows gain what the first consumers needed.** Public safety scans a pull
  request's title and body for denylisted terms; a push to a release branch (`release-branch-regex`)
  runs the full suite; `go-version-file`, `cache-dependency-path` and (cross build) `tool-dir` serve
  a repository that keeps the go-qa tool directive in `qa/go.mod` with the code module at the root.
  `docs/consumer-starter.md` now states the check names branch protection must require, the
  concurrency group a caller wants, an actions-qa-ci job that runs on every push, and the
  `docs-paths` default.
- **`run --changed` works with a relative `--root`** (issue 28), as the README runs a nested module
  (`go -C qa tool go-qa --root .. run --changed --base origin/main`). The root is made absolute where
  it is resolved; before, every package was reported as outside the module and the run failed with a
  usage error.

### Changed

- **The test step uses Go's test cache in local runs.** `go-qa run` without `--ci` runs
  `go test -race` (with the coverage flags), so a test whose inputs did not change is answered from
  the cache. It ran `go test -race -shuffle=on -count=1`, which reran every test on every run.
- **Random order only in forced runs.** go never caches a run with `-shuffle`, so shuffling now
  happens only in a forced run: every CI run (`--ci`, or a `CI` variable that is set and not `false`
  or `0`), `--no-cache`, or `test.cache = false`. These add `-shuffle=on -count=1`. A local run is in
  source order.
- **`--changed` runs `-race` on the changed packages only.** Their importers' tests run without it.
  A race that only an importer's tests exercise is missed by a `--changed` run, and is caught by the
  full run and by every CI run.
- **A cached run refuses a `GOFLAGS` holding `-count` or `-shuffle`** and names the flag.

### Added

- `[test] cache` (default `true`) and `go-qa run --no-cache`.
- `[[stage]] when = "full"`: the stage runs in full runs only, never in a `--changed` run.
- A stage running `go test` with `-count` or `-shuffle` (directly, after `go -C <dir>`, or in
  `GOFLAGS` behind `env`) is a configuration error unless it says `when = "full"`.
