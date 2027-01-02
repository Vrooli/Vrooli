package atlas

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"tech-tree-designer/internal/ontology"
	"tech-tree-designer/internal/planning"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func fixture(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(t.Context(), db,
		database.SchemaProviderFunc(ontology.Schema),
		database.SchemaProviderFunc(planning.Schema),
		database.SchemaProviderFunc(Schema)))
	return NewService(db), db
}

func newWorld(t *testing.T, s *Service, key string) string {
	t.Helper()
	resp, err := s.CreateWorld(t.Context(), &pb.CreateWorldRequest{Name: key, RequestId: key})
	require.NoError(t, err)
	return resp.World.Id
}

func load(t *testing.T, s *Service, req *pb.LoadWorldRequest) *pb.LoadWorldResponse {
	t.Helper()
	page, err := s.LoadWorld(t.Context(), req)
	require.NoError(t, err)
	return page
}

func edit(kind, id, raw string) *pb.Change { return &pb.Change{Kind: kind, Id: id, Json: raw} }
func remove(kind, id string) *pb.Change    { return &pb.Change{Kind: kind, Id: id, Remove: true} }
func mutation(id string, expected uint32, key string, changes ...*pb.Change) *pb.CommitWorldRequest {
	return &pb.CommitWorldRequest{WorldId: id, ExpectedRevision: expected, RequestId: key, Message: "Reconsider a design assumption", Changes: changes}
}

func TestStarterWorldsAndMacroSeed(t *testing.T) {
	s, db := fixture(t)
	ctx := t.Context()
	require.NoError(t, s.Initialize(ctx))
	require.NoError(t, s.Initialize(ctx))
	list, err := s.ListWorlds(ctx, &pb.ListWorldsRequest{})
	require.NoError(t, err)
	require.Len(t, list.Worlds, 3)
	require.Equal(t, "learning", list.Worlds[0].Id)
	require.Equal(t, "atlas", list.Worlds[2].Id)
	require.Equal(t, uint32(3), load(t, s, &pb.LoadWorldRequest{WorldId: "atlas", Kind: "tile", Parent: proto.String("")}).Total)
	learning := load(t, s, &pb.LoadWorldRequest{WorldId: "learning", Kind: "tile", Limit: 500})
	require.Equal(t, uint32(164), learning.Total)
	kinds := map[string]int{}
	for _, tile := range learning.Documents {
		var data struct{ ID, Name, Kind, Source string }
		require.NoError(t, json.Unmarshal([]byte(tile.Json), &data))
		require.Equal(t, tile.Id, data.ID)
		require.NotEmpty(t, data.Source)
		kinds[data.Kind]++
	}
	require.Equal(t, 100, kinds["app"])
	require.Equal(t, uint32(3), load(t, s, &pb.LoadWorldRequest{WorldId: "learning", Target: "seat-handoff"}).Total)
	require.Equal(t, uint32(10), load(t, s, &pb.LoadWorldRequest{WorldId: "learning", Kind: "release"}).Total)
	require.Equal(t, uint32(24), load(t, s, &pb.LoadWorldRequest{WorldId: "repository", Parent: proto.String("")}).Total)
	require.Equal(t, uint32(233), load(t, s, &pb.LoadWorldRequest{WorldId: "repository", Kind: "tile"}).Total)
	require.Equal(t, uint32(244), load(t, s, &pb.LoadWorldRequest{WorldId: "repository", Kind: "edge"}).Total)
	var legacy int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM capability").Scan(&legacy))
	require.Zero(t, legacy, "macro fallback never writes to legacy ontology")
	_, err = s.CommitWorld(ctx, mutation("learning", 1, "edit", edit("thought", "x", `{"id":"x","body":"saved"}`)))
	require.NoError(t, err)
	require.NoError(t, NewService(db).Initialize(ctx))
	require.Equal(t, uint32(2), load(t, s, &pb.LoadWorldRequest{WorldId: "learning", Id: "x"}).World.Revision)
}

