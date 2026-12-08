package ci_test

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runUnsigned runs scripts/unsigned-commits.sh on the JSON it is given and returns its exit code and
// everything it printed.
func runUnsigned(t *testing.T, input string) (int, string) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "unsigned-commits.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "bash", script)
	cmd.Stdin = strings.NewReader(input)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, out.String()
	case errors.As(err, &exit):
		return exit.ExitCode(), out.String()
	}
	t.Fatalf("bash: %v", err)

	return -1, ""
}

// A branch is refused when any commit it adds, a merge commit included, has no verified signature,
// and the failure names the commit; a branch of verified commits, or no commits, passes.
func TestTheUnsignedCommitCheckNamesEveryCommitWithoutAVerifiedSignature(t *testing.T) {
	const signed = `{"sha":"1111111111111111111111111111111111111111","verified":true,"reason":"valid","subject":"Add the thing"}`
	const unsignedMerge = `{"sha":"2222222222222222222222222222222222222222","verified":false,"reason":"unsigned","subject":"Merge branch main into feature"}`
	const unknownKey = `{"sha":"3333333333333333333333333333333333333333","verified":false,"reason":"no_user","subject":"Fix the other thing"}`

	for name, c := range map[string]struct {
		input string
		code  int
		mean  []string
	}{
		"no commits":              {"[]", 0, []string{"0 commit"}},
		"every commit verified":   {"[" + signed + "]", 0, []string{"1 commit"}},
		"one unsigned merge":      {"[" + signed + "," + unsignedMerge + "]", 1, []string{"222222222222", "unsigned", "Merge branch main into feature"}},
		"two unverified commits":  {"[" + unsignedMerge + "," + unknownKey + "]", 1, []string{"222222222222", "333333333333", "no_user"}},
		"not json":                {"not json", 2, []string{"not a JSON array"}},
		"commits without verdict": {`[{"sha":"abc"}]`, 2, []string{"not a JSON array"}},
	} {
		code, out := runUnsigned(t, c.input)
		if code != c.code {
			t.Errorf("%s: exit %d, want %d; output %q", name, code, c.code, out)
		}
		for _, want := range c.mean {
			if !strings.Contains(out, want) {
				t.Errorf("%s: output %q lacks %q", name, out, want)
			}
		}
	}
}

// The public-safety workflow runs the check as a job of its own, on by default and switched off only
// by the explicit input, on both architectures.
func TestThePublicSafetyWorkflowChecksSignaturesByDefault(t *testing.T) {
	w := readReusable(t, "reusable-public-safety.yml")
	in, ok := w.On.WorkflowCall.Inputs["require-signed-commits"].(map[string]any)
	if !ok {
		t.Fatal("reusable-public-safety.yml has no require-signed-commits input")
	}
	if in["type"] != "boolean" || in["default"] != true {
		t.Errorf("require-signed-commits must be a boolean defaulting to true, not %v", in)
	}
	j, ok := w.Jobs["signatures"]
	if !ok {
		t.Fatal("reusable-public-safety.yml has no signatures job")
	}
	uses := false
	for _, s := range j.Steps {
		uses = uses || strings.Contains(s.Run, "unsigned-commits.sh")
	}
	if !uses {
		t.Error("the signatures job never runs scripts/unsigned-commits.sh")
	}
}
