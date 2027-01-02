package graph

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	graphv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/graph"
)

func TestInventoryDistinguishesDeclarationsImportsAndMissingSources(t *testing.T) {
	inv := newInventory()
	inv.readManifest("alpha", "alpha.json", []byte(`{
		"service":{"name":"alpha","displayName":"Twin","tags":["data"]},
		"ports":{"ui":{}},
		"dependencies":{
			"scenarios":{"beta":{"required":true},"ghost":{"enabled":false},"unknown":{}},
			"resources":{"beta":{"enabled":true}}
		}
	}`))
	inv.readManifest("beta", "beta.json", []byte(`{"service":{"name":"beta","displayName":"Twin"}}`))
	inv.readManifest("resource:beta", "resource.json", []byte(`{"name":"beta","display_name":"Storage"}`))
	inv.readManifest("broken", "broken.json", []byte(`{"service":{"name":"alpha"}}`))
	inv.readImports(&graphv1.TechTreeGraph{
		ComputedAt: "2026-12-31T10:00:00Z",
		Edges: []*graphv1.TechEdge{
			{FromScenario: "alpha", ToScenario: "beta", Evidence: []*graphv1.GraphEvidence{{Path: "api/main.go", ImportPath: "beta/v1"}}},
			{FromScenario: "archived", ToScenario: "beta"},
		},
		Errors: []*graphv1.GraphError{{Source: "code-facts", Scenario: "beta", Message: "Incomplete extraction"}},
	})
	r := inv.finish(time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC))
	require.Len(t, r.Systems, 6)
	alpha := inv.byID["alpha"]
	require.True(t, alpha.HasUi)
	require.Equal(t, "Twin", alpha.Name)
	require.Equal(t, "Twin", inv.byID["beta"].Name)
	require.Equal(t, "Storage", inv.byID["resource:beta"].Name)
	require.NotContains(t, inv.byID, "ghost")
	require.Equal(t, []string{"beta", "resource:beta", "unknown"}, alpha.Declared)
	require.Equal(t, alpha.Declared, alpha.Dependencies)
	require.Equal(t, []string{"beta"}, alpha.Imports)
	require.Len(t, alpha.Edges, 4)
	require.True(t, alpha.Edges[0].Required)
	require.Equal(t, []string{"api/main.go · beta/v1"}, alpha.Edges[1].Evidence)
	require.True(t, inv.byID["broken"].Missing)
	require.True(t, inv.byID["unknown"].Missing)
	require.False(t, inv.byID["unknown"].Scanned)
	require.True(t, inv.byID["archived"].Scanned)
	require.True(t, inv.byID["archived"].Missing)
	require.Contains(t, inv.byID["beta"].Warnings, "code-facts · Incomplete extraction")
	require.Contains(t, strings.Join(r.Warnings, " "), "freshness")
}

func TestInventoryRevisionsTrackEvidenceNotReadTimeOrOrder(t *testing.T) {
	read := func(ts time.Time, first, second string) *graphv1.ListSystemsResponse {
		inv := newInventory()
		inv.readImports(&graphv1.TechTreeGraph{
			ComputedAt: ts.Format(time.RFC3339),
			Edges:      []*graphv1.TechEdge{{FromScenario: "from", ToScenario: "to", Evidence: []*graphv1.GraphEvidence{{Path: first}, {Path: second}}}},
		})
		return inv.finish(ts)
	}
	t0 := time.Now()
	a, b, c := read(t0, "a", "b"), read(t0.Add(time.Hour), "b", "a"), read(t0, "a", "c")
	require.Equal(t, a.Revision, b.Revision)
	require.NotEqual(t, a.Revision, c.Revision)
	require.Equal(t, a.Systems[1].Revision, c.Systems[1].Revision)
	require.NotEqual(t, a.Systems[0].Revision, c.Systems[0].Revision)
}

func TestCachedImportsCannotTurnWorktreesIntoSystems(t *testing.T) {
	inv := newInventory()
	inv.readImports(&graphv1.TechTreeGraph{
		Edges: []*graphv1.TechEdge{
			{FromScenario: ".alpha-tmp", ToScenario: "alpha"},
			{FromScenario: "alpha", ToScenario: ".alpha-tmp"},
			{FromScenario: "alpha", ToScenario: "historical-app"},
		},
		Errors: []*graphv1.GraphError{{Scenario: ".alpha-tmp", Message: "Timeout"}},
	})
	r := inv.finish(time.Now())
	require.Len(t, r.Systems, 2)
	require.NotContains(t, inv.byID, ".alpha-tmp")
	require.Equal(t, []string{"historical-app"}, inv.byID["alpha"].Imports)
	require.True(t, inv.byID["historical-app"].Missing)
	require.Contains(t, r.Warnings, "Excluded 1 invalid scenario identifiers from import scan")
}

func TestListSystemsAdmitsRepositoryWhenAnalyzerUnavailable(t *testing.T) {
	s := NewService(NewSDASource(&fakeSDAClient{err: errors.New("offline")}))
	result, err := s.ListSystems(t.Context())
	require.NoError(t, err)
	require.Contains(t, strings.Join(result.Warnings, " "), "Imports unavailable")
	contract, hasResources := false, false
	for _, item := range result.Systems {
		require.False(t, item.Scanned)
		if item.Id == "tech-tree-designer" {
			contract = true
			require.False(t, item.Missing)
			require.Contains(t, item.Declared, SourceSDA)
		}
		if item.Kind == "resource" && !item.Missing {
			hasResources = true
		}
	}
	require.True(t, contract)
	require.True(t, hasResources)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = s.ListSystems(ctx)
	require.ErrorIs(t, err, context.Canceled)
}