func TestOntologySnapshotPreservesIDsNotesAndSourceBytes(t *testing.T) {
	s, db := fixture(t)
	ctx := t.Context()
	_, err := db.Exec(`INSERT INTO capability VALUES
       ('from','a','Starting point','Local description','SECTOR',NULL,1,1.5,'2026-12-01T00:00:00Z','2026-12-02T00:00:00Z'),
       ('to','b','Next','Unchanged','COMPONENT','from',3,1,'2026-12-01T00:00:00Z','2026-12-02T00:00:00Z');
       INSERT INTO capability_edge VALUES ('from','to','REQUIRES'),('from','to','PROGRESSION');
       INSERT INTO fulfillment VALUES ('to','web-console','Recorded before field verification','2026-12-01T00:00:00Z');
       INSERT INTO coverage_exclusion VALUES ('x','Private scope','2026-12-01T00:00:00Z');
       INSERT INTO planned_scenario VALUES ('later','Later','','','experimental','2026-12-01T00:00:00Z','2026-12-01T00:00:00Z');
       INSERT INTO planned_proto_file VALUES('later','later/v1/api.proto','syntax = "proto3";  ','2026-12-01T00:00:00Z');`)
	require.NoError(t, err)
	require.NoError(t, s.Initialize(ctx))
	result := load(t, s, &pb.LoadWorldRequest{WorldId: "repository"})
	require.Len(t, result.Documents, 6)
	tile := load(t, s, &pb.LoadWorldRequest{WorldId: "repository", Parent: proto.String("from")}).Documents[0]
	require.Equal(t, "to", tile.Id)
	require.Contains(t, tile.Json, `"legacyKind":"COMPONENT"`)
	links := load(t, s, &pb.LoadWorldRequest{WorldId: "repository", Target: "to"})
	require.Len(t, links.Documents, 1)
	require.Contains(t, links.Documents[0].Json, "Recorded before field verification")
	require.Contains(t, links.Documents[0].Json, `"status":"proposed"`)
	require.Equal(t, uint32(2), load(t, s, &pb.LoadWorldRequest{WorldId: "repository", Kind: "edge"}).Total)
	require.Equal(t, uint32(1), load(t, s, &pb.LoadWorldRequest{WorldId: "repository", Kind: "exclusion", Query: "private scope"}).Total)

	_, err = s.CommitWorld(ctx, mutation("repository", 1, "change", edit("tile", "to", strings.Replace(tile.Json, "Next", "Different", 1))))
	require.NoError(t, err)
	var name, text string
	require.NoError(t, db.QueryRow("SELECT name FROM capability WHERE id='to'").Scan(&name))
	require.Equal(t, "Next", name)
	require.NoError(t, db.QueryRow("SELECT text FROM planned_proto_file WHERE planned_slug='later'").Scan(&text))
	require.Equal(t, `syntax = "proto3";  `, text)
	_, err = db.Exec("UPDATE capability SET name='New source name' WHERE id='to'")
	require.NoError(t, err)
	imported, err := s.CreateWorld(ctx, &pb.CreateWorldRequest{Name: "Fresh", RequestId: "snapshot", ImportOntology: true})
	require.NoError(t, err)
	require.Contains(t, load(t, s, &pb.LoadWorldRequest{WorldId: imported.World.Id, Id: "to"}).Documents[0].Json, "New source name")
	require.Contains(t, load(t, s, &pb.LoadWorldRequest{WorldId: "repository", Id: "to"}).Documents[0].Json, "Different")
}

