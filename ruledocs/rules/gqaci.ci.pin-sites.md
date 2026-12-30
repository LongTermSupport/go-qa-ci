# gqaci.ci.pin-sites

## What it flags

A place in `.github/workflows/*.yml` that names the go-qa-ci commit, when the places do not all name
the same one: a `uses:` of a go-qa-ci workflow or action, or a `go-qa-ci-ref` input. A reference that
is not a full 40-character commit (a branch, a tag, a short commit) is flagged too.

A `require` of go-qa-ci in a `go.mod` of the project whose release is not the commit the workflow
places name is flagged at its line. The release's commit is read from the Go module cache; a
pseudo-version names it by its last 12 characters. A release the cache records as fetched from
another tag is flagged too; one fetched by a branch is compared by its commit. A `go.mod` under
`testdata`, `vendor` or a directory starting with `.` or `_` is not read; any other that does not
parse fails the check.

## Why

A workflow that calls go-qa-ci runs the gate of one commit and checks out the tools of another when
its places differ. Each place passes on its own, and the run tests a combination nobody chose. A
branch, a tag or a short commit moves or is ambiguous, so the commit that ran is not the commit that
is named.

## How to fix correctly

Name one full 40-character commit in every place at once: each `uses:` and each `go-qa-ci-ref`.

```yaml
uses: LongTermSupport/go-qa-ci/.github/workflows/reusable-go-qa.yml@<40-character commit>
with:
  go-qa-ci-ref: <the same 40-character commit>
```

## Limits

An expression (`${{ }}`) names no commit until the workflow runs, and a workflow of this repository
is called by path: both are printed as not checked and never pass silently. A release is printed as
not compared, with its `go.mod` and the reason, when the module cache has no entry for it, the entry
records no commit or another repository, or a `replace` directive stands in for the module. A project
whose `go.mod` files do not require go-qa-ci is told that no release is compared. Only
`.github/workflows/*.yml` and `*.yaml` are read, not composite actions.

## Suppression

Not suppressible. Name one release.
