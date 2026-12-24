// Package placeholders is the one list of clearly fake values: the tokens, addresses and hosts a
// fixture or a document may hold without a scanner flagging them.
//
// The list is one tab-separated data file (list.tsv). A row is a fake only when the whole value
// matches it, never a substring, and the reader refuses a row that is not narrow:
//
//   - the pattern is anchored at both ends, so it names whole values only;
//   - a token starts with the reserved literal prefix, is bounded in length and has no free body:
//     no wildcard, no open repeat, no wide character class;
//   - an address or a host is a short fixed set of strings, so there is no free local part and no
//     free host name, and each ends in a reserved domain;
//   - the example matches its own pattern.
//
// Secret scans are told about the list only through GitleaksConfig, which allows whole secrets
// per rule and nothing else. A repository adds a fake by a reviewed change to list.tsv in this
// module, which is a release of it.
//
// A row names a scan rule only when a real scan flags its shape. Such a row comes with a test that
// runs the real gitleaks (loudly skipped where it is not installed, run in CI where tools.lock
// installs it) showing the fake allowed and the same shape with a real-looking body, under the same
// rule, still flagged. A row that names no rule adds nothing to the scan.
//
// The denylist's terms are kept outside every repository, so Load passes none: ParseAgainst
// refuses a row, example, pattern or any value it expands to that holds a term, and runs only where
// a caller hands it the terms. Nothing in this module does.
package placeholders

//go:generate go run gen.go

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"sort"
	"strings"
)

//go:embed list.tsv
var committed []byte

// Kinds a row may have.
const (
	KindToken = "token"
	KindEmail = "email"
	KindHost  = "host"
)

const (
	// ReservedPrefix starts every fake token: no provider issues a value that starts with it.
	ReservedPrefix = "FAKE_"
	maxValueLen    = 80
	maxRepeat      = 64
	maxClassRunes  = 16
	maxFixedValues = 32
	columns        = 6
)

var (
	reservedDomains  = []string{"example.com", "example.org", "example.net"}
	reservedSuffixes = []string{".example", ".test", ".invalid", ".localhost"}
	ruleID           = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
)

// Row is one clearly fake shape.
type Row struct {
	Name    string
	Kind    string
	Rules   []string // the scan rules this shape can trip; none when it trips no rule
	Pattern string
	Example string
	Purpose string
	re      *regexp.Regexp
}

// List is the parsed, validated list.
type List struct{ rows []Row }

// Load reads the list committed in this module.
func Load() (List, error) { return Parse(committed) }

// Parse reads and validates a list.
func Parse(data []byte) (List, error) { return ParseAgainst(data, nil) }

// ParseAgainst is Parse that also refuses a row whose example holds one of the given terms
// (compared case-insensitively as plain text): a fake that holds a private term is not fake.
func ParseAgainst(data []byte, terms []string) (List, error) {
	var rows []Row
	seen := map[string]bool{}
	for number, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		row, err := parseRow(line, terms)
		if err != nil {
			return List{}, fmt.Errorf("placeholders: line %d: %w", number+1, err)
		}
		if seen[row.Name] {
			return List{}, fmt.Errorf("placeholders: line %d: the name %q is used twice", number+1, row.Name)
		}
		seen[row.Name] = true
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return List{}, errors.New("placeholders: the list has no rows")
	}
	return List{rows: rows}, nil
}

func parseRow(line string, terms []string) (Row, error) {
	fields := strings.Split(line, "\t")
	if len(fields) != columns {
		return Row{}, fmt.Errorf("want %d tab-separated columns (name, kind, rules, pattern, example, purpose), got %d", columns, len(fields))
	}
	row := Row{Name: fields[0], Kind: fields[1], Pattern: fields[3], Example: fields[4], Purpose: fields[5]}
	if row.Name == "" || strings.TrimSpace(row.Purpose) == "" {
		return Row{}, errors.New("a row needs a name and a purpose")
	}
	rules, err := parseRules(fields[2])
	if err != nil {
		return Row{}, err
	}
	row.Rules = rules
	if strings.Contains(row.Pattern, "'''") {
		return Row{}, errors.New("a pattern may not hold three single quotes")
	}
	if err := checkPattern(row.Kind, row.Pattern); err != nil {
		return Row{}, fmt.Errorf("%s: %w", row.Name, err)
	}
	row.re, err = regexp.Compile(row.Pattern)
	if err != nil {
		return Row{}, fmt.Errorf("%s: %w", row.Name, err)
	}
	if !row.re.MatchString(row.Example) {
		return Row{}, fmt.Errorf("%s: the example %q does not match its own pattern", row.Name, row.Example)
	}
	if err := refuseTerms(row, terms); err != nil {
		return Row{}, err
	}
	return row, nil
}

