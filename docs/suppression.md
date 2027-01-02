# The suppression detector

The `suppression` tool is a Blocking defence (TOOLING-SPEC 4.3): it fails on every route by which a
finding can be silenced without an entry in the project record. An owner cannot decide what they are
never shown, so the toolchain does not leave the detectors' own escape hatches open.

`go-qa run -t suppression` scans every `.go` file, every `staticcheck.conf` and every
`.golangci.{yml,yaml,toml,json}` under the root (nested modules included). `.git` and `testdata`
are not walked, nor is what is below a `vendor` directory, and `scan_exclude` globs and
git-ignored paths are left out. What go builds is scanned: a committed `node_modules`, a package
whose own directory is named `vendor`, and a file that is a symbolic link. A link is reported and not
read when it is absolute, leads out of the project, or leads to a git-ignored file or into `.git`; one that does
not parse is reported without the parser's text. An import that go reads through a link, of a
directory or of a file the walk does not reach, into what git ignores, into `.git` or out of the
project is reported in the same way, naming the importing file. The imports followed are those of
the files the scan reads: not those of a file under `testdata`, a vendor tree or a `scan_exclude`
glob (Recorded gaps). So is such a link among the other files the tools read: the other kinds go
builds from, `go.sum`, `go.work.sum`, `sgconfig.yml`, and the rules, rule tests and utility rules it
names. Those under `testdata`, a vendor tree or a `scan_exclude` glob are not judged unless an import
or `sgconfig.yml` reaches them. A C, assembly or Fortran file is judged even where no Go package is,
since cgo's `#include` can reach it. `-p` limits the scan to the named paths. A link
that is not read is reported even so for a `go.mod` or `go.work`, and `go-qa run` refuses to start
any tool over a tree that holds one, whichever tools are asked for.

## The findings

| Identifier                     | Meaning                                                                        | Record can license it |
| ------------------------------ | ------------------------------------------------------------------------------ | --------------------- |
| `gqaci.suppression.unrecorded` | a suppression whose rule and file no `covers = "suppressions"` exception names | yes, by that entry    |
| `gqaci.suppression.bare`       | a suppression that names no rule, or gives no reason (the next section)        | no                    |
| `gqaci.suppression.exclusion-rule` | a golangci-lint `linters.exclusions.rules` entry ("Exclusion rules" below) | no                    |
| `gqaci.record.stale`           | a `covers = "suppressions"` exception that licenses nothing the scan found     | removed by the owner  |

An unparseable file is reported as `gqaci.suppression.unrecorded` with `cannot parse` and the parser's
own `file:line:column` position, whether or not the record names it: what the file silences is unknown,
so it cannot be licensed.

Staleness is judged only on a run over the whole project (no `-p`), because only this tool applies
suppression exceptions and a scoped scan sees only some of them. Exceptions with
`covers = "findings"` are judged by the detectors that apply them, not here.

## The routes, and the rule to record

A route is licensed by an exception whose `rule` is the text below and whose `path` is the file that
carries it. `covers` is left at its default, `suppressions`.

| Route                               | Rule recorded                                                                             |
| ----------------------------------- | ----------------------------------------------------------------------------------------- |
| golangci-lint disabling directive   | the linter, e.g. `errcheck` (one per linter named)                                        |
| staticcheck line or file ignore     | `staticcheck::SA1019` for a staticcheck code, else the check name as written              |
| gosec marker                        | `gosec::G104` (one per code named)                                                        |
| `ast-grep` ignore comment           | the ast-grep rule id as written                                                           |
| generated-code header               | `go::generated-header`                                                                    |
| import of a package `./...` leaves out (`testdata`, `_`, a dot-directory, below `vendor`) from a file that is not a test; `replace`, `go.work` and symbolic links are followed | `go::unchecked-import` |
| `staticcheck.conf`, a narrowed list | `staticcheck.conf::checks` (a `checks` list without `all` or `inherit`)                   |
| `staticcheck.conf`, a whitelist     | `staticcheck.conf::initialisms`, `::dot_import_whitelist`, `::http_status_code_whitelist` |
| golangci-lint configuration         | `golangci.yml::` plus the route below, whatever the file format                           |

Configuration routes (all under `golangci.yml::`; `X` is the value or item named):

| Setting                                                                                                                                            | Rule                                                                   |
| -------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| `linters.exclusions.paths`, `.presets`                                                                                                             | `exclusions.paths::X`, `exclusions.presets::X`                         |
| `linters.exclusions.generated` other than `disable`                                                                                                | `exclusions.generated::X`                                              |
| `formatters.exclusions.paths`, `.generated` other than `disable`                                                                                   | `formatters.exclusions.paths::X`, `formatters.exclusions.generated::X` |
| `linters.default` other than `standard` or `all`                                                                                                   | `linters.default::X`                                                   |
| `severity.rules` entry that is not `error`; `severity.default` other than `error`                                                                  | `severity.rules::<linters>/<severity>`, `severity.default::X`          |
| `issues.max-issues-per-linter`, `issues.max-same-issues` above 0                                                                                   | `issues.<key>::<value>`                                                |
| `issues.new`, `new-from-rev`, `new-from-merge-base`, `new-from-patch`                                                                              | `issues.new`, `issues.new-from-rev::X`, and so on                      |
| `run.tests: false`                                                                                                                                 | `run.tests`                                                            |
| `errcheck.exclude-functions` items                                                                                                                 | `errcheck.exclude-functions::X`                                        |
| `govet.disable-all`, `testifylint.disable-all`, `revive.ignore-generated-header` set to true                                                       | the setting name                                                       |
| `revive` rule with a non-empty `exclude`                                                                                                           | `revive.rules::<name>/exclude`                                         |

