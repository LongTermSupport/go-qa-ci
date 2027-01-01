# A new Go repository on go-qa-ci: the files to add

A repository adopts go-qa-ci's whole pipeline with the files below and nothing else. Every workflow
is a reusable workflow of this repository (`.github/workflows/reusable-*.yml`), so the pipeline is
maintained here and a consumer only calls it. Replace `<sha>` with one go-qa-ci commit (the one a release tag such as `v0.1.0` points at is a good
choice; a `uses:` pinned by commit cannot be moved by retagging), the same one
in every `uses:` and `go-qa-ci-ref` below and in `go.mod`: the pipeline that runs is then the one
that was reviewed, and moving to a new go-qa-ci is one reviewed change of that value.

| Gate                | Where it runs                                  | What it is                                                                                                                         |
| ------------------- | ---------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| go-qa               | `reusable-go-qa.yml`, amd64 and arm64          | `go tool go-qa run`: tests under `-race`, vet, golangci-lint, govulncheck, the coverage floor, the project record, project stages |
| cross build         | `reusable-cross-build.yml`                     | `CGO_ENABLED=0`, every command, linux/amd64 and linux/arm64                                                                        |
| public safety       | `reusable-public-safety.yml`                   | gitleaks over the tree and every commit, and the denylist from the `PRIVATE_TERMS` secret over the tree, every ref and commit, and a pull request's title and body |
| workflows           | `LongTermSupport/actions-qa-ci`                | lint of the workflows themselves                                                                                                   |
| release             | `reusable-release.yml`, on a `vX.Y.Z` tag      | `-trimpath -buildvcs=false` builds, `sha256sums.txt`, an SSH signature, a GitHub release                                           |

## 1. The tool directive (`go.mod`)

```sh
go get -tool github.com/LongTermSupport/go-qa-ci/cmd/go-qa@<sha>
```

This adds `tool github.com/LongTermSupport/go-qa-ci/cmd/go-qa` to `go.mod` and pins the version in
`go.sum`. `go tool go-qa` is then the one entry point, locally and in CI. A module that is not at the
repository root has its own `go.mod` and gets the directive there (`module-dir` below).

## 2. The configuration (`qa/go-qa.toml`)

```toml
[record]
# Who may sign a project-record decision (docs/record.md). A role is enough.
deciders = ["repository-owner"]

[coverage]
fail_under_statements = 90

# A project stage runs a command go-qa does not know, with its own build tags: see docs/stages.md.
# [[stage]]
# name = "tagged-tests"
# phase = "runners"
# says = "tests behind the integration build tag"
# command = ["go", "test", "-tags", "integration", "./..."]
```

The coverage floor, the record and the project stages live here, in one place; the workflows take
no input for them.

## 3. The caller (`.github/workflows/ci.yml`)

```yaml
name: CI
on:
  push:
    branches: ["**"]
    tags: ["v[0-9]+.[0-9]+.[0-9]+"]
  pull_request:
  workflow_dispatch:
  schedule:
    - cron: "17 4 * * 1" # optional: a weekly full run, a net for drift
permissions:
  contents: read
# A pull request's older run is cancelled by its newer push; a push is never cancelled, so no scan of
# the default branch is lost. A push has a group of its own (the run, not the commit: a fast-forward of
# the default branch to a branch's head pushes the same commit twice, and two runs of one commit would
# share a group and replace each other).
concurrency:
  group: ci-${{ github.event_name == 'pull_request' && github.ref || github.run_id }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}
jobs:
  go-qa:
    uses: LongTermSupport/go-qa-ci/.github/workflows/reusable-go-qa.yml@<sha>
    # with:
    #   module-dir: src      # a module that is not at the root
  cross-build:
    uses: LongTermSupport/go-qa-ci/.github/workflows/reusable-cross-build.yml@<sha>
    with:
      commands: |
        ./cmd/tool
        ./cmd/other
  workflows:
    runs-on: ubuntu-24.04
    permissions:
      contents: read
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          persist-credentials: false
      - uses: LongTermSupport/actions-qa-ci@cedb67d172c093bdc27fcd36ea15de262910b244 # v0.3.0
```