func TestAtomicReceiptReplayAndPinnedFork(t *testing.T) {
	s, db := fixture(t)
	ctx := t.Context()
	id := newWorld(t, s, "first")
	raw := `{ "id":"a", "note":"first", "exact":9007199254740993 }`
	r := mutation(id, 1, "one", edit("evidence", "a", raw), edit("decision", "a", `{"id":"a","basis":"first"}`))
	missing, err := s.LookupCommit(ctx, r)
	require.NoError(t, err)
	require.Nil(t, missing)
	first, err := s.CommitWorld(ctx, r)
	require.NoError(t, err)
	require.Equal(t, uint32(2), first.World.Revision)
	require.Equal(t, uint32(2), first.Commit.Changed)
	_, err = s.CommitWorld(ctx, mutation(id, 2, "two", edit("evidence", "a", `{"id":"a","note":"second"}`), remove("decision", "a")))
	require.NoError(t, err)
	replay, err := NewService(db).CommitWorld(ctx, r)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.True(t, proto.Equal(first.World, replay.World))
	require.True(t, proto.Equal(first.Commit, replay.Commit))
	found, err := s.LookupCommit(ctx, r)
	require.NoError(t, err)
	require.True(t, proto.Equal(first.Commit, found))
	r.Message = "conflicting content"
	_, err = s.CommitWorld(ctx, r)
	require.ErrorIs(t, err, ErrConflict)
	_, err = s.LookupCommit(ctx, r)
	require.ErrorIs(t, err, ErrConflict)
	_, err = s.CommitWorld(ctx, mutation(id, 2, "stale", remove("evidence", "a")))
	require.ErrorIs(t, err, ErrConflict)

	fork := &pb.CreateWorldRequest{Name: "Second", RequestId: "second", SourceWorldId: id, SourceRevision: 2}
	child, err := s.CreateWorld(ctx, fork)
	require.NoError(t, err)
	require.Equal(t, id, child.World.SourceWorldId)
	require.Equal(t, uint32(2), child.World.SourceRevision)
	require.Equal(t, uint32(1), child.World.Revision)
	var bodies int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM atlas_body").Scan(&bodies))
	require.Equal(t, 3, bodies, "fork must reuse immutable payloads")
	original := load(t, s, &pb.LoadWorldRequest{WorldId: child.World.Id, Kind: "evidence"})
	require.Equal(t, raw, original.Documents[0].Json)
	require.Equal(t, uint32(1), original.Documents[0].Revision)
	require.Equal(t, uint32(3), load(t, s, &pb.LoadWorldRequest{WorldId: id, Kind: "evidence"}).Documents[0].Revision)
	old := load(t, s, &pb.LoadWorldRequest{WorldId: id, Revision: 2, Kind: "evidence"})
	require.Equal(t, raw, old.Documents[0].Json)
	require.Equal(t, uint32(2), old.Documents[0].Revision)
	_, err = s.CommitWorld(ctx, mutation(child.World.Id, 1, "edit", remove("evidence", "a")))
	require.NoError(t, err)
	again, err := s.CreateWorld(ctx, fork)
	require.NoError(t, err)
	require.True(t, again.Replayed)
	require.True(t, proto.Equal(child.World, again.World))
	fork.Name = "Modified replay"
	_, err = s.CreateWorld(ctx, fork)
	require.ErrorIs(t, err, ErrConflict)
	fork.RequestId = "another"
	fork.SourceRevision = 0
	_, err = s.CreateWorld(ctx, fork)
	require.ErrorIs(t, err, ErrInvalid)
	fork.SourceRevision = 4
	_, err = s.CreateWorld(ctx, fork)
	require.ErrorIs(t, err, ErrMissing)

	log, err := s.ListHistory(ctx, &pb.ListHistoryRequest{WorldId: id, Kind: "decision", Id: "a"})
	require.NoError(t, err)
	require.Len(t, log.Commits, 2)
	require.Equal(t, uint32(3), log.Commits[0].Revision, "removal must stay discoverable")
	require.Equal(t, uint32(2), log.Commits[1].Revision)
}

