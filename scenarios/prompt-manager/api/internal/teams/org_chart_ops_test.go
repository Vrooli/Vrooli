package teams

import (
	"context"
	"testing"

	"prompt-manager/internal/store"
)

func orgChartHandlers() (*Handlers, *MockTeamStore) {
	teamStore := NewMockTeamStore()
	teamStore.teams["manager"] = &store.Team{ID: "manager", DisplayName: "Manager"}
	teamStore.teams["child"] = &store.Team{ID: "child", DisplayName: "Child"}
	teamStore.teams["grandchild"] = &store.Team{ID: "grandchild", DisplayName: "Grandchild"}
	return &Handlers{teamStore: teamStore}, teamStore
}

func TestSetOrgChartNormalizesAndPersistsRelationships(t *testing.T) {
	h, teamStore := orgChartHandlers()
	org, err := h.SetTeamOrgChart(context.Background(), "manager",
		[]store.OrgEdge{
			{ManagerAgentID: " lead ", ReportAgentID: " dev "},
			{ManagerAgentID: "lead", ReportAgentID: "dev"},
		},
		[]store.ManagedTeamEdge{
			{ManagerTeamID: "manager", ManagedTeamID: " child ", Status: "", Relationship: ""},
			{ManagerTeamID: "manager", ManagedTeamID: "child"},
		})
	if err != nil {
		t.Fatal(err)
	}
	if len(org.Edges) != 1 || org.Edges[0] != (store.OrgEdge{ManagerAgentID: "lead", ReportAgentID: "dev"}) {
		t.Fatalf("unexpected edges: %#v", org.Edges)
	}
	if len(org.ManagedTeamEdges) != 1 ||
		org.ManagedTeamEdges[0].ManagedTeamID != "child" ||
		org.ManagedTeamEdges[0].Status != "active" ||
		org.ManagedTeamEdges[0].Relationship != "supervises" {
		t.Fatalf("unexpected managed edges: %#v", org.ManagedTeamEdges)
	}
	if teamStore.orgChart["manager"] != org {
		t.Fatal("org chart was not saved")
	}
}

func TestOrgChartRejectsAgentAndTeamCycles(t *testing.T) {
	h, _ := orgChartHandlers()
	cases := []struct {
		name  string
		edges []store.OrgEdge
	}{
		{"self", []store.OrgEdge{{ManagerAgentID: "a", ReportAgentID: "a"}}},
		{"duplicate report", []store.OrgEdge{
			{ManagerAgentID: "a", ReportAgentID: "c"},
			{ManagerAgentID: "b", ReportAgentID: "c"},
		}},
		{"cycle", []store.OrgEdge{
			{ManagerAgentID: "b", ReportAgentID: "a"},
			{ManagerAgentID: "a", ReportAgentID: "b"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := h.SetTeamOrgChart(context.Background(), "manager", tc.edges, nil); !IsOrgChartValidationError(err) {
				t.Fatalf("expected validation error, got %v", err)
			}
		})
	}
	if _, err := h.SetTeamOrgChart(context.Background(), "manager", nil, []store.ManagedTeamEdge{{ManagedTeamID: "child"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.SetTeamOrgChart(context.Background(), "child", nil, []store.ManagedTeamEdge{{ManagedTeamID: "manager"}}); !IsOrgChartValidationError(err) {
		t.Fatalf("expected team cycle rejection, got %v", err)
	}
	if _, err := h.SetTeamOrgChart(context.Background(), "manager", nil, []store.ManagedTeamEdge{{ManagedTeamID: "manager"}}); !IsOrgChartValidationError(err) {
		t.Fatalf("expected self-managed rejection, got %v", err)
	}
	if _, err := h.SetTeamOrgChart(context.Background(), "manager", nil, []store.ManagedTeamEdge{{ManagerTeamID: "child", ManagedTeamID: "grandchild"}}); !IsOrgChartValidationError(err) {
		t.Fatalf("expected writer-ownership rejection, got %v", err)
	}
	if _, err := h.SetTeamOrgChart(context.Background(), "manager", nil, []store.ManagedTeamEdge{{ManagedTeamID: "missing"}}); !IsOrgChartValidationError(err) {
		t.Fatalf("expected missing managed team rejection, got %v", err)
	}
}

func TestOrgChartEdgeUpdateAndDelete(t *testing.T) {
	h, _ := orgChartHandlers()
	if _, err := h.UpdateTeamOrgChartEdge(context.Background(), "manager", "dev", "lead"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.UpdateTeamOrgChartEdge(context.Background(), "manager", "dev", "ops"); err != nil {
		t.Fatal(err)
	}
	org, err := h.GetTeamOrgChart(context.Background(), "manager")
	if err != nil {
		t.Fatal(err)
	}
	if len(org.Edges) != 1 || org.Edges[0].ManagerAgentID != "ops" || org.Edges[0].ReportAgentID != "dev" {
		t.Fatalf("edge was not replaced: %#v", org.Edges)
	}
	if _, err := h.UpdateTeamOrgChartEdge(context.Background(), "manager", "ops", "dev"); !IsOrgChartValidationError(err) {
		t.Fatalf("expected cycle rejection, got %v", err)
	}
	if _, err := h.DeleteTeamOrgChartEdge(context.Background(), "manager", "dev"); err != nil {
		t.Fatal(err)
	}
	org, err = h.GetTeamOrgChart(context.Background(), "manager")
	if err != nil {
		t.Fatal(err)
	}
	if len(org.Edges) != 0 {
		t.Fatalf("edge was not deleted: %#v", org.Edges)
	}
}

func TestGetOrgChartReturnsEmptyChartForLegacyTeam(t *testing.T) {
	h, _ := orgChartHandlers()
	org, err := h.GetTeamOrgChart(context.Background(), "manager")
	if err != nil {
		t.Fatal(err)
	}
	if org.TeamID != "manager" || org.Edges == nil || len(org.Edges) != 0 {
		t.Fatalf("unexpected legacy chart: %#v", org)
	}
	if _, err := h.GetTeamOrgChart(context.Background(), "missing"); err == nil {
		t.Fatal("expected missing team error")
	}
}