Public safety is its own workflow (`.github/workflows/public-safety.yml`), because it scans more
events than the CI does, tag pushes included:

```yaml
name: Public safety
on:
  push:
    branches: ["**"]
    tags: ["**"]
  pull_request:
  schedule:
    - cron: "29 4 * * 1"
permissions:
  contents: read
concurrency:
  group: public-safety-${{ github.event_name == 'pull_request' && github.ref || github.run_id }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}
jobs:
  public-safety:
    uses: LongTermSupport/go-qa-ci/.github/workflows/reusable-public-safety.yml@<sha>
    with:
      go-qa-ci-ref: <sha>
    secrets:
      PRIVATE_TERMS: ${{ secrets.PRIVATE_TERMS }}
```

The `workflows` job runs on every push and pull request, not only on pull requests: a protected branch
that receives no pull requests still needs the check to report on its pushes. Pin the actions-qa-ci
release the repository has adopted.

### The names of the checks

A job that calls a reusable workflow reports each of the workflow's jobs as `<caller job> / <inner
job>`, so branch protection must require these names (with the caller job ids above, which set the
prefix; a `name:` on the caller job replaces it):

| Caller job      | Checks to require                                                                                    |
| --------------- | ---------------------------------------------------------------------------------------------------- |
| `go-qa`         | `go-qa / go-qa (ubuntu-24.04)`, `go-qa / go-qa (ubuntu-24.04-arm)`, `go-qa / Scope`                   |
| `cross-build`   | `cross-build / Cross build (ubuntu-24.04)`, `... (ubuntu-24.04-arm)`, `cross-build / Scope`           |
| `public-safety` | `public-safety / Secret scan (gitleaks) (<runner>)`, `public-safety / Denylist scan (tree and history) (<runner>)`, `public-safety / Signed commits (<runner>)`, each for both runners |
| `release`       | `release / Build`, `release / Smoke (linux/amd64)`, `... (linux/arm64)`, `release / Sign and publish` (on a tag only: do not require it on branches) |
| `workflows`     | `workflows`                                                                                           |

The `go-qa (...)` names follow `runners`: a repository that passes a different list requires those.

`cache-dependency-path` lists the go.sum files that exist: a module with no dependencies has none, and
setup-go fails on a listed path that matches nothing. List only the ones the repository has.

### A repository that keeps the tool in `qa/`

When the `go-qa` tool directive lives in `qa/go.mod` and the code module is at the root, run go-qa
from `qa/` and point it back at the root, and name the root's `go.mod` and `go.sum` files:

```yaml
  go-qa:
    uses: LongTermSupport/go-qa-ci/.github/workflows/reusable-go-qa.yml@<sha>
    with:
      module-dir: qa
      command: go tool go-qa --root .. run
      go-version-file: go.mod
      cache-dependency-path: |
        go.sum
        qa/go.sum
  cross-build:
    uses: LongTermSupport/go-qa-ci/.github/workflows/reusable-cross-build.yml@<sha>
    with:
      commands: ./cmd/tool
      tool-dir: qa
      cache-dependency-path: |
        go.sum
        qa/go.sum
