package commands

import (
	"testing"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

func TestProbeAnswerReadsTheVerdictAsYesOrNoWithItsReason(t *testing.T) {
	for _, tc := range []struct {
		name    string
		verdict sharedcapacity.Verdict
		admit   bool
		reason  string
	}{
		{"grant", sharedcapacity.Verdict{Kind: "grant"}, true, "grant"},
		{"denial gives its reason", sharedcapacity.Verdict{Kind: "deny", Reason: "insufficient vram: needs 8 GiB"}, false, "insufficient vram: needs 8 GiB"},
		{"queue is a no", sharedcapacity.Verdict{Kind: "queue", Reason: "waiting for idle claims"}, false, "waiting for idle claims"},
		{"reasonless refusal names its kind", sharedcapacity.Verdict{Kind: "deny"}, false, "deny"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			admit, reason, err := probeAnswer(tc.verdict)
			if err != nil || admit != tc.admit || reason != tc.reason {
				t.Fatalf("probeAnswer = %v, %q, %v; want %v, %q", admit, reason, err, tc.admit, tc.reason)
			}
		})
	}
}
