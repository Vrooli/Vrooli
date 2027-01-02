package onboard

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vrooli-bridge/internal/machines"
	"vrooli-bridge/internal/registry"
)

type pairingScopeReader struct {
	node registry.Node
	err  error
}

func (r pairingScopeReader) Get(context.Context, string) (registry.Node, error) {
	return r.node, r.err
}

func TestExistingPairingScopesPreservesCurrentApprovedGrants(t *testing.T) {
	h := NewConnectHandler(Deps{Registry: pairingScopeReader{node: registry.Node{
		ID: "node-old", Scopes: []string{"vrooli-bridge:read", "scenario-to-cloud:read"},
	}}})
	scopes, err := h.existingPairingScopes(context.Background(), machines.Machine{
		Lineage: []machines.NodeLineage{{NodeID: "node-old", Current: true}},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"vrooli-bridge:read", "scenario-to-cloud:read"}, scopes)
}

func TestExistingPairingScopesKeepsEmptyGrantsDistinctFromFirstJoin(t *testing.T) {
	h := NewConnectHandler(Deps{Registry: pairingScopeReader{node: registry.Node{ID: "old"}}})
	scopes, err := h.existingPairingScopes(t.Context(), machines.Machine{Lineage: []machines.NodeLineage{{NodeID: "old", Current: true}}})
	require.NoError(t, err)
	require.Equal(t, []string{}, scopes)
	scopes, err = h.existingPairingScopes(t.Context(), machines.Machine{})
	require.NoError(t, err)
	require.Nil(t, scopes)
}

func TestExistingPairingScopesLeavesARemovedComputerToJoinAnew(t *testing.T) {
	h := NewConnectHandler(Deps{Registry: pairingScopeReader{node: registry.Node{
		ID: "node-old", Scopes: []string{"vrooli-bridge:write"}, RevokedAt: time.Now(),
	}}})
	scopes, err := h.existingPairingScopes(context.Background(), machines.Machine{
		Lineage: []machines.NodeLineage{{NodeID: "node-old", Current: true}},
	})
	require.NoError(t, err)
	require.Nil(t, scopes)
}

func TestExistingPairingScopesRejectsRegistryIdentityMismatch(t *testing.T) {
	h := NewConnectHandler(Deps{Registry: pairingScopeReader{node: registry.Node{
		ID: "different-node", Scopes: []string{"unrelated:write"},
	}}})
	_, err := h.existingPairingScopes(context.Background(), machines.Machine{
		ID: "machine-1", Lineage: []machines.NodeLineage{{NodeID: "current-node", Current: true}},
	})
	require.ErrorContains(t, err, "registry returned node")
}

func TestExistingPairingScopesFailsClosedWhenRegistryUnavailable(t *testing.T) {
	h := NewConnectHandler(Deps{})
	_, err := h.existingPairingScopes(context.Background(), machines.Machine{
		ID: "machine-1", Lineage: []machines.NodeLineage{{NodeID: "current-node", Current: true}},
	})
	require.ErrorContains(t, err, "registry unavailable")
}

func TestExistingPairingScopesRejectsAmbiguousCurrentLineage(t *testing.T) {
	h := NewConnectHandler(Deps{Registry: pairingScopeReader{node: registry.Node{ID: "node-1"}}})
	_, err := h.existingPairingScopes(context.Background(), machines.Machine{
		ID: "machine-1", Lineage: []machines.NodeLineage{
			{NodeID: "node-1", Current: true}, {NodeID: "node-2", Current: true},
		},
	})
	require.ErrorContains(t, err, "multiple current node identities")
}
