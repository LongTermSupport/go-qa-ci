package bashlimitscore

// testPolicy is a representative policy: test suites, plan-folder scaffolding, vendored and
// daemon-owned trees, and two daemon-deployed single files.
var testPolicy = Policy{
	Exemptions: []Exemption{
		{Pattern: "scripts/test-*.bash", Reason: "test suites drive a command or library", Tests: true},
		{Pattern: "tests/", Reason: "test suites and fixtures", Tests: true},
		{Pattern: ".semgrep/", Reason: "rule fixtures: full of the patterns the rules flag", Tests: true, Unjudged: true},
		{Pattern: "plans/[0-9]*/", Reason: "plan-local scaffolding"},
		{Pattern: "CLAUDE/Plan/[0-9]*/", Reason: "plan-folder scripts are plan-local scaffolding"},
		{Pattern: "CLAUDE/Plan/Completed/", Reason: "completed plans' scaffolding, kept as history"},
		{Pattern: "CLAUDE/Plan/Cancelled/", Reason: "cancelled plans' scaffolding, kept as history"},
		{Pattern: "files/home/.local/share/vmtest/guest-acceptance-*.bash", Reason: "guest-side acceptance checkers", Tests: true},
		{Pattern: "files/home/.local/share/vmtest/guest-prepare-*.bash", Reason: "guest-side test fixtures", Tests: true},
		{Pattern: "vendor/", Reason: "third-party Go modules as go mod vendor writes them", Unjudged: true},
		{Pattern: ".claude/init.sh", Reason: "daemon-owned file, replaced on every upgrade", Unjudged: true},
		{Pattern: ".claude/provision.sh", Reason: "daemon-owned file, replaced on every upgrade", Unjudged: true},
		{Pattern: ".claude/hooks/*", Reason: "daemon-generated hook scripts", Unjudged: true},
		{Pattern: ".claude/skills/hooks-daemon/", Reason: "daemon-owned skill scripts", Unjudged: true},
		{Pattern: ".claude/skills/docs-qa/", Reason: "daemon-owned skill scripts", Unjudged: true},
		{Pattern: ".claude/skills/docs-optimise/", Reason: "daemon-owned skill scripts", Unjudged: true},
	},
	DaemonOwned: []Exemption{
		{Pattern: "CLAUDE/Plan/mkplan.bash", Reason: "daemon-owned plan scaffolder, overwritten on every upgrade"},
		{Pattern: ".claude/ccy/claude-supervise", Reason: "daemon-owned supervisor launcher, overwritten on every upgrade"},
	},
}
