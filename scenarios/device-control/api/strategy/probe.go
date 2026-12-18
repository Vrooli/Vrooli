package strategy

import (
	"strings"
)

// WithSubstrates records the execution substrates that can host this adapter.
// The values are canonical placement.SubstrateKind strings; the resolver
// matches them against a fleet inventory and reports where the adapter can
// run, locally or on a trusted remote node. This is the single host-capability
// declaration; there is no separate host-operating-system list. A substrate
// whose catalogue entry does not name the current host simply yields no local
// candidate rather than a terminal verdict, which is what lets a Linux or
// Windows control plane reach a macOS-hosted adapter through the fleet.
func WithSubstrates(d Declaration, kinds ...string) Declaration {
	d.Substrates = append([]string{}, kinds...)
	return d
}

// ProbeCapability converts a declared capability into a truthful disposition.
// Adapters call it after probing their transport; callers must never infer an
// available capability from a static manifest alone.
func ProbeCapability(name string, ok bool, prerequisite, nextAction, evidence string) Capability {
	c := Capability{Name: name, Prerequisite: strings.TrimSpace(prerequisite), NextAction: strings.TrimSpace(nextAction), ProbeEvidence: strings.TrimSpace(evidence)}
	if ok {
		c.Status = StatusAvailable
		c.Prerequisite = ""
		c.NextAction = ""
	} else {
		c.Status = StatusUnavailable
	}
	return c
}

func UnavailableDeclaration(id, description string, caps []Capability, next ...string) Declaration {
	m := make(map[string]Capability, len(caps))
	for _, c := range caps {
		if c.Status == "" {
			c.Status = StatusUnavailable
		}
		m[c.Name] = c
	}
	return Declaration{StrategyID: id, Description: description, Status: StatusUnavailable, Capabilities: m, NextActions: next, Promotable: true, EvidenceClass: "release-grade", MinimumUsefulFPS: 5, Tiers: []string{}}
}
