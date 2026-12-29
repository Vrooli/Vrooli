package teams

import (
	"context"
	"sort"

	"prompt-manager/internal/store"
)

type teamRelationships struct {
	managed, managedBy map[string][]string
}

// Use the same team snapshot for both directions and for implicit supervision.
func (h *Handlers) teamRelationships(ctx context.Context, teams []store.Team) teamRelationships {
	index := teamRelationships{managed: make(map[string][]string), managedBy: make(map[string][]string)}
	archived := make(map[string]bool, len(teams))
	var deliveryIDs []string
	for _, team := range teams {
		archived[team.ID] = team.Archived
		if !team.Archived && team.Purpose == "delivery" && len(team.EffortRefs) > 0 {
			deliveryIDs = append(deliveryIDs, team.ID)
		}
	}
	for _, team := range teams {
		if team.Archived {
			continue
		}
		for _, edge := range h.effectiveManagedTeamEdges(ctx, team, deliveryIDs) {
			if edge.Status == "archived" {
				continue
			}
			manager, managed := edge.ManagerTeamID, edge.ManagedTeamID
			if !archived[managed] {
				index.managed[manager] = append(index.managed[manager], managed)
			}
			if !archived[manager] {
				index.managedBy[managed] = append(index.managedBy[managed], manager)
			}
		}
	}
	for _, ids := range index.managed {
		sort.Strings(ids)
	}
	for _, ids := range index.managedBy {
		sort.Strings(ids)
	}
	return index
}

// effectiveManagedTeamEdges projects the standing supervisor's canonical
// effort scope into team relationships. Delivery teams own their effortRefs;
// the standing supervision team owns the policy to watch those efforts. The
// projection is read-only and therefore disappears automatically when a team
// is archived or no longer declares an effort. Explicit org edges remain
// supported for other stable team-to-team relationships.
func (h *Handlers) effectiveManagedTeamEdges(ctx context.Context, manager store.Team, deliveryIDs []string) []store.ManagedTeamEdge {
	org, _ := h.teamStore.GetOrgChart(ctx, manager.ID)
	if org == nil {
		org = &store.OrgChart{TeamID: manager.ID}
	}
	edges := append([]store.ManagedTeamEdge(nil), org.ManagedTeamEdges...)
	if manager.Purpose != "supervision" {
		return edges
	}
	known := make(map[string]bool, len(edges))
	for _, edge := range edges {
		known[edge.ManagedTeamID] = true
	}
	for _, id := range deliveryIDs {
		if known[id] {
			continue
		}
		edges = append(edges, store.ManagedTeamEdge{
			ManagerTeamID: manager.ID,
			ManagedTeamID: id,
			Relationship:  "supervises",
			AuthorityRef:  "agent-manager:effort-board",
			Status:        "active",
		})
	}
	return edges
}
