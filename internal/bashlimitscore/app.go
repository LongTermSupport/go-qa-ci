package bashlimitscore

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// Mode is what a run does with the allowlist.
type Mode int

// The modes: a check judges; the others rewrite the allowlist.
const (
	// ModeCheck judges the tree and the allowlist and writes nothing.
	ModeCheck Mode = iota
	// ModeUpdate lowers records to the current measurements and drops entries that are within
	// limits or whose file is gone; it never raises a record, adds an entry, or drops one whose
	// file still exists.
	ModeUpdate
	// ModeRemeasure rewrites every record at the current measure; only when the measurer version
	// in the code is newer than the allowlist's, in the commit that changes it.
	ModeRemeasure
	// ModeSeed writes the first allowlist from the current tree; it refuses if one exists.
	ModeSeed
)

// allowlistMode is the mode of a written allowlist: a tracked file, world-readable like its
// siblings.
const allowlistMode = 0o644

// Options say where the repository is, which allowlist it keeps and what it exempts.
type Options struct {
	// Root is the repository root; empty means the git top level of Dir.
	Root string
	// Dir is where the run starts when Root is empty.
	Dir string
	// Allowlist is the allowlist's path relative to the root.
	Allowlist string
	// Base is the ref the allowlist is compared with; empty means the merge-base of HEAD and
	// origin's default branch, so commits that are not pushed yet are compared too.
	Base string
	// Policy is the repository's reviewed exemptions.
	Policy Policy
	// Program is the command that rewrites the allowlist, as the messages and the header of a
	// written allowlist name it ("mytool" in "run mytool --remeasure"). Empty keeps go-qa's own,
	// "go-qa bash-limits".
	Program string
	// SeedBaseline judges a base that has no allowlist against what a seed would write for the
	// tree now, so the commit that introduces the allowlist can hold the seeded list (go-qa's
	// own adoption route). Off, the gate is strict: only an empty list passes against such a
	// base and any other is an error, because its entries cannot be told from ones a commit added.
	SeedBaseline bool
}

// defaultProgram is the command name the package's texts carry, replaced by Options.Program.
const defaultProgram = "go-qa bash-limits"

// Result is what a run found and said.
type Result struct {
	// Verdict is the one-line summary of a passing check, or the note of a seed.
	Verdict string
	// Seeded says the run was a seed that wrote the first allowlist, and Verdict is its note.
	Seeded bool
	// SeedCount and SeedPath are, for a seed, the entries written and the allowlist's path
	// relative to the root.
	SeedCount int
	SeedPath  string
	// Notes are things a run did (a rewrite) that the reader should see.
	Notes []string
	// Findings are what the gate objects to; none means the run passed.
	Findings []Finding
}

// SeedRefusedError is a seed that found an allowlist already there: a refusal to act, as against
// a run that could not reach a verdict, so a command can exit with the findings code.
type SeedRefusedError struct {
	// Allowlist is the allowlist's path relative to the root.
	Allowlist string
}

func (e *SeedRefusedError) Error() string {
	return fmt.Sprintf("refusing to --seed: %s already exists (the ratchet is tightened with --update, never reseeded)", e.Allowlist)
}

// Run executes one mode. An error means no verdict could be reached (git failed, a file could
// not be read, the allowlist is missing, malformed or from another measurer), as against
// findings.
func Run(ctx context.Context, git Git, opts Options, mode Mode) (res Result, err error) {
	if !filepath.IsLocal(opts.Allowlist) {
		return Result{}, fmt.Errorf("the allowlist %q is not a path inside the repository", opts.Allowlist)
	}
	if err := opts.Policy.Validate(); err != nil {
		return Result{}, err
	}
	root := opts.Root
	if root == "" {
		top, err := gitRepo{git, opts.Dir}.topLevel(ctx)
		if err != nil {
			return Result{}, err
		}
		root = top
	}
	top, err := gitRepo{git, root}.topLevel(ctx)
	if err != nil {
		return Result{}, err
	}
	if !sameDir(top, root) {
		return Result{}, fmt.Errorf("the root %s is not the git top level %s: paths git reports are relative to the top level, so the root must be it", root, top)
	}
	repo, err := os.OpenRoot(root)
	if err != nil {
		return Result{}, err
	}
	defer func() { err = errors.Join(err, repo.Close()) }()
	s := &session{git: git, repo: repo, opts: opts, mode: mode}
	return s.check(ctx, root)
}

// session is one run.
type session struct {
	git  Git
	repo *os.Root
	opts Options
	res  Result
	mode Mode
}

// named is text with the command name replaced by the one the run was given.
func (s *session) named(text string) string {
	if s.opts.Program == "" {
		return text
	}
	// Only the command as the texts use it (followed by a flag, or closing the header's
	// parenthesis), so a path or message that merely contains the words is left alone.
	return strings.NewReplacer(
		defaultProgram+" --", s.opts.Program+" --",
		"("+defaultProgram+")", "("+s.opts.Program+")",
	).Replace(text)
}

