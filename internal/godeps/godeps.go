// Package godeps holds a module's go.mod to its dependency allowlist: every module the go.mod
// requires is listed with the reason it is needed, a pseudo-version or a replace directive has a
// row of its own, and a row the go.mod no longer needs is removed.
//
// The allowlist is a tab-separated file, `kind<TAB>module<TAB>reason`, with a `keepout` row
// carrying a package between the module and the reason. Versions live in go.mod and content hashes
// in go.sum, never in the allowlist.
package godeps

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
)

// Kind is what an allowlist row permits.
type Kind string

// The kinds of row.
const (
	// KindModule lets the module be required, directly or indirectly.
	KindModule Kind = "module"
	// KindPseudo lets the module be required at a pseudo-version, an untagged commit.
	KindPseudo Kind = "pseudo"
	// KindReplace lets go.mod carry a replace directive for the module.
	KindReplace Kind = "replace"
	// KindKeepout keeps the module out of a package: go list -deps over the package must not reach it.
	KindKeepout Kind = "keepout"
)

// The number of tab-separated fields of a row; a keepout row has the package before the reason.
const (
	rowFields     = 3
	keepoutFields = 4
)

// keepoutPackage is the package a keepout row may name: a directory of the module, as go list
// takes it.
var keepoutPackage = regexp.MustCompile(`^\./[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// Row is one allowlist entry and the line it is on; Package is a keepout row's package.
type Row struct {
	Kind    Kind
	Module  string
	Package string
	Reason  string
	Line    int
}

// Allowlist is a parsed allowlist file.
type Allowlist struct {
	Rows []Row
}

// Finding is one defect of the go.mod or of the allowlist. Allowlist says which file Line is in.
type Finding struct {
	Rule      string
	Message   string
	Line      int
	Allowlist bool
}

func (a Allowlist) has(k Kind, mod string) bool {
	return slices.ContainsFunc(a.Rows, func(r Row) bool { return r.Kind == k && r.Module == mod })
}

// Keepouts are the keepout rows, which a go list holds to.
func (a Allowlist) Keepouts() []Row {
	var out []Row
	for _, r := range a.Rows {
		if r.Kind == KindKeepout {
			out = append(out, r)
		}
	}
	return out
}

// Parse reads an allowlist strictly: every row is three fields (a keepout row four), a known kind,
// a module and a reason; no row is listed twice, and a kept-out module has its own module row.
func Parse(text string) (Allowlist, error) {
	var a Allowlist
	for i, line := range strings.Split(text, "\n") {
		n := i + 1
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		r, err := parseRow(strings.Split(line, "\t"), n)
		if err != nil {
			return Allowlist{}, err
		}
		if slices.ContainsFunc(a.Rows, func(o Row) bool { return o.Kind == r.Kind && o.Module == r.Module && o.Package == r.Package }) {
			return Allowlist{}, fmt.Errorf("line %d: %s %s is listed twice", n, r.Kind, strings.TrimSpace(r.Module+" "+r.Package))
		}
		a.Rows = append(a.Rows, r)
	}
	for _, r := range a.Rows {
		if r.Kind == KindKeepout && !a.has(KindModule, r.Module) {
			return Allowlist{}, fmt.Errorf("line %d: keepout %s has no module row: a module go.mod does not require needs no keepout", r.Line, r.Module)
		}
	}
	return a, nil
}

func parseRow(fields []string, n int) (Row, error) {
	want := rowFields
	if Kind(fields[0]) == KindKeepout {
		want = keepoutFields
	}
	if len(fields) != want {
		return Row{}, fmt.Errorf("line %d: want kind<TAB>module<TAB>reason (keepout: kind<TAB>module<TAB>package<TAB>reason), got %d field(s)", n, len(fields))
	}
	r := Row{Kind: Kind(fields[0]), Module: strings.TrimSpace(fields[1]), Reason: strings.TrimSpace(fields[len(fields)-1]), Line: n}
	switch r.Kind {
	case KindModule, KindPseudo, KindReplace:
	case KindKeepout:
		r.Package = strings.TrimSpace(fields[2])
		if !keepoutPackage.MatchString(r.Package) || slices.Contains(strings.Split(r.Package, "/"), "..") {
			return Row{}, fmt.Errorf("line %d: keepout package %q is not a directory of the module written ./<dir>", n, r.Package)
		}
	default:
		return Row{}, fmt.Errorf("line %d: unknown kind %q (module, pseudo, replace or keepout)", n, r.Kind)
	}
	if r.Module == "" || r.Reason == "" {
		return Row{}, fmt.Errorf("line %d: a row needs a module and a reason", n)
	}
	return r, nil
}

// Judge holds go.mod's requirements and replacements to the allowlist.
func Judge(goMod []byte, allow Allowlist) ([]Finding, error) {
	file, err := modfile.Parse("go.mod", goMod, nil)
	if err != nil {
		return nil, fmt.Errorf("reading go.mod: %w", err)
	}
	var findings []Finding
	needed := map[[2]string]bool{}
	need := func(k Kind, mod, rule, message string) {
		if allow.has(k, mod) {
			needed[[2]string{string(k), mod}] = true
			return
		}
		findings = append(findings, Finding{Rule: rule, Message: message})
	}
	for _, req := range file.Require {
		mod, version := req.Mod.Path, req.Mod.Version
		need(KindModule, mod, builtin.GoDepsUnlisted,
			fmt.Sprintf("%s %s is required but not on the allowlist: add a module row with the reason it is needed, or drop it", mod, version))
		if module.IsPseudoVersion(version) {
			need(KindPseudo, mod, builtin.GoDepsPseudo,
				fmt.Sprintf("%s is required at the pseudo-version %s, an untagged commit: require a tagged release, or add a pseudo row saying why none will do", mod, version))
		}
	}
	for _, rep := range file.Replace {
		need(KindReplace, rep.Old.Path, builtin.GoDepsReplace,
			fmt.Sprintf("go.mod replaces %s with %s: remove the replace directive, or add a replace row saying why", rep.Old.Path, rep.New.Path))
	}
	for _, r := range allow.Rows {
		if r.Kind == KindKeepout || needed[[2]string{string(r.Kind), r.Module}] {
			continue
		}
		findings = append(findings, Finding{
			Rule:      builtin.GoDepsStale,
			Message:   fmt.Sprintf("%s %s is allowed but go.mod does not need it: remove the row (and any keepout row for the module)", r.Kind, r.Module),
			Line:      r.Line,
			Allowlist: true,
		})
	}
	return findings, nil
}