```

## What a run tests: only what changed, the full suite where it matters

QA proves that a change is safe; anything not changed is not tested. A `scope` job in `reusable-go-qa.yml`
and `reusable-cross-build.yml` reads the event and the diff and decides:

| Trigger (the `reason` the scope job prints) | What runs                                                                                                        |
| ------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `docs-only`                                 | only the repo-wide defences (record, suppression, summary, docs, ci: seconds); the cross build's steps skip. The jobs still run and pass, so each required check reports under its own name. Documentation is `docs-paths` |
| `diff` (an ordinary push or pull request)   | `go-qa run --changed --base <base>`: the changed packages and the packages that import them; the cross build compiles that set for each platform (`go-qa run -t build --changed`) |
| `judge-change`                              | the full suite: a change to a workflow, `qa/`, a golangci configuration, `go.mod`, `go.sum`, `tools.lock` (`judge-paths`), which a diff cannot bound |
| `release-tag`                               | the full suite, on a pushed `vX.Y.Z` tag                                                                         |
| `release-pr`                                | the full suite, on a pull request that cuts a release: its branch matches `release-branch-regex` or its title `release-title-regex` |
| `release-branch`                            | the full suite, on a push to a branch matching `release-branch-regex` (a `release/**` branch)                   |
| `manual`                                    | the full suite, on `workflow_dispatch` (or `scope: full`)                                                        |
| `scheduled`                                 | the full suite, on the weekly schedule                                                                           |

A push to the default branch is never a full run by itself (it is often the dev line): it is measured
like any other push, and the full suite waits for the release pull request, the release tag, a manual
run, a judge-change or the schedule. The base of a pull request is its target branch; of a push to any other branch, the merge base with the
default branch, so a documentation commit cannot carry an earlier red code commit of the branch through;
of a push to the default branch, what it was before the push. A base that cannot be found (a rewritten
history) runs the full suite rather than guess, and so does a scope job that fails: the jobs run whatever
the scope job did, so a required check is never left skipped. Job names do not change with the scope.
On the branch that adopts these workflows, every push runs the full suite, a documentation one included:
the branch's own change is the workflows, a judge-change, and each push is measured from the merge base
with the default branch. That is the scope working, not a bug; it ends when the branch is merged.
A test that reads a documentation file belongs outside `docs-paths`. Public safety is the exception: it
scans every push, a documentation one included, because that is where a leaked term would be published.

Inputs of the reusable workflows:

| Workflow       | Input            | Default                           | Meaning                                                                    |
| -------------- | ---------------- | --------------------------------- | -------------------------------------------------------------------------- |
| go-qa          | `module-dir`     | `.`                               | the directory of the `go.mod` with the tool directive                      |
|                | `command`        | `go tool go-qa run`               | the go-qa command line, run in `module-dir`; the scope appends its flags   |
|                | `go-version-file` | `<module-dir>/go.mod`            | the go.mod whose toolchain is installed (all but public safety)            |
|                | `cache-dependency-path` | `<module-dir>/go.sum`      | the go.sum files the caches are keyed on, one per line (all but public safety) |
|                | `runners`        | `["ubuntu-24.04", "ubuntu-24.04-arm"]` | one job per runner label, while `arm64` is true                       |
|                | `setup-python`   | empty                             | a Python version installed before go-qa (`3.13`), for tests that run it    |
|                | `apt-packages`   | empty                             | packages `apt-get install`ed before go-qa (`tmux`), separated by spaces    |
| every workflow | `arm64`          | `true`                            | `false` is the explicit opt-out: amd64 only                                |
| go-qa, cross build | `scope`      | `auto`                            | `full` forces the whole suite                                              |
|                | `judge-paths`    | workflows, `qa/`, go.mod, go.sum, tools.lock, golangci config | globs, one per line: a change to one runs the full suite |
|                | `docs-paths`     | `*.md`, `docs/*.md`, `LICENSE`, `LICENSE.*`, `CHANGELOG` | globs, one per line: a change of only these runs only the repo-wide defences |
|                | `release-branch-regex` | `^release([/-].*)?$`        | a pull request from, or a push to, such a branch is a release being cut: the full suite runs |
|                | `release-title-regex` | `^Release v?[0-9]+\.[0-9]+\.[0-9]+` | a pull request with such a title cuts a release: the full suite runs |
| cross build    | `module-dir`     | `.`                               | the module                                                                 |
|                | `tool-dir`       | `module-dir`                      | the directory whose go.mod holds the go-qa tool directive                  |
|                | `go-qa-tool`     | `go-qa`                           | the tool directive's name, for the scoped build                            |
|                | `commands`       | required                          | one package path per line                                                  |
|                | `platforms`      | `linux/amd64 linux/arm64`         | GOOS/GOARCH pairs                                                          |
| public safety  | `go-qa-ci-ref`   | required                          | the go-qa-ci commit, the same as after the `@` of `uses:`                  |
|                | `require-signed-commits` | `true`                    | fails a pull request or push that adds a commit GitHub does not verify (a merge commit too); `false` is the explicit opt-out |
|                | `require-private-terms` | `false`                    | `true` fails a run whose `PRIVATE_TERMS` is empty or not set, except a pull request from a fork |
| release        | `module-dir`     | `.`                               | the module                                                                 |
|                | `commands`       | empty                             | one `./cmd/tool` or `name=./cmd/tool` per line; empty ships the source archive (a library) |
|                | `platforms`      | `linux/amd64 linux/arm64`         | GOOS/GOARCH pairs                                                          |
|                | `smoke-args`     | `--version`                       | every built command is run with these, on a runner of its own platform, before signing; empty skips |
|                | `artifact-name`  | `release-dist`                    | the artifact the jobs share; distinct per call within one run              |
|                | `tag`            | the pushed tag                    | `vX.Y.Z`                                                                   |
|                | `publish`        | `true`                            | `false` builds, signs and verifies without a release (a dry run)           |

Every reusable workflow runs on arm64 as well as amd64 by default, the same work on both. A caller
opts out only with `arm64: false`, never by omission. The arm64 job needs a runner labelled
`ubuntu-24.04-arm`. GitHub provides it free to public repositories; a private repository without
such a runner would queue that job forever, so it passes `arm64: false` until it has one. The
release workflow builds once, runs each platform's binaries on a runner of that platform (`Smoke`),
and signs and publishes those same files only when every smoke job passed. With `arm64: false` the
arm64 binaries are published unrun. A caller that uses the release workflow more than once in a run
gives each call its own `artifact-name`.

`expect-failure` (with `expected-message`) exists on every reusable workflow and is for proving a
gate on a planted defect (`.github/workflows/consumer-proof.yml` does): the job passes only when the
gate fails and prints that message. A consumer does not set it.

## 4. The release caller (`.github/workflows/release.yml`)

```yaml
name: Release
on:
  push:
    tags: ["v[0-9]+.[0-9]+.[0-9]+"]
permissions:
  contents: write
jobs:
  release:
    uses: LongTermSupport/go-qa-ci/.github/workflows/reusable-release.yml@<sha>
    with:
      commands: |
        ./cmd/tool
        ./cmd/other
    secrets:
      RELEASE_SIGNING_KEY: ${{ secrets.RELEASE_SIGNING_KEY }}
```

A library with no command leaves `commands` out: the release is then the source archive of the tag
(`<repository>_<tag>_source.tar.gz`), checksummed and signed like a binary.

A downloader verifies a release with the key's public half:

```sh
echo "release $(cat release-key.pub)" > allowed_signers
ssh-keygen -Y verify -f allowed_signers -I release -n goqaci-release -s sha256sums.txt.sig < sha256sums.txt
sha256sum --check sha256sums.txt
```

## What the repository owner sets, once

Two repository secrets, and nothing else in the settings:

- `PRIVATE_TERMS`: the denylist, one extended regular expression per line (`docs/denylist.example`
  shows the format). It never enters the repository or a log. A run with no such secret, or an empty
  one, **warns and passes** without the denylist scan: no private name is checked. A secret that is
  not empty but holds no pattern is refused. A repository that has a list and means it to be applied
  sets `require-private-terms: true`, and a missing or mistyped secret then **fails**.
- `RELEASE_SIGNING_KEY`: an unencrypted OpenSSH private key. A release with no key fails: a release
  is signed or it is not made. A release also fails when its tag does not point at the commit being
  built, so it runs on the pushed tag, not on a branch with a `tag` input.

Pull requests from forks, and Dependabot's, receive no repository secrets, so `PRIVATE_TERMS` is
empty there and they are not checked for private names until a run that has the list sees them. Add
the secret under Dependabot's secrets too if those should be checked.

With `require-private-terms: true`, a fork's pull request still warns and passes, so that outside
contributions are not all refused. Dependabot's pull requests fail unless the list is also set as a
Dependabot secret.

## What this does not include

- The go-deps allowlist (vendored, pinned, a reason per module) is not part of go-qa-ci.
- Branch protection (required checks, signed commits, no force push) is a repository setting.
- A repository's own agent tooling and hooks.
