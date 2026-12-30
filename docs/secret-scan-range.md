# Scanning your own unpushed commits for secrets

CI runs `scripts/secret-scan.sh --history`, which walks every ref. A finding in any commit on any
pushed branch makes every later run red, and a finding cannot be suppressed (no `.gitleaks.toml`,
no `.gitleaksignore`, `gitleaks:allow` ignored). The only exit is to make the commit unreachable,
which for a pushed branch is a force-push. So scan before the first push.

## Scan

In a repository that carries go-qa in its own tool module:

```bash
go -C qa tool go-qa --root .. secret-scan
```

It installs the pinned gitleaks, checksum-verified, when it is missing, and scans what `HEAD` adds
to origin's default branch with the flags and the placeholder allowlist of the script. Each finding
is named by rule, file, line and commit, never by value.

| Arguments             | Commits scanned                                |
| --------------------- | ---------------------------------------------- |
| none                  | origin's default branch `..HEAD`               |
| `--range <revisions>` | those, as git reads them: one word, no options |
| `--all`               | every commit reachable from any ref, as CI     |

Exit 0 is clean, 1 is a finding, 2 means the scan did not run. Where the clone has no
`origin/HEAD`, give `--range`.

Also scan once with `--all` before a first push when other local branches exist: that is the range
CI walks. The scan reads what each commit adds to files, and what a merge adds to the automatic
merge of its two parents (git 2.36 or later). It reads each commit as a push sends it, not as
`git replace` or a graft shows it.
Files git takes for binary are read as text too, except
where gitleaks' own default rules skip the path by its name (images, `.bin`, `.pdf` and the like).
It reads each commit's message too, and names a finding there `(commit message)` with its line; CI
does not. The messages of annotated tags and git notes are not read on their own.
For a finding in a message not yet pushed, reword the message. A pushed one is published: rotate the
value. `--all` goes on reporting it.
What a merge of more than two parents adds itself is not scanned (the verb warns of those), text in
a two-byte encoding is not matched, and compressed content is not unpacked.
Some rules want a space, quote or `;` after a value, so a NUL-terminated value in a binary file is
read but not matched. When git reports anything while being read, or its log is killed or fails
without a word, the scan did not run.

## What trips the default rules

A long string literal after a name that contains `token`, `key` or `secret` trips `generic-api-key`
even when it is a path or a unit file line. Build the long part from a named constant and
concatenation, or split the literal; both were clean where the single literal was not. Fix the
content, never the scanner.

Never print, paste or send a matched value: name the commit, file, line and rule.
