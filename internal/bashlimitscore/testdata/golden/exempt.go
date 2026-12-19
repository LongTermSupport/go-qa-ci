package golden

const daemonSkillReason = "daemon-owned skill scripts, replaced on upgrade"

// Exemptions is a table in the shapes the consumers write: positional and keyed entries, a
// constant reason and a concatenation.
var Exemptions = []Exemption{
	{"tests/", "test suites", true, false},
	{Pattern: "vendor/", Reason: "vendored", Unjudged: true},
	{"skills/a/", daemonSkillReason, false, false},
	{"skills/b/", "kept: " + "because", false, false},
}
