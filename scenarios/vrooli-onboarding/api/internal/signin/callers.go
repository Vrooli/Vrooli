// Package signin finds out who is calling.
package signin

import (
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/nodecaller"
	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// callers knows a person who asks from the first computer, the one that
// this one joined. They have full control here, as a person at this computer has,
// unless somebody set a limit on purpose: then they may look.
func callers() authn.Provider {
	return &nodecaller.Provider{Scenario: installation.ScenarioName, StateDir: installation.AgentStateDir(), Scopes: func(level string) []string {
		scopes := []string{installation.ScenarioName + ":read"}
		if level == nodestate.LevelFull {
			scopes = append(scopes, installation.ScenarioName+":write", installation.ScenarioName+":destructive")
		}
		return scopes
	}}
}
