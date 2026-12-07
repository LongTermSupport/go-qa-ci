package cli

import (
	"context"
	"flag"
	"io"

	"github.com/LongTermSupport/go-qa-ci/internal/bashlimits"
	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// runBashLimits is the bash-limits subcommand: it rewrites the ratchet allowlist (--seed writes the
// first one, --update lowers it, --remeasure rewrites it for a new measurer). Judging is the
// bash-limits tool of `run`.
func runBashLimits(rootPath string, cfg config.Config, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("go-qa bash-limits", flag.ContinueOnError)
	flags.SetOutput(stderr)
	seed := flags.Bool("seed", false, "write the first allowlist from the current tree; refuses if it exists")
	update := flags.Bool("update", false, "lower records and drop entries that are within limits or whose file is gone")
	remeasure := flags.Bool("remeasure", false, "rewrite every record at the current measure, in the commit that changes the measurer")
	if err := flags.Parse(args); err != nil {
		return ExitUsage
	}
	if flags.NArg() > 0 {
		return emit(stderr, ExitUsage, "go-qa bash-limits: unexpected argument %q", flags.Arg(0))
	}
	var mode bashlimits.Mode
	switch {
	case *seed && !*update && !*remeasure:
		mode = bashlimits.ModeSeed
	case *update && !*seed && !*remeasure:
		mode = bashlimits.ModeUpdate
	case *remeasure && !*seed && !*update:
		mode = bashlimits.ModeRemeasure
	default:
		return emit(stderr, ExitUsage, "go-qa bash-limits: give exactly one of --seed, --update, --remeasure")
	}
	res, err := tools.BashLimitsRewrite(context.Background(), rootPath, cfg, mode)
	if err != nil {
		return emit(stderr, ExitFailure, "go-qa: %v", err)
	}
	for _, note := range res.Notes {
		if code := emit(stderr, ExitOK, "bash-limits: %s", note); code != ExitOK {
			return code
		}
	}
	findings, err := tools.BashFindings(res)
	if err != nil {
		return emit(stderr, ExitFailure, "go-qa: %v", err)
	}
	for _, f := range findings {
		if code := emit(stderr, ExitFailure, "%s", f); code != ExitFailure {
			return code
		}
	}
	if len(findings) > 0 {
		return ExitFailure
	}
	if res.Verdict == "" {
		return ExitOK
	}
	return emit(stdout, ExitOK, "bash-limits: %s", res.Verdict)
}