// namedFindings is findings with their messages naming the run's command.
func (s *session) namedFindings(findings []Finding) []Finding {
	out := slices.Clone(findings)
	for i := range out {
		out[i].Msg = s.named(out[i].Msg)
	}
	return out
}

func (s *session) notef(format string, args ...any) {
	s.res.Notes = append(s.res.Notes, fmt.Sprintf(format, args...))
}

// check measures the tree and applies the mode.
func (s *session) check(ctx context.Context, root string) (Result, error) {
	files, err := gitRepo{s.git, root}.listFiles(ctx)
	if err != nil {
		return Result{}, err
	}
	scan, err := ScanTree(s.repo.FS(), files, s.opts.Policy)
	if err != nil {
		return Result{}, err
	}
	if s.mode == ModeSeed {
		return s.seedList(scan)
	}
	unshipped, err := s.verifyDaemonOwned(ctx, root, &scan)
	if err != nil {
		return Result{}, err
	}
	list, err := s.loadAllowlist()
	if err != nil {
		return Result{}, err
	}
	list, refused, err := s.apply(list, scan)
	if err != nil {
		return Result{}, err
	}
	if len(refused) > 0 {
		s.res.Findings = s.namedFindings(slices.Concat(unshipped, refused))
		return s.res, nil
	}
	findings := slices.Concat(unshipped, Evaluate(list.Records, scan), MaskedFindings(scan))
	more, err := s.againstBase(ctx, root, list, scan)
	if err != nil {
		return Result{}, err
	}
	s.res.Findings = s.namedFindings(slices.Concat(findings, more))
	if len(s.res.Findings) == 0 {
		checked := len(scan.Measured)
		s.res.Verdict = fmt.Sprintf("%d bash files: %d exempt, %d checked (%d allowlisted, %d within limits); %d judged by %s",
			checked+len(scan.Exempt), len(scan.Exempt), checked, len(list.Records), checked-len(list.Records), len(scan.Judged), MaskedRuleID)
	}
	return s.res, nil
}

// verifyDaemonOwned holds each daemon-owned file in the scan to an upgrade commit that shipped
// it; git is asked only when there is one to prove.
func (s *session) verifyDaemonOwned(ctx context.Context, root string, scan *Scan) ([]Finding, error) {
	if len(scan.DaemonOwned) == 0 {
		return nil, nil
	}
	shipped, err := gitRepo{s.git, root}.upgradeShippedFiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading hooks-daemon upgrade commits to prove the daemon-owned files: %w", err)
	}
	return VerifyDaemonOwned(scan, shipped), nil
}

// apply runs the rewriting mode, if any, and returns the allowlist to judge. Findings mean
// the rewrite was refused and nothing was written.
func (s *session) apply(list File, scan Scan) (File, []Finding, error) {
	switch {
	case s.mode == ModeRemeasure:
		if MeasurerVersion <= list.Version {
			return list, nil, fmt.Errorf("remeasure: %s is already at measurer %d and this gate is measurer %d; a remeasure is for the commit that raises MeasurerVersion", s.opts.Allowlist, list.Version, MeasurerVersion)
		}
		records, refused := Remeasure(list.Records, scan)
		return s.write(list, File{Version: MeasurerVersion, Records: records}, refused, "remeasure")
	case list.Version != MeasurerVersion:
		return list, nil, errors.New(s.named(fmt.Sprintf("%s was written by measurer %d and this gate is measurer %d: records from another measurer cannot be compared (run go-qa bash-limits --remeasure in the commit that changes the measurer)", s.opts.Allowlist, list.Version, MeasurerVersion)))
	case s.mode == ModeUpdate:
		records, refused := Tighten(list.Records, scan)
		return s.write(list, File{Version: MeasurerVersion, Records: records}, refused, "update")
	}
	return list, nil, nil
}

func (s *session) write(old, next File, refused []Finding, mode string) (File, []Finding, error) {
	if len(refused) > 0 {
		return old, refused, nil
	}
	if old.Version == next.Version && next.Records.Format() == old.Records.Format() {
		return old, nil, nil
	}
	if err := s.writeAllowlist(next.Records); err != nil {
		return old, nil, err
	}
	s.notef("%s rewrote the allowlist: %d -> %d entries", mode, len(old.Records), len(next.Records))
	return next, nil, nil
}

