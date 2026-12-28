package tools_test

import (
	"reflect"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// The set a docs-only run executes is pinned by name: one dropped or added fails here, and the
// flag runs this same set.
func TestTheDocsOnlySetIsTheFiveDocumentationDefences(t *testing.T) {
	t.Parallel()
	want := []string{"record", "suppression", "summary", "docs", "ci"}
	if got := tools.DocsOnly(); !reflect.DeepEqual(got, want) {
		t.Errorf("the docs-only set is %v, want %v", got, want)
	}
	for _, name := range tools.DocsOnly() {
		if _, found := tools.FromName(name); !found {
			t.Errorf("the docs-only set names %q, which is no tool of the catalogue", name)
		}
	}
}
