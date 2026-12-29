package review

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestFinalizeRoundFromResultAcceptsMatchingOutcomeAndVerdict(t *testing.T) {
	tests := []struct {
		name    string
		outcome string
		verdict string
	}{
		{name: "accepted ready", outcome: "accepted", verdict: "ready"},
		{name: "accepted with notes", outcome: "accepted", verdict: "ready_with_notes"},
		{name: "changes requested", outcome: "changes-requested", verdict: "needs_work"},
		{name: "inconclusive", outcome: "inconclusive", verdict: "not_assessable"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			round := Round{Status: RoundStatusGathering}
			result := reviewResultJSON(tt.outcome, tt.verdict)
			if err := FinalizeRoundFromResult(&round, result, tt.outcome); err != nil {
				t.Fatalf("FinalizeRoundFromResult: %v", err)
			}
			if round.Status != RoundStatusComplete || round.Classification != tt.verdict {
				t.Fatalf("round = %#v, want complete classification %q", round, tt.verdict)
			}
		})
	}
}

func TestFinalizeRoundFromResultRejectsMismatchedOutcomeAndVerdict(t *testing.T) {
	verdicts := []string{"ready", "ready_with_notes", "needs_work", "not_assessable"}
	outcomes := []string{"accepted", "changes-requested", "inconclusive"}
	for _, outcome := range outcomes {
		for _, verdict := range verdicts {
			if testReviewOutcomeMatchesVerdict(outcome, verdict) {
				continue
			}
			t.Run(outcome+" with "+verdict, func(t *testing.T) {
				round := Round{Status: RoundStatusGathering, Classification: "prior"}
				before := round
				err := FinalizeRoundFromResult(&round, reviewResultJSON(outcome, verdict), outcome)
				if err == nil || !strings.Contains(err.Error(), "contradicts") {
					t.Fatalf("FinalizeRoundFromResult error = %v, want contradiction", err)
				}
				if !reflect.DeepEqual(round, before) {
					t.Fatalf("invalid result mutated round: got %#v, want %#v", round, before)
				}
			})
		}
	}
}

func TestFinalizeRoundFromResultFailsClosedOnMalformedOrMissingTerminalFields(t *testing.T) {
	tests := []struct {
		name    string
		result  json.RawMessage
		outcome string
	}{
		{name: "malformed JSON", result: json.RawMessage(`{"outcome":`), outcome: "accepted"},
		{name: "missing result", result: json.RawMessage(`{}`), outcome: "accepted"},
		{name: "missing handoff", result: json.RawMessage(`{"outcome":"accepted"}`), outcome: "accepted"},
		{name: "missing verdict", result: json.RawMessage(`{"outcome":"accepted","handoff":{}}`), outcome: "accepted"},
		{name: "result disagrees with terminal outcome", result: reviewResultJSON("changes-requested", "needs_work"), outcome: "accepted"},
		{name: "unknown terminal outcome", result: reviewResultJSON("accepted", "ready"), outcome: "surprise"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			round := Round{Status: RoundStatusGathering, Classification: "prior"}
			before := round
			if err := FinalizeRoundFromResult(&round, tt.result, tt.outcome); err == nil {
				t.Fatal("FinalizeRoundFromResult unexpectedly accepted invalid terminal result")
			}
			if !reflect.DeepEqual(round, before) {
				t.Fatalf("invalid result mutated round: got %#v, want %#v", round, before)
			}
		})
	}
}

func reviewResultJSON(outcome, verdict string) json.RawMessage {
	return json.RawMessage(`{"outcome":"` + outcome + `","handoff":{"verdict":"` + verdict + `","agent_assessment":"checked"}}`)
}

func testReviewOutcomeMatchesVerdict(outcome, verdict string) bool {
	valid := map[string]map[string]bool{
		"accepted":          {"ready": true, "ready_with_notes": true},
		"changes-requested": {"needs_work": true},
		"inconclusive":      {"not_assessable": true},
	}
	return valid[outcome][verdict]
}
