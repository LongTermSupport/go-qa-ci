# go-qa-ci own CI runtime audit, 2026-12-08

Measured on the runs of PR 65 (a change to `.claude/` only, so every workflow ran). Times are job
wall-clock seconds from the GitHub jobs API. Both runners are GitHub-hosted.

## Where the time goes

| Job | amd64 | arm64 | Share |
| --- | --- | --- | --- |
| `Go (fmt, vet, test, lint)` | 376 | 351 | the whole run: its `go test -race` step is 343 / 328 of that |
| consumer-proof, go-qa clean consumer | 61 | 38 | |
| consumer-proof, planted failing test | 54 | 20 | |
| Self-gate (`go-qa run --ci`) | 23 | 19 | |
| everything else | under 35 each | | |

Wall-clock of a run is the slowest job: about 6.5 minutes, set by `go test -race`. Within it the
packages run in parallel and four dominate: `internal/tools` 272 s, `internal/cli` 217 s,
`internal/defences` 102 s, `internal/vet` 57 s. Without `-race` the same packages take 79 s and
50 s locally, so the race detector costs about 4x on the two slowest. No single test is slow (the
slowest is 11 s without `-race`); the time is spread over many tests that each start `go` or tool
subprocesses.

## Findings, largest saving first

1. **Every pull-request commit runs the whole suite twice.** `ci.yml`, `consumer-proof.yml` and
   `public-safety.yml` trigger on `push` to `branches: ["**"]` and on `pull_request`. A push to a
   PR branch therefore starts both a `push` run and a `pull_request` run: PR 65 shows two complete
   sets (runs 48165276280 and 48165290743, and the same for the other two workflows), with the
   `-race` job twice on each runner. Change `push` to `branches: [main]` (public-safety keeps its
   `tags: ["**"]`). The required checks come from the `pull_request` run, so protection is
   unaffected. Saves about half of all runner minutes on every PR, with no loss of coverage. A
   branch pushed with no PR is then not tested until it has one; that is the proportionate default
   for a fork.
2. **Run `-race` where it adds information.** The race detector finds the same data races on both
   architectures; the second leg adds little beyond the native-arm64 proof that the plain tests
   already give. Option: `-race` on amd64 only, plain `go test` on arm64 (saves about 250 s of
   arm64 runner time per run, and the arm64 leg falls to about 100 s). The arm64 leg still runs
   every test natively, which is the owner's requirement. This is a judgement for the owner, so
   it is left as a proposal, not made.
3. **Withdrawn.** It proposed ignoring `.claude/**` in `consumer-proof.yml`'s path filter. The
   filter lists `.claude/**` on purpose (agent instructions are judged), and the filter applies to
   `push` only, so it never governed the pull-request runs.
4. **Nothing else is worth cutting.** The scope gate, self-gate, lint and scans are each under
   35 s. Tool installation is 7 to 11 s thanks to the cache. The fixtures in consumer-proof are
   the point of that workflow and run in parallel.

## Not recommended

- Dropping the arm64 leg anywhere: required by the owner's standing rule, and `armProtection`
  would flag it.
- Splitting `internal/tools` tests into a second job: the wall-clock gain is at most the
  difference to the next package (about 55 s) for another job's setup cost.
