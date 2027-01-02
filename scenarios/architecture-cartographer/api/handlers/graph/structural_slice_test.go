package graph_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	graphh "architecture-cartographer/handlers/graph"
	intdomains "architecture-cartographer/internal/domains"
	domainmocks "architecture-cartographer/internal/domains/mocks"
	"architecture-cartographer/internal/graph"
	"architecture-cartographer/internal/graph/mocks"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	graphv1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture-cartographer/v1/graph"
)

func TestGetSlice_SecretsManagerStructuralGraph(t *testing.T) {
	const scenario = "secrets-manager"
	const domain = "Protected credential use"
	const connectOwner = "Connect adapter"
	ctx := context.Background()
	// Replay the relevant rows from the served snapshot that originally
	// produced a slice without handlers. Keep the extractor's file IDs,
	// route registrations, and import specs intact.
	data, err := os.ReadFile("testdata/secrets-manager-structural-snapshot.json")
	require.NoError(t, err)
	var snap graph.GraphSnapshot
	require.NoError(t, json.Unmarshal(data, &snap))
	h := graphh.NewHandler(&mocks.FakeService{Snapshots: []graph.GraphSnapshot{snap}},
		&domainmocks.FakeService{Map: intdomains.DerivedDomainMap{Scenario: scenario, Domains: []intdomains.DerivedDomain{
			{Name: domain, Paths: []string{"api/broker.go", "api/credential_use.go", "api/browser_driver.go", "api/internal/credentialuse/"}},
			// Give the real adapter an explicit competing owner in the fixture.
			{Name: connectOwner, Paths: []string{"api/credentials_connect.go"}},
		}}})

	getSlice := func(owner string) *graphv1.GetSliceResponse {
		t.Helper()
		resp, err := h.GetSlice(ctx, connect.NewRequest(&graphv1.GetSliceRequest{
			Scenario: scenario, Domain: owner, SnapshotId: snap.ID,
		}))
		require.NoError(t, err)
		require.Equal(t, snap.ID, resp.Msg.GetSlice().GetSnapshotId())
		return resp.Msg
	}
	got := getSlice(domain).GetSlice()
	require.Contains(t, got.GetSurfaces(), "api")
	for _, rung := range got.GetRungs() {
		var paths []string
		for _, file := range rung.GetFiles() {
			paths = append(paths, file.GetPath())
		}
		require.NotContains(t, paths, "api/credentials_connect.go")
		require.NotContains(t, paths, "api/server.go")
		switch rung.GetName() {
		case "handler":
			require.True(t, rung.GetPresent())
			require.Equal(t, []string{"api/broker.go", "api/credential_use.go"}, paths)
		case "internal":
			require.True(t, rung.GetPresent())
			require.Contains(t, paths, "api/internal/credentialuse/lifecycle.go")
			require.Contains(t, paths, "api/internal/credentialuse/flow/transition.go")
		}
	}
	require.Len(t, got.GetLayerEdges(), 1)
	require.Equal(t, "handler", got.GetLayerEdges()[0].GetFromRung())
	require.Equal(t, "internal", got.GetLayerEdges()[0].GetToRung())
	require.Equal(t, "import", got.GetLayerEdges()[0].GetKind())

	adapter := getSlice(connectOwner).GetSlice().GetRungs()[1]
	require.Len(t, adapter.GetFiles(), 1)
	require.Equal(t, "api/credentials_connect.go", adapter.GetFiles()[0].GetPath())
}
