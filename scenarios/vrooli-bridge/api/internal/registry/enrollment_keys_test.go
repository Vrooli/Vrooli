package registry_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/nodereach/jobcase"
	"vrooli-bridge/internal/nodeauth"
	"vrooli-bridge/internal/registry"
	"vrooli-bridge/internal/registry/mocks"
)

type pairedKey struct {
	key    ed25519.PublicKey
	active bool
}

func (p *pairedKey) ActivePublicKey(context.Context, string) (ed25519.PublicKey, bool, error) {
	return p.key, p.active, nil
}

func TestEnrollmentKeyRequiresLiveRegistryAndPairing(t *testing.T) {
	ctx := t.Context()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	pair := &pairedKey{public, true}
	nodes := mocks.NewFakeRepository()
	reg := registry.NewService(nodes, registry.WithEnrollmentKeys(pair))
	check := nodeauth.NewVerifier(reg)
	now := time.Now()
	proof := ed25519.Sign(private, nodeauth.SigningPayload("worker", now))
	verify := func() error { return check.Verify(ctx, "worker", now, proof) }
	require.ErrorIs(t, verify(), nodeauth.ErrUnknownNode)
	node := registry.Node{ID: "worker", Kind: registry.KindSSH}
	nodes.Seed(node)
	require.ErrorIs(t, verify(), nodeauth.ErrUnknownNode)
	node.Kind = registry.KindAgent
	nodes.Seed(node)
	require.NoError(t, verify())
	active, err := reg.Get(ctx, node.ID)
	require.NoError(t, err)
	require.Equal(t, jobcase.KeyDigest(public), active.EnrollmentKeyDigest)
	pair.active = false
	require.ErrorIs(t, verify(), nodeauth.ErrUnknownNode)
	pair.active = true
	nodes.GetErr = errors.New("registry unavailable")
	require.ErrorIs(t, verify(), nodes.GetErr)
	nodes.GetErr = nil
	// Simulate power loss after the durable revoke and before key cleanup.
	_, err = reg.Revoke(ctx, node.ID)
	require.NoError(t, err)
	require.True(t, pair.active)
	require.ErrorIs(t, verify(), nodeauth.ErrUnknownNode)
	revoked, err := reg.Get(ctx, node.ID)
	require.NoError(t, err)
	require.Empty(t, revoked.EnrollmentKeyDigest)
}

func TestPairedControllerAuthenticatesOnlyForPresence(t *testing.T) {
	ctx := t.Context()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	keys := &pairedKey{public, true}
	nodes := mocks.NewFakeRepository()
	reg := registry.NewService(nodes, registry.WithEnrollmentKeys(keys))
	now := time.Now()
	const id = "controller"
	proof := ed25519.Sign(private, nodeauth.SigningPayload(id, now))
	verify := func() error { return nodeauth.NewVerifier(reg.PresenceKeys()).Verify(ctx, id, now, proof) }
	for _, kind := range []string{registry.KindSSH, registry.KindAttached} {
		nodes.Seed(registry.Node{ID: id, Kind: kind})
		require.ErrorIs(t, verify(), nodeauth.ErrUnknownNode)
	}
	nodes.Seed(registry.Node{ID: id, Kind: registry.KindControlPlane})
	require.NoError(t, verify())
	require.ErrorIs(t, nodeauth.NewVerifier(reg).Verify(ctx, id, now, proof), nodeauth.ErrUnknownNode)
	n, err := reg.Get(ctx, id)
	require.NoError(t, err)
	require.Empty(t, n.EnrollmentKeyDigest)
	keys.active = false
	require.ErrorIs(t, verify(), nodeauth.ErrUnknownNode)
	keys.active = true
	_, err = reg.Revoke(ctx, id)
	require.NoError(t, err)
	require.ErrorIs(t, verify(), nodeauth.ErrUnknownNode)
}
