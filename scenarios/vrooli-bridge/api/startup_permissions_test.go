package main

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"

	relayhandler "vrooli-bridge/handlers/relay"
	"vrooli-bridge/internal/dispatch"
	"vrooli-bridge/internal/machines"
	"vrooli-bridge/internal/modules"
	"vrooli-bridge/internal/pairing"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/registry"
	"vrooli-bridge/internal/relay"
)

// Exercise the production registrar and relay reader on an isolated older
// database. A restart can finish an interrupted rejoin after the owner has
// since reduced the node's permissions.
func TestStartupPreservesLimitedRelayAccess(t *testing.T) {
	t.Run("approval claimed before shutdown", func(t *testing.T) {
		checkStartupRelayAccess(t, true)
	})
	t.Run("unclaimed request expired during shutdown", func(t *testing.T) {
		checkStartupRelayAccess(t, false)
	})
}

func checkStartupRelayAccess(t *testing.T, claimed bool) {
	ctx := t.Context()
	d := databasetest.NewSQLite(t)
	clock := scheduletest.New(time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC))
	require.NoError(t, database.EnsureSchemas(ctx, d, modules.AllSchemas()...))
	_, err := d.ExecContext(ctx, `ALTER TABLE nodes DROP COLUMN limited_at;
		INSERT INTO nodes(id,name,scopes,owner_revision,created_at,updated_at)
		VALUES('old','office','["*:read"]',7,'2026-12-01T00:00:00Z','2026-12-01T00:00:00Z')`)
	require.NoError(t, err)

	repo := pairing.NewSQLiteRepository(d, clock)
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	require.NoError(t, repo.StoreCredential(ctx, pairing.Credential{NodeID: "old", PublicKey: key}))
	request, err := repo.CreateRequest(ctx, pairing.PairingRequest{Name: "office", PublicKey: key, Status: pairing.RequestPending})
	require.NoError(t, err)
	_, err = repo.PrepareEnrollmentSaga(ctx, pairing.EnrollmentSaga{
		CorrelationID: "pairing-request:" + request.ID, RequestID: request.ID, PublicKey: key,
		Facts: pairing.NodeFacts{Name: "office", Scopes: []string{"*"}},
	})
	require.NoError(t, err)
	if claimed {
		// Crash after the approval was claimed, before updating the saga.
		require.NoError(t, repo.ClaimRequest(ctx, request.ID))
	}

	for pass := range 2 {
		clock.Advance(time.Hour)
		require.NoError(t, registry.Migrate(ctx, d))
		require.NoError(t, pairing.Migrate(ctx, d))
		require.NoError(t, machines.Migrate(ctx, d))
		require.NoError(t, relay.Migrate(ctx, d))
		require.NoError(t, database.EnsureSchemas(ctx, d, modules.AllSchemas()...))
		require.NoError(t, machines.BackfillLegacy(ctx, d))
		nodes := registry.NewService(registry.NewSQLiteRepository(d, clock), registry.WithGrantValidator(func([]string) error { return nil }))
		pairings := pairing.NewService(pairing.NewSQLiteRepository(d, clock), registrarAdapter{svc: nodes}, clock)
		recovered, err := pairings.ReconcileEnrollments(ctx)
		require.NoError(t, err)
		result, err := pairings.GetRequest(ctx, request.ID)
		require.NoError(t, err)
		if claimed {
			require.Equal(t, 1-pass, recovered)
			require.Equal(t, pairing.RequestApproved, result.Status)
			require.Equal(t, "old", result.NodeID)
		} else {
			require.Zero(t, recovered)
			require.Equal(t, pairing.RequestExpired, result.Status)
			require.Empty(t, result.NodeID)
		}

		// Only a permitted read can reach the offline check. No channel is opened.
		service := relayhandler.NewService(nodes, presence.NewHub(clock), nil, nil, nil)
		_, err = service.Call(ctx, relay.Request{NodeID: "old", Scenario: "demo", Command: "scenario test"})
		require.ErrorAs(t, err, &dispatch.ErrVerbOutOfScope{})
		_, err = service.Call(ctx, relay.Request{NodeID: "old", Scenario: "demo", Command: "scenario status"})
		require.ErrorAs(t, err, &dispatch.ErrNodeOffline{})

		node, err := nodes.Get(ctx, "old")
		require.NoError(t, err)
		require.Equal(t, []string{"*:read"}, node.Scopes)
		require.Equal(t, int64(7), node.OwnerRevision)
		require.NotZero(t, node.LimitedAt)
	}
}
