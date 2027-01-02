package teams

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"prompt-manager/internal/store"
)

type validationError struct{ err error }

func (e *validationError) Error() string { return e.err.Error() }
func (e *validationError) Unwrap() error { return e.err }

func invalidOrgChart(format string, args ...any) error {
	return &validationError{err: fmt.Errorf(format, args...)}
}

// GetTeamOrgChart returns a team's explicit org chart. Teams created before
// org charts were stored resolve to an empty chart instead of a read error.
func (h *Handlers) GetTeamOrgChart(ctx context.Context, teamID string) (*store.OrgChart, error) {
	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		return nil, fmt.Errorf("team not found")
	}
	org, err := h.teamStore.GetOrgChart(ctx, teamID)
	if err != nil || org == nil {
		return &store.OrgChart{TeamID: teamID, Edges: []store.OrgEdge{}}, nil
	}
	org.TeamID = teamID
	if org.Edges == nil {
		org.Edges = []store.OrgEdge{}
	}
	return org, nil
}

// SetTeamOrgChart validates and replaces the team's reporting lines and
// explicit managed-team relationships. Only the manager endpoint's own chart
// can be written; cycles are rejected across the whole team hierarchy.
func (h *Handlers) SetTeamOrgChart(
	ctx context.Context,
	teamID string,
	edges []store.OrgEdge,
	managed []store.ManagedTeamEdge,
) (*store.OrgChart, error) {
	if err := h.requireTeamManagement(ctx, teamID); err != nil {
		return nil, err
	}
	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		return nil, fmt.Errorf("team not found")
	}
	normalizedEdges, err := normalizeAgentOrgEdges(edges)
	if err != nil {
		return nil, err
	}
	normalizedManaged, err := h.normalizeManagedTeamEdges(ctx, teamID, managed)
	if err != nil {
		return nil, err
	}
	if err := h.validateManagedTeamCycles(ctx, teamID, normalizedManaged); err != nil {
		return nil, err
	}
	org := &store.OrgChart{
		TeamID:           teamID,
		Edges:            normalizedEdges,
		ManagedTeamEdges: normalizedManaged,
	}
	if err := h.teamStore.SetOrgChart(ctx, teamID, org); err != nil {
		return nil, err
	}
	return org, nil
}

// UpdateTeamOrgChartEdge sets the manager for one report inside a team.
func (h *Handlers) UpdateTeamOrgChartEdge(ctx context.Context, teamID, reportAgentID, managerAgentID string) (*store.OrgChart, error) {
	report := strings.TrimSpace(reportAgentID)
	manager := strings.TrimSpace(managerAgentID)
	if report == "" || manager == "" {
		return nil, invalidOrgChart("reporting lines need both a manager and a report")
	}
	if err := h.requireTeamManagement(ctx, teamID); err != nil {
		return nil, err
	}
	org, err := h.GetTeamOrgChart(ctx, teamID)
	if err != nil {
		return nil, err
	}
	edges := make([]store.OrgEdge, 0, len(org.Edges)+1)
	replaced := false
	for _, edge := range org.Edges {
		if edge.ReportAgentID == report {
			edges = append(edges, store.OrgEdge{ManagerAgentID: manager, ReportAgentID: report})
			replaced = true
			continue
		}
		edges = append(edges, edge)
	}
	if !replaced {
		edges = append(edges, store.OrgEdge{ManagerAgentID: manager, ReportAgentID: report})
	}
	return h.SetTeamOrgChart(ctx, teamID, edges, org.ManagedTeamEdges)
}

// DeleteTeamOrgChartEdge removes the reporting line for one report.
func (h *Handlers) DeleteTeamOrgChartEdge(ctx context.Context, teamID, reportAgentID string) (*store.OrgChart, error) {
	report := strings.TrimSpace(reportAgentID)
	if report == "" {
		return nil, invalidOrgChart("report agent is required")
	}
	if err := h.requireTeamManagement(ctx, teamID); err != nil {
		return nil, err
	}
	org, err := h.GetTeamOrgChart(ctx, teamID)
	if err != nil {
		return nil, err
	}
	edges := make([]store.OrgEdge, 0, len(org.Edges))
	for _, edge := range org.Edges {
		if edge.ReportAgentID != report {
			edges = append(edges, edge)
		}
	}
	return h.SetTeamOrgChart(ctx, teamID, edges, org.ManagedTeamEdges)
}

