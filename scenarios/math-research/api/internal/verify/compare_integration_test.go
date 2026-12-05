package verify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineComparator(t *testing.T) {
	resource := os.Getenv("MATH_RESEARCH_TEST_COMPARATOR")
	if resource == "" {
		t.Skip("set MATH_RESEARCH_TEST_COMPARATOR to the resource-mathlib command with the v4.36.0 profile installed")
	}
	t.Setenv("MATH_RESEARCH_TEST_SENTINEL", "visible only on the host")
	target := []byte(`import Lean

axiom unreachable : False

def MathResearchTarget.Goal : Prop := ∀ n : Nat, n = n
`)
	cases := []struct {
		name, proof, verdict, diagnostic string
	}{
		{"valid in the isolated worker", `by
  run_tac
    if (← IO.getEnv "MATH_RESEARCH_TEST_SENTINEL").isSome then
      throwError "host environment was inherited"
  intro n
  rfl`, "verified", "Your solution is okay!"},
		{"unfinished", "by sorry", "rejected", "sorryAx"},
		{"wrong statement", "by exact True.intro", "rejected", "Type mismatch"},
		{"extra top-level command", "fun _ => rfl\n\n#check Nat", "rejected", "end of input"},
		{"custom axiom", "fun _ => unreachable.elim", "rejected", "unreachable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := New(resource).Compare(context.Background(), target, []byte(tc.proof))
			if err != nil {
				t.Fatal(err)
			}
			if result.Verdict != tc.verdict || !strings.Contains(result.Diagnostics, tc.diagnostic) {
				t.Fatalf("unexpected comparison: %+v", result)
			}
			if result.TargetSHA256 != digest(target) || result.CandidateSHA256 != digest([]byte(tc.proof)) ||
				result.LeanToolchain != "leanprover/lean4:v4.36.0" || result.Mode != "lake-comparator-paranoid" ||
				len(result.CheckerSHA256) != 64 || len(result.MathlibCommit) != 40 {
				t.Fatalf("comparison did not bind all replay inputs: %+v", result)
			}
			if tc.verdict == "verified" {
				for _, kernel := range []string{"Lean paranoid", "lean4lean", "nanoda", "con-leche", "con-ron", "Lean default"} {
					if !strings.Contains(result.Diagnostics, kernel+" kernel accepts the solution") {
						t.Errorf("no acceptance from %s in %s", kernel, result.Diagnostics)
					}
				}
			}
		})
	}
	t.Run("invalid reviewed target", func(t *testing.T) {
		result, err := New(resource).Compare(t.Context(), []byte("def Unrelated : Prop := True\n"), []byte("True.intro"))
		if err == nil || !strings.Contains(err.Error(), "compile reviewed challenge") || result.Verdict != "" {
			t.Fatalf("invalid target produced a candidate judgment: %+v, %v", result, err)
		}
	})
}

func TestOfflineComparatorWorker(t *testing.T) {
	if os.Getenv("MATH_RESEARCH_TEST_COMPARATOR") == "" {
		t.Skip("set MATH_RESEARCH_TEST_COMPARATOR to run the live comparator worker tests")
	}
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		t.Fatal(err)
	}
	w := worker{root: t.TempDir(), toolchain: t.TempDir(), bwrap: bwrap}
	fixture := []struct {
		name, text string
	}{
		{"comparison/comparator.json", "{}"},
		{"challenge-export/proof.ndjson", "challenge"},
		{"candidate-export/proof.ndjson", "candidate"},
		{"candidate-input/Proof.lean", "source data"},
	}
	for _, file := range fixture {
		name := filepath.Join(w.root, file.name)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(file.text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(w.toolchain, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MATH_RESEARCH_TEST_SENTINEL", "visible only on the host")
	lake := `#!/bin/sh
set -eu
test -z "${MATH_RESEARCH_TEST_SENTINEL:-}"
test ! -e /candidate-input/Proof.lean
test ! -e /mathlib
test "$PWD" = /comparison
test -r comparator.json
test -r "$4"
test -r "$6"
printf 'compared both exports\n'
`
	if err := os.WriteFile(filepath.Join(w.toolchain, "bin", "lake"), []byte(lake), 0700); err != nil {
		t.Fatal(err)
	}
	if output, err := w.runComparator(t.Context()); err != nil || output != "compared both exports\n" {
		t.Fatalf("comparator worker output = %q, error = %v", output, err)
	}
}
