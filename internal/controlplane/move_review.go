package controlplane

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/operatorstate"
)

// Keeping returns a copy of a proposed move with selected running apps kept
// on. Applying the proposal repeats the selection against a fresh inventory.
// The saved preview is for explanations only.
func (m Move) Keeping(names string) (Move, error) {
	if names == "" {
		return m, nil
	}
	if m.MovedAt != "" || len(m.Review) == 0 || len(m.KeepOn) > 0 {
		return Move{}, errors.New("there are no open apps awaiting a restart preference")
	}
	chosen := map[string]bool{}
	if names == "all" {
		for _, app := range m.Review {
			chosen[app] = true
		}
	} else {
		for _, name := range strings.Split(names, ",") {
			name = strings.TrimSpace(name)
			if !slices.Contains(m.Review, name) {
				return Move{}, fmt.Errorf("%q is not in the list of open apps to review", name)
			}
			chosen[name] = true
		}
	}
	changes := slices.Clone(m.Changes)
	for i, c := range changes {
		if chosen[c.App] {
			changes[i].Mode = operatorstate.ModeAlwaysOn
			changes[i].Why = "you chose to keep it on"
			m.KeepOn = append(m.KeepOn, c.App)
		}
	}
	result := newMove("", changes)
	m.Changes, m.Plan = result.Changes, result.Plan
	return m, nil
}
