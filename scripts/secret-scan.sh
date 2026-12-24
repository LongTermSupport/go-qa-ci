#!/usr/bin/env bash
# Secret scan with gitleaks (https://github.com/gitleaks/gitleaks), default rule set, redacted
# output. Complements scripts/public-safety-scan.sh: that one catches project-specific terms from an
# external denylist, this one catches credentials, keys and tokens by pattern and entropy.
#
# Usage: scripts/secret-scan.sh [mode]
#   --history   every commit reachable from any ref (default; pre-push, CI, pre-publication audit)
#   --staged    staged changes (pre-commit)
#   --tree      tracked files in the working tree
#
# No suppression route: a tracked .gitleaks.toml or .gitleaksignore is refused and inline
# `gitleaks:allow` comments are ignored. A false positive is fixed by changing the content (for
# example a value from placeholders/list.tsv, the one list of clearly fake values) or, if that is
# impossible, by changing this script or that list in review.
# The gitleaks version used in CI is pinned in tools.lock, with the sha256 of its archive.
set -euo pipefail

if ! command -v gitleaks > /dev/null; then
    echo "secret-scan: gitleaks is not installed (scripts/install-tools.sh gitleaks installs the version tools.lock pins)" >&2
    exit 2
fi
repo_dir="$(git rev-parse --show-toplevel)"
for config in .gitleaks.toml .gitleaksignore; do
    if [[ -e "${repo_dir}/${config}" ]]; then
        echo "secret-scan: ${config} is not allowed; it would let findings be suppressed" >&2
        exit 2
    fi
done

work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
# The one configuration gitleaks gets: its default rules plus the allowlists generated from
# placeholders/list.tsv (whole secrets, per rule, nothing else). It is read from go-qa-ci's own tree
# by absolute path, never from the repository being scanned, so a consumer cannot shadow it.
script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
placeholder_config="${script_dir}/../placeholders/gitleaks.toml"
if [[ ! -f "${placeholder_config}" ]]; then
    echo "secret-scan: ${placeholder_config} is missing; go-qa-ci is not whole" >&2
    exit 2
fi
placeholder_config="$(cd -- "$(dirname -- "${placeholder_config}")" && pwd -P)/gitleaks.toml"
# An empty ignore directory, so no ignore file from anywhere else applies.
common=(--no-banner --redact --ignore-gitleaks-allow --gitleaks-ignore-path "${work}" --config "${placeholder_config}")

mode="${1:---history}"
case "${mode}" in
    --history)
        gitleaks git "${common[@]}" --log-opts="--all" "${repo_dir}"
        ;;
    --staged)
        gitleaks git "${common[@]}" --pre-commit --staged "${repo_dir}"
        ;;
    --tree)
        mkdir "${work}/tree"
        # Contents come from git blobs, never from the working files, so a symlink is scanned as
        # its target string and nothing outside the repository is read.
        while IFS= read -r -d '' entry; do
            read -r file_mode blob_id _ <<< "${entry%%$'\t'*}"
            file="${entry#*$'\t'}"
            [[ "${file_mode}" == 160000 ]] && continue # a submodule pin has no blob here
            mkdir -p "${work}/tree/$(dirname -- "${file}")"
            git -C "${repo_dir}" cat-file blob "${blob_id}" > "${work}/tree/${file}"
        done < <(git -C "${repo_dir}" ls-files -s -z)
        gitleaks dir "${common[@]}" "${work}/tree"
        ;;
    *)
        echo "secret-scan: unknown mode ${mode}" >&2
        exit 2
        ;;
esac
echo "secret-scan: clean (${mode})"
