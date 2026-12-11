# Scanning your own unpushed commits for secrets

CI runs `scripts/secret-scan.sh --history`, which walks every ref. A finding in any commit on any
pushed branch makes every later run red, and a finding cannot be suppressed (no `.gitleaks.toml`,
no `.gitleaksignore`, `gitleaks:allow` ignored). The only exit is to make the commit unreachable,
which for a pushed branch is a force-push. So scan before the first push.

## Install the pinned gitleaks

The version and archive checksum are pinned in `tools.lock`. go-qa installs it, checksum-verified,
into a version-keyed directory:

```bash
GOQA_TOOLS_DIR=<dir> scripts/install-tools.sh --print-path gitleaks
```

The last line printed is the directory that holds `gitleaks`. In a repository that carries go-qa in
its own tool module, `go tool go-qa --root .. install-tools gitleaks` does the same, and honours
`GOQA_TOOLS_DIR` too (default: the user cache directory, `go-qa/tools`). Never install gitleaks any
other way: the pin and the checksum are the point.

## Scan a range

The flags are the ones `scripts/secret-scan.sh` uses: redacted output, inline allow comments
ignored, and an empty ignore directory so no ignore file from anywhere applies.

```bash
mkdir -p <scratch>/gl-empty
<gitleaks-dir>/gitleaks git --no-banner --redact --ignore-gitleaks-allow \
    --gitleaks-ignore-path <scratch>/gl-empty \
    --log-opts="origin/main..HEAD" \
    --report-format json --report-path <scratch>/gl.json .
```

"no leaks found" and exit 0 is clean. The log of a finding names no rule or file, so list them from
the report, without the value:

```bash
python3 -I -c "import json; [print(f['RuleID'], f['File'], f['StartLine'], f['Commit'][:9]) for f in json.load(open('<scratch>/gl.json'))]"
```

Also scan once with `--log-opts="--all"` before a first push when other local branches exist: that
is the range CI walks. Commit messages are scanned too, so keep them free of the shapes below.

## What trips the default rules

A long string literal after a name that contains `token`, `key` or `secret` trips `generic-api-key`
even when it is a path or a unit file line. Build the long part from a named constant and
concatenation, or split the literal; both were clean where the single literal was not. Fix the
content, never the scanner.

Never print, paste or send a matched value: name the commit, file, line and rule.