func normalizeAgentOrgEdges(edges []store.OrgEdge) ([]store.OrgEdge, error) {
	normalized := make([]store.OrgEdge, 0, len(edges))
	reportManager := make(map[string]string, len(edges))
	for _, edge := range edges {
		manager := strings.TrimSpace(edge.ManagerAgentID)
		report := strings.TrimSpace(edge.ReportAgentID)
		if manager == "" || report == "" {
			return nil, invalidOrgChart("reporting lines need both a manager and a report")
		}
		if manager == report {
			return nil, invalidOrgChart("agent %q cannot manage themselves", report)
		}
		if prior, ok := reportManager[report]; ok {
			if prior != manager {
				return nil, invalidOrgChart("agent %q already reports to %q", report, prior)
			}
			continue
		}
		reportManager[report] = manager
		normalized = append(normalized, store.OrgEdge{ManagerAgentID: manager, ReportAgentID: report})
	}
	for report := range reportManager {
		seen := make(map[string]bool)
		current := report
		for current != "" {
			if seen[current] {
				return nil, invalidOrgChart("reporting lines form a cycle")
			}
			seen[current] = true
			current = reportManager[current]
		}
	}
	return normalized, nil
}

func (h *Handlers) normalizeManagedTeamEdges(ctx context.Context, teamID string, edges []store.ManagedTeamEdge) ([]store.ManagedTeamEdge, error) {
	normalized := make([]store.ManagedTeamEdge, 0, len(edges))
	seen := make(map[string]bool, len(edges))
	for _, edge := range edges {
		managerID := strings.TrimSpace(edge.ManagerTeamID)
		if managerID != "" && managerID != teamID {
			return nil, invalidOrgChart("a team can only write its own managed-team relationships")
		}
		managedID := strings.TrimSpace(edge.ManagedTeamID)
		if managedID == "" {
			return nil, invalidOrgChart("managed team is required")
		}
		if managedID == teamID {
			return nil, invalidOrgChart("a team cannot manage itself")
		}
		if seen[managedID] {
			continue
		}
		if _, err := h.teamStore.Get(ctx, managedID); err != nil {
			return nil, invalidOrgChart("managed team %q not found", managedID)
		}
		seen[managedID] = true
		status := strings.TrimSpace(edge.Status)
		if status == "" {
			status = "active"
		}
		if status != "active" && status != "archived" {
			return nil, invalidOrgChart("managed-team status must be active or archived")
		}
		relationship := strings.TrimSpace(edge.Relationship)
		if relationship == "" {
			relationship = "supervises"
		}
		normalized = append(normalized, store.ManagedTeamEdge{
			ManagerTeamID: teamID,
			ManagedTeamID: managedID,
			Relationship:  relationship,
			AuthorityRef:  strings.TrimSpace(edge.AuthorityRef),
			Status:        status,
		})
	}
	return normalized, nil
}

func (h *Handlers) validateManagedTeamCycles(ctx context.Context, teamID string, managed []store.ManagedTeamEdge) error {
	teams, err := h.teamStore.List(ctx)
	if err != nil {
		return err
	}
	adjacency := make(map[string][]string)
	add := func(manager string, edges []store.ManagedTeamEdge) {
		for _, edge := range edges {
			if strings.TrimSpace(edge.Status) == "archived" {
				continue
			}
			next := strings.TrimSpace(edge.ManagedTeamID)
			if next == "" {
				continue
			}
			adjacency[manager] = append(adjacency[manager], next)
		}
	}
	for _, team := range teams {
		if team.Archived {
			continue
		}
		if team.ID == teamID {
			add(teamID, managed)
			continue
		}
		org, orgErr := h.teamStore.GetOrgChart(ctx, team.ID)
		if orgErr != nil || org == nil {
			continue
		}
		add(team.ID, org.ManagedTeamEdges)
	}
	state := make(map[string]int)
	var visit func(string) error
	visit = func(node string) error {
		switch state[node] {
		case 1:
			return invalidOrgChart("managed-team relationships form a cycle")
		case 2:
			return nil
		}
		state[node] = 1
		for _, next := range adjacency[node] {
			if err := visit(next); err != nil {
				return err
			}
		}
		state[node] = 2
		return nil
	}
	for _, team := range teams {
		if err := visit(team.ID); err != nil {
			return err
		}
	}
	return nil
}

// IsOrgChartValidationError reports whether the error is a caller-correctable
// org chart validation failure.
func IsOrgChartValidationError(err error) bool {
	var validation *validationError
	return errors.As(err, &validation)
}
