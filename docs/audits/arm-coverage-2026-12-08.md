# arm64 coverage audit, 2026-12-08

Read-only audit for the owner's word that every ccy, teamchat and go repo has full arm64 testing in
Actions. Sources: the workflows on each default branch and the live branch protection of `main`.
Latest releases then: go-qa-ci v0.4.0, actions-qa-ci v0.5.0.

| Repo | go-qa-ci pin | actions-qa-ci pin | Test, build and scan jobs with an arm64 leg on push | `main` protection requires the arm64 legs | Issue |
| --- | --- | --- | --- | --- | --- |
| lts-agentic-ccy | v0.3.0 (`9261232`) | v0.4.0 (`a300cf2`) | go-qa, cross-build, public-safety, judge: yes. Tag release smoke runs on arm64. | go-qa and the actions-qa-ci gate: yes. cross-build and public-safety: **no**, the required names are the old unsuffixed ones, which nothing reports now | [ccy#150](https://github.com/LongTermSupport/lts-agentic-ccy/issues/150) |
| lts-agentic-teamchat | v0.3.0 (`9261232`) | v0.4.0 (`a300cf2`) | go-qa, cross-build, public-safety, judge: yes. Tag release smoke runs on arm64. | yes, both runners for every check | none |
| lts-agentic-go-kit | v0.3.0 (`9261232`) | v0.4.0 (`a300cf2`) | go-qa, cross-build, public-safety, judge: yes. No release workflow. | yes, both runners for every check | none |
| go-qa-ci | itself | v0.4.0 | go, self-gate, public-safety, consumer-proof: yes | **no**, `main` is unprotected | [go-qa-ci#53](https://github.com/LongTermSupport/go-qa-ci/issues/53) |
| actions-qa-ci | none (does not call go-qa-ci) | itself | `Checks` and the php-qa-ci dogfood: yes. `update-tools` runs `go vet` and `go test` on amd64 only (schedule and manual run). | **no**, `main` is unprotected | [actions-qa-ci#79](https://github.com/LongTermSupport/actions-qa-ci/issues/79) |
| lightning-lts | none | none | **none**: no workflows at all | unreadable (private repository, plan limit) | [lightning-lts#18](https://github.com/LongTermSupport/lightning-lts/issues/18) |

Notes:

- Every push to a branch runs CI in ccy, teamchat, go-kit and go-qa-ci, so main is covered. actions-qa-ci
  runs it on pushes to main that change more than documentation.
- The pins of go-qa-ci (v0.3.0) and actions-qa-ci (v0.4.0) in the three consumers are behind the latest
  releases; this is a version gap, not an arm64 gap, so no issue was filed.
- Changing branch protection needs the owner; none was changed here.
