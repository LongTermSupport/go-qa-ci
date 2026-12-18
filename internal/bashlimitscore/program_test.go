package bashlimitscore

import (
	"strings"
	"testing"
)

// Options.Program names the command that rewrites the allowlist, in the messages and in the header
// of a written allowlist; empty keeps today's text, so go-qa's own output does not change.
func TestProgramNamesTheCommandInMessagesAndTheAllowlistHeader(t *testing.T) {
	const own = "go-qa bash-limits"

	t.Run("default keeps go-qa's text", func(t *testing.T) {
		root := repo(t)
		put(t, root, "scripts/small.bash", script(5))
		put(t, root, allowlistRel, Allowlist{"files/bin/long": {Code: 80, Stmts: 80}, "run.bash": {Code: 500, Stmts: 500}, "scripts/small.bash": {Code: 5, Stmts: 5}}.Format())
		got := runMode(t, root, ModeCheck, nil)
		if !strings.Contains(got.text(), "("+own+" --update)") {
			t.Errorf("the default must name %q:\n%s", own, got.text())
		}
	})

	t.Run("a finding names the given command", func(t *testing.T) {
		root := repo(t)
		put(t, root, allowlistRel, Allowlist{"files/bin/long": {Code: 80, Stmts: 80}, "run.bash": {Code: 500, Stmts: 500}, "scripts/small.bash": {Code: 5, Stmts: 5}}.Format())
		got := runMode(t, root, ModeCheck, func(o *Options) { o.Program = "mytool" })
		if !strings.Contains(got.text(), "(mytool --update)") || strings.Contains(got.text(), own) {
			t.Errorf("want mytool and no %q:\n%s", own, got.text())
		}
	})

	t.Run("a missing allowlist names the given command", func(t *testing.T) {
		got := runMode(t, repo(t), ModeCheck, func(o *Options) { o.Program = "mytool"; o.Allowlist = "none.allowlist" })
		if got.failure == nil || !strings.Contains(got.failure.Error(), "mytool --seed") || strings.Contains(got.failure.Error(), own) {
			t.Errorf("got %v", got.failure)
		}
	})

	t.Run("a written allowlist's header names the given command", func(t *testing.T) {
		root := t.TempDir()
		gitIn(t, root, "init", "-q")
		put(t, root, "scripts/small.bash", script(5))
		gitIn(t, root, "add", "-A")
		gitIn(t, root, "commit", "-q", "-m", "x")
		got := runMode(t, root, ModeSeed, func(o *Options) { o.Program = "mytool" })
		if got.failure != nil {
			t.Fatal(got.failure)
		}
		text := readAllowlist(t, root)
		if !strings.Contains(text, "(mytool).") || !strings.Contains(text, "`mytool --update`") || strings.Contains(text, own) {
			t.Errorf("the header must name mytool and not %q:\n%s", own, text)
		}
	})

	t.Run("a measurer mismatch names the given command", func(t *testing.T) {
		root := repo(t)
		put(t, root, allowlistRel, "# measurer: 1\nfiles/bin/long\n")
		got := runMode(t, root, ModeCheck, func(o *Options) { o.Program = "mytool" })
		if got.failure == nil || !strings.Contains(got.failure.Error(), "mytool --remeasure") || strings.Contains(got.failure.Error(), own) {
			t.Errorf("got %v", got.failure)
		}
	})
}
