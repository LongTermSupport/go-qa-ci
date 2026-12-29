#!/usr/bin/env bash
# Writes the denylist secret (passed as $DENYLIST) to a private file outside the checkout and
# exports its path as GQACI_DENYLIST for later steps. With an empty or unset secret it warns, writes
# no list and passes: a repository may have no private names, and a pull request from a fork
# receives no secrets. DENYLIST_SECRET_NAME names the secret in the warning (default
# GQACI_DENYLIST).
set -euo pipefail

name="${DENYLIST_SECRET_NAME:-GQACI_DENYLIST}"

if [[ -z "${DENYLIST:-}" ]]; then
    echo "::warning::${name} is empty or not set; the denylist scan does not run," \
        "so private names are not checked"
    exit 0
fi
umask 077
path="${RUNNER_TEMP:?}/public-safety-denylist"
printf '%s\n' "${DENYLIST}" > "${path}"
echo "GQACI_DENYLIST=${path}" >> "${GITHUB_ENV:?}"
