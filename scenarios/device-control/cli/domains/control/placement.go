package control

import (
	"encoding/json"
	"fmt"
)

// placementPlan is the compact projection of the strategy list's placement
// verdicts. It answers "where can this run, and what is the gap?" without
// making the caller read every full declaration.
type placementPlan struct {
	Local      map[string]any   `json:"local_node,omitempty"`
	HostTools  []map[string]any `json:"host_tools,omitempty"`
	Strategies []placementRow   `json:"strategies"`
}

type placementRow struct {
	ID         string   `json:"id"`
	Status     string   `json:"status"`
	Placement  string   `json:"placement"`
	Gap        string   `json:"gap,omitempty"`
	Candidates []string `json:"candidates,omitempty"`
}

// placementPlanAt projects the /strategies response into a placement plan. An
// empty only keeps every strategy; a non-empty only must match exactly one
// strategy or the call fails rather than silently returning nothing.
func placementPlanAt(raw []byte, only string) (placementPlan, error) {
	var payload struct {
		LocalNode  map[string]any   `json:"local_node"`
		HostTools  []map[string]any `json:"host_tools"`
		Strategies []struct {
			ID        string `json:"id"`
			Status    string `json:"status"`
			Placement struct {
				Status     string `json:"status"`
				Gap        string `json:"gap"`
				Candidates []struct {
					NodeID    string `json:"node_id"`
					Substrate string `json:"substrate"`
					Transport string `json:"transport"`
					Evidence  string `json:"evidence"`
				} `json:"candidates"`
			} `json:"placement"`
		} `json:"strategies"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return placementPlan{}, err
	}
	plan := placementPlan{Local: payload.LocalNode, HostTools: payload.HostTools, Strategies: []placementRow{}}
	found := only == ""
	for _, s := range payload.Strategies {
		if only != "" && s.ID != only {
			continue
		}
		found = true
		row := placementRow{ID: s.ID, Status: s.Status, Placement: s.Placement.Status, Gap: s.Placement.Gap}
		for _, candidate := range s.Placement.Candidates {
			row.Candidates = append(row.Candidates, fmt.Sprintf("%s/%s/%s/%s", candidate.NodeID, candidate.Substrate, candidate.Transport, candidate.Evidence))
		}
		plan.Strategies = append(plan.Strategies, row)
	}
	if only != "" && !found {
		return placementPlan{}, fmt.Errorf("unknown strategy %q", only)
	}
	return plan, nil
}
