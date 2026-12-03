# gqaci.ci.setup-go-cache

## What it flags

An `actions/setup-go` step in `.github/workflows/*.yml` that caches (its default) on a key that
matches no file: `cache-dependency-path` names no file of the repository, or, when it is not set,
there is no `go.sum` at the repository root.

## Why

setup-go keys the module and build caches on the hash of the files `cache-dependency-path` names,
else of `go.sum` at the root. With nothing to hash it restores nothing, so every run downloads the
modules and rebuilds from cold: the runner redoes work whose inputs did not change. For a module
that is not at the root, the default key is the usual cause.

## How to fix correctly

Set `cache-dependency-path` on the step to the module's `go.sum`, for a module in `sub/`:

```yaml
- uses: actions/setup-go@v5
  with:
    go-version-file: sub/go.mod
    cache-dependency-path: sub/go.sum
```

Name every module's `go.sum` (one per line, or a glob such as `**/go.sum`) when the workflow builds
several. Do not switch the cache off to pass: `cache: false` is not flagged, but it is the same
cold start by choice. A key built from a `${{ }}` expression is not judged.

## Suppression

Not suppressible. Fix the key.
