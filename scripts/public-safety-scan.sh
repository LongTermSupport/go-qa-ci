#!/usr/bin/env bash
# Public-safety scan: fails when repository content matches any term in a denylist that is kept
# OUTSIDE this repository (so the list itself is never published).
#
# Usage:
#   GQACI_DENYLIST=/path/to/denylist scripts/public-safety-scan.sh [mode]
#   (or once per clone: git config gqaci.denylist /path/to/denylist)
# Modes:
#   --tree           every tracked file as git stores it (symlinks as their target string, binary
#                    files included), contents and paths (default)
#   --staged         staged changes (pre-commit)
#   --message FILE   a commit message file (commit-msg)
#   --history        every ref: commit diffs, messages, author and committer identities, annotated
#                    tag messages, notes and ref names (pre-push, CI, pre-publication audit)
#   --range RANGE    only the commits in a revision range (BASE..HEAD): diffs, messages and identities;
#                    what a change adds, so an old leak elsewhere in history does not block it
#   --stdin          text on standard input (issue and PR text before posting, CI on issue events)
#
# Denylist format: one extended regular expression per line, matched case-insensitively. Carriage
# returns and leading or trailing whitespace are stripped; blank lines and lines whose first
# non-blank character is '#' are ignored. docs/denylist.example shows the format with
# placeholder terms. Output names the location and the denylist line number, never the matched
# term, so logs do not republish what the list protects.
set -euo pipefail

# What is scanned is what a push sends, not what git replace shows in an object's place or the
# parents a graft gives a commit. The graft file named cannot exist.
export GIT_NO_REPLACE_OBJECTS=1 GIT_GRAFT_FILE=/dev/null/no-grafts
# The patch of every commit, whatever the user's settings show of it: no textconv program, the root
# commit's diff, and what a merge changes against each of its parents.
log_patch=(log --diff-merges=separate --root --no-textconv --no-color -p --text)

denylist="${GQACI_DENYLIST:-}"
if [[ -z "${denylist}" ]] && configured="$(git config --get gqaci.denylist)"; then
    denylist="${configured}"
fi
if [[ -z "${denylist}" || ! -r "${denylist}" ]]; then
    echo "public-safety-scan: set GQACI_DENYLIST (or git config gqaci.denylist) to a readable denylist file outside the repo" >&2
    exit 2
fi
repo_dir="$(git rev-parse --show-toplevel)"
# Resolve the file itself, so a symlink to a file inside the repository is refused too.
case "$(realpath -- "${denylist}")" in
    "$(realpath -- "${repo_dir}")/"*)
        echo "public-safety-scan: the denylist must live outside the repository" >&2
        exit 2
        ;;
esac

