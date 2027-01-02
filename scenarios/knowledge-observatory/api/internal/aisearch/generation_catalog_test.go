package aisearch

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	search "github.com/vrooli/ai-go/search"
	apidb "github.com/vrooli/api-core/database"
	"knowledge-observatory/internal/dbtest"
)

func generationCatalogFixture(id string, state search.GenerationLifecycleState, created time.Time) search.GenerationRecord {
	return search.GenerationRecord{
		Metadata: search.GenerationMetadata{
			ID: id, Owner: "knowledge-observatory", Namespace: "vrooli-docs", Alias: "docs",
			CreatedAt: created, SourceDigest: "sha256:source", Model: "embedder-v3",
			EmbeddingRole: "embedding.default", EmbeddingDimensions: 768, Full: true,
		},
		CollectionName: "docs__" + id, State: state,
		Lease:  search.GenerationLease{ID: "lease-" + id, Holder: "reindexer", ExpiresAt: created.Add(time.Hour)},
		Points: 7, Bytes: 128, QdrantDiskBytes: 256, QdrantDiskBytesKnown: true,
		CleanupOutcome: "preserved", UpdatedAt: created.Add(time.Minute),
	}
}

func newTestGenerationCatalog(t *testing.T) *SQLiteGenerationCatalog {
	t.Helper()
	db := dbtest.New(t, apidb.SchemaProviderFunc(GenerationCatalogSchema))
	catalog, err := NewSQLiteGenerationCatalog(db)
	if err != nil {
		t.Fatal(err)
	}
	return catalog
}

func TestSQLiteGenerationCatalogRoundTripsFullRecordAndIsIdempotent(t *testing.T) {
	catalog := newTestGenerationCatalog(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.FixedZone("source", -5*60*60))
	want := generationCatalogFixture("g-1", search.GenerationStateCandidate, now)

	if err := catalog.SaveGenerationRecord(ctx, want); err != nil {
		t.Fatalf("save record: %v", err)
	}
	rows, err := catalog.db.QueryContext(ctx, "SELECT record_json FROM ko_qdrant_generation_catalog WHERE generation_id = ?", want.Metadata.ID)
	if err != nil {
		t.Fatal(err)
	}
	var before string
	if !rows.Next() {
		t.Fatal("saved record was not found")
	}
	if err := rows.Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}

	if err := catalog.SaveGenerationRecord(ctx, want); err != nil {
		t.Fatalf("idempotent save: %v", err)
	}
	var after string
	if err := catalog.db.QueryRowContext(ctx, "SELECT record_json FROM ko_qdrant_generation_catalog WHERE generation_id = ?", want.Metadata.ID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("idempotent save changed durable JSON\nbefore: %s\nafter:  %s", before, after)
	}

	got, err := catalog.ListGenerationRecords(ctx, "vrooli-docs", "docs")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("ListGenerationRecords returned %d records, want 1", len(got))
	}
	want.Metadata.CreatedAt = want.Metadata.CreatedAt.UTC()
	want.UpdatedAt = want.UpdatedAt.UTC()
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(got[0])
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("round-trip record mismatch\nwant: %s\ngot:  %s", wantJSON, gotJSON)
	}
}

func TestSQLiteGenerationCatalogSealsSourceCoverageMetadata(t *testing.T) {
	catalog := newTestGenerationCatalog(t)
	ctx := context.Background()
	record := generationCatalogFixture("sealed-source", search.GenerationStateCandidate, testGenerationTime())
	record.Metadata.SourceCount = 12
	record.Metadata.SourceExclusionDigest = "exclusion-digest"
	record.Metadata.ExcludedSourceCount = 3
	if err := catalog.SaveGenerationRecord(ctx, record); err != nil {
		t.Fatal(err)
	}
	mutations := []struct {
		name string
		edit func(*search.GenerationRecord)
	}{
		{"source digest", func(r *search.GenerationRecord) { r.Metadata.SourceDigest = "changed-source" }},
		{"source count", func(r *search.GenerationRecord) { r.Metadata.SourceCount++ }},
		{"exclusion digest", func(r *search.GenerationRecord) { r.Metadata.SourceExclusionDigest = "changed-exclusions" }},
		{"excluded source count", func(r *search.GenerationRecord) { r.Metadata.ExcludedSourceCount++ }},
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			changed := record
			mutation.edit(&changed)
			if err := catalog.SaveGenerationRecord(ctx, changed); err == nil {
				t.Fatal("mutating sealed source coverage metadata succeeded")
			}
		})
	}
}

