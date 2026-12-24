package placeholders_test

import (
	"os"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/placeholders"
)

const (
	goodToken = "fake-token\ttoken\tgeneric-api-key\t^FAKE_[0-9a-f]{8}$\tFAKE_0123abcd\ta token for a fixture\n"
	goodEmail = "fake-email\temail\t-\t^(fakename|fakeuser)@fakedomain\\.example$\tfakename@fakedomain.example\tan address for a fixture\n"
	goodHost  = "fake-host\thost\t-\t^host-a\\.example$\thost-a.example\ta host for a fixture\n"
)

func TestParseAcceptsTheThreeKinds(t *testing.T) {
	list, err := placeholders.Parse([]byte(goodToken + goodEmail + goodHost))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(list.Rows()); got != 3 {
		t.Fatalf("rows = %d, want 3", got)
	}
}

func TestParseRefusesARowThatIsNotNarrow(t *testing.T) {
	cases := map[string]string{
		"match anything":                  "^.*$",
		"free body after a prefix":        "^FAKE_.*$",
		"x then anything":                 "^x.*$",
		"a wide class with an open plus":  "^[A-Za-z0-9]+$",
		"a wide class bounded":            "^FAKE_[A-Za-z0-9+/_-]{20}$",
		"unanchored at the start":         "FAKE_[0-9a-f]{8}$",
		"unanchored at the end":           "^FAKE_[0-9a-f]{8}",
		"an open repeat":                  "^FAKE_[0-9a-f]{8,}$",
		"a star":                          "^FAKE_[0-9a-f]*$",
		"too long":                        "^FAKE_[0-9a-f]{200}$",
		"a prefix not reserved":           "^abcde_[0-9a-f]{8}$",
		"an optional prefix":              "^(FAKE_)?[0-9a-f]{8}$",
		"any character":                   "^FAKE_.{8}$",
		"alternation hiding a free body":  "^(FAKE_[0-9a-f]{8}|.*)$",
		"a prefix too short to reserve":   "^FA[0-9a-f]{8}$",
		"unparseable":                     "^FAKE_[0-9$",
		"a case-insensitive flag":         "^(?i)FAKE_[0-9a-f]{8}$",
		"a multi-line flag unanchoring $": "^(?m)FAKE_[0-9a-f]{8}$",
	}
	for name, pattern := range cases {
		t.Run(name, func(t *testing.T) {
			row := "r\ttoken\t-\t" + pattern + "\tFAKE_0123abcd\ta fixture token\n"
			if _, err := placeholders.Parse([]byte(row)); err == nil {
				t.Fatalf("pattern %q was accepted", pattern)
			}
		})
	}
}

func TestParseRefusesAFreeLocalPartOrFreeHost(t *testing.T) {
	cases := map[string]string{
		"email free local part": "email\t^[a-z]+@fakedomain\\.example$\tfakename@fakedomain.example",
		"email any domain":      "email\t^fakename@[a-z]+\\.example$\tfakename@fakedomain.example",
		"email real domain":     "email\t^fakename@realdomain\\.org$\tfakename@realdomain.org",
		"host free name":        "host\t^[a-z]+\\.example$\thost-a.example",
		"host real domain":      "host\t^host-a\\.com$\thost-a.com",
		"email with a star":     "email\t^fake*name@fakedomain\\.example$\tfakename@fakedomain.example",
	}
	for name, spec := range cases {
		t.Run(name, func(t *testing.T) {
			parts := strings.Split(spec, "\t")
			row := "r\t" + parts[0] + "\t-\t" + parts[1] + "\t" + parts[2] + "\ta fixture value\n"
			if _, err := placeholders.Parse([]byte(row)); err == nil {
				t.Fatalf("row %q was accepted", spec)
			}
		})
	}
}

func TestParseRefusesABadRow(t *testing.T) {
	cases := map[string]string{
		"example does not match":   "r\ttoken\t-\t^FAKE_[0-9a-f]{8}$\tFAKE_zzzzzzzz\ta fixture token\n",
		"unknown kind":             "r\tsecret\t-\t^FAKE_[0-9a-f]{8}$\tFAKE_0123abcd\ta fixture token\n",
		"missing purpose":          "r\ttoken\t-\t^FAKE_[0-9a-f]{8}$\tFAKE_0123abcd\t\n",
		"too few columns":          "r\ttoken\t^FAKE_[0-9a-f]{8}$\tFAKE_0123abcd\ta fixture token\n",
		"too many columns":         "r\ttoken\t-\t^FAKE_[0-9a-f]{8}$\tFAKE_0123abcd\ta fixture token\textra\n",
		"empty name":               "\ttoken\t-\t^FAKE_[0-9a-f]{8}$\tFAKE_0123abcd\ta fixture token\n",
		"duplicate name":           goodToken + goodToken,
		"no rows at all":           "# only a comment\n",
		"a rule id that is a path": "r\ttoken\t../x\t^FAKE_[0-9a-f]{8}$\tFAKE_0123abcd\ta fixture token\n",
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := placeholders.Parse([]byte(data)); err == nil {
				t.Fatalf("data %q was accepted", data)
			}
		})
	}
}

