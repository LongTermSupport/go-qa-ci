#!/usr/bin/env bash
# Writes the denylist secret (passed as $DENYLIST) to a private file outside the checkout and
# exports its path as GQACI_DENYLIST for later steps. A missing secret fails the job, except on pull
# requests from forks when FORK_PR is "true", which receive no secrets: those are scanned again when
# merged. DENYLIST_SECRET_NAME names the secret in the message (default GQACI_DENYLIST).
set -euo pipefail

name="${DENYLIST_SECRET_NAME:-GQACI_DENYLIST}"

if [[ -z "${DENYLIST:-}" ]]; then
    if [[ "${FORK_PR:-false}" == "true" ]]; then
        echo "::warning::${name} is not available to pull requests from forks; the denylist scan runs after merge"
        exit 0
    fi
    echo "::error::repository secret ${name} is not set; the public-safety denylist scan cannot run"
    exit 1
fi
umask 077
path="${RUNNER_TEMP:?}/public-safety-denylist"
printf '%s\n' "${DENYLIST}" > "${path}"
echo "GQACI_DENYLIST=${path}" >> "${GITHUB_ENV:?}"
