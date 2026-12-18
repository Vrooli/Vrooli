package control

import (
	"encoding/json"
	"sort"
)

// capabilityMatrix answers "which transport can do X?" from the live strategy
// list: for each capability, the strategies that currently declare it
// available, and for each step kind, the strategies that can execute it. It is
// the machine twin of the reference's expected-strategy matrix, but it is the
// probe's answer rather than a hand-maintained expectation.
type capabilityMatrix struct {
	Strategies   []string            `json:"strategies"`
	Capabilities []string            `json:"available_capabilities"`
	Available    map[string][]string `json:"capability_to_strategies"`
	StepKinds    map[string][]string `json:"step_kind_to_strategies"`
}

func capabilityMatrixAt(raw []byte) (capabilityMatrix, error) {
	var envelope struct {
		Strategies []struct {
			ID                  string   `json:"id"`
			ExecutableStepKinds []string `json:"executable_step_kinds"`
			Capabilities        map[string]struct {
				Status string `json:"status"`
			} `json:"capabilities"`
		} `json:"strategies"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return capabilityMatrix{}, err
	}
	matrix := capabilityMatrix{
		Available: map[string][]string{},
		StepKinds: map[string][]string{},
	}
	strategies := make([]string, 0, len(envelope.Strategies))
	availableCapabilities := map[string]bool{}
	executableKinds := map[string]bool{}
	for _, strategy := range envelope.Strategies {
		strategies = append(strategies, strategy.ID)
		for name, capability := range strategy.Capabilities {
			if capability.Status == "available" {
				availableCapabilities[name] = true
				matrix.Available[name] = append(matrix.Available[name], strategy.ID)
			}
		}
		for _, kind := range strategy.ExecutableStepKinds {
			executableKinds[kind] = true
			matrix.StepKinds[kind] = append(matrix.StepKinds[kind], strategy.ID)
		}
	}
	sort.Strings(strategies)
	matrix.Strategies = strategies
	for name := range availableCapabilities {
		matrix.Capabilities = append(matrix.Capabilities, name)
	}
	sort.Strings(matrix.Capabilities)
	for _, list := range matrix.Available {
		sort.Strings(list)
	}
	for _, list := range matrix.StepKinds {
		sort.Strings(list)
	}
	return matrix, nil
}
