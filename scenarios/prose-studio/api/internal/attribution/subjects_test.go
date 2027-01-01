package attribution

import (
	"strings"
	"testing"
)

func TestReviewSubjectsSwappedRanges(t *testing.T) {
	claim := "Tide Charts goes from 13.10% to 8.56%, while City Books goes from 12.62% to 9.39%"
	source := "Tide Charts goes from 12.62% to 9.39%, while City Books goes from 13.10% to 8.56%"
	reason := reviewSubjects(claim, source)
	if reason == "" {
		t.Fatal("expected manual review reason for swapped subject ranges")
	}
	if strings.Contains(reason, "Tide") || strings.Contains(reason, "13.10") {
		t.Fatalf("reason should not echo untrusted text: %q", reason)
	}
	if reason != subjectSwapReason {
		t.Fatalf("unexpected reason: %q", reason)
	}
}

func TestReviewSubjectsNoFlag(t *testing.T) {
	cases := []struct {
		name  string
		claim string
		src   string
	}{
		{
			name:  "identical",
			claim: "Tide Charts goes from 13.10% to 8.56%, while City Books goes from 12.62% to 9.39%",
			src:   "Tide Charts goes from 13.10% to 8.56%, while City Books goes from 12.62% to 9.39%",
		},
		{
			name:  "reordered clauses",
			claim: "Tide Charts goes from 13.10% to 8.56%, while City Books goes from 12.62% to 9.39%",
			src:   "City Books goes from 12.62% to 9.39%, while Tide Charts goes from 13.10% to 8.56%",
		},
		{
			name:  "correct single subset",
			claim: "Tide Charts goes from 13.10% to 8.56%",
			src:   "Tide Charts goes from 13.10% to 8.56%, while City Books goes from 12.62% to 9.39%",
		},
		{
			name:  "correct single subset with conjunction",
			claim: "City Books goes from 12.62% to 9.39%",
			src:   "Tide Charts goes from 13.10% to 8.56%, while City Books goes from 12.62% to 9.39%",
		},
		{
			name:  "different ranges not a swap",
			claim: "Tide Charts goes from 13.10% to 8.56%, while City Books goes from 12.62% to 9.39%",
			src:   "Tide Charts goes from 15.00% to 9.00%, while City Books goes from 14.00% to 10.00%",
		},
		{
			name:  "direction order only",
			claim: "Tide Charts fell from 13.10% to 8.56%, while City Books fell from 12.62% to 9.39%",
			src:   "Tide Charts went from 8.56% to 13.10%, while City Books went from 9.39% to 12.62%",
		},
		{
			name:  "percent formatting",
			claim: "Tide Charts goes from 13.10% to 8.56%, while City Books goes from 12.62% to 9.39%",
			src:   "Tide Charts goes from 13.1 percent to 8.56 percent, while City Books goes from 12.62 percent to 9.39 percent",
		},
		{
			name:  "lowercase clauses reordered",
			claim: "The error rate rose from 4% to 7%, while latency fell from 20 ms to 15 ms.",
			src:   "Latency fell from 20 ms to 15 ms, while the error rate rose from 4% to 7%.",
		},
		{
			name:  "unrelated sentences",
			claim: "Tide Charts goes from 13.10% to 8.56%, while City Books goes from 12.62% to 9.39%",
			src:   "Revenue rose last quarter.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if reason := reviewSubjects(tc.claim, tc.src); reason != "" {
				t.Fatalf("expected no review reason, got %q", reason)
			}
		})
	}
}

func TestReviewSubjectsSwappedVariants(t *testing.T) {
	cases := []struct {
		name  string
		claim string
		src   string
	}{
		{
			name:  "single word names semicolon",
			claim: "Acme goes from 1% to 2%; Beta goes from 3% to 4%",
			src:   "Acme goes from 3% to 4%; Beta goes from 1% to 2%",
		},
		{
			name:  "multi word names conjunction variants",
			claim: "North Wind Bank rose from 4.2% to 6.1%, whereas South City Press dropped from 8.0% to 5.5%",
			src:   "North Wind Bank dropped from 8.0% to 5.5%, but South City Press rose from 4.2% to 6.1%",
		},
		{
			name:  "comma clauses no conjunction",
			claim: "Tide Charts goes from 13.10% to 8.56%, City Books goes from 12.62% to 9.39%",
			src:   "Tide Charts goes from 12.62% to 9.39%, City Books goes from 13.10% to 8.56%",
		},
		{
			name:  "explicit from to with shared verb variants",
			claim: "Harbor Lights increased from 10 to 12, while River Cafe declined from 15 to 11",
			src:   "Harbor Lights declined from 15 to 11, while River Cafe increased from 10 to 12",
		},
		{
			name:  "between pair",
			claim: "Harbor Lights ranged between 10 and 12, while River Cafe ranged between 15 and 11",
			src:   "Harbor Lights ranged between 15 and 11, while River Cafe ranged between 10 and 12",
		},
		{
			name:  "lowercase swapped",
			claim: "The error rate rose from 4% to 7%, while latency fell from 20 ms to 15 ms.",
			src:   "The error rate fell from 20 ms to 15 ms, while latency rose from 4% to 7%.",
		},
		{
			name:  "three subjects pair swap",
			claim: "Acme goes from 1% to 2%, Beta goes from 3% to 4%, Gamma goes from 5% to 6%",
			src:   "Acme goes from 3% to 4%, Beta goes from 1% to 2%, Gamma goes from 5% to 6%",
		},
		{
			name:  "single values swapped",
			claim: "Acme stands at 13%, while Beta stands at 12%",
			src:   "Acme stands at 12%, while Beta stands at 13%",
		},
		{
			name:  "post range subject",
			claim: "From 13% to 8% for Tide Charts, from 12% to 9% for City Books",
			src:   "From 12% to 9% for Tide Charts, from 13% to 8% for City Books",
		},
		{
			name:  "name with connector word",
			claim: "Bank of America goes from 2% to 4%, while City Books goes from 6% to 8%",
			src:   "Bank of America goes from 6% to 8%, while City Books goes from 2% to 4%",
		},
		{
			name:  "colon style",
			claim: "Tide Charts: from 13% to 8%, City Books: from 12% to 9%",
			src:   "Tide Charts: from 12% to 9%, City Books: from 13% to 8%",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if reason := reviewSubjects(tc.claim, tc.src); reason == "" {
				t.Fatalf("expected review reason for claim %q vs source %q", tc.claim, tc.src)
			}
		})
	}
}

func TestReviewSubjectsMalformedAndEmpty(t *testing.T) {
	if reason := reviewSubjects("", ""); reason != "" {
		t.Fatalf("expected empty result, got %q", reason)
	}
	if reason := reviewSubjects("Acme only 42%", "Beta only 42%"); reason != "" {
		t.Fatalf("expected no result for incomparable text, got %q", reason)
	}
	if reason := reviewSubjects("Acme from 1 to 2", "City Books from 2 to 1"); reason != "" {
		t.Fatalf("expected no result when only one common subject, got %q", reason)
	}
}
