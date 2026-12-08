# The bash-limits detector

The `bash-limits` tool keeps bash to very small helpers. It measures every bash file git knows
(tracked, or untracked and not ignored) from its syntax tree and fails any that is over a limit and
not held on a ratchet allowlist that may only shrink.

It is **off by default**: a repository with bash over the limits fails it until it is seeded. Switch
it on with `bash_limits = true` under `[tools]`; `go-qa run -t bash-limits` runs it without that.

## The limits

A bash file is over a limit when it has more than **60 code lines**, **90 statements** or **4
functions**, uses an **associative array**, builds an **interactive UI** (`fzf`, `select`, menus), or
does **data parsing** past one `jq` call (`python -c`, `yq`, more than one `jq`). Comments and blank
lines are not code. A bash file is one with a bash shebang, or a `.bash` or `.sh` name, or a Jinja
template of either (measured with its tags set aside).

## Configuration

```toml
[tools]
bash_limits = true

[bash_limits]
allowlist = "qa/bash-limits.allowlist"   # relative to the root
base = ""                                # ref the allowlist is compared with; empty = merge-base with origin's default branch

[[bash_limits.exempt]]                   # a kind of file the limits do not judge
pattern = "tests/"                       # a path pattern; a trailing / covers everything below
reason = "test suites drive a command; a Go port retires them"
tests = true                             # test code: an allowlist row for it may be dropped where it stands
# unjudged = true                        # vendored or daemon-owned bash no rule of the gate judges

[[bash_limits.daemon_owned]]             # one exact file a hooks daemon overwrites on every upgrade
path = ".claude/init.sh"
reason = "deployed by the hooks daemon"
```

Every exemption needs a reason, and states it in the repository where a reviewer sees it.

## The daemon-owned exemption

A `daemon_owned` file is exempt from the limits because the daemon deploys and overwrites it, so its
size is not the repository's to choose. That exemption is held to proof: the file counts only while a
hooks-daemon upgrade commit in the history names it in the `modified_files=` list of its
`<<<UPGRADE_METADATA ... UPGRADE_METADATA>>>` block. A file only named like a daemon file is measured
as any other, and one the history does not prove fails `gqaci.bashlimits.unshipped`.

## The ratchet

The allowlist holds each over-limit file at the size it had; a record only ever goes down. Against the
base ref the gate fails an entry added, a record raised, or an entry dropped while its file lives on.
A base that has no allowlist is the commit that introduces it, and what `go-qa bash-limits --seed`
would write for the tree is its baseline: the seeded list passes, so a repository that already has
over-limit bash adopts the gate in one commit (run `--seed`, commit the allowlist and the
`bash_limits = true` switch together). In that commit an entry the seed would not write (a file within
the limits, or one that does not exist) or a record above what it would write is judged as an entry
added or a record raised, and fails; the next commit has this one as its base and is held to it as to
any. An empty list also passes, and then every over-limit file is a breach.

| Command                          | What                                                                        |
| -------------------------------- | --------------------------------------------------------------------------- |
| `go-qa bash-limits --seed`       | write the first allowlist from the tree; refuses if one exists              |
| `go-qa bash-limits --update`     | lower records, drop entries within limits or whose file is gone; never raise |
| `go-qa bash-limits --remeasure`  | rewrite every record after the measurer changed, in the commit that changes it |

## The findings

| Identifier                     | Meaning                                                                  |
| ------------------------------ | ------------------------------------------------------------------------ |
| `gqaci.bashlimits.breach`      | a file over a limit that the allowlist does not hold                     |
| `gqaci.bashlimits.ratchet`     | the allowlist grew, or an entry cannot leave                             |
| `gqaci.bashlimits.stale`       | a row no longer matches its file (gone, within limits, under its record) |
| `gqaci.bashlimits.unshipped`   | a daemon-owned file no upgrade commit names                              |
| `gqaci.bashlimits.masked`      | an assignment hides a command substitution's failure from errexit        |
| `gqaci.bashlimits.invalid`     | no verdict: the allowlist is missing or malformed, git or the base fails |

`masked` is a defect rule, not a limit: it judges every bash file that is not `unjudged`, exempt or
not, and has no allowlist. None of the findings can be licensed by a record exception. Each page says
how to fix it correctly (`go-qa rule-doc gqaci.bashlimits.breach`).

## Diff mode

The allowlist compares with a base ref and the limits are per file, so `go-qa run --changed` does not
narrow the tool: it judges the whole tree every time.