func TestFailureRollsBackAllEditsAndDoesNotConsumeRequestKey(t *testing.T) {
	s, db := fixture(t)
	ctx := t.Context()
	id := newWorld(t, s, "design")
	sector := edit("tile", "s", `{"id":"s","kind":"sector","parent":"","name":"Top"}`)
	child := edit("tile", "d", `{"id":"d","kind":"domain","parent":"s","name":"Domain"}`)
	_, err := s.CommitWorld(ctx, mutation(id, 1, "start", child, sector))
	require.NoError(t, err, "batch order does not determine referential integrity")
	valid := edit("tile", "s", strings.Replace(sector.Json, "Top", "Changed", 1))
	for _, bad := range []*pb.Change{
		nil, valid, remove("tile", "missing"), remove("tile", "d-never-existed"),
		edit("tile", "d", `{"id":"d","kind":"domain","parent":"d","name":"Loop"}`),
		edit("tile", "d", `{"id":"d","kind":"capability","parent":"s","name":"Skip"}`),
		edit("tile", "d", `{"id":"d","kind":"domain","parent":"absent","name":"Lost"}`),
		edit("tile", "d", `{"id":"d","kind":"domain","parent":"s","name":"D","locked":"false"}`),
		edit("tile", "d", `{"id":"d","kind":"domain","parent":"s","name":"D","generatedBy":[]}`),
		edit("tile", "d", `{"id":"d","kind":"domain","parent":"s","name":"D","checks":[false]}`),
		edit("tile", "d", `{"id":"d","kind":"domain","parent":"s","name":"D","checks":["`+strings.Repeat("é", 401)+`"]}`),
		edit("tile", "d", `{"id":"d","kind":"domain","parent":"s","name":"D","checks":["a","b","c","d","e","f","g","h","i"]}`),
		edit("connection", "z", `{"id":"z","target":"missing","relation":"reuse","status":"accepted","system":"x"}`),
		edit("evidence", "a", `{"id":"b"}`), edit("evidence", "a", `{"id":"b","id":"a"}`),
		edit("evidence", "a", `{"id":"a"} []`), edit("evidence", "a", `[]`), edit("evidence", "a", `null`),
		edit("market", "a", `{"id":"a","name":"Too much","paid":2,"tam":1}`),
		edit("market-link", "d", `{"id":"d","pool":"absent"}`),
	} {
		_, err = s.CommitWorld(ctx, mutation(id, 2, "retry", valid, bad))
		require.ErrorIs(t, err, ErrInvalid, "bad change %v", bad)
	}
	_, err = s.CommitWorld(ctx, mutation(id, 2, "retry", remove("tile", "s")))
	require.ErrorIs(t, err, ErrInvalid)
	_, err = s.CommitWorld(ctx, mutation(id, 2, "retry", edit("thought", "a", strings.Repeat(" ", MaxDocumentBytes+1))))
	require.ErrorIs(t, err, ErrLimit)
	var bodies int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM atlas_body").Scan(&bodies))
	require.Equal(t, 2, bodies)
	page := load(t, s, &pb.LoadWorldRequest{WorldId: id, Id: "s"})
	require.Equal(t, uint32(2), page.World.Revision)
	require.Equal(t, sector.Json, page.Documents[0].Json)
	_, err = s.CommitWorld(ctx, mutation(id, 2, "retry", remove("tile", "s"), remove("tile", "d")))
	require.NoError(t, err)
	require.Zero(t, load(t, s, &pb.LoadWorldRequest{WorldId: id}).Total)
}

func TestPinnedPagesRejectChangedQueryAndPreserveMembership(t *testing.T) {
	s, db := fixture(t)
	ctx := t.Context()
	newWorld(t, s, "A")
	id := newWorld(t, s, "B")
	directory, err := s.ListWorlds(ctx, &pb.ListWorldsRequest{Limit: 1})
	require.NoError(t, err)
	require.NotEmpty(t, directory.NextCursor)
	input := []*pb.Change{}
	for _, key := range []string{"a", "b", "c"} {
		input = append(input, edit("thought", key, fmt.Sprintf(`{"id":%q,"body":"Known"}`, key)))
	}
	_, err = s.CommitWorld(ctx, mutation(id, 1, "record", input...))
	require.NoError(t, err)
	newWorld(t, s, "C")
	directory, err = s.ListWorlds(ctx, &pb.ListWorldsRequest{Cursor: directory.NextCursor})
	require.NoError(t, err)
	require.Len(t, directory.Worlds, 1)
	require.Equal(t, uint32(1), directory.Worlds[0].Revision)
	first := load(t, s, &pb.LoadWorldRequest{WorldId: id, Kind: "thought", Query: "known", Limit: 1})
	require.Equal(t, uint32(3), first.Total)
	require.NotEmpty(t, first.NextCursor)
	_, err = s.CommitWorld(ctx, mutation(id, 2, "later", remove("thought", "b"), edit("thought", "c", `{"id":"c","body":"changed"}`)))
	require.NoError(t, err)
	second := load(t, NewService(db), &pb.LoadWorldRequest{WorldId: id, Kind: "thought", Query: "known", Cursor: first.NextCursor})
	require.Len(t, second.Documents, 2)
	require.Equal(t, "b", second.Documents[0].Id)
	require.Equal(t, "c", second.Documents[1].Id)
	require.Empty(t, second.NextCursor)
	require.Equal(t, uint32(2), second.World.Revision)
	for _, r := range []*pb.LoadWorldRequest{
		{WorldId: id, Kind: "thought", Query: "known", Cursor: first.NextCursor + "x"},
		{WorldId: id, Kind: "thought", Query: "known", Revision: 3, Cursor: first.NextCursor},
		{WorldId: id, Kind: "thought", Query: "unknown", Cursor: first.NextCursor},
		{WorldId: id, Kind: "evidence", Query: "known", Cursor: first.NextCursor},
		{WorldId: id, Kind: "thought", Query: "known", Parent: proto.String(""), Cursor: first.NextCursor},
	} {
		_, err = s.LoadWorld(ctx, r)
		require.ErrorIs(t, err, ErrInvalid)
	}
	_, err = s.ListHistory(ctx, &pb.ListHistoryRequest{WorldId: id, Cursor: first.NextCursor})
	require.ErrorIs(t, err, ErrInvalid)
	_, err = s.LoadWorld(ctx, &pb.LoadWorldRequest{WorldId: id, Limit: 501})
	require.ErrorIs(t, err, ErrLimit)
	_, err = s.LoadWorld(ctx, &pb.LoadWorldRequest{WorldId: id, Revision: 23})
	require.ErrorIs(t, err, ErrMissing)
	history, err := s.ListHistory(ctx, &pb.ListHistoryRequest{WorldId: id, Limit: 1})
	require.NoError(t, err)
	_, err = s.CommitWorld(ctx, mutation(id, 3, "recent", remove("thought", "a")))
	require.NoError(t, err)
	older, err := s.ListHistory(ctx, &pb.ListHistoryRequest{WorldId: id, Cursor: history.NextCursor})
	require.NoError(t, err)
	require.Len(t, older.Commits, 2)
	require.Equal(t, uint32(2), older.Commits[0].Revision)
	require.Equal(t, uint32(1), older.Commits[1].Revision)
}

