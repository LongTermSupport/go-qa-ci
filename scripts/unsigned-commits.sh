#!/usr/bin/env bash
# unsigned-commits.sh: fails when a commit has no verified signature.
#
# Reads on standard input a JSON array of commits, each {"sha", "verified", "reason", "subject"} as
# the public-safety workflow builds it from the GitHub API (a pull request's commits, or the commits
# a push adds). A commit is signed when GitHub verified its signature; a merge commit counts like any
# other, which is how a branch with one unsigned merge commit gets caught here and not only when it
# is refused at the push to a protected branch.
#
# Exit 0 when every commit is verified (or there are none), 1 when any is not, 2 on input that is
# not a JSON array of commits.
set -euo pipefail

input="$(cat)"
if ! jq -e 'type == "array" and all(.[]; type == "object" and has("sha") and has("verified"))' <<< "${input}" > /dev/null; then
  echo "::error::unsigned-commits.sh: standard input is not a JSON array of commits with sha and verified" >&2
  exit 2
fi

unsigned="$(jq -r '.[] | select(.verified != true) | "  \(.sha[0:12]) (\(.reason // "unsigned")): \(.subject // "")"' <<< "${input}")"
if [[ -n "${unsigned}" ]]; then
  echo "::error::commits without a verified signature, which a main that requires signed commits refuses:"
  printf '%s\n' "${unsigned}"
  echo "History is never rewritten or force-pushed: make the work again as signed commits (git commit -S) on a fresh ci/ branch from the default branch, or recreate an unsigned merge commit with git merge -S, push that branch and land it as a merge commit." >&2
  exit 1
fi
count="$(jq 'length' <<< "${input}")"
echo "all ${count} commit(s) carry a verified signature"
