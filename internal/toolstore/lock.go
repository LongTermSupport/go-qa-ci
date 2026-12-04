// Package toolstore installs the external tools tools.lock pins into a directory go-qa manages,
// keyed by version, and makes go-qa resolve those copies before anything else on PATH.
//
// An install is verified before it is placed (a release archive against the sha256 the lock pins,
// a Go tool by the Go checksum database), built in a scratch directory and renamed into place, so
// a failure never leaves a tool that looks installed.
package toolstore

import (
	"bufio"
	"fmt"
	"slices"
	"strings"
)

// Kind is how a tool is obtained.
type Kind int

// The two ways tools.lock pins a tool.
const (
	// KindGo is built from source with `go install <package>@<version>`.
	KindGo Kind = iota
	// KindRelease is the publisher's release archive for the platform, verified against its pinned sha256.
	KindRelease
)

// Tool is one pinned tool.
type Tool struct {
	Name    string
	Version string
	// Package is the Go package of a KindGo tool.
	Package string
	// Sums are the pinned checksums of a KindRelease tool's archive by platform ("linux/amd64");
	// none for a platform the lock does not pin.
	Sums map[string]string
	Kind Kind
}

// Sum is the pinned checksum of the tool's archive for a platform; empty when the lock has none.
func (t Tool) Sum(platform string) string { return t.Sums[platform] }

// checksumSections are the tools.lock sections holding checksums, by the platform they pin.
var checksumSections = map[string]string{
	"checksums":             "linux/amd64",
	"checksums.linux_arm64": "linux/arm64",
}

// checksumSection is the section that pins a platform's checksums.
func checksumSection(platform string) string {
	for section, p := range checksumSections {
		if p == platform {
			return "[" + section + "]"
		}
	}
	return "[checksums]"
}

// Lock is the parsed tools.lock.
type Lock struct {
	tools map[string]Tool
}

// ParseLock reads the text of tools.lock.
func ParseLock(text string) (Lock, error) {
	lock := Lock{tools: map[string]Tool{}}
	sums := map[string]map[string]string{}
	section := ""
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			section = strings.Trim(line, "[]")
			if _, isSum := checksumSections[section]; section != "go" && section != "release" && !isSum {
				return Lock{}, fmt.Errorf("tools.lock: unknown section [%s]", section)
			}
			continue
		}
		name, raw, ok := strings.Cut(line, " = ")
		value := strings.Trim(raw, `"`)
		if !ok || section == "" || name == "" || value == "" {
			return Lock{}, fmt.Errorf("tools.lock: malformed line %q", line)
		}
		if err := lock.add(sums, section, name, value); err != nil {
			return Lock{}, err
		}
	}
	if err := scanner.Err(); err != nil {
		return Lock{}, fmt.Errorf("reading tools.lock: %w", err)
	}
	if err := lock.attachSums(sums); err != nil {
		return Lock{}, err
	}
	return lock, nil
}

// add records one `name = "value"` line of a section: a tool, or a checksum held in sums by
// platform until every tool is known.
func (l Lock) add(sums map[string]map[string]string, section, name, value string) error {
	switch section {
	case "go":
		pkg, version, found := strings.Cut(value, "@")
		if !found {
			return fmt.Errorf("tools.lock: %s = %q is not package@version", name, value)
		}
		l.tools[name] = Tool{Name: name, Kind: KindGo, Version: version, Package: pkg}
	case "release":
		l.tools[name] = Tool{Name: name, Kind: KindRelease, Version: value}
	default:
		platform := checksumSections[section]
		if sums[platform] == nil {
			sums[platform] = map[string]string{}
		}
		sums[platform][name] = value
	}
	return nil
}

// attachSums gives each [release] tool its pinned checksums; a checksum for anything else is an error.
func (l Lock) attachSums(sums map[string]map[string]string) error {
	for platform, byName := range sums {
		for name, sum := range byName {
			tool, found := l.tools[name]
			if !found || tool.Kind != KindRelease {
				return fmt.Errorf("tools.lock: %s pins %s, which is not in [release]", checksumSection(platform), name)
			}
			if tool.Sums == nil {
				tool.Sums = map[string]string{}
			}
			tool.Sums[platform] = sum
			l.tools[name] = tool
		}
	}
	return nil
}

// Names are the pinned tools, sorted.
func (l Lock) Names() []string {
	names := make([]string, 0, len(l.tools))
	for name := range l.tools {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Tool is the pin for name; a name tools.lock does not pin is an error.
func (l Lock) Tool(name string) (Tool, error) {
	tool, ok := l.tools[name]
	if !ok {
		return Tool{}, fmt.Errorf("%s is not pinned in tools.lock", name)
	}
	return tool, nil
}
