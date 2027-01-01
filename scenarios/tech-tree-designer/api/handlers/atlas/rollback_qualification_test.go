//go:build atlas_qualification

package atlas_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tech-tree-designer/internal/atlas"
	"tech-tree-designer/internal/modules"
	"tech-tree-designer/internal/ontology"
	"tech-tree-designer/internal/planning"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/database/sqlite"
	"github.com/vrooli/api-core/storage"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
)

var legacyTables = []string{"capability", "capability_edge", "fulfillment", "coverage_exclusion", "planned_scenario", "planned_proto_file", "roadmap_sector", "roadmap_milestone"}

func openIsolated(t *testing.T, path string, readOnly bool) *sql.DB {
	t.Helper()
	var dsn string
	var err error
	if readOnly {
		dsn, err = storage.SQLiteReadOnlyDSNAt(path)
	} else {
		dsn, err = storage.SQLiteDSNAt(path, storage.SQLiteTuning{})
	}
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

type legacyState struct {
	Rows         map[string]int
	RowSHA256    string
	ReaderSHA256 string
}

// Include every legacy column, even those not projected by the public readers.
func inspectLegacy(t *testing.T, db *sql.DB) legacyState {
	t.Helper()
	ctx := t.Context()
	var check string
	require.NoError(t, db.QueryRow("PRAGMA integrity_check").Scan(&check))
	require.Equal(t, "ok", check)
	counts := map[string]int{}
	hash := sha256.New()
	for _, table := range legacyTables {
		rows, err := db.QueryContext(ctx, "SELECT * FROM "+table+" ORDER BY rowid")
		require.NoError(t, err)
		columns, err := rows.Columns()
		require.NoError(t, err)
		counts[table] = 0
		fmt.Fprintln(hash, table, columns)
		for rows.Next() {
			values := make([]any, len(columns))
			ptrs := make([]any, len(columns))
			for i := range values {
				ptrs[i] = &values[i]
			}
			require.NoError(t, rows.Scan(ptrs...))
			require.NoError(t, json.NewEncoder(hash).Encode(values))
			counts[table]++
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
	}
	reader := ontology.NewSQLiteRepository(db)
	nodes, err := reader.ListCapabilities(ctx, ontology.CapabilityFilter{})
	require.NoError(t, err)
	edges, err := reader.ListCapabilityEdges(ctx)
	require.NoError(t, err)
	links, err := reader.ListFulfillments(ctx, ontology.FulfillmentFilter{})
	require.NoError(t, err)
	plans, err := planning.NewSQLiteRepository(db).ListScenarios(ctx, planning.ListFilter{})
	require.NoError(t, err)
	raw, err := json.Marshal([]any{nodes, edges, links, plans})
	require.NoError(t, err)
	return legacyState{counts, fmt.Sprintf("%x", hash.Sum(nil)), fmt.Sprintf("%x", sha256.Sum256(raw))}
}

// Only Snapshot opens the supplied file. Every write below is under TempDir.
func TestWorldDeploymentAndRollback(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	file := func(name string) string { return filepath.Join(dir, name+".db") }
	source := os.Getenv("ATLAS_RESTORE_SOURCE")
	require.NotEmpty(t, source)
	require.NoError(t, sqlite.Snapshot(ctx, source, file("snapshot")))
	snapshot := openIsolated(t, file("snapshot"), true)
	before := inspectLegacy(t, snapshot)
	require.NoError(t, snapshot.Close())

	// Rehearse the old-to-new path even if the supplied copy is already upgraded.
	db := openIsolated(t, file("rehearsal"), false)
	_, err := db.Exec("ATTACH DATABASE ? AS old", file("snapshot"))
	require.NoError(t, err)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.Exec("PRAGMA defer_foreign_keys=ON")
	require.NoError(t, err)
	for _, table := range legacyTables {
		var ddl string
		require.NoError(t, tx.QueryRow("SELECT sql FROM old.sqlite_master WHERE type='table' AND name=?", table).Scan(&ddl))
		_, err = tx.Exec(ddl)
		require.NoError(t, err)
		_, err = tx.Exec("INSERT INTO " + table + " SELECT * FROM old." + table + " ORDER BY rowid")
		require.NoError(t, err)
	}
	require.NoError(t, tx.Commit())
	_, err = db.Exec("DETACH DATABASE old")
	require.NoError(t, err)
	require.Equal(t, before, inspectLegacy(t, db))
	require.NoError(t, sqlite.Snapshot(ctx, file("rehearsal"), file("backup")))

	install := func(ctx context.Context, db *sql.DB) *atlas.Service {
		require.NoError(t, database.EnsureSchemas(ctx, db, modules.AllSchemas()...))
		svc := atlas.NewService(db)
		require.NoError(t, svc.Initialize(ctx))
		return svc
	}
	svc := install(ctx, db)
	for kind, table := range map[string]string{"tile": "capability", "edge": "capability_edge", "connection": "fulfillment", "exclusion": "coverage_exclusion"} {
		page, err := svc.LoadWorld(ctx, &pb.LoadWorldRequest{WorldId: "repository", Kind: kind})
		require.NoError(t, err)
		require.Equal(t, before.Rows[table], int(page.Total), kind)
	}
	commit := &pb.CommitWorldRequest{WorldId: "repository", ExpectedRevision: 1, RequestId: "trial", Message: "Exercise history recovery",
		Changes: []*pb.Change{{Kind: "evidence", Id: "trial", Json: `{ "id":"trial", "observation":"retained" }`}}}
	_, err = svc.CommitWorld(ctx, commit)
	require.NoError(t, err)
	after := inspectLegacy(t, db)
	require.Equal(t, before, after)
	require.NoError(t, db.Close())

	// An old reader must not be able to write during rollback. Retain the
	// migrated store as a separate pin and restore the old backup in isolation.
	require.NoError(t, sqlite.Snapshot(ctx, file("rehearsal"), file("pinned")))
	pinned := openIsolated(t, file("pinned"), true)
	rollback := inspectLegacy(t, pinned)
	require.Equal(t, before, rollback)
	_, err = pinned.Exec("UPDATE atlas_world SET name='invalid'")
	require.Error(t, err)
	require.Contains(t, err.Error(), "readonly")
	require.NoError(t, pinned.Close())
	require.NoError(t, sqlite.Snapshot(ctx, file("backup"), file("restored")))
	old := openIsolated(t, file("restored"), true)
	restored := inspectLegacy(t, old)
	require.Equal(t, before, restored)
	var created int
	require.NoError(t, old.QueryRow("SELECT count(*) FROM sqlite_master WHERE name LIKE 'atlas_%'").Scan(&created))
	require.Zero(t, created)
	require.NoError(t, old.Close())

	resumed := openIsolated(t, file("pinned"), false)
	service := install(ctx, resumed)
	receipt, err := service.CommitWorld(ctx, commit)
	require.NoError(t, err)
	require.True(t, receipt.Replayed)
	page, err := service.LoadWorld(ctx, &pb.LoadWorldRequest{WorldId: "repository", Revision: 2, Kind: "evidence", Id: "trial"})
	require.NoError(t, err)
	require.Len(t, page.Documents, 1)
	require.Equal(t, commit.Changes[0].Json, page.Documents[0].Json)
	require.Equal(t, before, inspectLegacy(t, resumed))
	report := map[string]any{"capturedAt": time.Now().UTC(), "source": filepath.Base(source), "before": before, "after": after, "readOnlyRollback": rollback, "restored": restored, "replayedRevision": receipt.Commit.Revision}
	output, err := os.OpenFile(os.Getenv("ATLAS_RESULTS"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	require.NoError(t, err)
	defer output.Close()
	require.NoError(t, json.NewEncoder(output).Encode(report))
}
