package cli

import (
	"context"
	"strings"
)

const (
	// tagFile and noteFile stand where a finding's path would, as messageFile does.
	tagFile  = "(tag message)"
	noteFile = "(note)"
)

// pushedText is text a push publishes that is in no file: file says what kind it is, and id is the
// commit it belongs to, or the tag object it is the message of.
type pushedText struct {
	file string
	id   string
	text string
}

// pushedTexts is the messages of commits, their notes and the messages of the annotated tags on
// them. With all, a note is a file of its ref's commits, which the scan of the log reads, and
// every annotated tag a ref holds is read.
func pushedTexts(ctx context.Context, top, commits string, all bool) ([]pushedText, error) {
	texts, err := commitTexts(ctx, top, commits, all, messageFile, "%B")
	if err != nil {
		return nil, err
	}
	inRange := map[string]bool{}
	for _, t := range texts {
		inRange[t.id] = true
	}
	if !all {
		// Every notes ref, whatever the user's settings show.
		notes, noteErr := commitTexts(ctx, top, commits, all, noteFile, "%N", "--notes=*")
		if noteErr != nil {
			return nil, noteErr
		}
		for _, n := range notes {
			if n.text != "" {
				texts = append(texts, n)
			}
		}
	}
	tags, err := tagTexts(ctx, top, inRange, all)
	if err != nil {
		return nil, err
	}
	return append(texts, tags...), nil
}

// commitTexts is what git log prints of each commit for the placeholder.
func commitTexts(ctx context.Context, top, commits string, all bool, file, placeholder string, options ...string) ([]pushedText, error) {
	// The user's settings must not add to a text or re-encode it.
	args := append([]string{"log", "--no-color", "--no-show-signature", "--encoding=UTF-8", "-z", "--format=%H%n" + placeholder}, options...)
	if !all {
		args = append(args, "--end-of-options")
	}
	log, err := gitOutput(ctx, top, append(args, commits, "--")...)
	if err != nil {
		return nil, err
	}
	var texts []pushedText
	for record := range strings.SplitSeq(log, "\x00") {
		if record == "" {
			continue
		}
		commit, text, _ := strings.Cut(record, "\n")
		texts = append(texts, pushedText{file: file, id: commit, text: text})
	}
	return texts, nil
}

// tagTexts is the message of each annotated tag a ref holds, and of each tag behind it. Without
// all, only tags that lead to a commit of the range are read.
func tagTexts(ctx context.Context, top string, inRange map[string]bool, all bool) ([]pushedText, error) {
	refs, err := gitOutput(ctx, top, "for-each-ref", "--format=%(objecttype) %(objectname)")
	if err != nil {
		return nil, err
	}
	var texts []pushedText
	read := map[string]bool{}
	for line := range strings.Lines(refs) {
		kind, id, _ := strings.Cut(strings.TrimSpace(line), " ")
		var chain []pushedText
		for kind == "tag" {
			object, readErr := gitOutput(ctx, top, "cat-file", "tag", id)
			if readErr != nil {
				return nil, readErr
			}
			headers, message, _ := strings.Cut(object, "\n\n")
			chain = append(chain, pushedText{file: tagFile, id: id, text: message})
			for header := range strings.SplitSeq(headers, "\n") {
				switch name, value, _ := strings.Cut(header, " "); name {
				case "object":
					id = value
				case "type":
					kind = value
				}
			}
		}
		if !all && !inRange[id] {
			continue
		}
		for _, t := range chain {
			if !read[t.id] {
				read[t.id] = true
				texts = append(texts, t)
			}
		}
	}
	return texts, nil
}