func TestSQLiteGenerationCatalogEnforcesTransitionsAndOneActiveWithRollbackRecovery(t *testing.T) {
	catalog := newTestGenerationCatalog(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	previous := generationCatalogFixture("previous", search.GenerationStateRetired, now)
	candidate := generationCatalogFixture("candidate", search.GenerationStateCandidate, now.Add(time.Hour))
	if err := catalog.SaveGenerationRecord(ctx, previous); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveGenerationRecord(ctx, candidate); err != nil {
		t.Fatal(err)
	}

	previous.State = search.GenerationStateActive
	previous.UpdatedAt = now.Add(2 * time.Hour)
	if err := catalog.SaveGenerationRecord(ctx, previous); err != nil {
		t.Fatalf("rollback reactivation: %v", err)
	}
	candidate.State = search.GenerationStateActive
	candidate.UpdatedAt = now.Add(3 * time.Hour)
	if err := catalog.SaveGenerationRecord(ctx, candidate); err != nil {
		t.Fatalf("candidate promotion: %v", err)
	}
	records, err := catalog.ListGenerationRecords(ctx, "vrooli-docs", "docs")
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]search.GenerationLifecycleState{}
	active := 0
	for _, record := range records {
		states[record.Metadata.ID] = record.State
		if record.State == search.GenerationStateActive {
			active++
		}
	}
	if active != 1 || states["candidate"] != search.GenerationStateActive || states["previous"] != search.GenerationStateRetired {
		t.Fatalf("active invariant/recovery state mismatch: active=%d states=%v", active, states)
	}

	invalid := candidate
	invalid.State = search.GenerationStateDeleted
	invalid.UpdatedAt = now.Add(4 * time.Hour)
	if err := catalog.SaveGenerationRecord(ctx, invalid); err == nil {
		t.Fatal("candidate -> deleted transition unexpectedly succeeded")
	}

	changedIdentity := candidate
	changedIdentity.Metadata.Owner = "another-owner"
	changedIdentity.State = search.GenerationStateRetired
	changedIdentity.UpdatedAt = now.Add(5 * time.Hour)
	if err := catalog.SaveGenerationRecord(ctx, changedIdentity); err == nil {
		t.Fatal("generation owner mutation unexpectedly succeeded")
	}
}

func TestSQLiteGenerationCatalogRequiresRoutedDBAndFiltersByNamespaceAlias(t *testing.T) {
	if _, err := NewSQLiteGenerationCatalog(nil); err == nil {
		t.Fatal("NewSQLiteGenerationCatalog(nil) succeeded")
	}
	catalog := newTestGenerationCatalog(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := catalog.SaveGenerationRecord(ctx, generationCatalogFixture("one", search.GenerationStateCandidate, now)); err != nil {
		t.Fatal(err)
	}
	other := generationCatalogFixture("other", search.GenerationStateCandidate, now.Add(time.Second))
	other.Metadata.Namespace = "other-namespace"
	if err := catalog.SaveGenerationRecord(ctx, other); err != nil {
		t.Fatal(err)
	}
	records, err := catalog.ListGenerationRecords(ctx, "vrooli-docs", "docs")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Metadata.ID != "one" {
		t.Fatalf("namespace/alias filter returned %#v", records)
	}
	if _, err := catalog.ListGenerationRecords(ctx, " ", "docs"); err == nil {
		t.Fatal("blank namespace accepted")
	}
}

func TestSQLiteGenerationCatalogSchemaIsAdditiveAndIdempotent(t *testing.T) {
	catalog := newTestGenerationCatalog(t)
	ctx := context.Background()
	// Applying the provider twice mirrors EnsureSchemas boot behavior.
	if _, err := catalog.db.ExecContext(ctx, GenerationCatalogSchema()); err != nil {
		t.Fatalf("reapply catalog schema: %v", err)
	}
	var count int
	if err := catalog.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'ko_qdrant_generation_catalog'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("catalog table count = %d, want 1", count)
	}
}

func TestSQLiteGenerationCatalogSchemaAddsCoverageGuardToExistingDatabase(t *testing.T) {
	catalog := newTestGenerationCatalog(t)
	ctx := context.Background()
	// The original validate_update trigger already exists on deployed databases.
	// Remove only the newly versioned coverage guard to simulate that upgrade state.
	if _, err := catalog.db.ExecContext(ctx, `DROP TRIGGER IF EXISTS ko_qdrant_generation_catalog_validate_coverage_update`); err != nil {
		t.Fatal(err)
	}
	record := generationCatalogFixture("upgrade-seal", search.GenerationStateCandidate, testGenerationTime())
	record.Metadata.SourceCount = 12
	record.Metadata.SourceExclusionDigest = "exclusion-digest"
	record.Metadata.ExcludedSourceCount = 3
	if err := catalog.SaveGenerationRecord(ctx, record); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.db.ExecContext(ctx, GenerationCatalogSchema()); err != nil {
		t.Fatalf("apply upgraded catalog schema: %v", err)
	}
	record.Metadata.SourceExclusionDigest = "mutated-digest"
	if err := catalog.SaveGenerationRecord(ctx, record); err == nil {
		t.Fatal("upgraded database did not enforce immutable source coverage")
	}
}