// refuseTerms refuses a row that can match a value holding a denylist term: its pattern text, its
// example, and, for an address or a host, every value the pattern expands to.
func refuseTerms(row Row, terms []string) error {
	texts := []string{row.Pattern, row.Example}
	if row.Kind != KindToken {
		parsed, err := syntax.Parse(row.Pattern, syntax.Perl)
		if err != nil {
			return err
		}
		values, err := fixedValues(&syntax.Regexp{Op: syntax.OpConcat, Sub: parsed.Sub[1 : len(parsed.Sub)-1]})
		if err != nil {
			return err
		}
		texts = append(texts, values...)
	}
	for _, term := range terms {
		for _, text := range texts {
			if term != "" && strings.Contains(strings.ToLower(text), strings.ToLower(term)) {
				return fmt.Errorf("%s: a value the row matches holds a term the denylist protects", row.Name)
			}
		}
	}
	return nil
}

func parseRules(field string) ([]string, error) {
	if field == "-" {
		return nil, nil
	}
	var rules []string
	for _, id := range strings.Split(field, ",") {
		if !ruleID.MatchString(id) {
			return nil, fmt.Errorf("%q is not a scan rule id", id)
		}
		rules = append(rules, id)
	}
	return rules, nil
}

func checkPattern(kind, pattern string) error {
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return err
	}
	if parsed.Op != syntax.OpConcat || len(parsed.Sub) < 3 ||
		parsed.Sub[0].Op != syntax.OpBeginText || parsed.Sub[len(parsed.Sub)-1].Op != syntax.OpEndText {
		return errors.New("the pattern must be anchored at both ends (^ ... $) and name a whole value")
	}
	body := parsed.Sub[1 : len(parsed.Sub)-1]
	switch kind {
	case KindToken:
		return checkToken(body)
	case KindEmail, KindHost:
		return checkFixed(kind, body)
	default:
		return fmt.Errorf("unknown kind %q (want %s, %s or %s)", kind, KindToken, KindEmail, KindHost)
	}
}

func checkToken(body []*syntax.Regexp) error {
	first := body[0]
	if first.Op != syntax.OpLiteral || first.Flags&syntax.FoldCase != 0 ||
		!strings.HasPrefix(string(first.Rune), ReservedPrefix) {
		return fmt.Errorf("a token starts with the reserved literal prefix %s", ReservedPrefix)
	}
	longest := 0
	for _, node := range body {
		if err := checkBounded(node); err != nil {
			return err
		}
		longest += longestMatch(node)
	}
	if longest > maxValueLen {
		return fmt.Errorf("a token is at most %d characters, this one can be %d", maxValueLen, longest)
	}
	return nil
}

// structural are the constructs that only combine other parts of a pattern.
var structural = map[syntax.Op]bool{syntax.OpConcat: true, syntax.OpAlternate: true, syntax.OpCapture: true}

func checkBounded(node *syntax.Regexp) error {
	if err := checkNode(node); err != nil {
		return err
	}
	for _, sub := range node.Sub {
		if err := checkBounded(sub); err != nil {
			return err
		}
	}
	return nil
}

// checkNode refuses one construct that leaves the body free.
func checkNode(node *syntax.Regexp) error {
	if node.Op == syntax.OpLiteral && node.Flags&syntax.FoldCase != 0 {
		return errors.New("a case-insensitive literal is not a fixed value")
	}
	if node.Op == syntax.OpCharClass && classSize(node) > maxClassRunes {
		return fmt.Errorf("a character class is at most %d characters (a fixed body alphabet)", maxClassRunes)
	}
	if node.Op == syntax.OpRepeat && (node.Max < 0 || node.Max > maxRepeat) {
		return fmt.Errorf("a repeat is bounded and at most %d", maxRepeat)
	}
	if node.Op != syntax.OpLiteral && node.Op != syntax.OpCharClass && node.Op != syntax.OpRepeat && !structural[node.Op] {
		return fmt.Errorf("the construct %s leaves the body free", node.Op)
	}
	return nil
}

func classSize(node *syntax.Regexp) int {
	size := 0
	for i := 0; i+1 < len(node.Rune); i += 2 {
		size += int(node.Rune[i+1]-node.Rune[i]) + 1
	}
	return size
}

func longestMatch(node *syntax.Regexp) int {
	if node.Op == syntax.OpLiteral {
		return len(node.Rune)
	}
	if node.Op == syntax.OpCharClass {
		return 1
	}
	if node.Op == syntax.OpRepeat {
		return node.Max * longestMatch(node.Sub[0])
	}
	longest, total := 0, 0
	for _, sub := range node.Sub {
		longest = max(longest, longestMatch(sub))
		total += longestMatch(sub)
	}
	if node.Op == syntax.OpAlternate {
		return longest
	}
	return total // a concatenation; a group has one part
}

