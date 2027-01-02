package scopecatalog

import "testing"

// The catalog is the data-driven source of truth for whether a verified local
// agent may hold and execute a capability. The operator's default is trust-first:
// an undeclared capability is agent-eligible, and a scenario withholds one only
// by declaring agent_eligible:false.
func TestAgentEligibleDefaultsToTrustFirst(t *testing.T) {
	catalog := Catalog{AuthenticationProfiles: []AuthenticationProfile{
		{
			Scenario: "demo",
			Capabilities: []Capability{
				{ID: "demo:read", Effect: EffectRead, AgentEligible: true},
				{ID: "demo:secrets", Effect: EffectRead, AgentEligible: false},
			},
		},
	}}

	if eligible, declared := catalog.AgentEligible("demo:read"); !eligible || !declared {
		t.Fatalf("declared agent-eligible capability = (%v,%v), want (true,true)", eligible, declared)
	}
	if eligible, declared := catalog.AgentEligible("demo:secrets"); eligible || !declared {
		t.Fatalf("declared agent-ineligible capability = (%v,%v), want (false,true)", eligible, declared)
	}
	// Undeclared capabilities are agent-eligible by default; protection is opt-in.
	if eligible, declared := catalog.AgentEligible("demo:undeclared"); !eligible || declared {
		t.Fatalf("undeclared capability = (%v,%v), want (true,false)", eligible, declared)
	}
	if eligible, declared := catalog.AgentEligible(""); eligible || declared {
		t.Fatalf("empty capability = (%v,%v), want (false,false)", eligible, declared)
	}
}
