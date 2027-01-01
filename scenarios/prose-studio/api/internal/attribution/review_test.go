package attribution

import (
	"strings"
	"testing"
)

func TestLexicalReviewFlagsOrderUnitAndDirection(t *testing.T) {
	for _, tt := range []struct {
		name, source, claim, reason string
	}{
		{
			"ordered comparison",
			"[1] Raising the threshold from 10 to 12 releases 107 tickets across the trees.",
			"Raising the threshold from 12 to 10 releases 107 tickets across the trees [1].",
			"comparison order",
		},
		{
			"unit change",
			"[1] The browser request expires after 5 minutes.",
			"The browser request expires after 5 hours [1].",
			"unit",
		},
		{
			"direction change",
			"[1] The error rate rose from 4% to 7%.",
			"The error rate fell from 4% to 7% [1].",
			"direction",
		},
		{
			"unicode percent and direction",
			"[1] The error rate rose from 4٪ to 7٪.",
			"The error rate fell from 4% to 7% [1].",
			"direction",
		},
		{
			"arrow comparison",
			"[1] The error rate rose from 4% to 7%.",
			"The error rate rose from 7% → 4% [1].",
			"comparison order",
		},
		{
			"minimal unit change",
			"[1] The timeout is 5 minutes.",
			"The timeout is 5 hours [1].",
			"unit",
		},
		{
			"unicode temperature unit",
			"[1] The sample was held at 5°C.",
			"The sample was held at 5°F [1].",
			"unit",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for name, got := range map[string]Finding{
				"current": Current(tt.claim, tt.source)[0].Finding,
				"draft":   GroundDraft(tt.claim, []string{tt.source})[0],
			} {
				if got.Supported || !strings.Contains(got.Reason, tt.reason) || !strings.Contains(got.Reason, "source [1]") {
					t.Errorf("%s: %+v", name, got)
				}
				if len(got.Citations) != 1 || got.Citations[0] != 1 {
					t.Errorf("%s citations: %+v", name, got)
				}
				if !strings.HasPrefix(got.Reason, "Check ") {
					t.Errorf("%s asserts instead of asking for review: %q", name, got.Reason)
				}
			}
		})
	}
}

func TestLexicalReviewPreservesAccurateClaims(t *testing.T) {
	for _, tt := range []struct {
		name, source, claim string
	}{
		{"copy", "[1] Raising the threshold from 10 to 12 releases 107 tickets across the trees.", "Raising the threshold from 10 to 12 releases 107 tickets across the trees [1]."},
		{"subset", "[1] Raising the threshold from 10 to 12 releases 107 tickets across the trees.", "Raising the threshold releases 107 tickets [1]."},
		{"paraphrase direction", "[1] The error rate rose from 4% to 7%.", "The error rate increased from 4% to 7% [1]."},
		{"unit alias", "[1] The browser request expires after 5 minutes.", "The browser request expires after 5 min [1]."},
		{"reordered facts", "[1] The error rate rose from 4% to 7%, and latency fell from 20 ms to 15 ms.", "Latency fell from 20 ms to 15 ms, while the error rate rose from 4% to 7% [1]."},
		{"reordered clauses", "[1] The report covered 12% of claims and 72% of billing charges.", "72% of billing charges and 12% of claims were covered in the report [1]."},
		{"unicode percent copy", "[1] The error rate rose from 4٪ to 7٪.", "The error rate rose from 4% to 7% [1]."},
		{"only cited passage", "[1] The browser request expires after 5 minutes.\n[2] The browser request expires after 5 hours.", "The browser request expires after 5 minutes [1]."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := Current(tt.claim, tt.source); len(got) != 0 {
				t.Errorf("current: %+v", got)
			}
			got := GroundDraft(tt.claim, []string{tt.source})
			if len(got) != 1 || !got[0].Supported {
				t.Errorf("draft: %+v", got)
			}
			_ = got
		})
	}
}
