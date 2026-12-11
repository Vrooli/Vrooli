package work

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"personal-planner/internal/workdeps"
)

// [REQ:PLAN-P1-001]
func TestWorkDependencyConcurrentInverseEditsCannotCreateCycle(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "graph.db")+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(4)
	_, err = db.Exec(Schema() + `CREATE TABLE calendar_schedule_state(id TEXT PRIMARY KEY, revision INTEGER);
		INSERT INTO calendar_schedule_state VALUES('default',1);
		INSERT INTO work_items(id,title,created_at,updated_at) VALUES('a','A','2026-12-01','2026-12-01'),('b','B','2026-12-01','2026-12-01');`)
	require.NoError(t, err)
	commands := NewDependencyCommands(db)
	ctx := context.Background()
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, edit := range []workdeps.Edit{
		{WorkItemID: "a", ExpectedRevision: 1, IdempotencyKey: "a", Edges: []workdeps.Edge{{PredecessorID: "b"}}},
		{WorkItemID: "b", ExpectedRevision: 1, IdempotencyKey: "b", Edges: []workdeps.Edge{{PredecessorID: "a"}}},
	} {
		workers.Go(func() { _, err := commands.Set(ctx, edit); results <- err })
	}
	workers.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
			continue
		}
		require.ErrorAs(t, err, new(workdeps.ErrInvalidGraph))
		require.ErrorContains(t, err, "cycle")
	}
	require.Equal(t, 1, winners)
	var size, revision int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM work_dependencies`).Scan(&size))
	require.NoError(t, db.QueryRow(`SELECT revision FROM calendar_schedule_state WHERE id='default'`).Scan(&revision))
	require.Equal(t, 1, size)
	require.Equal(t, 2, revision)
}