// writeAllowlist writes the file whole as a temporary beside it, created exclusively under a
// random name, and renames it over the name: the checkout's os.Root follows a link at the last
// name, so a write in place would land on whatever a link there names, and the rename replaces
// the link instead. The mode is set on the temporary, so the umask never narrows it.
func (s *session) writeAllowlist(list Allowlist) (err error) {
	rel := s.opts.Allowlist
	if err := s.repo.MkdirAll(filepath.Dir(rel), 0o750); err != nil {
		return fmt.Errorf("write %s: %w", rel, err)
	}
	tmp := rel + ".tmp." + rand.Text()
	f, err := s.repo.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, allowlistMode)
	if err != nil {
		return fmt.Errorf("write %s: %w", rel, err)
	}
	_, werr := f.WriteString(s.named(list.Format()))
	if err := errors.Join(werr, f.Chmod(allowlistMode), f.Close()); err != nil {
		return errors.Join(fmt.Errorf("write %s: %w", rel, err), s.repo.Remove(tmp))
	}
	if err := s.repo.Rename(tmp, rel); err != nil {
		return errors.Join(fmt.Errorf("write %s: %w", rel, err), s.repo.Remove(tmp))
	}
	return nil
}

func (s *session) loadAllowlist() (File, error) {
	return s.parseAt(func() (string, bool, error) {
		text, err := readRegular(s.repo, s.opts.Allowlist)
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		return string(text), err == nil, err
	}, errors.New(s.named(fmt.Sprintf("%s does not exist: create it once with go-qa bash-limits --seed", s.opts.Allowlist))))
}

// parseAt reads an allowlist from where fetch finds it; missing is the error to return when
// there is none.
func (s *session) parseAt(fetch func() (string, bool, error), missing error) (File, error) {
	text, found, err := fetch()
	if err != nil {
		return File{}, fmt.Errorf("read %s: %w", s.opts.Allowlist, err)
	}
	if !found {
		return File{}, missing
	}
	list, err := ParseAllowlist(text)
	if err != nil {
		return File{}, fmt.Errorf("%s: %w", s.opts.Allowlist, err)
	}
	return list, nil
}

func (s *session) seedList(scan Scan) (Result, error) {
	rel := s.opts.Allowlist
	_, err := s.repo.Stat(rel)
	if err == nil {
		return Result{}, &SeedRefusedError{Allowlist: rel}
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return Result{}, fmt.Errorf("stat %s: %w", rel, err)
	}
	list := Seed(scan.Measured)
	if err := s.writeAllowlist(list); err != nil {
		return Result{}, err
	}
	s.res.Seeded = true
	s.res.SeedCount, s.res.SeedPath = len(list), rel
	s.res.Verdict = fmt.Sprintf("seeded: %d allowlisted file(s) written to %s", len(list), rel)
	return s.res, nil
}

// againstBase compares the allowlist with the one committed at the base ref: Base, else the
// merge-base with origin's default branch. A base without an allowlist is an error when the
// list has an entry, which it would let in; an empty list adds none, so the commit that
// introduces the file passes.
func (s *session) againstBase(ctx context.Context, root string, list File, scan Scan) ([]Finding, error) {
	repo := gitRepo{s.git, root}
	ref, rel := s.opts.Base, filepath.ToSlash(s.opts.Allowlist)
	if ref == "" {
		var err error
		if ref, err = repo.mergeBaseWithDefault(ctx); err != nil {
			return nil, fmt.Errorf("no base to compare the allowlist with (give a base ref: --base, or base in go-qa's [bash_limits]): %w", err)
		}
	}
	missing := fmt.Errorf("%s has no allowlist at %s: the base must be a commit that already has one, or no new entry could be told from an old one", ref, rel)
	base, err := s.parseAt(func() (string, bool, error) {
		return repo.fileAtRef(ctx, ref, rel)
	}, missing)
	if errors.Is(err, missing) && !s.opts.SeedBaseline && len(list.Records) == 0 {
		// Strict: an empty list adds no entry, so it passes against a base with no allowlist.
		base, err = File{Version: MeasurerVersion, Records: Allowlist{}}, nil
	}
	if errors.Is(err, missing) && s.opts.SeedBaseline {
		// The commit that introduces the allowlist has no base to compare with, so what --seed
		// would write for this tree is the baseline: the seeded list passes, and an entry it would
		// not hold, or a record above what it would write, is judged as one added or raised. The
		// next commit has this one as its base and is held to it as to any.
		base, err = File{Version: MeasurerVersion, Records: Seed(scan.Measured)}, nil
	}
	if err != nil {
		return nil, err
	}
	return CompareBase(base, list, scan), nil
}

// sameDir reports whether a and b are one directory, however their paths are spelt.
func sameDir(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	return aerr == nil && berr == nil && os.SameFile(ai, bi)
}

// readRegular is name's bytes when it is a regular file under root, opened without waiting on a
// FIFO put at the name.
func readRegular(root *os.Root, name string) (data []byte, err error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	data, err = io.ReadAll(io.LimitReader(f, maxScriptBytes+1))
	if err == nil && len(data) > maxScriptBytes {
		err = fmt.Errorf("%s is over %d bytes, more than any bash file this gate measures", name, maxScriptBytes)
	}
	return data, err
}

// maxScriptBytes is the most read of one file: a bound keeps a planted sparse file from being
// read whole.
const maxScriptBytes = 16 << 20
