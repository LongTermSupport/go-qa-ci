package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
	"github.com/LongTermSupport/go-qa-ci/internal/suppression"
)

// refuseUnreadLinks fails a run over a tree holding a symbolic link the suppression scan will not
// read through: one to a git-ignored file, into .git, or out of the project, a link of that kind
// that an import reads through among them. go and the linters
// follow it and quote what they cannot accept into the log, so it is refused before any of them starts.
func refuseUnreadLinks(ctx context.Context, rootPath string, cfg config.Config) error {
	ignored, err := gitscope.Ignored(ctx, rootPath)
	if err != nil {
		return fmt.Errorf("looking for links: %w", err)
	}
	result, err := suppression.Scan(rootPath, suppression.Options{Exclude: cfg.ScanExclude, Ignored: ignored})
	if err != nil {
		return fmt.Errorf("looking for links: %w", err)
	}
	var links []string
	for _, file := range result.Unparseable {
		if file.Unread {
			links = append(links, file.Path+": "+file.Message)
		}
	}
	if len(links) == 0 {
		return nil
	}
	return fmt.Errorf("no tool is run, since go and the linters follow a link and quote what it leads to:\n  %s", strings.Join(links, "\n  "))
}
