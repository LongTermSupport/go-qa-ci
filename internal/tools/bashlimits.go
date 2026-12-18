package tools

import (
	"context"
	"fmt"

	"github.com/LongTermSupport/go-qa-ci/internal/bashlimits"
	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
)

// bashRules maps a bash-limits finding kind to the rule it is reported under.
var bashRules = map[string]string{
	bashlimits.KindBreach:    builtin.BashLimitsBreach,
	bashlimits.KindGrew:      builtin.BashLimitsRatchet,
	bashlimits.KindAdded:     builtin.BashLimitsRatchet,
	bashlimits.KindRaised:    builtin.BashLimitsRatchet,
	bashlimits.KindDropped:   builtin.BashLimitsRatchet,
	bashlimits.KindMeasure:   builtin.BashLimitsRatchet,
	bashlimits.KindOrphan:    builtin.BashLimitsRatchet,
	bashlimits.KindTighten:   builtin.BashLimitsStale,
	bashlimits.KindWithin:    builtin.BashLimitsStale,
	bashlimits.KindStale:     builtin.BashLimitsStale,
	bashlimits.KindUnshipped: builtin.BashLimitsUnshipped,
	bashlimits.KindMasked:    builtin.BashLimitsMasked,
}

// BashLimitsOptions is the bash-limits run the configuration describes, rooted at root.
func BashLimitsOptions(root string, cfg config.Config) bashlimits.Options {
	var policy bashlimits.Policy
	for _, e := range cfg.BashLimits.Exempt {
		policy.Exemptions = append(policy.Exemptions, bashlimits.Exemption{Pattern: e.Pattern, Reason: e.Reason, Tests: e.Tests, Unjudged: e.Unjudged})
	}
	for _, d := range cfg.BashLimits.DaemonOwned {
		policy.DaemonOwned = append(policy.DaemonOwned, bashlimits.Exemption{Pattern: d.Path, Reason: d.Reason})
	}
	return bashlimits.Options{Root: root, Allowlist: cfg.BashLimits.Allowlist, Base: cfg.BashLimits.Base, Policy: policy, SeedBaseline: true}
}

// runBashLimits holds every bash file git knows to the small-helper limits and the ratchet
// allowlist. The allowlist and the limits are the project's, so a diff-mode run does not narrow it.
func (e Executor) runBashLimits() pipeline.Outcome {
	res, err := bashlimits.Run(context.Background(), bashlimits.OSGit{}, BashLimitsOptions(e.Ctx.Root, e.Ctx.Config), bashlimits.ModeCheck)
	if err != nil {
		return e.reportAll([]finding.Finding{{Rule: builtin.BashLimitsInvalid, Path: e.Ctx.Config.BashLimits.Allowlist, Message: err.Error()}})
	}
	findings, err := BashFindings(res)
	if err != nil {
		return e.fail("%v", err)
	}
	return e.reportAll(findings)
}

// BashFindings are the findings of a bash-limits run, each under the rule its kind belongs to.
func BashFindings(res bashlimits.Result) ([]finding.Finding, error) {
	findings := make([]finding.Finding, 0, len(res.Findings))
	for _, f := range res.Findings {
		rule, known := bashRules[f.Kind]
		if !known {
			return nil, fmt.Errorf("bash-limits: finding kind %q has no rule", f.Kind)
		}
		findings = append(findings, finding.Finding{Rule: rule, Path: f.Path, Message: f.Msg})
	}
	return findings, nil
}

// BashLimitsRewrite runs a rewriting mode of the allowlist (seed, update, remeasure) and returns
// what it did; findings mean the rewrite was refused.
func BashLimitsRewrite(ctx context.Context, root string, cfg config.Config, mode bashlimits.Mode) (bashlimits.Result, error) {
	res, err := bashlimits.Run(ctx, bashlimits.OSGit{}, BashLimitsOptions(root, cfg), mode)
	if err != nil {
		return bashlimits.Result{}, fmt.Errorf("bash-limits: %w", err)
	}
	return res, nil
}