func TestWireBudgetAndCancellation(t *testing.T) {
	s, _ := fixture(t)
	ctx := t.Context()
	id := newWorld(t, s, "wide")
	var docs []*pb.Change
	for i := range 16 {
		key := fmt.Sprint(i)
		docs = append(docs, edit("memo", key, fmt.Sprintf(`{"id":%q,"body":%q}`, key, strings.Repeat("<&>", 40000))))
	}
	_, err := s.CommitWorld(ctx, mutation(id, 1, "add", docs...))
	require.NoError(t, err)
	query := &pb.LoadWorldRequest{WorldId: id}
	n := 0
	for {
		p := load(t, s, query)
		require.NotEmpty(t, p.Documents)
		raw, err := protojson.Marshal(p)
		require.NoError(t, err)
		require.Less(t, len(raw), 1<<20)
		n += len(p.Documents)
		if p.NextCursor == "" {
			break
		}
		query.Cursor = p.NextCursor
	}
	require.Equal(t, len(docs), n)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = s.LoadWorld(canceled, &pb.LoadWorldRequest{WorldId: id})
	require.ErrorIs(t, err, context.Canceled)
	_, err = s.CommitWorld(canceled, mutation(id, 2, "cancel", remove("memo", "0")))
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, uint32(2), load(t, s, &pb.LoadWorldRequest{WorldId: id, Id: "0"}).World.Revision)
}

func TestLiteralSearchKeepsWorldAndRevisionBoundaries(t *testing.T) {
	s, _ := fixture(t)
	ctx := t.Context()
	id, other := newWorld(t, s, "one"), newWorld(t, s, "two")
	change := edit("thought", "key", `{"id":"key","body":"Café (one OR other)"}`)
	_, err := s.CommitWorld(ctx, mutation(id, 1, "record", change))
	require.NoError(t, err)
	for _, literal := range []string{"café", "(one OR other)", `"body"`} {
		require.Equal(t, uint32(1), load(t, s, &pb.LoadWorldRequest{WorldId: id, Query: literal}).Total, literal)
		require.Zero(t, load(t, s, &pb.LoadWorldRequest{WorldId: other, Query: literal}).Total)
	}
	require.Zero(t, load(t, s, &pb.LoadWorldRequest{WorldId: id, Query: `" OR "key`}).Total)
	_, err = s.CommitWorld(ctx, mutation(id, 2, "delete", remove("thought", "key")))
	require.NoError(t, err)
	require.Zero(t, load(t, s, &pb.LoadWorldRequest{WorldId: id, Query: "other"}).Total)
	require.Equal(t, uint32(1), load(t, s, &pb.LoadWorldRequest{WorldId: id, Revision: 2, Query: "other"}).Total)
}

