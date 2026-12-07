# gqaci.bashlimits.unshipped

## What it flags

A `[[bash_limits.daemon_owned]]` file that no hooks-daemon upgrade commit in the history names in the
`modified_files=` list of its `UPGRADE_METADATA` block.

## Why

A daemon-owned file is exempt because the daemon deploys it and overwrites it on every upgrade, so
its size is not this repository's to choose. That exemption is held to proof: a file only named like a
daemon file, or hand-written, is measured as any other.

## How to fix correctly

If the daemon does deploy the file, run the daemon's upgrade so the commit that ships it names it. If
it does not, delete the `daemon_owned` entry and bring the file within the limits (or onto the
allowlist at its size, then port it to Go).

## Suppression

Not suppressible.