func TestParseRefusesAnExampleThatHoldsADenylistTerm(t *testing.T) {
	_, err := placeholders.ParseAgainst([]byte(goodEmail), []string{"fakename"})
	if err == nil {
		t.Fatal("an example holding a denylist term was accepted")
	}
	if _, err := placeholders.ParseAgainst([]byte(goodEmail), []string{"someotherterm"}); err != nil {
		t.Fatal(err)
	}
}

func TestParseAgainstChecksEveryValueARowCanMatch(t *testing.T) {
	row := "r\temail\t-\t^(fakename|realterm)@fakedomain\\.example$\tfakename@fakedomain.example\tan address\n"
	if _, err := placeholders.ParseAgainst([]byte(row), []string{"realterm"}); err == nil {
		t.Fatal("a second value holding a denylist term was accepted")
	}
	host := "r\thost\t-\t^(host-a|privatehost)\\.example$\thost-a.example\ta host\n"
	if _, err := placeholders.ParseAgainst([]byte(host), []string{"privatehost"}); err == nil {
		t.Fatal("a second host holding a denylist term was accepted")
	}
	prefixed := "r\ttoken\t-\t^FAKE_(TOKEN|realterm)$\tFAKE_TOKEN\ta prefixed value\n"
	if _, err := placeholders.ParseAgainst([]byte(prefixed), []string{"realterm"}); err == nil {
		t.Fatal("a token pattern holding a denylist term was accepted")
	}
}

func TestMatchIsWholeValueOnly(t *testing.T) {
	list, err := placeholders.Parse([]byte(goodToken + goodEmail))
	if err != nil {
		t.Fatal(err)
	}
	for _, ok := range []string{"FAKE_0123abcd", "fakename@fakedomain.example", "fakeuser@fakedomain.example"} {
		if _, found := list.Match(ok); !found {
			t.Errorf("%q should match", ok)
		}
	}
	for _, bad := range []string{
		"xFAKE_0123abcd", "FAKE_0123abcdx", "FAKE_0123abc", "token=FAKE_0123abcd",
		"other@fakedomain.example", "fakename@fakedomain.example.evil",
	} {
		if _, found := list.Match(bad); found {
			t.Errorf("%q should not match", bad)
		}
	}
}

func TestExampleByKind(t *testing.T) {
	list, err := placeholders.Parse([]byte(goodToken + goodEmail + goodHost))
	if err != nil {
		t.Fatal(err)
	}
	got, found := list.Example("host")
	if !found || got != "host-a.example" {
		t.Fatalf("host example = %q, %v", got, found)
	}
	if _, found := list.Example("nothing"); found {
		t.Fatal("an unknown kind has no example")
	}
}

func TestLoadReadsTheCommittedList(t *testing.T) {
	list, err := placeholders.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"token", "email", "host"} {
		if _, found := list.Example(kind); !found {
			t.Errorf("the committed list has no %s row", kind)
		}
	}
}

func TestGitleaksConfigIsPerRuleAndWholeSecretOnly(t *testing.T) {
	list, err := placeholders.Parse([]byte(goodToken + goodEmail))
	if err != nil {
		t.Fatal(err)
	}
	config := string(list.GitleaksConfig())
	for _, want := range []string{
		"[extend]", "useDefault = true",
		"[[rules]]", `id = "generic-api-key"`, "[[rules.allowlists]]", `regexTarget = "secret"`,
		"'''^FAKE_[0-9a-f]{8}$'''",
	} {
		if !strings.Contains(config, want) {
			t.Errorf("config lacks %q:\n%s", want, config)
		}
	}
	for _, banned := range []string{"[allowlist]", "[[allowlists]]", "paths", "commits", "stopwords", `regexTarget = "line"`, `regexTarget = "match"`} {
		if strings.Contains(config, banned) {
			t.Errorf("config holds %q:\n%s", banned, config)
		}
	}
	if strings.Contains(config, "fakename@") {
		t.Errorf("a row naming no rule must add nothing to the scan:\n%s", config)
	}
}

func TestCommittedGitleaksConfigIsWhatTheListGenerates(t *testing.T) {
	list, err := placeholders.Load()
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile("gitleaks.toml")
	if err != nil {
		t.Fatal(err)
	}
	if string(committed) != string(list.GitleaksConfig()) {
		t.Fatal("placeholders/gitleaks.toml is not what list.tsv generates: run `go generate ./placeholders/`")
	}
}

func TestGitleaksConfigIsDeterministic(t *testing.T) {
	list, err := placeholders.Parse([]byte(goodHost + goodToken))
	if err != nil {
		t.Fatal(err)
	}
	first, second := list.GitleaksConfig(), list.GitleaksConfig()
	if string(first) != string(second) {
		t.Fatal("two renderings differ")
	}
}
