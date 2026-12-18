package aisearch

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	search "github.com/vrooli/ai-go/search"
)

type generationFixtureSource struct {
	calls            int
	docsByCall       [][]search.SourceDoc
	exclusionsByCall [][]SourceExclusion
	err              error
}

func (s *generationFixtureSource) load() ([]search.SourceDoc, []SourceExclusion, error) {
	s.calls++
	if s.err != nil {
		return nil, nil, s.err
	}
	idx := s.calls - 1
	callIndex := idx
	if idx >= len(s.docsByCall) {
		idx = len(s.docsByCall) - 1
	}
	if idx < 0 {
		return nil, nil, nil
	}
	var exclusions []SourceExclusion
	if callIndex < len(s.exclusionsByCall) {
		exclusions = s.exclusionsByCall[callIndex]
	}
	return s.docsByCall[idx], exclusions, nil
}

func (s *generationFixtureSource) LoadAll(context.Context) ([]search.SourceDoc, error) {
	docs, _, err := s.load()
	return docs, err
}

func (s *generationFixtureSource) LoadSnapshot(context.Context) ([]search.SourceDoc, []SourceExclusion, error) {
	return s.load()
}

type generationFixtureCatalog struct {
	records []search.GenerationRecord
	err     error
}

func (c *generationFixtureCatalog) ListGenerationRecords(_ context.Context, namespace, alias string) ([]search.GenerationRecord, error) {
	if c.err != nil {
		return nil, c.err
	}
	var found []search.GenerationRecord
	for _, r := range c.records {
		if r.Metadata.Namespace == namespace && r.Metadata.Alias == alias {
			found = append(found, r)
		}
	}
	return found, nil
}
func (c *generationFixtureCatalog) SaveGenerationRecord(_ context.Context, r search.GenerationRecord) error {
	for n := range c.records {
		if c.records[n].Metadata.ID == r.Metadata.ID {
			c.records[n] = r
			return nil
		}
	}
	c.records = append(c.records, r)
	return nil
}
func (c *generationFixtureCatalog) activate(metadata search.GenerationMetadata) {
	if metadata.SourceExclusionDigest == "" {
		metadata.SourceExclusionDigest = snapshotExclusionDigest(nil)
	}
	for n := range c.records {
		if c.records[n].State == search.GenerationStateActive {
			c.records[n].State = search.GenerationStateRetired
		}
	}
	c.records = append(c.records, search.GenerationRecord{Metadata: metadata, CollectionName: "collection-" + metadata.ID, State: search.GenerationStateActive})
}

type generationFixtureInventory struct {
	values               map[string]map[string]string
	exclusions           map[string][]SourceExclusion
	saveErr              error
	savedBeforePromotion bool
	catalog              *generationFixtureCatalog
}

func (s *generationFixtureInventory) LoadGenerationSourceExclusions(_ context.Context, id string) ([]SourceExclusion, error) {
	return cloneExclusions(s.exclusions[id]), nil
}

func (s *generationFixtureInventory) SaveGenerationSourceExclusions(_ context.Context, id string, exclusions []SourceExclusion) error {
	if s.exclusions == nil {
		s.exclusions = map[string][]SourceExclusion{}
	}
	if existing, ok := s.exclusions[id]; ok && !reflect.DeepEqual(existing, exclusions) {
		return fmt.Errorf("source exclusions for generation %q are immutable", id)
	}
	s.exclusions[id] = cloneExclusions(exclusions)
	return nil
}

func (s *generationFixtureInventory) LoadGenerationSourceInventory(_ context.Context, id string) (map[string]string, error) {
	copy := map[string]string{}
	for k, v := range s.values[id] {
		copy[k] = v
	}
	return copy, nil
}
func (s *generationFixtureInventory) SaveGenerationSourceInventory(_ context.Context, id string, inventory map[string]string) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	for _, r := range s.catalog.records {
		if r.Metadata.ID == id && r.State == search.GenerationStateActive {
			s.savedBeforePromotion = false
		}
	}
	if s.savedBeforePromotion || len(s.values) == 0 {
		s.savedBeforePromotion = true
	}
	copy := map[string]string{}
	for k, v := range inventory {
		copy[k] = v
	}
	s.values[id] = copy
	return nil
}