# One predicate for the whole script: a denylist line is a pattern unless, after stripping carriage
# returns and surrounding whitespace, it is empty or a comment.
patterns=()
numbers=()
number=0
while IFS= read -r raw || [[ -n "${raw}" ]]; do
    number=$((number + 1))
    line="${raw//$'\r'/}"
    line="${line#"${line%%[![:space:]]*}"}"
    line="${line%"${line##*[![:space:]]}"}"
    [[ -z "${line}" || "${line}" == \#* ]] && continue
    status=0
    grep -E -- "${line}" /dev/null || status=$?
    if (( status > 1 )); then
        echo "public-safety-scan: denylist line ${number} is not a valid extended regular expression" >&2
        exit 2
    fi
    patterns+=("${line}")
    numbers+=("${number}")
done < "${denylist}"
if (( ${#patterns[@]} == 0 )); then
    echo "public-safety-scan: the denylist has no patterns; an empty list would pass everything" >&2
    exit 2
fi

mode="${1:---tree}"
diff_lines=0
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
text="${work}/text"
locations="${work}/locations"
paths="${work}/paths"

# The history skip (owner-approved): GQACI_HISTORY_SKIP_COMMITS is a list of full commit shas whose
# PATCH --history does not read, one per line as "<40-hex sha> # why", blank and comment lines
# ignored. Everything else of those commits (message, identities) and every other commit is
# scanned as before, and no path, term or ref is ever exempted. The list is the authority; the
# optional GQACI_HISTORY_SKIP_COMMITS_FILE names a record of it kept in the checkout and, when that
# file exists, must say exactly the same, so a change cannot widen the exemption by editing the
# file alone. Both apply to --history and --range, are refused for any other mode, and
# are unset by default.
skip_text="${GQACI_HISTORY_SKIP_COMMITS:-}"
skip_record="${GQACI_HISTORY_SKIP_COMMITS_FILE:-}"
skip_shas=()
skip_norm=()
parsed_shas=()
parsed_norm=()

# parse_skip_entries LABEL TEXT: fills parsed_shas and parsed_norm, or exits 2 naming the line.
parse_skip_entries() {
    local label="$1" body="$2" raw line sha known n=0
    parsed_shas=()
    parsed_norm=()
    while IFS= read -r raw || [[ -n "${raw}" ]]; do
        n=$((n + 1))
        line="${raw//$'\r'/}"
        line="${line#"${line%%[![:space:]]*}"}"
        line="${line%"${line##*[![:space:]]}"}"
        [[ -z "${line}" || "${line}" == \#* ]] && continue
        if [[ ! "${line}" =~ ^([0-9a-f]{40})[[:space:]]+#[[:space:]]*([^[:space:]].*)$ ]]; then
            echo "public-safety-scan: ${label} line ${n} is not a full 40-hex commit sha, then a # comment saying why" >&2
            exit 2
        fi
        sha="${BASH_REMATCH[1]}"
        if (( ${#parsed_shas[@]} > 0 )); then
            for known in "${parsed_shas[@]}"; do
                if [[ "${known}" == "${sha}" ]]; then
                    echo "public-safety-scan: ${label} line ${n} lists commit ${sha} a second time" >&2
                    exit 2
                fi
            done
        fi
        parsed_shas+=("${sha}")
        parsed_norm+=("${sha} # ${BASH_REMATCH[2]}")
    done <<< "${body}"
}

if [[ -n "${skip_text}${skip_record}" ]]; then
    if [[ "${mode}" != "--history" && "${mode}" != "--range" ]]; then
        echo "public-safety-scan: a commit skip list applies only to --history and --range, not ${mode}" >&2
        exit 2
    fi
    parse_skip_entries "GQACI_HISTORY_SKIP_COMMITS" "${skip_text}"
    skip_shas=("${parsed_shas[@]}")
    skip_norm=("${parsed_norm[@]}")
    if [[ -n "${skip_record}" ]]; then
        if (( ${#skip_shas[@]} == 0 )); then
            echo "public-safety-scan: a skip record file alone exempts nothing; set GQACI_HISTORY_SKIP_COMMITS to the list it records" >&2
            exit 2
        fi
        record_path="${skip_record}"
        [[ "${record_path}" == /* ]] || record_path="${repo_dir}/${record_path}"
        if [[ -e "${record_path}" ]]; then
            case "$(realpath -- "${record_path}")" in
                "$(realpath -- "${repo_dir}")/"*) ;;
                *)
                    echo "public-safety-scan: the skip record file must be inside the repository" >&2
                    exit 2
                    ;;
            esac
            parse_skip_entries "the skip record file" "$(cat -- "${record_path}")"
            want="$(printf '%s\n' "${skip_norm[@]}" | LC_ALL=C sort)"
            have="$(printf '%s\n' "${parsed_norm[@]}" | LC_ALL=C sort)"
            if [[ "${want}" != "${have}" ]]; then
                echo "public-safety-scan: the skip record file does not say what GQACI_HISTORY_SKIP_COMMITS says; the list is the authority, so change it first" >&2
                exit 2
            fi
        fi
    fi
fi

# skip_log REVISION-ARGS...: the git log text of those revisions into ${text}, with the PATCH of
# each listed commit dropped (its message and identities stay). Needs a non-empty skip_shas.
skip_log() {
    local sha token skipped
    # Every listed sha must be a commit of this history, else the list is stale or wrong.
    git -C "${repo_dir}" rev-list --all > "${work}/all-commits"
    for sha in "${skip_shas[@]}"; do
        if ! grep -qxF -- "${sha}" "${work}/all-commits"; then
            echo "public-safety-scan: skip list names commit ${sha}, which is not in this repository's history" >&2
            exit 2
        fi
    done
    # Header and end-of-message markers carry a fresh random token, so no commit message can
    # forge one; the patch lines after an end marker are dropped only for a listed commit.
    # Linux only (CI runners and the dev VMs): the kernel's uuid source.
    token="$(cat /proc/sys/kernel/random/uuid)"
    : > "${work}/skip-seen"
    git -C "${repo_dir}" "${log_patch[@]}" \
        --format="${token}H %H%ncommit %H%nauthor %an <%ae>%ncommitter %cn <%ce>%n%B%n${token}E" "$@" \
        | GQ_TOKEN="${token}" GQ_LIST="${skip_shas[*]}" GQ_SEEN="${work}/skip-seen" awk '
            BEGIN {
                n = split(ENVIRON["GQ_LIST"], listed, " ")
                for (i = 1; i <= n; i++) skip[listed[i]] = 1
                head = ENVIRON["GQ_TOKEN"] "H "
                tail = ENVIRON["GQ_TOKEN"] "E"
            }
            index($0, head) == 1 { current = substr($0, length(head) + 1); dropping = 0; next }
            $0 == tail { if (current in skip) { dropping = 1; print current >> ENVIRON["GQ_SEEN"] }; next }
            !dropping { print }
        ' > "${text}"
    skipped="$(sort -u "${work}/skip-seen" | wc -l)"
    echo "public-safety-scan: skipped the patch of ${skipped} listed commits (message and identities still scanned):"
    sort -u "${work}/skip-seen" | awk '{ print "  " $0 }'
}

case "${mode}" in
    --tree)
        # text holds blob contents only; locations and paths are kept in parallel files so the
        # report can name a file by index when the file name itself matches a pattern. Contents
        # come from git, never from the working file, so a symlink is scanned as its target
        # string and nothing outside the repository is read.
        : > "${text}"
        : > "${locations}"
        : > "${paths}"
        index=0
        while IFS= read -r -d '' entry; do
            read -r file_mode blob_id _ <<< "${entry%%$'\t'*}"
            file="${entry#*$'\t'}"
            if [[ "${file}" == *$'\n'* ]]; then
                # The location and path maps are newline-delimited; a name holding a newline would
                # put them out of step with the scanned text, so it is refused, not mislocated.
                echo "public-safety-scan: a tracked file name contains a newline (tracked entry $((index + 1))); rename it before scanning" >&2
                exit 2
            fi
            index=$((index + 1))
            printf '%s\n' "${file}" >> "${paths}"
            [[ "${file_mode}" == 160000 ]] && continue # a submodule pin has no blob here
            git -C "${repo_dir}" cat-file blob "${blob_id}" \
                | GQ_INDEX="${index}" GQ_FILE="${file}" GQ_OUT="${locations}" \
                    awk '{ print $0; print ENVIRON["GQ_INDEX"] "\t" FNR "\t" ENVIRON["GQ_FILE"] >> ENVIRON["GQ_OUT"] }' \
                    >> "${text}"
        done < <(git -C "${repo_dir}" ls-files -s -z)
        ;;
    --staged)
        # quotePath=false keeps non-ASCII names literal, so a name is matched as it is written.
        git -C "${repo_dir}" -c core.quotePath=false diff --cached --no-ext-diff --no-textconv --text --unified=0 --no-color > "${text}"
        diff_lines="$(wc -l < "${text}")"
        # One location per scanned line, so a hit in an added line is reported as file:line of the
        # new file; the file names appended below are reported as staged path numbers.
        awk '
            /^diff --git / { file = ""; line = 0; print "0\t"; next }
            /^\+\+\+ b\// { file = substr($0, 7); print "0\t" file; next }
            /^@@ / { match($0, /\+[0-9]+/); line = substr($0, RSTART + 1, RLENGTH - 1) + 0; print "0\t" file; next }
            /^\+/ { print line "\t" file; line++; next }
            { print "0\t" file }
        ' "${text}" > "${locations}"
        git -C "${repo_dir}" -c core.quotePath=false diff --cached --name-only >> "${text}"
        ;;
    --message)
        cp "${2:?--message needs a file}" "${text}"
        ;;
    --history)
        if (( ${#skip_shas[@]} == 0 )); then
            git -C "${repo_dir}" "${log_patch[@]}" --all \
                --format='commit %H%nauthor %an <%ae>%ncommitter %cn <%ce>%n%B' > "${text}"
        else
            skip_log --all
        fi
        git -C "${repo_dir}" for-each-ref \
            --format='ref %(refname)%0atagger %(taggername) %(taggeremail)%0a%(contents)' >> "${text}"
        ;;
    --range)
        # Only the commits a change adds: diffs, messages and identities of a revision range such as
        # BASE..HEAD. No ref names or tag messages: those are not commits the change adds. The
        # blocking CI scan uses this; --history stays the full audit.
        range="${2:-}"
        if [[ -z "${range}" || "${range}" == -* ]] || ! git -C "${repo_dir}" rev-list --end-of-options "${range}" > /dev/null; then
            echo "public-safety-scan: --range needs a valid revision range that does not start with -" >&2
            exit 2
        fi
        if (( ${#skip_shas[@]} == 0 )); then
            git -C "${repo_dir}" "${log_patch[@]}" \
                --format='commit %H%nauthor %an <%ae>%ncommitter %cn <%ce>%n%B' --end-of-options "${range}" > "${text}"
        else
            skip_log --end-of-options "${range}"
        fi
        ;;
    --stdin)
        cat > "${text}"
        ;;
    *)
        echo "public-safety-scan: unknown mode ${mode}" >&2
        exit 2
        ;;
esac

# True when any denylist pattern matches the argument; used so a path is never printed when it
# would republish a term, whichever denylist line the hit came from.
matches_any_pattern() {
    local candidate="$1" pattern
    for pattern in "${patterns[@]}"; do
        grep -qiE -- "${pattern}" <<< "${candidate}" && return 0
    done
    return 1
}

found=0
for i in "${!patterns[@]}"; do
    pattern="${patterns[i]}"
    number="${numbers[i]}"
    status=0
    matches="$(grep -naiE -- "${pattern}" "${text}")" || status=$?
    if (( status > 1 )); then
        echo "public-safety-scan: grep failed on denylist line ${number}" >&2
        exit 2
    fi
    if (( status == 0 )); then
        found=1
        while IFS= read -r hit; do
            line_number="${hit%%:*}"
            if [[ "${mode}" == "--tree" ]]; then
                location="$(awk -v n="${line_number}" 'NR == n { print; exit }' "${locations}")"
                if [[ -z "${location}" ]]; then
                    echo "public-safety-scan: no file location for scanned text line ${line_number}; refusing to guess" >&2
                    exit 2
                fi
                IFS=$'\t' read -r file_index file_line file_name <<< "${location}"
                if matches_any_pattern "${file_name}"; then
                    where="tracked path #${file_index}:${file_line}"
                else
                    where="${file_name}:${file_line}"
                fi
            elif [[ "${mode}" == "--staged" ]]; then
                if (( line_number > diff_lines )); then
                    where="staged path #$((line_number - diff_lines))"
                else
                    location="$(awk -v n="${line_number}" 'NR == n { print; exit }' "${locations}")"
                    file_line="${location%%$'\t'*}"
                    file_name="${location#*$'\t'}"
                    if [[ -z "${file_name}" || "${file_line}" == 0 ]] || matches_any_pattern "${file_name}"; then
                        where="staged diff line ${line_number}"
                    else
                        where="staged ${file_name}:${file_line}"
                    fi
                fi
            else
                where="${mode#--} text line ${line_number}"
            fi
            echo "public-safety: denylist line ${number} matched at ${where}"
        done <<< "${matches}"
    fi
    if [[ "${mode}" == "--tree" ]]; then
        status=0
        path_matches="$(grep -naiE -- "${pattern}" "${paths}")" || status=$?
        if (( status == 0 )); then
            found=1
            while IFS= read -r hit; do
                echo "public-safety: denylist line ${number} matched at tracked path #${hit%%:*}"
            done <<< "${path_matches}"
        fi
    fi
done

if (( found )); then
    echo "public-safety-scan: FAILED (${mode}); remove the matched content before it is committed or published" >&2
    exit 1
fi
echo "public-safety-scan: clean (${mode})"
