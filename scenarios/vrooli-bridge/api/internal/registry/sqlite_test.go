package registry_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"vrooli-bridge/internal/registry"

	db "github.com/vrooli/api-core/databasetest"

	"github.com/vrooli/api-core/scheduletest"

	"github.com/stretchr/testify/require"

	apidb "github.com/vrooli/api-core/database"

	localdb "vrooli-bridge/internal/database"
)

func newSchemaDB(t *testing.T) (*sql.DB, *scheduletest.FakeClock) {
	t.Helper()
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(registry.Schema),
	))
	return d, clk
}

// [REQ:BRG-P0-001] A registered node persists its full durable identity and
// round-trips OS/arch/revision/endpoint/capabilities/scopes intact.
func TestSQLiteRepository_CreateGetRoundTrip(t *testing.T) {
	d, clk := newSchemaDB(t)
	repo := registry.NewSQLiteRepository(d, clk)
	ctx := context.Background()

	created, err := repo.Create(ctx, registry.Node{
		Name:         "mac-mini",
		OS:           "darwin",
		Arch:         "arm64",
		MachineArch:  "amd64",
		BinaryArch:   "arm64",
		Revision:     "abc123",
		Endpoint:     "https://node.local",
		Capabilities: []string{"scenario test*"},
		Scopes:       []string{"scenario test*", "registry list"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, created.ID)
	require.Equal(t, clk.Now().UTC(), created.CreatedAt)

	got, err := repo.Get(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "mac-mini", got.Name)
	require.Equal(t, "darwin", got.OS)
	require.Equal(t, "arm64", got.Arch)
	require.Equal(t, "amd64", got.MachineArch)
	require.Equal(t, "arm64", got.BinaryArch)
	require.Equal(t, "abc123", got.Revision)
	require.Equal(t, "https://node.local", got.Endpoint)
	require.Equal(t, []string{"scenario test*"}, got.Capabilities)
	require.Equal(t, []string{"scenario test*", "registry list"}, got.Scopes)
	require.False(t, got.Revoked())
	require.True(t, got.LastSeenAt.IsZero())
}

func TestSQLiteRepository_UpdateCASReplayConflictAndStaleAreAtomic(t *testing.T) {
	d, clk := newSchemaDB(t)
	repo := registry.NewSQLiteRepository(d, clk)
	ctx := context.Background()
	n, err := repo.Create(ctx, registry.Node{Name: "before", OS: "linux", Arch: "amd64", Endpoint: "https://secret.example"})
	require.NoError(t, err)
	m := registry.CASMutation{ActorID: "owner-a", RequestID: "request-1", TargetID: n.ID, Subject: registry.UpdateNodeSubject, ExpectedRevision: 1, PayloadDigest: "sha256:payload", Node: n}
	m.Node.Name = "after"
	first, err := repo.UpdateCAS(ctx, m)
	require.NoError(t, err)
	require.Equal(t, int64(2), first.Node.OwnerRevision)
	require.Equal(t, int64(2), first.Receipt.NewRevision)
	require.NotContains(t, fmt.Sprintf("%+v", first.Receipt), "secret.example")
	replay, err := repo.UpdateCAS(ctx, m)
	require.NoError(t, err)
	require.Equal(t, first.Receipt, replay.Receipt)
	conflict := m
	conflict.Node.Name = "different"
	conflict.PayloadDigest = "sha256:other"
	_, err = repo.UpdateCAS(ctx, conflict)
	var identityConflict registry.ErrRequestIdentityConflict
	require.ErrorAs(t, err, &identityConflict)
	authorityConflict := m
	authorityConflict.ActorID = "owner-b"
	_, err = repo.UpdateCAS(ctx, authorityConflict)
	require.ErrorAs(t, err, &identityConflict)
	stale := m
	stale.RequestID = "request-2"
	_, err = repo.UpdateCAS(ctx, stale)
	var revisionConflict registry.ErrRevisionConflict
	require.ErrorAs(t, err, &revisionConflict)
	current, err := repo.Get(ctx, n.ID)
	require.NoError(t, err)
	require.Equal(t, "after", current.Name)
	require.Equal(t, int64(2), current.OwnerRevision)
	var receipts int
	require.NoError(t, d.QueryRowContext(ctx, `SELECT COUNT(*) FROM node_update_receipts`).Scan(&receipts))
	require.Equal(t, 1, receipts, "stale mutation must not persist a receipt")
}

func TestSQLiteRepository_PersistsCapabilityInventory(t *testing.T) {
	d, clk := newSchemaDB(t)
	repo := registry.NewSQLiteRepository(d, clk)
	ctx := context.Background()
	node, err := repo.Create(ctx, registry.Node{Name: "mac", OS: "darwin", Arch: "amd64"})
	require.NoError(t, err)
	when := time.Date(2026, 8, 31, 12, 0, 0, 0, time.UTC)
	want := []registry.CapabilityObservation{{Capability: "ai-cli", ID: "grok", State: "missing", ProbedAt: when, Detail: "command is not on PATH"}}
	require.NoError(t, repo.UpdateCapabilityInventory(ctx, node.ID, want, when))
	got, err := repo.Get(ctx, node.ID)
	require.NoError(t, err)
	require.Equal(t, want, got.CapabilityInventory)
	require.Equal(t, when, got.CapabilityProbedAt)
}

func TestSQLiteRepository_UpdateArchitecturePreservesOwnerFields(t *testing.T) {
	d, clk := newSchemaDB(t)
	repo := registry.NewSQLiteRepository(d, clk)
	ctx := context.Background()
	n, err := repo.Create(ctx, registry.Node{Name: "mac", OS: "darwin", Arch: "amd64", Endpoint: "https://node"})
	require.NoError(t, err)

	clk.Advance(time.Minute)
	require.NoError(t, repo.UpdateArchitecture(ctx, n.ID, "amd64", "amd64"))
	got, err := repo.Get(ctx, n.ID)
	require.NoError(t, err)
	require.Equal(t, "mac", got.Name)
	require.Equal(t, "https://node", got.Endpoint)
	require.Equal(t, "amd64", got.MachineArch)
	require.Equal(t, "amd64", got.BinaryArch)
	require.Equal(t, "amd64", got.Arch)
	require.True(t, got.UpdatedAt.After(n.UpdatedAt))
}

func TestSQLiteRepository_GetMissingReturnsTyped(t *testing.T) {
	d, clk := newSchemaDB(t)
	repo := registry.NewSQLiteRepository(d, clk)
	_, err := repo.Get(context.Background(), "nope")
	require.ErrorAs(t, err, &registry.ErrNodeNotFound{})
}

// [REQ:BRG-P0-001] List returns nodes newest-first.
func TestSQLiteRepository_ListNewestFirst(t *testing.T) {
	d, clk := newSchemaDB(t)
	repo := registry.NewSQLiteRepository(d, clk)
	ctx := context.Background()

	first, err := repo.Create(ctx, registry.Node{Name: "a", OS: "linux", Arch: "amd64"})
	require.NoError(t, err)
	clk.Advance(time.Minute)
	second, err := repo.Create(ctx, registry.Node{Name: "b", OS: "linux", Arch: "amd64"})
	require.NoError(t, err)

	nodes, err := repo.List(ctx)
	require.NoError(t, err)
	require.Len(t, nodes, 2)
	require.Equal(t, second.ID, nodes[0].ID, "newest first")
	require.Equal(t, first.ID, nodes[1].ID)
}

// [REQ:BRG-P0-001] Revoke stamps revoked_at atomically and is idempotent.
func TestSQLiteRepository_RevokeIsIdempotent(t *testing.T) {
	d, clk := newSchemaDB(t)
	repo := registry.NewSQLiteRepository(d, clk)
	ctx := context.Background()

	n, err := repo.Create(ctx, registry.Node{Name: "a", OS: "linux", Arch: "amd64"})
	require.NoError(t, err)

	clk.Advance(time.Hour)
	revoked, err := repo.Revoke(ctx, n.ID)
	require.NoError(t, err)
	require.True(t, revoked.Revoked())
	firstRevokedAt := revoked.RevokedAt

	// A second revoke is a no-op that returns the same revoked_at.
	clk.Advance(time.Hour)
	again, err := repo.Revoke(ctx, n.ID)
	require.NoError(t, err)
	require.Equal(t, firstRevokedAt, again.RevokedAt, "revoke must not re-stamp an already-revoked node")

	got, err := repo.Get(ctx, n.ID)
	require.NoError(t, err)
	require.True(t, got.Revoked())
}

func TestSQLiteRepository_RevokeMissing(t *testing.T) {
	d, clk := newSchemaDB(t)
	repo := registry.NewSQLiteRepository(d, clk)
	_, err := repo.Revoke(context.Background(), "nope")
	require.ErrorAs(t, err, &registry.ErrNodeNotFound{})
}

// [REQ:BRG-P0-001] Update mutates the editable surface and bumps updated_at,
// while preserving immutable fields (os/arch/created_at).
func TestSQLiteRepository_UpdatePreservesImmutable(t *testing.T) {
	d, clk := newSchemaDB(t)
	repo := registry.NewSQLiteRepository(d, clk)
	ctx := context.Background()

	n, err := repo.Create(ctx, registry.Node{Name: "a", OS: "linux", Arch: "amd64", Capabilities: []string{"x"}})
	require.NoError(t, err)

	clk.Advance(time.Minute)
	updated, err := repo.Update(ctx, registry.Node{
		ID: n.ID, Name: "renamed", Endpoint: "https://new", Scopes: []string{"scenario test*"}, Revision: "rev9",
	})
	require.NoError(t, err)
	require.Equal(t, "renamed", updated.Name)
	require.Equal(t, "https://new", updated.Endpoint)
	require.Equal(t, []string{"scenario test*"}, updated.Scopes)
	require.Equal(t, "rev9", updated.Revision)
	require.Equal(t, "linux", updated.OS, "os immutable")
	require.Equal(t, n.CreatedAt, updated.CreatedAt, "created_at immutable")
	require.True(t, updated.UpdatedAt.After(n.UpdatedAt))
}

// [REQ:BRG-P0-003] TouchLastSeen records a heartbeat timestamp; a heartbeat
// from an unknown node is a silent no-op (never errors the presence path).
func TestSQLiteRepository_TouchLastSeen(t *testing.T) {
	d, clk := newSchemaDB(t)
	repo := registry.NewSQLiteRepository(d, clk)
	ctx := context.Background()

	n, err := repo.Create(ctx, registry.Node{Name: "a", OS: "linux", Arch: "amd64"})
	require.NoError(t, err)

	seen := clk.Now().Add(2 * time.Hour)
	require.NoError(t, repo.TouchLastSeen(ctx, n.ID, seen))

	got, err := repo.Get(ctx, n.ID)
	require.NoError(t, err)
	require.Equal(t, seen.UTC(), got.LastSeenAt)

	// Unknown node: no error.
	require.NoError(t, repo.TouchLastSeen(ctx, "ghost", seen))
}

// TestSQLiteRepository_AppliesSchemaIdempotently guards the IF-NOT-EXISTS
// migrate-never-recreate contract.
func TestSQLiteRepository_AppliesSchemaIdempotently(t *testing.T) {
	d := db.NewSQLite(t)
	ctx := context.Background()
	apply := func() error {
		return apidb.EnsureSchemas(ctx, d,
			apidb.SchemaProviderFunc(localdb.SystemSchema),
			apidb.SchemaProviderFunc(registry.Schema),
		)
	}
	require.NoError(t, apply())
	require.NoError(t, apply())
}

// An upgrade is never authority to change a stored grant. Check the stored
// bytes as well as the repository view, including its own first-read migration.
func TestMigratePreservesNodeGrants(t *testing.T) {
	const at = "2026-12-01T00:00:00Z"
	for _, row := range []struct {
		name, kind, scopes, revoked string
		limited                     bool
	}{
		{"read", "agent", `["*:read"]`, "", true},
		{"specific", "agent", `[ "vrooli-bridge:read", "vrooli:read" ]`, "", true},
		{"none", "agent", `[]`, "", true},
		{"empty", "agent", ``, "", true},
		{"full", "agent", `["*"]`, "", false},
		{"mixed", "agent", `[ "demo:read", "*" ]`, "", false},
		{"revoked", "agent", `["demo:read"]`, at, false},
		{"local", "control_plane", `["demo:read"]`, "", false},
		{"ssh", "ssh", `[]`, "", false},
		{"attached", "attached", `[]`, "", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			d, clock := newSchemaDB(t)
			ctx := t.Context()
			_, err := d.ExecContext(ctx, "ALTER TABLE nodes DROP COLUMN limited_at")
			require.NoError(t, err)
			_, err = d.ExecContext(ctx, `INSERT INTO nodes
				(id,name,kind,scopes,revoked_at,created_at,updated_at,owner_revision,enrollment_generation,revision)
				VALUES('one','office',?,?,?,?,?,17,3,'rev')`, row.kind, row.scopes, row.revoked, at, at)
			require.NoError(t, err)
			var first time.Time
			for pass := range 2 {
				require.NoError(t, registry.Migrate(ctx, d))
				require.NoError(t, apidb.EnsureSchemas(ctx, d, apidb.SchemaProviderFunc(registry.Schema)))
				node, err := registry.NewSQLiteRepository(d, clock).Get(ctx, "one")
				require.NoError(t, err)
				var raw string
				require.NoError(t, d.QueryRowContext(ctx, "SELECT scopes FROM nodes WHERE id='one'").Scan(&raw))
				require.Equal(t, row.scopes, raw)
				require.Equal(t, int64(17), node.OwnerRevision)
				require.Equal(t, int64(3), node.EnrollmentGeneration)
				require.Equal(t, "rev", node.Revision)
				require.Equal(t, row.revoked != "", node.Revoked())
				require.Equal(t, at, node.UpdatedAt.Format(time.RFC3339Nano))
				require.Equal(t, row.limited, !node.LimitedAt.IsZero())
				if pass == 0 {
					first = node.LimitedAt
				} else {
					require.Equal(t, first, node.LimitedAt)
				}
			}
		})
	}
}

func TestMigrateResumesInterruptedLimitBackfill(t *testing.T) {
	d, clock := newSchemaDB(t)
	ctx := t.Context()
	_, err := d.ExecContext(ctx, `ALTER TABLE nodes DROP COLUMN limited_at;
		ALTER TABLE nodes DROP COLUMN owner_revision;
		ALTER TABLE nodes DROP COLUMN deployment_tier;
		ALTER TABLE nodes DROP COLUMN kind;
		INSERT INTO nodes(id,name,scopes,created_at,updated_at)
		VALUES('old','office','["*:read"]','2026-01-01T00:00:00Z','2026-01-02T00:00:00Z');
		CREATE TRIGGER interrupted BEFORE UPDATE ON nodes
		BEGIN SELECT RAISE(ABORT, 'stop after ALTER'); END`)
	require.NoError(t, err)
	require.ErrorContains(t, registry.Migrate(ctx, d), "stop after ALTER")
	var scopes, marker string
	require.NoError(t, d.QueryRowContext(ctx, "SELECT scopes,limited_at FROM nodes").Scan(&scopes, &marker))
	require.Equal(t, `["*:read"]`, scopes)
	require.Empty(t, marker)
	_, err = d.ExecContext(ctx, "DROP TRIGGER interrupted")
	require.NoError(t, err)
	require.NoError(t, registry.Migrate(ctx, d))
	require.NoError(t, apidb.EnsureSchemas(ctx, d, apidb.SchemaProviderFunc(registry.Schema)))
	node, err := registry.NewSQLiteRepository(d, clock).Get(ctx, "old")
	require.NoError(t, err)
	require.Equal(t, []string{"*:read"}, node.Scopes)
	require.Equal(t, int64(1), node.OwnerRevision)
	require.NotZero(t, node.LimitedAt)
}

func TestMigrateLeavesUnreadableGrantsClosed(t *testing.T) {
	d, clock := newSchemaDB(t)
	ctx := t.Context()
	_, err := d.ExecContext(ctx, `ALTER TABLE nodes DROP COLUMN limited_at;
		INSERT INTO nodes(id,name,scopes,created_at,updated_at)
		VALUES('bad','office','["*"','2026-01-01T00:00:00Z','2026-01-02T00:00:00Z')`)
	require.NoError(t, err)
	require.NoError(t, registry.Migrate(ctx, d))
	_, err = registry.NewSQLiteRepository(d, clock).Get(ctx, "bad")
	require.ErrorContains(t, err, "decode scopes")
}

func TestOwnerLimitPersistsUntilLifted(t *testing.T) {
	d, clock := newSchemaDB(t)
	repo := registry.NewSQLiteRepository(d, clock)
	svc := registry.NewService(repo, registry.WithGrantValidator(func([]string) error { return nil }))
	node, err := svc.Register(t.Context(), registry.RegisterInput{Name: "office", OS: "linux", Arch: "amd64", Scopes: []string{"*"}})
	require.NoError(t, err)
	require.Zero(t, node.LimitedAt)
	update := registry.UpdateInput{ID: node.ID, Name: node.Name, Scopes: []string{"*:read"}}
	first := clock.Now()
	_, err = svc.UpdateCAS(t.Context(), registry.UpdateCASInput{ActorID: "me", RequestID: "one", ExpectedRevision: node.OwnerRevision, Update: update})
	require.NoError(t, err)
	clock.Advance(time.Hour)
	update.Name = "study"
	_, err = svc.Update(t.Context(), update)
	require.NoError(t, err)

	require.NoError(t, registry.Migrate(t.Context(), d))
	node, err = registry.NewSQLiteRepository(d, clock).Get(t.Context(), node.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"*:read"}, node.Scopes, "a restart must keep the owner's limit")
	require.True(t, node.LimitedAt.Equal(first), node.LimitedAt)
	update.Scopes = []string{"*"}
	node, err = svc.Update(t.Context(), update)
	require.NoError(t, err)
	require.Zero(t, node.LimitedAt)
}
