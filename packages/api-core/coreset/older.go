package coreset

import (
	"encoding/json"
	"fmt"
	"slices"
)

// OlderSettings is what settings from before modes say about running apps.
// Programs from that time stay around, on this computer and on others, so
// their way of saying it is read here and nowhere else.
type OlderSettings struct {
	// KeptUp are the apps that were named to be kept running.
	KeptUp []string
	// Off were turned off by a person. Restarted were brought back when they
	// stopped.
	Off, Restarted map[string]bool
}

// ReadOlderSettings reads an operator state that has not been moved to modes.
// It reports false for one that has: there `apps` is the only owner, and what
// an older program still writes in the older way does not count.
func ReadOlderSettings(raw []byte) (OlderSettings, bool, error) {
	older := OlderSettings{Off: map[string]bool{}, Restarted: map[string]bool{}}
	var state struct {
		Apps json.RawMessage `json:"apps"`
		Core *struct {
			Seed    []string      `json:"seed"`
			Members []ComponentID `json:"members"`
		} `json:"core"`
		Scenarios map[string]struct {
			Enabled     *bool `json:"enabled"`
			AutoRestart *bool `json:"auto_restart"`
		} `json:"scenarios"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return older, false, fmt.Errorf("read the settings from before modes: %w", err)
	}
	if state.Apps != nil {
		return older, false, nil
	}
	found := state.Core != nil
	if state.Core != nil {
		kept := slices.Clone(state.Core.Seed)
		for _, member := range state.Core.Members {
			if member.Kind == MemberKindScenario {
				kept = append(kept, member.Name)
			}
		}
		older.KeptUp = normalizeSorted(kept)
	}
	for name, choice := range state.Scenarios {
		found = found || choice.Enabled != nil || choice.AutoRestart != nil
		if choice.Enabled != nil && !*choice.Enabled {
			older.Off[normalizeName(name)] = true
		}
		if choice.AutoRestart != nil && *choice.AutoRestart {
			older.Restarted[normalizeName(name)] = true
		}
	}
	return older, found, nil
}

// Modes says the same as modes, so that until the move an app that was turned
// off stays off, and one that was kept up stays up.
func (o OlderSettings) Modes() map[string]string {
	modes := map[string]string{}
	for name := range o.Off {
		modes[name] = modePutAway
	}
	for name := range o.Restarted {
		modes[name] = modeAlwaysOn
	}
	for _, name := range o.KeptUp {
		modes[name] = modeAlwaysOn
	}
	return modes
}
