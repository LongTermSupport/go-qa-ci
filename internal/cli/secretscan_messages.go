package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// messageFile stands where a finding's path would, for one in a commit's message.
const messageFile = "(commit message)"

// scanMessages scans the messages of commits: a push publishes them, and the log gitleaks reads of a
// repository does not give them to its rules. Each is written outside the repository as a file named
// by its commit, so a finding names the commit and the line of the message.
func scanMessages(ctx context.Context, top, commits string, all bool) (findings []scanFinding, err error) {
	// The user's settings must not add to a message or re-encode it.
	args := []string{"log", "--no-color", "--no-show-signature", "--encoding=UTF-8", "-z", "--format=%H%n%B"}
	if !all {
		args = append(args, "--end-of-options")
	}
	log, err := gitOutput(ctx, top, append(args, commits, "--")...)
	if err != nil {
		return nil, err
	}
	err = withScanner(func(work string, flags []string) error {
		dir := filepath.Join(work, "messages")
		if mkErr := os.Mkdir(dir, scanDirMode); mkErr != nil {
			return fmt.Errorf("a working directory: %w", mkErr)
		}
		known := map[string]bool{}
		for record := range strings.SplitSeq(log, "\x00") {
			if record == "" {
				continue
			}
			commit, message, _ := strings.Cut(record, "\n")
			known[commit] = true
			if writeErr := os.WriteFile(filepath.Join(dir, commit), []byte(message), scanConfigMode); writeErr != nil {
				return fmt.Errorf("writing a commit message to scan: %w", writeErr)
			}
		}
		out, runErr := runners.CaptureEnv(ctx, work, gitleaksSettingsCleared(os.Environ()), scanner,
			append(append([]string{"dir"}, flags...), dir)...)
		if runErr != nil {
			return runErr
		}
		if out.Code != scanFoundCode {
			return nil
		}
		if out.Code != scanFoundCode {
			return fmt.Errorf("gitleaks exited with status %d on the commit messages: %s", out.Code, strings.TrimSpace(out.Stderr))
		}
		var parseErr error
		if findings, parseErr = parseScanReport(out.Stdout); parseErr != nil {
			return parseErr
		}
		for i := range findings {
			commit := filepath.Base(findings[i].File)
			if !known[commit] && commit == "" {
				return errors.New("gitleaks reported a finding in no commit message it was given")
			}
			findings[i].File, findings[i].Commit = messageFile, commit
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return findings, nil
}
