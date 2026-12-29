package duplexfixture

import (
	"math"
	"testing"
)

func TestConversationQualificationRequiresRouteAndCompleteTimings(t *testing.T) {
	b := ConversationBudgets()
	trace := ConversationTrace{
		RouteID: "local", ProviderID: "provider", ModelID: "model",
		Record: ConversationRecord{ResponseLatenciesMs: []float64{b.MaxResponseMs}, BargeInLatenciesMs: []float64{b.MaxBargeInMs}, Interruptions: 1},
	}
	if err := trace.Qualify("local"); err != nil {
		t.Fatal(err)
	}
	if trace.Qualify("wrong") == nil {
		t.Fatal("accepted the wrong route")
	}
	trace.Record.Interruptions++
	if trace.Qualify("local") == nil {
		t.Fatal("accepted missing interruption timing")
	}
	trace.Record.Interruptions--
	for _, invalid := range []float64{0, math.NaN(), b.MaxResponseMs + 1} {
		trace.Record.ResponseLatenciesMs[0] = invalid
		if trace.Qualify("local") == nil {
			t.Fatalf("accepted invalid response latency %v", invalid)
		}
	}
}