### A switch-off for all code is not a suppression

A check runs on all code, or it is off for all code with a one-line reason beside it in the
configuration. Which checks run is the defence set a project chooses (README: "Writing rules"),
not an exclusion of findings, so none of these needs a record entry and none is in the table:

- a linter in `linters.disable` (or left out of `linters.enable`);
- one rule in its linter's own switch-off list: `gosec.excludes`, `govet.disable`,
  `gocritic.disabled-checks`, `gocritic.disabled-tags`, `testifylint.disable`, a revive rule with
  `disabled: true`, and a staticcheck check removed with `-XXXX` (in golangci-lint's
  `staticcheck.checks` or in a `staticcheck.conf` whose list keeps `all` or `inherit`).

Write the reason as a comment on the line, so a reader of the configuration sees why the check is
off. What stays a route is what hides findings in part of the code (the exclusions, a revive
`exclude`, `errcheck.exclude-functions`) or weakens checks without naming one (`*.disable-all`, a
narrowed `linters.default` or staticcheck list, a severity below `error`, the staticcheck
whitelists, the issue caps and `issues.new*`). A path or text exclusion rule is never licensable
(next section).

### Exclusion rules

A `linters.exclusions.rules` entry keeps a check in the defence set while hiding it in the files
or findings its pattern selects. It fails as `gqaci.suppression.exclusion-rule`, whatever the
record says: fix the code, or turn the check off for all code with a one-line reason. The finding
names the entry as `golangci.yml::exclusions.rules::<linters>[/<text>]` (the linters joined by `+`,
or `*` for none) and points at its line. A record exception naming such a rule is invalid
(`gqaci.record.invalid`, docs/record.md) and, licensing nothing, stale.

A `<linters>` detail (severity rules) is the linters joined by `+`, or `*` for none. The record
cannot bind an entry to one setting among several of the same rule in a file: the path of the
exception is the configuration file, so the justification must state which it covers. A TOML configuration has no usable lines
(it is converted before reading), so its findings point at line 0.

The default issue caps of golangci-lint (50 per linter, 3 of the same issue) would hide findings, but
`go-qa run` passes both as 0 on the command line, which overrides the file, so a configuration that
leaves them unset hides nothing from this toolchain and is no route. A cap set above 0 is a route:
it states an intent to hide, and it would hide findings if the file were run by golangci-lint alone.

## Bare suppressions

`gqaci.suppression.bare` fails even when the record names the rule:

- a disabling directive naming no linter, naming `all` (which silences every linter exactly as a
  bare directive does), or naming linters but giving no `// reason`;
- a staticcheck ignore naming no check or giving no reason;
- a gosec or ast-grep marker naming no rule.

## Where the generated-header check lives

In this detector, not in an analyzer. A `// Code generated ... DO NOT EDIT.` header (and the other
phrases golangci-lint's lax generated-file matching accepts: "do not edit", "autogenerated file")
before the package clause makes golangci-lint and staticcheck skip the file, so a hand-written
header is a suppression route. Syntax suffices to see it, so it needs no type information, and it
must be licensed through the record like every other route. Every file with such a header needs an
exception (a `policy = true` glob where a generator emits many); a `//go:generate` directive does
not account for it, because a directive cannot prove that a generator wrote the file. The matching
is deliberately as wide as golangci-lint's, so a doc comment before the package clause that says
"do not edit" is also a finding: reword it.

## Recorded gaps (TOOLING-SPEC 9.2)

go-qa does not claim conformance with 4.3; these routes are not covered:

- `ast-grep-ignore` is read in Go comments only, not in the other languages an ast-grep rule reads.
- The list of golangci-lint per-linter settings that hide findings in part of the code or weaken
  checks without naming one is closed (the tables above); a setting of a linter not listed there
  is not seen.
- A configuration passed with `-c` or from outside the root, `//go:build ignore`, and `t.Skip`
  without a condition are not covered.
- The configuration the bundled baseline supplies when a project has none is not scanned; the
  baseline itself excludes no finding.
- Only files under the root are scanned; vendored and `testdata` trees are skipped by design.
- A link that only an unscanned file imports through (one under `testdata`, a vendor tree or a
  `scan_exclude` glob) is not followed, so a package reached by way of such a file is not judged.
- A golangci-lint configuration keeps no per-setting identity beyond the rule detail, so two
  severity rules for the same linters and severity are one rule, and one record entry licenses
  both; the justification has to say which it covers.
