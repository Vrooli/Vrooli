package control

import (
	"encoding/json"
	"sort"
)

// strategyRow is the compact view of one strategy: what it is, where it can
// run, and how it is doing — without every capability probe.
type strategyRow struct {
	ID               string   `json:"id"`
	Status           string   `json:"status"`
	Placement        string   `json:"placement,omitempty"`
	Substrates       []string `json:"substrates,omitempty"`
	Available        []string `json:"available,omitempty"`
	ExecutableSteps  int      `json:"executable_steps"`
	UnavailableSteps int      `json:"unavailable_steps"`
}

// compactStrategiesAt projects the /strategies response into one row per
// strategy. `device-control strategy list --full` keeps the complete
// declaration; the default is the compact view an operator or agent reads.
func compactStrategiesAt(raw []byte) (map[string]any, error) {
	var envelope struct {
		Strategies []struct {
			ID                   string            `json:"id"`
			Status               string            `json:"status"`
			Substrates           []string          `json:"substrates"`
			ExecutableStepKinds  []string          `json:"executable_step_kinds"`
			UnavailableStepKinds map[string]string `json:"unavailable_step_kinds"`
			Capabilities         map[string]struct {
				Status string `json:"status"`
			} `json:"capabilities"`
			Placement struct {
				Status string `json:"status"`
			} `json:"placement"`
		} `json:"strategies"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	rows := make([]strategyRow, 0, len(envelope.Strategies))
	for _, strategy := range envelope.Strategies {
		available := make([]string, 0, len(strategy.Capabilities))
		for name, capability := range strategy.Capabilities {
			if capability.Status == "available" {
				available = append(available, name)
			}
		}
		sort.Strings(available)
		rows = append(rows, strategyRow{
			ID:               strategy.ID,
			Status:           strategy.Status,
			Placement:        strategy.Placement.Status,
			Substrates:       strategy.Substrates,
			Available:        available,
			ExecutableSteps:  len(strategy.ExecutableStepKinds),
			UnavailableSteps: len(strategy.UnavailableStepKinds),
		})
	}
	return map[string]any{"strategies": rows}, nil
}