type generationFixtureStore struct {
	active            map[string]string
	candidate         map[string]map[string]string
	candidateMetadata map[string]search.GenerationMetadata
	validationCount   int
	rolledBack        []string
	promoted          []string
	failValidate      error
	catalog           *generationFixtureCatalog
}

func (s *generationFixtureStore) BeginGeneration(_ context.Context, metadata search.GenerationMetadata) error {
	candidate := map[string]string{}
	if !metadata.Full {
		for id, hash := range s.active {
			candidate[id] = hash
		}
	}
	s.candidate[metadata.ID] = candidate
	if s.candidateMetadata == nil {
		s.candidateMetadata = map[string]search.GenerationMetadata{}
	}
	s.candidateMetadata[metadata.ID] = metadata
	return nil
}
func (s *generationFixtureStore) LookupActiveSources(_ context.Context, ids []string) (map[string]search.StoredSourceState, error) {
	out := map[string]search.StoredSourceState{}
	for _, id := range ids {
		if hash, ok := s.active[id]; ok {
			out[id] = search.StoredSourceState{SourceHash: hash, Model: "embed-model", ChunkPolicy: "markdown-contextual-v1"}
		}
	}
	return out, nil
}
func (s *generationFixtureStore) StageSource(_ context.Context, gen string, write search.GenerationSourceWrite) error {
	s.candidate[gen][write.SourceID] = write.SourceHash
	return nil
}
func (s *generationFixtureStore) StageDelete(_ context.Context, gen, id string) error {
	delete(s.candidate[gen], id)
	return nil
}
func (s *generationFixtureStore) ValidateGeneration(_ context.Context, gen string) (search.GenerationValidation, error) {
	if s.failValidate != nil {
		return search.GenerationValidation{}, s.failValidate
	}
	sourceCount := len(s.candidate[gen])
	if s.validationCount > 0 {
		sourceCount = s.validationCount
	}
	return search.GenerationValidation{SourceCount: sourceCount, PointCount: len(s.candidate[gen]), Valid: true}, nil
}
func (s *generationFixtureStore) PromoteGeneration(_ context.Context, gen string) error {
	s.active = s.candidate[gen]
	s.promoted = append(s.promoted, gen)
	metadata := s.candidateMetadata[gen]
	metadata.SourceDigest = inventoryDigest(s.active)
	s.catalog.activate(metadata)
	return nil
}
func (s *generationFixtureStore) RollbackGeneration(_ context.Context, gen string) error {
	delete(s.candidate, gen)
	s.rolledBack = append(s.rolledBack, gen)
	return nil
}
func (s *generationFixtureStore) CleanupGenerations(context.Context, int) error { return nil }

