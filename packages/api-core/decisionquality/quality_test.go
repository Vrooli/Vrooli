package decisionquality

import (
	"strings"
	"testing"
)

func readyInput() Input {
	return Input{
		Question:             "Restructure both deletion floors?",
		Options:              []Option{{Key: "yes", Label: "Yes, restructure both"}, {Key: "no", Label: "No, keep them"}},
		Recommended:          "yes",
		RecommendationReason: "The floors block the same run twice and never show the safe route.",
		BigPicture:           "Five runs a day stop to confirm the same deletion.",
		Packet:               "/work/guard/restructure/BRIEF.md",
		Refusable:            true,
	}
}

func codes(report Report) []string {
	out := make([]string, 0, len(report.Findings))
	for _, finding := range report.Findings {
		out = append(out, finding.Code)
	}
	return out
}

func has(report Report, code string) bool {
	for _, finding := range report.Findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestReadyDecisionHasNoFindingsAndAScoreOfOneHundred(t *testing.T) {
	report := Assess(readyInput())
	if report.Grade != Ready {
		t.Fatalf("grade = %q, want ready (%v)", report.Grade, codes(report))
	}
	if report.Score != 100 || len(report.Findings) != 0 {
		t.Fatalf("score = %d, findings = %v", report.Score, codes(report))
	}
	if len(report.Basis) == 0 {
		t.Fatal("a report must name the checks that ran")
	}
}

func TestEachCoverSmellIsFound(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Input)
		code   string
		grade  Grade
	}{
		{"no question", func(in *Input) { in.Question = " " }, "no_question", Refused},
		{"long question", func(in *Input) { in.Question = strings.Repeat("word ", 60) }, "question_too_long", NeedsWork},
		{"local path", func(in *Input) { in.Question = "Approve the file in /home/me/plan.md?" }, "path_in_question", NeedsWork},
		{"no options", func(in *Input) { in.Options = nil }, "no_options", NeedsWork},
		{"empty option label", func(in *Input) { in.Options[0].Label = "" }, "option_without_effect", NeedsWork},
		{"duplicate options", func(in *Input) { in.Options[1].Label = in.Options[0].Label }, "duplicate_options", NeedsWork},
		{"no recommendation", func(in *Input) { in.Recommended = "" }, "no_recommendation", NeedsWork},
		{"recommendation not offered", func(in *Input) { in.Recommended = "maybe" }, "recommendation_not_an_option", Refused},
		{"jargon", func(in *Input) { in.BigPicture = "Run the sandbox fixture before the smoke test." }, "jargon", NeedsWork},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := readyInput()
			tt.mutate(&in)
			report := Assess(in)
			if !has(report, tt.code) {
				t.Fatalf("missing %q in %v", tt.code, codes(report))
			}
			if report.Grade != tt.grade {
				t.Fatalf("grade = %q, want %q (%v)", report.Grade, tt.grade, codes(report))
			}
		})
	}
}

func TestIndependentJudgmentCanLeaveOptionsUnranked(t *testing.T) {
	in := readyInput()
	in.IndependentJudgment = true
	in.Recommended = ""
	if report := Assess(in); report.Grade != Ready {
		t.Fatalf("grade = %q, want %q (%v)", report.Grade, Ready, codes(report))
	}
	in.Recommended = "invalid"
	if report := Assess(in); !has(report, "recommendation_not_an_option") {
		t.Fatalf("invalid recommendation was accepted: %v", codes(report))
	}
}

func TestPlainProductNamesAreNotInternalIdsOrJargon(t *testing.T) {
	in := readyInput()
	in.Question = "Should we ship the F150 update and the S-400 rack?"
	in.BigPicture = "A mockup of the new page is ready; the stubborn cache is warm."
	report := Assess(in)
	for _, code := range []string{"internal_id_in_question", "jargon"} {
		if has(report, code) {
			t.Fatalf("%q fired on ordinary words: %v", code, codes(report))
		}
	}
}

func TestOrdinaryWordsDoNotLookLikeBuildVocabularyOrIds(t *testing.T) {
	in := readyInput()
	in.Question = "Approve the F150 and S-400 purchases?"
	in.BigPicture = "The mockup is ready; the stubborn cache was cleared."
	report := Assess(in)
	if has(report, "jargon") || has(report, "internal_id_in_question") {
		t.Fatalf("ordinary words or model numbers were flagged: %v", codes(report))
	}
}

func TestCallerFindingsAreKeptDedupedAndOrderedFirst(t *testing.T) {
	in := readyInput()
	in.Findings = []Finding{
		{Code: "explainer_restates", Severity: Blocking, Field: "attachments[0]", Owner: Page, Message: "page restates the cover"},
		{Code: "page_no_picture", Severity: Advice, Field: "attachments[0]", Owner: Page, Message: "no picture"},
		{Code: "explainer_restates", Severity: Blocking, Field: "attachments[0]", Owner: Page, Message: "duplicate"},
	}
	report := Assess(in)
	if report.Grade != Refused {
		t.Fatalf("grade = %q, want refused", report.Grade)
	}
	if got := codes(report); got[0] != "explainer_restates" {
		t.Fatalf("blocking finding should sort first: %v", got)
	}
	count := 0
	for _, finding := range report.Findings {
		if finding.Code == "explainer_restates" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("duplicate finding kept %d times", count)
	}
	// Caller findings are not re-derived: the model adds only cover smells.
	if has(report, "no_question") || has(report, "packet_missing") {
		t.Fatalf("a complete cover grew findings: %v", codes(report))
	}
}

func TestANonRefusableAskIsNeverGradedRefused(t *testing.T) {
	in := readyInput()
	in.Refusable = false
	in.Question = ""
	report := Assess(in)
	if report.Grade != NeedsWork {
		t.Fatalf("grade = %q, want needs_work", report.Grade)
	}
	for _, finding := range report.Findings {
		if finding.Severity == Blocking {
			t.Fatalf("non-refusable ask kept a blocking finding: %v", report.Findings)
		}
	}
}

func TestScoreNeverGoesNegative(t *testing.T) {
	in := Input{Refusable: true}
	report := Assess(in)
	if report.Score < 0 {
		t.Fatalf("score = %d", report.Score)
	}
	if report.Grade != Refused {
		t.Fatalf("grade = %q, want refused", report.Grade)
	}
}

func TestSummaryIsPlainLanguage(t *testing.T) {
	if got := Assess(readyInput()).Summary(); got != "Ready to answer" {
		t.Fatalf("ready summary = %q", got)
	}
	in := readyInput()
	in.Options = nil
	if got := Assess(in).Summary(); !strings.Contains(got, "improve") {
		t.Fatalf("needs-work summary = %q", got)
	}
	in = readyInput()
	in.Question = ""
	if got := Assess(in).Summary(); !strings.HasPrefix(got, "Returned:") {
		t.Fatalf("refused summary = %q", got)
	}
}
