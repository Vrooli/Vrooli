package verify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// [REQ:MATH-P0-001] [REQ:MATH-P0-003]
func TestOfflineVerifier(t *testing.T) {
	resource := os.Getenv("MATH_RESEARCH_TEST_RESOURCE")
	if resource == "" {
		t.Skip("set MATH_RESEARCH_TEST_RESOURCE to the installed, ready resource-mathlib command")
	}
	if _, err := exec.LookPath(resource); err != nil {
		t.Fatal(err)
	}
	verifier := New(resource)
	t.Setenv("MATH_RESEARCH_TEST_SENTINEL", "visible only on the host")
	target := []byte(`import Mathlib.Tactic

axiom inadmissible : False

def MathResearchTarget.Goal : Prop := ∀ n : ℕ, n < n + 1
`)
	cases := []struct {
		name, proof, verdict, diagnostic string
	}{
		{"valid", "by intro n; omega", "verified", ""},
		{"unfinished", "by sorry", "rejected", "sorryAx"},
		{"wrong, weaker statement", "by exact True.intro", "rejected", "Type mismatch"},
		{"new top-level command", "by intro n; omega\n\naxiom forged : False", "rejected", "end of input"},
		{"custom axiom", "fun _ => inadmissible.elim", "rejected", "inadmissible"},
		{"host environment is cleared", `by
  run_tac
    if (← IO.getEnv "MATH_RESEARCH_TEST_SENTINEL").isSome then
      throwError "host environment was inherited"
  intro n
  omega`, "verified", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			receipt, err := verifier.Check(context.Background(), target, []byte(tc.proof))
			if err != nil {
				t.Fatal(err)
			}
			if receipt.Verdict != tc.verdict || !strings.Contains(receipt.Diagnostics, tc.diagnostic) {
				t.Fatalf("unexpected receipt: %+v", receipt)
			}
			if receipt.TargetSHA256 != digest(target) || receipt.CandidateSHA256 != digest([]byte(tc.proof)) ||
				len(receipt.CheckerSHA256) != 64 || len(receipt.MathlibCommit) != 40 || receipt.LeanToolchain == "" {
				t.Fatalf("receipt did not bind all replay inputs: %+v", receipt)
			}
		})
	}
}

// [REQ:MATH-P0-003]
func TestResearchExamples(t *testing.T) {
	resource := os.Getenv("MATH_RESEARCH_TEST_RESOURCE")
	if resource == "" {
		t.Skip("set MATH_RESEARCH_TEST_RESOURCE to the installed, ready resource-mathlib command")
	}
	for _, name := range []string{"euclid", "wowii-268"} {
		t.Run(name, func(t *testing.T) {
			example := filepath.Join("..", "..", "..", "examples", name)
			target, err := os.ReadFile(filepath.Join(example, "Target.lean"))
			if err != nil {
				t.Fatal(err)
			}
			proof, err := os.ReadFile(filepath.Join(example, "Proof.lean"))
			if err != nil {
				t.Fatal(err)
			}
			receipt, err := New(resource).Check(context.Background(), target, proof)
			if err != nil {
				t.Fatal(err)
			}
			if receipt.Verdict != "verified" {
				t.Fatalf("proof replay rejected: %+v", receipt)
			}
			t.Logf("verified %s, candidate %s, axioms %v", receipt.TargetSHA256, receipt.CandidateSHA256, receipt.Axioms)
		})
	}
}