func newGenerationIndexerFixture(t *testing.T, docs [][]search.SourceDoc, catalog *generationFixtureCatalog, store *generationFixtureStore, inventory *generationFixtureInventory) (*GenerationIndexer, *generationFixtureSource) {
	t.Helper()
	source := &generationFixtureSource{docsByCall: docs}
	inventory.catalog = catalog
	if inventory.values == nil {
		inventory.values = map[string]map[string]string{}
	}
	if store.candidate == nil {
		store.candidate = map[string]map[string]string{}
	}
	store.catalog = catalog
	indexer, err := NewGenerationIndexer(GenerationIndexerOptions{
		Embedder: generationFixtureEmbedder{}, Store: store, Catalog: catalog, Inventory: inventory, Source: source,
		Embedding: search.EmbeddingPolicy{Model: "embed-model", Dimensions: 3, Role: "embedding.default"},
		Metadata:  search.GenerationMetadata{Owner: "knowledge-observatory", Namespace: "owner_docs", Alias: "owner_docs"},
		Clock:     func() time.Time { return time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC) }, NewGenerationID: func() string { return fmt.Sprintf("g-%d", len(catalog.records)+1) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return indexer, source
}

type generationFixtureEmbedder struct{}

func (generationFixtureEmbedder) Embed(context.Context, string) ([]float64, error) {
	return []float64{1, 0, 0}, nil
}
func (generationFixtureEmbedder) Available(context.Context) bool { return true }

type blockingGenerationEmbedder struct {
	started chan struct{}
	release chan struct{}
}

func (e *blockingGenerationEmbedder) Embed(ctx context.Context, _ string) ([]float64, error) {
	select {
	case <-e.started:
	default:
		close(e.started)
	}
	select {
	case <-e.release:
		return []float64{1, 0, 0}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (*blockingGenerationEmbedder) Available(context.Context) bool { return true }

func TestGenerationIndexerFirstBuildPersistsInventoryBeforePromotion(t *testing.T) {
	catalog := &generationFixtureCatalog{}
	store := &generationFixtureStore{active: map[string]string{}, candidate: map[string]map[string]string{}}
	inventory := &generationFixtureInventory{savedBeforePromotion: true, values: map[string]map[string]string{}, exclusions: map[string][]SourceExclusion{}}
	indexer, _ := newGenerationIndexerFixture(t, [][]search.SourceDoc{{{ID: "doc:a", ContentHash: "a1", Kind: DocKind, Body: "alpha"}}}, catalog, store, inventory)
	result, err := indexer.Reindex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Promoted || !result.Generation.Full || len(store.active) != 1 {
		t.Fatalf("unexpected first generation: %+v active=%v", result, store.active)
	}
	if len(inventory.values["g-1"]) != 1 || !inventory.savedBeforePromotion {
		t.Fatalf("candidate inventory missing/not pre-promotion: %#v", inventory.values)
	}
	if result.Generation.SourceExclusionDigest != snapshotExclusionDigest(nil) || result.Generation.ExcludedSourceCount != 0 {
		t.Fatalf("generation coverage metadata missing: %+v", result.Generation)
	}
	if status := indexer.Status(); status.State != "active" || status.SourceCount != 1 || status.SourceDigest == "" {
		t.Fatalf("bad bounded status: %+v", status)
	}
}

func TestGenerationIndexerStatusUsesSealedSnapshotSourceCount(t *testing.T) {
	docs := []search.SourceDoc{
		{ID: "doc:a", ContentHash: "a1", Kind: DocKind, Body: "alpha"},
		{ID: "doc:b", ContentHash: "b1", Kind: DocKind, Body: "beta"},
	}
	catalog := &generationFixtureCatalog{}
	store := &generationFixtureStore{active: map[string]string{}, validationCount: 1}
	inventory := &generationFixtureInventory{savedBeforePromotion: true}
	indexer, _ := newGenerationIndexerFixture(t, [][]search.SourceDoc{docs}, catalog, store, inventory)

	result, err := indexer.Reindex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Validation.SourceCount != 1 {
		t.Fatalf("fixture should simulate one source with no indexed vectors: %+v", result.Validation)
	}
	if result.Generation.SourceCount != 2 {
		t.Fatalf("sealed generation source count = %d, want 2", result.Generation.SourceCount)
	}
	if got := indexer.Status().SourceCount; got != 2 {
		t.Fatalf("status source_count = %d, want sealed snapshot count 2", got)
	}
}

func TestGenerationIndexerRunningStatusPublishesCandidateIdentity(t *testing.T) {
	catalog := &generationFixtureCatalog{}
	store := &generationFixtureStore{active: map[string]string{}, candidate: map[string]map[string]string{}}
	inventory := &generationFixtureInventory{savedBeforePromotion: true, values: map[string]map[string]string{}, exclusions: map[string][]SourceExclusion{}}
	store.catalog = catalog
	inventory.catalog = catalog
	embedder := &blockingGenerationEmbedder{started: make(chan struct{}), release: make(chan struct{})}
	source := &generationFixtureSource{docsByCall: [][]search.SourceDoc{{{ID: "doc:a", ContentHash: "a1", Kind: DocKind, Body: "alpha"}}}}
	indexer, err := NewGenerationIndexer(GenerationIndexerOptions{
		Embedder: embedder, Store: store, Catalog: catalog, Inventory: inventory, Source: source,
		Embedding:       search.EmbeddingPolicy{Model: "embed-model", Dimensions: 3, Role: "embedding.default"},
		Metadata:        search.GenerationMetadata{Owner: "knowledge-observatory", Namespace: "owner_docs", Alias: "owner_docs"},
		NewGenerationID: func() string { return "g-live" },
	})
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		result *search.StreamingResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := indexer.Reindex(context.Background())
		done <- outcome{result: result, err: err}
	}()

	select {
	case <-embedder.started:
	case <-time.After(2 * time.Second):
		t.Fatal("embedding did not reach the blocked candidate stage")
	}
	status := indexer.Status()
	if status.State != "running" || status.Stage != "begin_generation" || status.GenerationID != "g-live" || status.SourceCount != 1 || status.SourceDigest == "" {
		t.Fatalf("running status omitted candidate identity or sealed coverage: %+v", status)
	}
	close(embedder.release)
	select {
	case result := <-done:
		if result.err != nil || result.result == nil || !result.result.Promoted {
			t.Fatalf("generation run failed after releasing embedder: result=%+v err=%v", result.result, result.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("generation run did not finish after releasing embedder")
	}
}

func TestGenerationIndexerChangedExclusionsPromotesCoverageOnlyGeneration(t *testing.T) {
	doc := search.SourceDoc{ID: "doc:a", ContentHash: "a1", Kind: DocKind, Body: "alpha"}
	firstExclusion := SourceExclusion{Scenario: "fixture", Path: "docs/old.md", Maturity: "retired", Reason: "declared_maturity"}
	secondExclusion := SourceExclusion{Scenario: "fixture", Path: "docs/next.md", Maturity: "missing", Reason: "declared_maturity"}
	catalog := &generationFixtureCatalog{}
	store := &generationFixtureStore{active: map[string]string{}}
	inventory := &generationFixtureInventory{savedBeforePromotion: true}
	indexer, source := newGenerationIndexerFixture(t, [][]search.SourceDoc{{doc}}, catalog, store, inventory)
	source.exclusionsByCall = [][]SourceExclusion{{firstExclusion}, {firstExclusion}, {secondExclusion}, {secondExclusion}}
	first, err := indexer.Reindex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !first.Promoted || first.Generation.SourceExclusionDigest != snapshotExclusionDigest([]SourceExclusion{firstExclusion}) {
		t.Fatalf("first exclusion generation was not promoted: %+v", first)
	}
	second, err := indexer.Reindex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !second.Promoted || second.Generation.ID == first.Generation.ID || second.Generation.SourceDigest != first.Generation.SourceDigest {
		t.Fatalf("changed exclusion coverage should promote a new generation without changing document digest: first=%+v second=%+v", first.Generation, second.Generation)
	}
	if second.Generation.SourceExclusionDigest != snapshotExclusionDigest([]SourceExclusion{secondExclusion}) || second.Generation.ExcludedSourceCount != 1 {
		t.Fatalf("second generation metadata lost the changed exclusion receipt: %+v", second.Generation)
	}
	if !reflect.DeepEqual(inventory.exclusions[second.Generation.ID], []SourceExclusion{secondExclusion}) {
		t.Fatalf("second generation did not persist its exclusion manifest: %v", inventory.exclusions[second.Generation.ID])
	}
	restartedIndexer, _ := newGenerationIndexerFixture(t, [][]search.SourceDoc{{doc}}, catalog, store, inventory)
	receipt, err := restartedIndexer.SourceReceipt(context.Background(), second.Generation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.CoverageState != "complete" || receipt.SourceCount != 1 || !reflect.DeepEqual(receipt.Exclusions, []SourceExclusion{secondExclusion}) {
		t.Fatalf("durable source receipt did not round-trip: %+v", receipt)
	}
	if !reflect.DeepEqual(store.active, map[string]string{"doc:a": "a1"}) {
		t.Fatalf("coverage-only promotion changed document sources: %v", store.active)
	}
}

func TestGenerationIndexerNoopsOnSameActiveDigest(t *testing.T) {
	docs := []search.SourceDoc{{ID: "doc:a", ContentHash: "a1", Kind: DocKind, Body: "alpha"}}
	catalog := &generationFixtureCatalog{}
	activeDigest := inventoryDigest(map[string]string{"doc:a": "a1"})
	catalog.activate(search.GenerationMetadata{ID: "old", Owner: "knowledge-observatory", Namespace: "owner_docs", Alias: "owner_docs", SourceDigest: activeDigest})
	store := &generationFixtureStore{active: map[string]string{"doc:a": "a1"}, catalog: catalog}
	inventory := &generationFixtureInventory{values: map[string]map[string]string{"old": {"doc:a": "a1"}}, catalog: catalog}
	indexer, _ := newGenerationIndexerFixture(t, [][]search.SourceDoc{docs}, catalog, store, inventory)
	result, err := indexer.Reindex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Promoted || len(store.promoted) != 0 || len(store.candidate) != 0 {
		t.Fatalf("same digest should no-op: %+v", result)
	}
	if status := indexer.Status(); status.State != "noop" || status.Changed != 0 {
		t.Fatalf("bad no-op status: %+v", status)
	}
}

func TestGenerationIndexerPlanReportsSafeSourceDelta(t *testing.T) {
	catalog := &generationFixtureCatalog{}
	old := map[string]string{"doc:a": "a1", "doc:b": "b1"}
	catalog.activate(search.GenerationMetadata{ID: "old", Owner: "knowledge-observatory", Namespace: "owner_docs", Alias: "owner_docs", SourceDigest: inventoryDigest(old)})
	store := &generationFixtureStore{active: old, catalog: catalog}
	inventory := &generationFixtureInventory{values: map[string]map[string]string{"old": old}, catalog: catalog}
	docs := []search.SourceDoc{{ID: "doc:a", ContentHash: "a2", Kind: DocKind, Body: "changed"}, {ID: "doc:c", ContentHash: "c1", Kind: DocKind, Body: "new"}}
	indexer, _ := newGenerationIndexerFixture(t, [][]search.SourceDoc{docs}, catalog, store, inventory)
	plan, err := indexer.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if plan.Full || plan.Noop || plan.GenerationID != "old" || plan.SourceCount != 2 || plan.Changed != 2 || plan.Deleted != 1 || plan.SourceDigest == "" {
		t.Fatalf("unexpected source delta plan: %+v", plan)
	}
}

func TestGenerationIndexerChangedAndDeletedSourcesUseSafeDelta(t *testing.T) {
	catalog := &generationFixtureCatalog{}
	old := map[string]string{"doc:a": "a1", "doc:b": "b1"}
	digest := inventoryDigest(old)
	catalog.activate(search.GenerationMetadata{ID: "old", Owner: "knowledge-observatory", Namespace: "owner_docs", Alias: "owner_docs", SourceDigest: digest})
	store := &generationFixtureStore{active: map[string]string{"doc:a": "a1", "doc:b": "b1"}, catalog: catalog}
	inventory := &generationFixtureInventory{values: map[string]map[string]string{"old": old}, catalog: catalog}
	docs := []search.SourceDoc{{ID: "doc:a", ContentHash: "a2", Kind: DocKind, Body: "changed"}, {ID: "doc:c", ContentHash: "c1", Kind: DocKind, Body: "new"}}
	indexer, _ := newGenerationIndexerFixture(t, [][]search.SourceDoc{docs}, catalog, store, inventory)
	result, err := indexer.Reindex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"doc:a": "a2", "doc:c": "c1"}
	if result.Generation.Full || !reflect.DeepEqual(store.active, want) || result.Deleted != 1 {
		t.Fatalf("delta lost/retained sources: result=%+v active=%v", result, store.active)
	}
	if status := indexer.Status(); status.Changed != 2 || status.Deleted != 1 || status.SourceCount != 2 {
		t.Fatalf("bad delta status: %+v", status)
	}
}

func TestGenerationIndexerPrePromotionDriftRollsBack(t *testing.T) {
	catalog := &generationFixtureCatalog{}
	old := map[string]string{"doc:a": "a1"}
	catalog.activate(search.GenerationMetadata{ID: "old", Owner: "knowledge-observatory", Namespace: "owner_docs", Alias: "owner_docs", SourceDigest: inventoryDigest(old)})
	store := &generationFixtureStore{active: map[string]string{"doc:a": "a1"}, catalog: catalog}
	inventory := &generationFixtureInventory{values: map[string]map[string]string{"old": old}, catalog: catalog}
	first := []search.SourceDoc{{ID: "doc:a", ContentHash: "a2", Kind: DocKind, Body: "first"}}
	second := []search.SourceDoc{{ID: "doc:a", ContentHash: "a3", Kind: DocKind, Body: "drift"}}
	indexer, _ := newGenerationIndexerFixture(t, [][]search.SourceDoc{first, second}, catalog, store, inventory)
	_, err := indexer.Reindex(context.Background())
	if err == nil {
		t.Fatal("source drift did not abort")
	}
	if !reflect.DeepEqual(store.active, old) || len(store.rolledBack) != 1 || len(store.promoted) != 0 {
		t.Fatalf("drift did not preserve active/rollback candidate: active=%v rollback=%v promote=%v", store.active, store.rolledBack, store.promoted)
	}
	if indexer.Status().State != "failed" {
		t.Fatalf("status did not expose failure: %+v", indexer.Status())
	}
}

func TestGenerationIndexerErrorsDoNotPromote(t *testing.T) {
	failure := errors.New("catalog unavailable")
	catalog := &generationFixtureCatalog{err: failure}
	store := &generationFixtureStore{active: map[string]string{}}
	inventory := &generationFixtureInventory{}
	indexer, _ := newGenerationIndexerFixture(t, [][]search.SourceDoc{{{ID: "doc:a", ContentHash: "a1", Kind: DocKind, Body: "alpha"}}}, catalog, store, inventory)
	if _, err := indexer.Reindex(context.Background()); !errors.Is(err, failure) {
		t.Fatalf("expected catalog error, got %v", err)
	}
	if len(store.promoted) != 0 || indexer.Status().State != "failed" || len(indexer.Status().Error) > 512 {
		t.Fatalf("error outcome/status incorrect: %+v", indexer.Status())
	}
}

func TestGenerationIndexerFallsBackToFullWhenActiveInventoryIsUnproven(t *testing.T) {
	catalog := &generationFixtureCatalog{}
	catalog.activate(search.GenerationMetadata{ID: "old", Owner: "knowledge-observatory", Namespace: "owner_docs", Alias: "owner_docs", SourceDigest: "missing-manifest"})
	store := &generationFixtureStore{active: map[string]string{"doc:gone": "old-hash"}, catalog: catalog}
	inventory := &generationFixtureInventory{values: map[string]map[string]string{}, catalog: catalog}
	docs := []search.SourceDoc{{ID: "doc:kept", ContentHash: "new-hash", Kind: DocKind, Body: "kept"}}
	indexer, _ := newGenerationIndexerFixture(t, [][]search.SourceDoc{docs}, catalog, store, inventory)
	result, err := indexer.Reindex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Generation.Full || !reflect.DeepEqual(store.active, map[string]string{"doc:kept": "new-hash"}) {
		t.Fatalf("unproven inventory did not trigger safe full rebuild: result=%+v active=%v", result, store.active)
	}
}

type generationBlockingEmbedder struct{ entered chan struct{} }

func (e generationBlockingEmbedder) Embed(ctx context.Context, _ string) ([]float64, error) {
	select {
	case e.entered <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return nil, ctx.Err()
}
func (generationBlockingEmbedder) Available(context.Context) bool { return true }

func TestGenerationIndexerCancelRollsBackAndOverlappingRunReturnsBusy(t *testing.T) {
	catalog := &generationFixtureCatalog{}
	store := &generationFixtureStore{active: map[string]string{}}
	inventory := &generationFixtureInventory{}
	indexer, _ := newGenerationIndexerFixture(t, [][]search.SourceDoc{{{ID: "doc:a", ContentHash: "a1", Kind: DocKind, Body: "alpha body large enough to be embedded"}}}, catalog, store, inventory)
	entered := make(chan struct{}, 1)
	indexer.reconciler.Embedder = generationBlockingEmbedder{entered: entered}
	finished := make(chan error, 1)
	go func() { _, err := indexer.Reindex(context.Background()); finished <- err }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("indexer did not reach embedding")
	}
	if _, err := indexer.Reindex(context.Background()); !errors.Is(err, ErrGenerationIndexBusy) {
		t.Fatalf("overlapping run should fail busy, got %v", err)
	}
	if !indexer.Cancel() {
		t.Fatal("Cancel did not find the active run")
	}
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled run returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled indexer did not stop")
	}
	if len(store.rolledBack) != 1 || len(store.promoted) != 0 {
		t.Fatalf("cancel failed to roll back: rollback=%v promoted=%v", store.rolledBack, store.promoted)
	}
	if status := indexer.Status(); status.State != "cancelled" || status.FinishedAt.IsZero() {
		t.Fatalf("cancellation status should be terminal and timestamped: %+v", status)
	}
	if indexer.Cancel() {
		t.Fatal("Cancel reported a run after completion")
	}
}