func TestConcurrentWriters(t *testing.T) {
	for _, same := range []bool{false, true} {
		t.Run(fmt.Sprintf("identical=%t", same), func(t *testing.T) {
			s, db := fixture(t)
			db.SetMaxOpenConns(4)
			id := newWorld(t, s, "competition")
			ctx := t.Context()
			var wg sync.WaitGroup
			results := make(chan error, 8)
			for i := range 8 {
				wg.Go(func() {
					key := fmt.Sprint(i)
					if same {
						key = "same"
					}
					_, err := s.CommitWorld(ctx, mutation(id, 1, key, edit("thought", "a", `{"id":"a"}`)))
					results <- err
				})
			}
			wg.Wait()
			close(results)
			successes := 0
			for err := range results {
				if err == nil {
					successes++
				} else if !errors.Is(err, ErrConflict) {
					t.Fatal(err)
				}
			}
			if same {
				require.Equal(t, 8, successes)
			} else {
				require.Equal(t, 1, successes)
			}
			require.Equal(t, uint32(2), load(t, s, &pb.LoadWorldRequest{WorldId: id}).World.Revision)
		})
	}
}

func TestMarketDependenciesRejectImpossibleRecipes(t *testing.T) {
	s, _ := fixture(t)
	ctx := t.Context()
	require.NoError(t, s.Initialize(ctx))
	r := load(t, s, &pb.LoadWorldRequest{WorldId: "learning", Kind: "release", Id: "lease-broker"}).Documents[0]
	changed := func(changes map[string]any) *pb.Change {
		var data map[string]any
		require.NoError(t, json.Unmarshal([]byte(r.Json), &data))
		for field, value := range changes {
			data[field] = value
		}
		raw, err := json.Marshal(data)
		require.NoError(t, err)
		return edit("release", r.Id, string(raw))
	}
	for _, bad := range []*pb.Change{
		remove("release", "lease-broker"),
		remove("market", "market-seat-access"),
		remove("tile", "lease-broker"),
		changed(map[string]any{"deps": []string{"turn-queue"}}),
		changed(map[string]any{"cost": -1}),
		changed(map[string]any{"costUnknown": "true", "cost": 0}),
		changed(map[string]any{"costUnknown": true, "cost": 1}),
	} {
		_, err := s.CommitWorld(ctx, mutation("learning", 1, "retry", bad))
		require.ErrorIs(t, err, ErrInvalid, "bad change %v", bad)
	}
	for i, pending := range []bool{true, false} {
		_, err := s.CommitWorld(ctx, mutation("learning", uint32(i+1), fmt.Sprint("cost-", i), changed(map[string]any{"cost": 0, "costUnknown": pending})))
		require.NoError(t, err)
	}
}

func TestOversizedOntologyRecordsDoNotBlockStartup(t *testing.T) {
	s, db := fixture(t)
	ctx := t.Context()
	// The sort by parent ID visits "child" before "middle" here.
	large := strings.Repeat("x", MaxDocumentBytes+1)
	_, err := db.Exec(`INSERT INTO capability VALUES
		('z','z','Top','','SECTOR',NULL,0,1,'2026-12-01T00:00:00Z','2026-12-01T00:00:00Z'),
		('middle','middle','Oversized',?,'COMPONENT','z',0,1,'2026-12-01T00:00:00Z','2026-12-01T00:00:00Z'),
		('child','child','Child','','COMPONENT','middle',0,1,'2026-12-01T00:00:00Z','2026-12-01T00:00:00Z')`, large)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO capability_edge VALUES ('middle','child','REQUIRES');
		INSERT INTO fulfillment VALUES ('child','agent-manager','External','2026-12-01T00:00:00Z');`)
	require.NoError(t, err)
	require.NoError(t, s.Initialize(ctx))
	for kind, count := range map[string]uint32{"tile": 1, "quarantine-tile": 2, "quarantine-connection": 1, "quarantine-edge": 1} {
		require.Equal(t, count, load(t, s, &pb.LoadWorldRequest{WorldId: "repository", Kind: kind}).Total, kind)
	}
	var text string
	require.NoError(t, db.QueryRow(`SELECT description FROM capability WHERE id='middle'`).Scan(&text))
	require.Equal(t, large, text)
}
