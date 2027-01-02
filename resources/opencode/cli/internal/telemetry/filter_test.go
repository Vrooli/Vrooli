package telemetry

import (
	"testing"

	"github.com/vrooli/cli-core/harnesscontract"
)

func TestFilterExcludesSyntheticSessionsAndTheirChildren(t *testing.T) {
	telemetry := harnesscontract.Telemetry{
		Sessions: []harnesscontract.SessionRecord{
			{ID: "real", Provider: "opencode-go", Model: "deepseek"},
			{ID: "debug", Provider: "localdebug", Model: "aaa-nested"},
			{ID: "marker", Provider: "ollama", Model: "ZZZ-marker-model"},
		},
		Turns: []harnesscontract.TurnRecord{
			{SessionID: "real", Provider: "opencode-go", Model: "deepseek"},
			{SessionID: "debug"},
			{SessionID: "marker", Provider: "ollama", Model: "ZZZ-marker-model"},
			{SessionID: "external", Provider: "mock", Model: "anything"},
		},
		Compactions: []harnesscontract.CompactionRecord{
			{SessionID: "real", Provider: "opencode-go", Model: "deepseek"},
			{SessionID: "debug"},
		},
	}
	filtered, excluded := Filter{}.Apply(telemetry)
	if excluded != 6 {
		t.Fatalf("excluded = %d, want 6", excluded)
	}
	if len(filtered.Sessions) != 1 || filtered.Sessions[0].ID != "real" {
		t.Fatalf("sessions = %+v", filtered.Sessions)
	}
	if len(filtered.Turns) != 1 || filtered.Turns[0].SessionID != "real" {
		t.Fatalf("turns = %+v", filtered.Turns)
	}
	if len(filtered.Compactions) != 1 || filtered.Compactions[0].SessionID != "real" {
		t.Fatalf("compactions = %+v", filtered.Compactions)
	}
}

func TestFilterHonorsExplicitPrefixesAndIncludeSynthetic(t *testing.T) {
	telemetry := harnesscontract.Telemetry{
		Turns: []harnesscontract.TurnRecord{
			{Provider: "hosted-a", Model: "alpha"},
			{Provider: "hosted-b", Model: "beta"},
			{Provider: "localdebug", Model: "fixture"},
		},
	}
	filtered, excluded := Filter{ExcludeModels: []string{"alph"}}.Apply(telemetry)
	if excluded != 2 || len(filtered.Turns) != 1 || filtered.Turns[0].Model != "beta" {
		t.Fatalf("explicit exclude = %+v excluded=%d", filtered.Turns, excluded)
	}
	filtered, excluded = Filter{IncludeSynthetic: true}.Apply(telemetry)
	if excluded != 0 || len(filtered.Turns) != 3 {
		t.Fatalf("include synthetic = %+v excluded=%d", filtered.Turns, excluded)
	}
}
