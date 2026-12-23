package config_test

import (
	"reflect"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
)

// The test and coverage steps also cover the nested module holding the analyzer driver, once, and
// only when there is one.
func TestTestModulesAddsTheNestedAnalyzersModuleOnce(t *testing.T) {
	for _, tc := range []struct {
		name    string
		modules []string
		module  string
		want    []string
	}{
		{"no analyzers module", []string{"a"}, "", []string{"", "a"}},
		{"driver in the root module", nil, ".", []string{""}},
		{"nested analyzers module", []string{"a"}, "qa", []string{"", "a", "qa"}},
		{"already named, spelled differently", []string{"qa"}, "./qa", []string{"", "qa"}},
		{"outside the root is never added", nil, "../qa", []string{""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Default()
			cfg.Modules = tc.modules
			cfg.Analyzers.Module = tc.module
			if got := cfg.TestModules(); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
