# main protection wanted, 2026-12-08

For the owner. Read-only survey; nothing was changed. Check names are as CI prints them, both
architectures. A job skipped for a documentation-only change counts as passed, so these are safe to
require on every pull request. Settings other than the checks follow `lts-agentic-go-kit`, read live
today: signed commits required, force pushes and deletions refused, administrators included.

Linear history is **off** for go-qa-ci and actions-qa-ci: both merge with merge commits, and a linear
history rule would refuse them. (go-kit and ccy have it on today; that is theirs to settle.)

## lts-agentic-ccy: replace three stale names with six

Today it requires `cross-build / Cross build`, `public-safety / Secret scan (gitleaks)` and
`public-safety / Denylist scan (tree and history)`, which nothing reports any more. Wanted, whole list
(issue [ccy#150](https://github.com/LongTermSupport/lts-agentic-ccy/issues/150)):

- `actions-qa-ci`
- `go-qa / Scope`
- `go-qa / go-qa (ubuntu-24.04)`
- `go-qa / go-qa (ubuntu-24.04-arm)`
- `cross-build / Scope`
- `cross-build / Cross build (ubuntu-24.04)`
- `cross-build / Cross build (ubuntu-24.04-arm)`
- `public-safety / Secret scan (gitleaks) (ubuntu-24.04)`
- `public-safety / Secret scan (gitleaks) (ubuntu-24.04-arm)`
- `public-safety / Denylist scan (tree and history) (ubuntu-24.04)`
- `public-safety / Denylist scan (tree and history) (ubuntu-24.04-arm)`

## go-qa-ci: protect main (none today)

Issue [go-qa-ci#53](https://github.com/LongTermSupport/go-qa-ci/issues/53). Require a pull request and:

- `Scope of the change`
- `Go (fmt, vet, test, lint) (ubuntu-24.04)`
- `Go (fmt, vet, test, lint) (ubuntu-24.04-arm)`
- `Self-gate (go-qa run --ci) (ubuntu-24.04)`
- `Self-gate (go-qa run --ci) (ubuntu-24.04-arm)`
- `Workflow and script lint`
- `actions-qa-ci`
- `Secret scan (gitleaks) (ubuntu-24.04)`
- `Secret scan (gitleaks) (ubuntu-24.04-arm)`
- `Denylist scan (tree and history) (ubuntu-24.04)`
- `Denylist scan (tree and history) (ubuntu-24.04-arm)`

The consumer-proof jobs are left out: they run only when the reusable workflows change.

## actions-qa-ci: protect main (none today)

Issue [actions-qa-ci#79](https://github.com/LongTermSupport/actions-qa-ci/issues/79). Require a pull request and:

- `CI` (the gate: it needs every job below and fails unless each passed on both architectures)
- `Scope`
- `Checks (ubuntu-24.04)`
- `Checks (ubuntu-24.04-arm)`
- `Dogfood php-qa-ci (ubuntu-24.04)`
- `Dogfood php-qa-ci (ubuntu-24.04-arm)`
