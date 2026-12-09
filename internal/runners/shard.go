package runners

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	profileDirMode = 0o750
	rootSlug       = "_root"
	emptyProfile   = "mode: atomic\n"
)

// profileFile matches the name of a shard's coverage profile: <module>.<index>of<count>.cover.
var profileFile = regexp.MustCompile(`^(.+)\.([0-9]+)of([0-9]+)\.cover$`)

// ListPackages is the import path of every package under dir, sorted, so every machine of a
// sharded run sees the same list in the same order. Given package patterns it lists those
// packages only (the packages git publishes, so an ignored directory is never dealt out).
func ListPackages(ctx context.Context, dir string, patterns ...string) ([]string, error) {
	out, err := Capture(ctx, dir, goBinary, append([]string{"list"}, orAll(patterns)...)...)
	if err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("go list exited %d: %s", out.Code, strings.TrimSpace(out.Stderr))
	}
	packages := strings.Fields(out.Stdout)
	slices.Sort(packages)
	return packages, nil
}

// ShardOf is the packages of shard index (counted from 1) of count: the sorted list dealt out in
// turn, so the shards are disjoint and together hold every package.
func ShardOf(packages []string, index, count int) []string {
	var mine []string
	for i, pkg := range packages {
		if i%count == index-1 {
			mine = append(mine, pkg)
		}
	}
	return mine
}

// ProfileFile is the name of the coverage profile shard index of count writes for a module.
func ProfileFile(module string, index, count int) string {
	return moduleSlug(module) + "." + strconv.Itoa(index) + "of" + strconv.Itoa(count) + ".cover"
}

// moduleSlug names a module in a profile file: its directory with the slashes made underscores.
func moduleSlug(module string) string {
	if module == "" {
		return rootSlug
	}
	// Injective: an underscore is escaped, so a/b and a_b never share a file.
	return strings.NewReplacer("_", "_u", "/", "_s").Replace(filepath.ToSlash(module))
}

// RemoveProfile deletes a profile left by an earlier run, so a shard that fails leaves none for the
// merge to mistake for its own.
func RemoveProfile(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing the stale coverage profile: %w", err)
	}
	return nil
}

// WriteEmptyProfile writes the profile of a shard that was dealt no package.
func WriteEmptyProfile(path string) error {
	return writeProfile(path, []byte(emptyProfile))
}

func copyProfile(from, to string) (err error) {
	src, err := os.OpenRoot(filepath.Dir(from))
	if err != nil {
		return fmt.Errorf("opening the coverage directory: %w", err)
	}
	defer func() {
		if closeErr := src.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("closing the coverage directory: %w", closeErr)
		}
	}()
	data, err := src.ReadFile(filepath.Base(from))
	if err != nil {
		return fmt.Errorf("reading the coverage profile: %w", err)
	}
	return writeProfile(to, data)
}

func writeProfile(path string, data []byte) (err error) {
	if err = os.MkdirAll(filepath.Dir(path), profileDirMode); err != nil {
		return fmt.Errorf("creating the coverage profile directory: %w", err)
	}
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("opening the coverage profile directory: %w", err)
	}
	defer func() {
		if closeErr := dir.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("closing the coverage profile directory: %w", closeErr)
		}
	}()
	if err = dir.WriteFile(filepath.Base(path), data, profileMode); err != nil {
		return fmt.Errorf("writing the coverage profile: %w", err)
	}
	return nil
}

// MergedCoverage judges the coverage of a module from the profiles its shards left in profileDir,
// run in dir (the module, where the profile's files resolve). Every shard of the count the
// profiles name must be there: a missing one would be read as code no test reaches. found is false
// when profileDir holds no profile of the module at all.
func MergedCoverage(ctx context.Context, dir, profileDir, module string) (cov Coverage, found bool, err error) {
	parts, err := shardProfiles(profileDir, module)
	if err != nil || len(parts) == 0 {
		return Coverage{}, false, err
	}
	scratch, err := os.MkdirTemp("", "go-qa-merge-")
	if err != nil {
		return Coverage{}, false, fmt.Errorf("creating a coverage directory: %w", err)
	}
	defer func() {
		if removeErr := os.RemoveAll(scratch); removeErr != nil && err == nil {
			err = fmt.Errorf("removing %s: %w", scratch, removeErr)
		}
	}()
	for _, part := range parts {
		if err = copyProfile(filepath.Join(profileDir, part), filepath.Join(scratch, part)); err != nil {
			return Coverage{}, false, err
		}
	}
	if err = mergeProfiles(scratch, profileName, parts); err != nil {
		return Coverage{}, false, err
	}
	cov, err = measureProfile(ctx, dir, filepath.Join(scratch, profileName))
	return cov, true, err
}

// shardProfiles lists the profile files of a module in profileDir, and fails unless they are
// exactly the shards 1..count of one count.
func shardProfiles(profileDir, module string) ([]string, error) {
	entries, err := os.ReadDir(profileDir)
	if err != nil {
		return nil, fmt.Errorf("reading the coverage profile directory: %w", err)
	}
	slug := moduleSlug(module)
	var names []string
	seen := map[int]bool{}
	count := 0
	for _, entry := range entries {
		match := profileFile.FindStringSubmatch(entry.Name())
		if match == nil || match[1] != slug {
			continue
		}
		index, indexErr := strconv.Atoi(match[2])
		n, countErr := strconv.Atoi(match[3])
		if indexErr != nil || countErr != nil || n < 1 {
			return nil, fmt.Errorf("%s is not a shard profile name", entry.Name())
		}
		if count != 0 && n != count {
			return nil, fmt.Errorf("the profiles of %s disagree on the shard count (%d and %d)", slug, count, n)
		}
		count = n
		seen[index] = true
		names = append(names, entry.Name())
	}
	for i := 1; i <= count; i++ {
		if !seen[i] {
			return nil, fmt.Errorf("the profile of shard %d of %d of %s is missing from %s", i, count, slug, profileDir)
		}
	}
	if len(names) != count {
		return nil, fmt.Errorf("%s holds %d profiles of %s for %d shards", profileDir, len(names), slug, count)
	}
	slices.Sort(names)
	return names, nil
}
