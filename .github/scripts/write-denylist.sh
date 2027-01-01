#!/usr/bin/env bash
# Writes the denylist secret (passed as $DENYLIST) to a private file outside the checkout and
# exports its path as GQACI_DENYLIST for later steps. With an empty or unset secret it warns, writes
# no list and passes: a repository may have no private names, and a pull request from a fork
# receives no secrets. DENYLIST_SECRET_NAME names the secret in the warning (default
# GQACI_DENYLIST). DENYLIST_REQUIRED=true makes a missing list fail instead, except on a pull request
# from a fork: EVENT_NAME is pull_request and PR_HEAD_REPO differs from PR_BASE_REPO.
set -euo pipefail

name="${DENYLIST_SECRET_NAME:-GQACI_DENYLIST}"
required="${DENYLIST_REQUIRED:-false}"

case "${required}" in
    true | false) ;;
    *)
        echo "::error::DENYLIST_REQUIRED must be true or false, not '${required}'"
        exit 2
        ;;
esac

fork_pull_request=false
if [[ "${EVENT_NAME:-}" == "pull_request" && -n "${PR_BASE_REPO:-}" &&
    "${PR_HEAD_REPO:-}" != "${PR_BASE_REPO}" ]]; then
    fork_pull_request=true
fi

if [[ -z "${DENYLIST:-}" ]]; then
    if [[ "${required}" == "true" && "${fork_pull_request}" == "false" ]]; then
        echo "::error::${name} is required and is empty or not set," \
            "so private names cannot be checked"
        exit 1
    fi
    echo "::warning::${name} is empty or not set; the denylist scan does not run," \
        "so private names are not checked"
    exit 0
fi
umask 077
path="${RUNNER_TEMP:?}/public-safety-denylist"
printf '%s\n' "${DENYLIST}" > "${path}"
echo "GQACI_DENYLIST=${path}" >> "${GITHUB_ENV:?}"
