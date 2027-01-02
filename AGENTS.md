<!-- BEGIN go-qa-ci generated defences: run `go-qa summary` to refresh; do not edit -->

Active defences. Failures print these ids as listed, except for the code-prefixed golangci linters (gocritic, gosec, govet, revive, staticcheck): a failure prints linter::code (for example staticcheck::SA1019) while the list shows the linter name only. Each entry ends with the command that prints its full documentation. Exceptions only via the project record, with a justification.

- `gqaci.ci.pin-sites` (builtin, error): every place that names the go-qa-ci commit names the same commit. Fix: Name one full 40-character commit in every place at once: each `uses:` and each `go-qa-ci-ref`. Docs: `go-qa rule-doc gqaci.ci.pin-sites`
- `gqaci.ci.setup-go-cache` (builtin, error): no setup-go cache is keyed on a file that does not exist. Fix: Set `cache-dependency-path` on the step to the module's `go.sum`, for a module in `sub/`: Docs: `go-qa rule-doc gqaci.ci.setup-go-cache`
- `gqaci.docs.dangling` (builtin, error): every listed identifier resolves to documentation. Fix: Add the page. For a project rule, create `<docs_dir>/<identifier>.md` (`docs/defences` by default) whose first line is `# <identifier>` and which has a `## How to fix correctly` section stating, specifically enough to act on, what to write instead. For a bundled page, correct the first line or add the section in `ruledocs/rules/`. Docs: `go-qa rule-doc gqaci.docs.dangling`
- `gqaci.docs.orphan` (builtin, error): every project documentation page belongs to an identifier the project can see. Fix: Delete the page if its defence is gone. If the defence was renamed, rename the page to the identifier it now prints. If the defence should still run, restore it so that it is listed again. Docs: `go-qa rule-doc gqaci.docs.orphan`
- `gqaci.mod.unlisted` (builtin, error): every Go module of the project is listed, or left out with its reason. Fix: List the module's directory under `modules` in `qa/go-qa.toml`. Only where no step is to check it, such as projects the tests build, add a `[[modules_left_out]]` entry with a `path` glob and the `reason`. Docs: `go-qa rule-doc gqaci.mod.unlisted`
- `gqaci.record.budget` (builtin, error): the project record stays within its budgets. Fix: Remove exceptions by fixing the code they excuse, then prune them from the record. Do not raise a budget to make the gate pass: raising one is a decision for the owner, made in `qa/go-qa.toml` and signed through the ratchet. Docs: `go-qa rule-doc gqaci.record.budget`
- `gqaci.record.expired` (builtin, error): no project-record exception is past its review date. Fix: Re-read the justification against today's code. If the hazard is still accepted, re-decide the entry: set a fresh `decided_on` and a `review_by` inside the horizon of the author's tier. If the code no longer needs it, delete the entry. Better still, fix the code the rule flags and remove the exception. Docs: `go-qa rule-doc gqaci.record.expired`
- `gqaci.record.invalid` (builtin, error): every project-record exception is well formed, attributed and justified. Fix: Edit the entry so that it states a decision. Name the hazard the rule guards against, say why it does not apply here, and give the scope (one file, or the glob and why it is that wide). Fill in `decided_by`, `added_by_model` (`human` or a model id with a configured prefix), `decided_on` and a `review_by` inside the horizon, or, for an exception inherent to the code, `permanent = true` with no `review_by` and a configured decider as `decided_by`. If you cannot write an honest justification, delete the entry and fix the code the rule flags instead. Docs: `go-qa rule-doc gqaci.record.invalid`
- `gqaci.record.ratchet` (builtin, error): the project record grows only by a signed decision. Fix: If the record shrank, lower `high_water` to the count (outside CI `go-qa run` does it for you; in CI commit the lowered value). To raise the ceiling, a configured decider updates `decided_by`, sets `decided_on` to today and writes a `reason` naming why the raise is needed. If `history_base` does not resolve, set it to a ref that exists and fetch enough history for it. Docs: `go-qa rule-doc gqaci.record.ratchet`
- `gqaci.record.stale` (builtin, error): every project-record exception still covers something. Fix: Delete the exception from the record (`go-qa record prune <number>` removes it and lowers the ratchet ceiling). If the suppression moved, update `path` to its new location and re-read the justification to confirm it still holds. Docs: `go-qa rule-doc gqaci.record.stale`
- `gqaci.rules.unnamed` (builtin, error): every project ast-grep rule has an id. Fix: Give the rule an `id` that is stable and meaningful (not derived from its position), and add a page named after it in the project documentation directory. Docs: `go-qa rule-doc gqaci.rules.unnamed`
- `gqaci.rules.untested` (builtin, error): every project ast-grep rule has valid and invalid test cases. Fix: Add a test file for the rule listing at least one `valid` and one `invalid` snippet, and run `ast-grep test` until it passes. Docs: `go-qa rule-doc gqaci.rules.untested`
- `gqaci.summary.stale` (builtin, error): the generated agent summary is current. Fix: Run `go-qa summary` and commit the regenerated region. Do not edit the region by hand: it is overwritten. Docs: `go-qa rule-doc gqaci.summary.stale`
- `gqaci.suppression.bare` (builtin, error): every suppression names the rule it silences. Fix: Remove the directive and fix the code. If a single named rule genuinely does not apply, name it in the directive and record the exception. Docs: `go-qa rule-doc gqaci.suppression.bare`
- `gqaci.suppression.exclusion-rule` (builtin, error): no check is excluded from part of the code by a golangci-lint exclusion rule. Fix: Fix the code so the check passes, and delete the exclusion rule. If the check is more noise than signal for this project, turn it off for all code instead, with a one-line reason as a comment on the line: a linter in `linters.disable`, or the rule in its linter's own switch-off list (`gosec.excludes`, `govet.disable`, `gocritic.disabled-checks`, `testifylint.disable`, a staticcheck `-XXXX` check, a revive rule with `disabled: true`). A switch-off for all code needs no record entry. Then delete any record entry that named the exclusion rule. Docs: `go-qa rule-doc gqaci.suppression.exclusion-rule`
- `gqaci.suppression.unrecorded` (builtin, error): every suppression has an exception in the project record. Fix: Fix the code so the finding disappears, and delete the directive. Only where the finding is a true false positive for this project, add an exception to the record that names the rule and the exact path, with a justification stating the hazard and why it does not apply. The finding prints the rule and path to record. An unparseable file is fixed, not recorded. Docs: `go-qa rule-doc gqaci.suppression.unrecorded`
- `gqaci.testreads.stale` (builtin, error): every declared test read names a file and a package. Fix: Change the entry to the file or package as it is named now, or delete it if no test reads the file any more. Docs: `go-qa rule-doc gqaci.testreads.stale`
- `gqaci.testreads.undeclared` (builtin, error): every file a test reads outside its package is declared, so a change of it runs the test. Fix: Add the declaration the finding names to the go-qa configuration, or move the file under the package's `testdata`. Docs: `go-qa rule-doc gqaci.testreads.undeclared`
- `bodyclose` (golangci, error): Checks whether HTTP response body is closed successfully. Docs: `golangci-lint help linters`
- `depguard` (golangci, error): Go linter that checks if package imports are in a list of acceptable packages. Docs: `golangci-lint help linters`
- `durationcheck` (golangci, error): Check for two durations multiplied together. Docs: `golangci-lint help linters`
- `errcheck` (golangci, error): Errcheck is a program for checking for unchecked errors in Go code. These unchecked errors can be critical bugs in some cases. Docs: `golangci-lint help linters`
- `errchkjson` (golangci, error): Checks types passed to the json encoding functions. Reports unsupported types and reports occurrences where the check for the returned error can be omitted. Docs: `golangci-lint help linters`
- `errorlint` (golangci, error): Find code that can cause problems with the error wrapping scheme introduced in Go 1.13. Docs: `golangci-lint help linters`
- `exhaustive` (golangci, error): Check exhaustiveness of enum switch statements. Docs: `golangci-lint help linters`
- `gocognit` (golangci, error): Computes and checks the cognitive complexity of functions. Docs: `golangci-lint help linters`
- `gocritic` (golangci, error): Provides diagnostics that check for bugs, performance and style issues. Docs: `golangci-lint help linters`
- `gosec` (golangci, error): Inspects source code for security problems. Docs: `golangci-lint help linters`
- `govet` (golangci, error): Vet examines Go source code and reports suspicious constructs. It is roughly the same as 'go vet' and uses its passes. Docs: `golangci-lint help linters`
- `ineffassign` (golangci, error): Detects when assignments to existing variables are not used. Docs: `golangci-lint help linters`
- `misspell` (golangci, error): Finds commonly misspelled English words. Docs: `golangci-lint help linters`
- `nilerr` (golangci, error): Find the code that returns nil even if it checks that the error is not nil. Docs: `golangci-lint help linters`
- `nilnil` (golangci, error): Checks that there is no simultaneous return of `nil` error and an invalid value. Docs: `golangci-lint help linters`
- `nolintlint` (golangci, error): Reports ill-formed or insufficient nolint directives. Docs: `golangci-lint help linters`
- `predeclared` (golangci, error): Find code that shadows one of Go's predeclared identifiers. Docs: `golangci-lint help linters`
- `revive` (golangci, error): Fast, configurable, extensible, flexible, and beautiful linter for Go. Drop-in replacement of golint. Docs: `golangci-lint help linters`
- `staticcheck` (golangci, error): It's the set of rules from staticcheck. Docs: `golangci-lint help linters`
- `testifylint` (golangci, error): Checks usage of github.com/stretchr/testify. Docs: `golangci-lint help linters`
- `thelper` (golangci, error): Thelper detects tests helpers which do not start with the t.Helper() method. Docs: `golangci-lint help linters`
- `unconvert` (golangci, error): Remove unnecessary type conversions. Docs: `golangci-lint help linters`
- `unparam` (golangci, error): Reports unused function parameters. Docs: `golangci-lint help linters`
- `unused` (golangci, error): Checks Go code for unused constants, variables, functions and types. Docs: `golangci-lint help linters`
- `usestdlibvars` (golangci, error): A linter that detect the possibility to use variables/constants from the Go standard library. Docs: `golangci-lint help linters`
- `gqaci_defer_in_loop` (analyzer, error): gqaci_defer_in_loop forbids defer inside a loop body. Fix: Give each iteration its own function, so it returns every time: Docs: `go-qa rule-doc gqaci_defer_in_loop`
- `gqaci_exec_context` (analyzer, error): gqaci_exec_context forbids exec.Command where a context is in scope. Fix: Use `exec.CommandContext`, with the context in scope: Docs: `go-qa rule-doc gqaci_exec_context`
- `gqaci_exit_outside_main` (analyzer, error): gqaci_exit_outside_main forbids ending the process outside main. Fix: Return the error, and let `main` print it and choose the exit code: Docs: `go-qa rule-doc gqaci_exit_outside_main`
- `gqaci_init_side_effects` (analyzer, error): gqaci_init_side_effects forbids side effects in init functions. Fix: Move the work into a function and call it from `main` (or from the code that needs it), where its error is handled: Docs: `go-qa rule-doc gqaci_init_side_effects`
- `gqaci_map_range_order` (analyzer, error): gqaci_map_range_order forbids letting map iteration order decide the order of output. Fix: Collect the keys, sort them, and iterate the sorted keys: Docs: `go-qa rule-doc gqaci_map_range_order`
- `gqaci_sensitive_format` (analyzer, error): gqaci_sensitive_format forbids printing a sensitive value without redaction. Fix: Give the sensitive type a method that prints a fixed placeholder, so every use of it is safe and no call site has to remember: Docs: `go-qa rule-doc gqaci_sensitive_format`
- `gqaci_shell_exec` (analyzer, error): gqaci_shell_exec forbids starting a shell with -c. Fix: Pass the program and each argument as separate values, so nothing is parsed: Docs: `go-qa rule-doc gqaci_shell_exec`
- `gqaci_test_clock` (analyzer, error): gqaci_test_clock forbids reading the wall clock in a test file. Fix: Inject the clock where the code under test reads it, and hand the test a fixed instant: Docs: `go-qa rule-doc gqaci_test_clock`
- `gqaci_unconditional_skip` (analyzer, error): gqaci_unconditional_skip forbids a test that skips itself unconditionally. Fix: Fix the test or delete it. If it can only run in some environments, say which, in code: Docs: `go-qa rule-doc gqaci_unconditional_skip`

Gate steps, in order (`go-qa tools`): fmt, record, suppression, summary, docs, ci, ast-grep, golangci, analyzers, deadcode, vuln, mod, build, test, coverage.

Project-record exceptions (prefer fixing the code; an exception names its hazard and scope):

- none

Record budget (`go-qa record list`):

- exceptions: 0 of 10
- per rule: at most 3 (none yet)
- policy-level (glob): 0 of 0
- ratchet: high_water 0
- review horizon: 180 days

<!-- END go-qa-ci generated defences -->
