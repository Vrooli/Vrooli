package atlas

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

// Opt in with go test ./internal/atlas -run '^$' -bench AtlasIndexedWorld -benchtime=1x.
// Use the actual mutation and paging methods on a temporary on-disk world.
// This stress case isolates storage and does not qualify end-to-end latency.
func BenchmarkAtlasIndexedWorld(b *testing.B) {
	ctx := context.Background()
	dsn, err := storage.SQLiteDSNAt(filepath.Join(b.TempDir(), "scale.db"), storage.SQLiteTuning{})
	require.NoError(b, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(b, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	require.NoError(b, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(Schema)))
	service := NewService(db)
	w, err := service.CreateWorld(ctx, &pb.CreateWorldRequest{Name: "Scale trial", RequestId: "trial"})
	require.NoError(b, err)
	id := w.World.Id
	write := func(docs []*pb.Change) {
		r, err := service.CommitWorld(ctx, &pb.CommitWorldRequest{WorldId: id, ExpectedRevision: w.World.Revision,
			RequestId: fmt.Sprint(w.World.Revision), Message: "Add applications", Changes: docs})
		require.NoError(b, err)
		w.World = r.World
	}
	tile := func(id, kind, parent string) *pb.Change {
		return &pb.Change{Kind: "tile", Id: id, Json: fmt.Sprintf(`{"id":%q,"kind":%q,"parent":%q,"name":%q}`, id, kind, parent, id)}
	}
	write([]*pb.Change{tile("s", "sector", ""), tile("d", "domain", "s"), tile("c", "capability", "d")})
	start := time.Now()
	for i := 0; i < 200000; i += 1000 {
		docs := make([]*pb.Change, 1000)
		for j := range docs {
			docs[j] = tile(fmt.Sprintf("app-%06d", i+j), "app", "c")
		}
		write(docs)
	}
	require.Equal(b, uint32(200003), w.World.DocumentCount)
	b.Logf("200,000 app writes via 200 commits in %s", time.Since(start))
	pin := w.World.Revision
	var wg sync.WaitGroup
	const readers = 4
	failures := make(chan error, readers)
	times := make([]time.Duration, 100*readers)
	for reader := range readers {
		wg.Go(func() {
			query := &pb.LoadWorldRequest{WorldId: id, Revision: pin, Parent: proto.String("c"), Limit: 100}
			for i := 0; i < 100; i++ {
				t := time.Now()
				result, err := service.LoadWorld(ctx, query)
				times[reader*100+i] = time.Since(t)
				if err != nil {
					failures <- err
					return
				}
				if result.Total != 200000 || len(result.Documents) != 100 || result.World.Revision != pin || result.Documents[0].Id != fmt.Sprintf("app-%06d", i*100) {
					failures <- fmt.Errorf("reader %d inconsistent at page %d", reader, i)
					return
				}
				query.Cursor = result.NextCursor
			}
		})
	}
	start = time.Now()
	write([]*pb.Change{tile("app-200000", "app", "c")})
	mutation := time.Since(start)
	wg.Wait()
	close(failures)
	for err := range failures {
		require.NoError(b, err)
	}
	slices.Sort(times)
	b.Logf("4 readers × 100 consecutive 100-item pages with one concurrent mutation. p50=%s p95=%s p99=%s max=%s mutation=%s", times[199], times[379], times[395], times[399], mutation)
	b.ResetTimer()
	for range b.N {
		result, err := service.LoadWorld(ctx, &pb.LoadWorldRequest{WorldId: id, Kind: "tile", Id: "app-199999"})
		require.NoError(b, err)
		require.Len(b, result.Documents, 1)
	}
}
