package telemetry

import (
	"strings"

	"github.com/vrooli/cli-core/harnesscontract"
)

// Filter controls which observed records enter a measurement. Synthetic
// providers and models come from local debug fixtures; including them by
// default would let a one-turn fixture distort a real calibration.
type Filter struct {
	IncludeSynthetic bool
	ExcludeProviders []string
	ExcludeModels    []string
}

// Apply returns the retained telemetry and the number of records removed.
// A record is synthetic when its provider or model is a known debug identity,
// or when it belongs to a session with one. Explicit excludes are prefixes.
func (f Filter) Apply(telemetry harnesscontract.Telemetry) (harnesscontract.Telemetry, int) {
	syntheticSessions := map[string]bool{}
	for _, session := range telemetry.Sessions {
		if f.synthetic(session.Provider, session.Model) {
			syntheticSessions[session.ID] = true
		}
	}
	excluded := 0
	retained := harnesscontract.Telemetry{
		Sessions:    make([]harnesscontract.SessionRecord, 0, len(telemetry.Sessions)),
		Turns:       make([]harnesscontract.TurnRecord, 0, len(telemetry.Turns)),
		Compactions: make([]harnesscontract.CompactionRecord, 0, len(telemetry.Compactions)),
	}
	for _, session := range telemetry.Sessions {
		if f.synthetic(session.Provider, session.Model) {
			excluded++
			continue
		}
		retained.Sessions = append(retained.Sessions, session)
	}
	for _, turn := range telemetry.Turns {
		if syntheticSessions[turn.SessionID] || f.synthetic(turn.Provider, turn.Model) {
			excluded++
			continue
		}
		retained.Turns = append(retained.Turns, turn)
	}
	for _, compaction := range telemetry.Compactions {
		if syntheticSessions[compaction.SessionID] || f.synthetic(compaction.Provider, compaction.Model) {
			excluded++
			continue
		}
		retained.Compactions = append(retained.Compactions, compaction)
	}
	return retained, excluded
}

func (f Filter) synthetic(provider, model string) bool {
	if f.IncludeSynthetic {
		return false
	}
	provider = strings.ToLower(strings.TrimSpace(provider))
	model = strings.ToLower(strings.TrimSpace(model))
	bare := model
	if provider != "" {
		bare = strings.TrimPrefix(bare, provider+"/")
	}
	for _, excluded := range f.ExcludeProviders {
		if prefix := strings.ToLower(strings.TrimSpace(excluded)); prefix != "" && strings.HasPrefix(provider, prefix) {
			return true
		}
	}
	for _, excluded := range f.ExcludeModels {
		if prefix := strings.ToLower(strings.TrimSpace(excluded)); prefix != "" && (strings.HasPrefix(model, prefix) || strings.HasPrefix(bare, prefix)) {
			return true
		}
	}
	return syntheticProvider(provider) || syntheticModel(bare)
}

func syntheticProvider(provider string) bool {
	switch provider {
	case "localdebug", "ollamadebug", "test", "mock", "fixture", "debug", "synthetic":
		return true
	default:
		return false
	}
}

func syntheticModel(model string) bool {
	return strings.HasPrefix(model, "zzz-") || strings.HasPrefix(model, "synthetic-")
}
