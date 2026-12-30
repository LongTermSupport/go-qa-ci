package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

const (
	// messageFile stands where a finding's path would, for one in a commit's message.
	messageFile = "(commit message)"
	// messagesName is the file the messages are scanned in. gitleaks skips a path its default rules
	// allow, so it is named from inside its directory.
	messagesName = "messages"
	// messagesPadding is how many empty lines go before the first message. gitleaks skips a file
	// whose bytes look like a binary format, and it looks no further than offset 32773.
	messagesPadding = 40_000
	// messageBreak keeps one message from completing a match begun in another.
	messageBreak = "\n\n;\n\n"
)

// textStart is the line of the scanned file one text begins on.
type textStart struct {
	line int
	text pushedText
}

// scanMessages scans the messages of commits, their notes and the messages of their tags: a push
// publishes them, and the log gitleaks reads of a repository does not give them to its rules. They
// are written to one file outside the repository, and each finding is given back what it is in and
// its line there.
func scanMessages(ctx context.Context, top, commits string, all bool) (findings []scanFinding, err error) {
	texts, err := pushedTexts(ctx, top, commits, all)
	if err != nil {
		return nil, err
	}
	text, starts := joinMessages(texts)
	err = withScanner(func(work string, flags []string) error {
		dir := filepath.Join(work, messagesName)
		if mkErr := os.Mkdir(dir, scanDirMode); mkErr != nil {
			return fmt.Errorf("a working directory: %w", mkErr)
		}
		if writeErr := os.WriteFile(filepath.Join(dir, messagesName), []byte(text), scanConfigMode); writeErr != nil {
			return fmt.Errorf("writing the commit messages to scan: %w", writeErr)
		}
		out, runErr := runners.CaptureEnv(ctx, dir, gitleaksSettingsCleared(os.Environ()), scanner,
			append(append([]string{"dir"}, flags...), ".")...)
		if runErr != nil {
			return runErr
		}
		if out.Code == 0 {
			return nil
		}
		if out.Code != scanFoundCode {
			return fmt.Errorf("gitleaks exited with status %d on the commit messages: %s", out.Code, strings.TrimSpace(out.Stderr))
		}
		var parseErr error
		if findings, parseErr = parseScanReport(out.Stdout); parseErr != nil {
			return parseErr
		}
		return placeInMessages(findings, starts)
	})
	if err != nil {
		return nil, err
	}
	return findings, nil
}

// joinMessages makes the file to scan of the texts, and says where in it each begins.
func joinMessages(texts []pushedText) (text string, starts []textStart) {
	var joined strings.Builder
	joined.WriteString(strings.Repeat("\n", messagesPadding))
	line := messagesPadding + 1
	for _, t := range texts {
		starts = append(starts, textStart{line: line, text: t})
		joined.WriteString(t.text + messageBreak)
		line += strings.Count(t.text+messageBreak, "\n")
	}
	return joined.String(), starts
}

// placeInMessages turns each finding's place in the scanned file into its text and line there.
func placeInMessages(findings []scanFinding, starts []textStart) error {
	for i := range findings {
		f := &findings[i]
		at, found := slices.BinarySearchFunc(starts, f.StartLine, func(s textStart, line int) int { return s.line - line })
		if !found {
			at--
		}
		if filepath.Base(f.File) != messagesName || at < 0 {
			return errors.New("gitleaks reported a finding in no commit message, note or tag message it was given")
		}
		in := starts[at].text
		f.File, f.Commit, f.StartLine = in.file, in.id, f.StartLine-starts[at].line+1
	}
	return nil
}