func checkFixed(kind string, body []*syntax.Regexp) error {
	values, err := fixedValues(&syntax.Regexp{Op: syntax.OpConcat, Sub: body})
	if err != nil {
		return fmt.Errorf("an address or a host is a short fixed set of strings: %w", err)
	}
	for _, value := range values {
		domain := value
		if kind == KindEmail {
			local, rest, found := strings.Cut(value, "@")
			if !found || local == "" || strings.Contains(rest, "@") {
				return fmt.Errorf("%q is not a fixed local part, an @ and a domain", value)
			}
			domain = rest
		}
		if !reservedDomain(domain) {
			return fmt.Errorf("%q does not end in a reserved domain", value)
		}
	}
	return nil
}

func reservedDomain(domain string) bool {
	for _, name := range reservedDomains {
		if domain == name || strings.HasSuffix(domain, "."+name) {
			return true
		}
	}
	for _, suffix := range reservedSuffixes {
		if strings.HasSuffix(domain, suffix) && len(domain) > len(suffix) {
			return true
		}
	}
	return false
}

// fixedValues lists every string a pattern of literals, groups and alternatives can match.
func fixedValues(node *syntax.Regexp) ([]string, error) {
	if node.Op == syntax.OpLiteral {
		if node.Flags&syntax.FoldCase != 0 {
			return nil, errors.New("a case-insensitive literal")
		}
		return []string{string(node.Rune)}, nil
	}
	if node.Op == syntax.OpCharClass {
		return classValues(node)
	}
	if node.Op == syntax.OpCapture {
		return fixedValues(node.Sub[0])
	}
	if node.Op == syntax.OpAlternate {
		return alternativeValues(node.Sub)
	}
	if node.Op == syntax.OpConcat {
		return concatenatedValues(node.Sub)
	}
	return nil, fmt.Errorf("the construct %s is not a fixed string", node.Op)
}

// classValues lists a short class: the parser folds (a|b|c) into one, and a short class is still a
// short fixed set.
func classValues(node *syntax.Regexp) ([]string, error) {
	if classSize(node) > maxClassRunes {
		return nil, errors.New("a character class wider than a short fixed set")
	}
	var values []string
	for i := 0; i+1 < len(node.Rune); i += 2 {
		for r := node.Rune[i]; r <= node.Rune[i+1]; r++ {
			values = append(values, string(r))
		}
	}
	return values, nil
}

func alternativeValues(subs []*syntax.Regexp) ([]string, error) {
	var all []string
	for _, sub := range subs {
		values, err := fixedValues(sub)
		if err != nil {
			return nil, err
		}
		all = append(all, values...)
	}
	return capped(all)
}

func concatenatedValues(subs []*syntax.Regexp) ([]string, error) {
	all := []string{""}
	for _, sub := range subs {
		values, err := fixedValues(sub)
		if err != nil {
			return nil, err
		}
		var next []string
		for _, head := range all {
			for _, tail := range values {
				next = append(next, head+tail)
			}
		}
		if all, err = capped(next); err != nil {
			return nil, err
		}
	}
	return all, nil
}

func capped(values []string) ([]string, error) {
	if len(values) > maxFixedValues {
		return nil, fmt.Errorf("more than %d fixed values", maxFixedValues)
	}
	return values, nil
}

// Rows returns the rows in file order.
func (l List) Rows() []Row { return append([]Row(nil), l.rows...) }

// Match returns the row the whole value matches.
func (l List) Match(value string) (Row, bool) {
	for _, row := range l.rows {
		if row.re.MatchString(value) {
			return row, true
		}
	}
	return Row{}, false
}

// Example returns the example of the first row of a kind, the value a fixture starts from.
func (l List) Example(kind string) (string, bool) {
	for _, row := range l.rows {
		if row.Kind == kind {
			return row.Example, true
		}
	}
	return "", false
}

// GitleaksConfig is the configuration secret-scan.sh gives gitleaks: its default rules, plus for
// each scan rule a row names an allowlist of that row's whole-secret patterns. Nothing else is
// written: no global allowlist, no file, commit or stop-word entry, and the target is always the
// secret itself, never the line or the match.
func (l List) GitleaksConfig() []byte {
	byRule := map[string][]string{}
	for _, row := range l.rows {
		for _, id := range row.Rules {
			byRule[id] = append(byRule[id], row.Pattern)
		}
	}
	ids := make([]string, 0, len(byRule))
	for id := range byRule {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out strings.Builder
	out.WriteString("# Generated from placeholders/list.tsv by the placeholders package. Do not edit.\n")
	out.WriteString("[extend]\nuseDefault = true\n")
	for _, id := range ids {
		fmt.Fprintf(&out, "\n[[rules]]\nid = %q\n\n[[rules.allowlists]]\n", id)
		out.WriteString("description = \"clearly fake placeholder values, whole secrets only\"\n")
		out.WriteString("regexTarget = \"secret\"\nregexes = [\n")
		for _, pattern := range byRule[id] {
			fmt.Fprintf(&out, "  '''%s''',\n", pattern)
		}
		out.WriteString("]\n")
	}
	return []byte(out.String())
}
