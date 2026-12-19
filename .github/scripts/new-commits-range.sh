#!/usr/bin/env bash
# Works out what the denylist scan must read on this event, as GITHUB_OUTPUT lines:
#   mode=range   range=<A..B>   the commits the change adds (a pull request: its commits not in the
#                               base; a push to a branch: the pushed range)
#   mode=tag                    a tag push adds no commit; the tag's own message is scanned instead
#   mode=history                the full audit of every ref (a scheduled or manual run, which reports and
#                               gates nothing; also any event this does not know, as before)
# An event whose range cannot be worked out is refused (exit 2): a scan that cannot say what it
# covers must not read as one that passed.
#
# Environment: EVENT_NAME, PR_BASE_SHA, PR_HEAD_SHA, BEFORE, SHA, REF_TYPE, DEFAULT_BRANCH.
set -euo pipefail

event="${EVENT_NAME:?EVENT_NAME is required}"
zeros='^0+$'

known_commit() {
    [[ -n "${1:-}" && ! "$1" =~ ${zeros} ]] && git cat-file -e "$1^{commit}" 2> /dev/null
}

case "${event}" in
    pull_request)
        if ! known_commit "${PR_BASE_SHA:-}" || ! known_commit "${PR_HEAD_SHA:-}"; then
            echo "new-commits-range: the pull request's base or head commit is not in this checkout" >&2
            exit 2
        fi
        echo "mode=range"
        echo "range=${PR_BASE_SHA}..${PR_HEAD_SHA}"
        ;;
    push)
        if [[ "${REF_TYPE:-}" == "tag" ]]; then
            echo "mode=tag"
            exit 0
        fi
        sha="${SHA:?SHA is required}"
        if known_commit "${BEFORE:-}"; then
            echo "mode=range"
            echo "range=${BEFORE}..${sha}"
        elif git rev-parse --verify --quiet "refs/remotes/origin/${DEFAULT_BRANCH:?DEFAULT_BRANCH is required}" > /dev/null; then
            # A new branch, or history that was rewritten: what it adds is what the default branch lacks.
            echo "mode=range"
            echo "range=origin/${DEFAULT_BRANCH}..${sha}"
        elif [[ "${BEFORE:-}" =~ ${zeros} ]]; then
            # The first push of a repository: everything it holds is new.
            echo "mode=range"
            echo "range=${sha}"
        else
            echo "new-commits-range: cannot tell what this push adds" >&2
            exit 2
        fi
        ;;
    *)
        # A scheduled or manual run, and any event this does not know: the full audit, as before.
        echo "mode=history"
        ;;
esac
