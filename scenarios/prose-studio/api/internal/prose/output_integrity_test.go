package prose

import (
	"strings"
	"testing"

	"github.com/vrooli/textmetrics"
)

func TestOutputIntegrityProblem(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		artifacts []string
		want      string
	}{
		{"clean", "The proof was formalized and machine-checked.", nil, ""},
		{"year is fine", "It was posed in 1859 and stood open.", nil, ""},
		{"stray number", "Alpoege announced a proof. 134209568. It was checked.", nil, "unsupplied_number:134209568"},
		{"supplied number", "The run took 134209568 seconds.", []string{"took 134209568 seconds"}, ""},
		{"placeholder", "Hello {{first_name}}, welcome.", nil, "placeholder:{{first_name}}"},
		{"control token", "text <|im_start|> more", nil, "placeholder:<|im_start|>"},
		{"bracketed placeholder", "no secret [redacted] will bind them.", nil, "placeholder:[redacted]"},
		{"bracketed instruction", "Sign here: [your name].", nil, "placeholder:[your name]"},
		{"citation is not a placeholder", "As shown earlier [12], the bound holds.", nil, ""},
		{"structured repetition is not flagged", "{\"a\":1}\n{\"a\":1}\n{\"a\":1}\n", nil, ""},
	}
	for _, tc := range cases {
		if got := outputIntegrityProblem(tc.text, tc.artifacts); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestDemonstrativeOpenerRate(t *testing.T) {
	low := "The proof was checked. Alpoege announced it. Researchers verified every step."
	if rate := demonstrativeOpenerRate(low); rate != 0 {
		t.Fatalf("low rate = %v, want 0", rate)
	}
	high := "This is one point. This is another point. This is a third point. This is a fourth."
	if rate := demonstrativeOpenerRate(high); rate != 1 {
		t.Fatalf("high rate = %v, want 1", rate)
	}
}

func TestGateRejectsDemonstrativeOpeners(t *testing.T) {
	text := "This is one point. This is another point. This is a third point. This is a fourth."
	measurement := textmetrics.Analyze(text, nil)
	got := gate(measurement, Constraints{MinWords: 1, MaxDemonstrativeOpenerRate: 0.3}, text, gateInputs{})
	if got.Eligible || !strings.HasPrefix(got.Reason, "demonstrative_openers:") {
		t.Fatalf("expected a demonstrative-opener rejection, got %+v", got)
	}
}

func TestArtifactCitationsGroundADocument(t *testing.T) {
	artifacts := []string{"In 2026 Levent Alpoege announced a formal proof of the Riemann hypothesis, developed with the assistance of the AI model Claude."}
	citations := artifactCitations(artifacts)
	if len(citations) != 1 || citations[0].Excerpt != artifacts[0] {
		t.Fatalf("citation mapping wrong: %#v", citations)
	}
	text := "In 2026 Levent Alpoege announced a formal proof of the Riemann hypothesis. The vendor shipped 42000 units in the spring."
	findings := GroundDraft(text, citations)
	if len(findings) != 2 {
		t.Fatalf("expected 2 concrete sentences, got %#v", findings)
	}
	if !findings[0].Supported {
		t.Fatalf("the sourced sentence should be supported: %#v", findings[0])
	}
	if findings[1].Supported {
		t.Fatalf("the unsourced sentence should be flagged: %#v", findings[1])
	}
}

func TestGateRejectsStrayNumber(t *testing.T) {
	text := "The proof settled a conjecture. 134209568. It was formalized."
	measurement := textmetrics.Analyze(text, nil)
	got := gate(measurement, Constraints{MinWords: 1}, text, gateInputs{})
	if got.Eligible || !strings.HasPrefix(got.Reason, "output_integrity:") {
		t.Fatalf("expected an output_integrity rejection, got %+v", got)
	}
}
