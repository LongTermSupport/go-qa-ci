#!/usr/bin/env bash
# ci-scope begin
# Decides how much QA a run owes (the owner's rule: QA proves that CHANGES are SAFE; anything not
# changed is not tested; a comprehensive run only where it really matters). Writes mode, reason
# and base to $GITHUB_OUTPUT:
#   mode full      everything: the whole suite
#   mode diff      only what changed against base, and what depends on it
#   mode docs-only only documentation changed: the repo-wide defences (record, suppression, summary,
#                  docs, ci) still run, the Go stages and the cross build do not
# reason names the trigger: release-pr (a pull request that cuts a release: a release branch or a
# "Release X.Y.Z" title), release-branch (a push to a release branch), release-tag, manual, scheduled, judge-change (a change a
# diff cannot bound: workflows, QA and lint configuration, go.mod/go.sum, pinned tool versions),
# docs-only, no-change or diff.
# The same block is inlined in reusable-go-qa.yml and reusable-cross-build.yml; tests/ci holds the
# copies equal to .github/scripts/ci-scope.sh and runs it on every case.
set -euo pipefail

event="${GITHUB_EVENT_NAME:?}"
ref="${GITHUB_REF:-}"
head_ref="${HEAD_REF:-}"
base_ref="${BASE_REF:-}"
before="${BEFORE:-}"
default_branch="${DEFAULT_BRANCH:-main}"
judge_paths="${JUDGE_PATHS:?}"
docs_paths="${DOCS_PATHS:?}"
release_regex="${RELEASE_BRANCH_REGEX:?}"
release_title_regex="${RELEASE_TITLE_REGEX:?}"
pr_title="${PR_TITLE:-}"

emit() {
  printf 'mode=%s\nreason=%s\nbase=%s\n' "$1" "$2" "$3" >> "${GITHUB_OUTPUT:?}"
  echo "scope: ${1} (${2})${3:+, against ${3}}"
}

if [[ "${event}" == "workflow_dispatch" ]]; then
  emit full manual ""
  exit 0
fi
if [[ "${event}" == "schedule" ]]; then
  emit full scheduled ""
  exit 0
fi
if [[ "${event}" == "push" && "${ref}" == refs/tags/v* ]]; then
  emit full release-tag ""
  exit 0
fi
# A push to a release branch is the release being prepared: the whole suite.
if [[ "${event}" == "push" && "${ref}" == refs/heads/* && "${ref#refs/heads/}" =~ ${release_regex} ]]; then
  emit full release-branch ""
  exit 0
fi
# A push to the default branch is never a full run by itself: that line is often the dev line.
if [[ "${event}" == "pull_request" ]] && { [[ "${head_ref}" =~ ${release_regex} ]] || [[ "${pr_title}" =~ ${release_title_regex} ]]; }; then
  emit full release-pr "origin/${base_ref}"
  exit 0
fi

# What the change is measured against. A pull request: its target branch. A branch other than the
# default one: the merge base with the default branch, the whole branch, not the last push, so a
# documentation commit cannot carry a red code commit through. The default branch is often the dev
# line: a push to it is measured against what it was before the push (a history the push rewrote
# can be missing from the clone, and nothing can then be measured: the whole suite runs).
if [[ "${event}" == "pull_request" ]]; then
  base="origin/${base_ref}"
elif [[ "${ref}" != "refs/heads/${default_branch}" ]]; then
  base="origin/${default_branch}"
elif [[ -n "${before}" && ! "${before}" =~ ^0+$ ]]; then
  if ! git cat-file -e "${before}^{commit}" 2> /dev/null; then
    emit full no-base ""
    exit 0
  fi
  base="${before}"
else
  base="origin/${default_branch}"
fi
if ! git rev-parse --verify --quiet "${base}^{commit}" > /dev/null; then
  emit full no-base ""
  exit 0
fi

# Patterns are git pathspecs: a "*" crosses "/", a pattern without one names a path from the root.
# Pathspec magic (a leading ":") is refused: it would change what the pattern means.
mapfile -t judge < <(printf '%s\n' "${judge_paths}" | grep -v '^[[:space:]]*$' || true)
mapfile -t docs < <(printf '%s\n' "${docs_paths}" | grep -v '^[[:space:]]*$' || true)
excludes=()
for pattern in "${judge[@]}" "${docs[@]}"; do
  if [[ "${pattern}" == :* ]]; then
    echo "scope: the pattern '${pattern}' starts with ':'; pathspec magic is not allowed in judge-paths or docs-paths" >&2
    exit 2
  fi
done
for pattern in "${docs[@]}"; do
  excludes+=(":(exclude)${pattern}")
done

# The files changed since the base (its merge base, for a pull request), narrowed by pathspecs. A
# failing git is a failing script, never "nothing changed".
changed_files() {
  git diff --name-only "${base}...HEAD" -- "$@" 2> /dev/null || git diff --name-only "${base}" HEAD -- "$@"
}

judged=""
if (( ${#judge[@]} > 0 )); then
  judged="$(changed_files "${judge[@]}")"
fi
everything="$(changed_files)"
undocumented="$(changed_files . "${excludes[@]}")"

if [[ -n "${judged}" ]]; then
  emit full judge-change "${base}"
elif [[ -z "${everything}" ]]; then
  emit docs-only no-change "${base}"
elif [[ -z "${undocumented}" ]]; then
  emit docs-only docs-only "${base}"
else
  emit diff diff "${base}"
fi
# ci-scope end
