package aisearch

import (
	"context"
	"sync"
	"testing"
	"time"
)

type lifecycleCatalogFixture struct {
	mu       sync.Mutex
	records  map[string]GenerationRecord
	receipts map[string]GenerationCleanupReceipt
}

func newLifecycleCatalogFixture(records ...GenerationRecord) *lifecycleCatalogFixture {
	catalog := &lifecycleCatalogFixture{records: map[string]GenerationRecord{}, receipts: map[string]GenerationCleanupReceipt{}}
	for _, record := range records {
		catalog.records[record.CollectionName] = record
	}
	return catalog
}

func (c *lifecycleCatalogFixture) ListGenerationRecords(context.Context, string, string) ([]GenerationRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	result := make([]GenerationRecord, 0, len(c.records))
	for _, record := range c.records {
		result = append(result, record)
	}
	return result, nil
}

func (c *lifecycleCatalogFixture) SaveGenerationRecord(_ context.Context, record GenerationRecord) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.records[record.CollectionName] = record
	return nil
}

func (c *lifecycleCatalogFixture) LoadGenerationCleanupReceipt(_ context.Context, key string) (GenerationCleanupReceipt, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	receipt, ok := c.receipts[key]
	return receipt, ok, nil
}

func (c *lifecycleCatalogFixture) SaveGenerationCleanupReceipt(_ context.Context, receipt GenerationCleanupReceipt) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.receipts[receipt.IdempotencyKey] = receipt
	return nil
}

func TestGenerationLifecycleTransitionsAreExplicit(t *testing.T) {
	valid := [][2]GenerationLifecycleState{
		{GenerationStateBuilding, GenerationStateCandidate},
		{GenerationStateCandidate, GenerationStateActive},
		{GenerationStateActive, GenerationStateRetired},
		{GenerationStateRetired, GenerationStateExpired},
		{GenerationStateExpired, GenerationStateDeleted},
		{GenerationStateFailed, GenerationStateDeleted},
		{GenerationStateQuarantined, GenerationStateProtected},
	}
	for _, pair := range valid {
		if !ValidGenerationTransition(pair[0], pair[1]) {
			t.Errorf("transition %q -> %q should be valid", pair[0], pair[1])
		}
	}
	for _, pair := range [][2]GenerationLifecycleState{
		{GenerationStateDeleted, GenerationStateActive},
		{GenerationStateQuarantined, GenerationStateDeleted},
		{GenerationStateFailed, GenerationStateActive},
	} {
		if ValidGenerationTransition(pair[0], pair[1]) {
			t.Errorf("transition %q -> %q should be rejected", pair[0], pair[1])
		}
	}
}

func TestQdrantOwnerCleanupProtectsActiveRollbackAndLeasedGenerations(t *testing.T) {
	fake := newFakeQdrant()
	const alias = "fixture_search"
	now := time.Date(2026, 9, 9, 7, 0, 0, 0, time.UTC)
	old := now.Add(-96 * time.Hour)
	ids := []string{"gen-active", "gen-rollback", "gen-leased", "gen-expired", "gen-failed", "gen-unknown"}
	for _, id := range ids {
		fake.collections[generationCollectionName(alias, id)] = &fakeCollection{points: 1}
	}
	active := generationCollectionName(alias, "gen-active")
	fake.aliases[alias] = active
	records := []GenerationRecord{
		{Metadata: GenerationMetadata{ID: "gen-active", CreatedAt: old, Owner: "agent-manager", Namespace: alias, Alias: alias}, CollectionName: active, State: GenerationStateActive, Bytes: 123, UpdatedAt: old},
		{Metadata: GenerationMetadata{ID: "gen-rollback", CreatedAt: now.Add(-80 * time.Hour)}, CollectionName: generationCollectionName(alias, "gen-rollback"), State: GenerationStateRetired, UpdatedAt: now.Add(-80 * time.Hour)},
		{Metadata: GenerationMetadata{ID: "gen-leased", CreatedAt: old}, CollectionName: generationCollectionName(alias, "gen-leased"), State: GenerationStateRetired, Lease: GenerationLease{ID: "lease-1", ExpiresAt: now.Add(time.Hour)}, UpdatedAt: old},
		{Metadata: GenerationMetadata{ID: "gen-expired", CreatedAt: old}, CollectionName: generationCollectionName(alias, "gen-expired"), State: GenerationStateRetired, UpdatedAt: old},
		{Metadata: GenerationMetadata{ID: "gen-failed", CreatedAt: now.Add(-2 * time.Hour)}, CollectionName: generationCollectionName(alias, "gen-failed"), State: GenerationStateFailed, UpdatedAt: now.Add(-2 * time.Hour)},
	}
	catalog := newLifecycleCatalogFixture(records...)
	store, raw := newTestGenerationStore(t, fake, alias)
	raw.catalog = catalog
	raw.namespace = alias
	raw.now = func() time.Time { return now }
	policy := DefaultGenerationRetentionPolicy()
	policy.PolicyRevision = "test-v1"
	policy.KeepRollback = 1
	policy.MaxGenerationCount = 10
	inspection, err := raw.InspectGenerationLifecycle(context.Background(), policy)
	if err != nil {
		t.Fatal(err)
	}
	if inspection.LogicalBytes != 123 {
		t.Fatalf("owner total excluded active bytes: %d", inspection.LogicalBytes)
	}
	if len(inspection.Eligible) != 2 || !containsString(inspection.Eligible, generationCollectionName(alias, "gen-expired")) || !containsString(inspection.Eligible, generationCollectionName(alias, "gen-failed")) {
		t.Fatalf("eligible=%v, want expired and failed generations", inspection.Eligible)
	}
	for _, name := range []string{active, generationCollectionName(alias, "gen-rollback"), generationCollectionName(alias, "gen-leased")} {
		if !containsString(inspection.Protected, name) {
			t.Fatalf("%q should be protected: %v", name, inspection.Protected)
		}
	}
	if !containsString(inspection.Quarantined, generationCollectionName(alias, "gen-unknown")) {
		t.Fatalf("unknown collection must be quarantined: %v", inspection.Quarantined)
	}

	plan, err := raw.PreviewGenerationCleanup(context.Background(), policy, "plan-1")
	if err != nil {
		t.Fatal(err)
	}
	plan.Approved = true
	// A caller may submit a subset, but never a foreign collection or a mismatched ID.
	mismatch := plan.Candidates[0]
	mismatch.GenerationID = "gen-active"
	plan.Candidates = append([]GenerationCleanupCandidate{mismatch, {GenerationID: "foreign", CollectionName: "other_search"}}, plan.Candidates...)
	receipt, err := raw.ApplyGenerationCleanup(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(receipt.SkippedCollections) != 2 {
		t.Fatalf("skipped=%v", receipt.SkippedCollections)
	}
	if len(receipt.DeletedCollections) != 2 {
		t.Fatalf("deleted=%v, want two approved collections", receipt.DeletedCollections)
	}
	if len(fake.deletes) != 2 {
		t.Fatalf("qdrant deletes=%v, want two", fake.deletes)
	}
	for _, name := range []string{active, generationCollectionName(alias, "gen-rollback"), generationCollectionName(alias, "gen-leased"), generationCollectionName(alias, "gen-unknown")} {
		if _, ok := fake.collections[name]; !ok {
			t.Fatalf("protected/quarantined collection %q was deleted", name)
		}
	}
	second, err := raw.ApplyGenerationCleanup(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.deletes) != 2 || len(second.DeletedCollections) != 2 {
		t.Fatalf("repeated cleanup was not receipt-idempotent: deletes=%v second=%v", fake.deletes, second)
	}
	if second.IdempotencyKey != receipt.IdempotencyKey {
		t.Fatalf("receipt key changed: %q vs %q", second.IdempotencyKey, receipt.IdempotencyKey)
	}
	_ = store
}

func TestQdrantOwnerInspectionNormalizesStaleCatalogActiveState(t *testing.T) {
	fake := newFakeQdrant()
	const alias = "fixture_search"
	now := time.Date(2026, 9, 9, 7, 0, 0, 0, time.UTC)
	active := generationCollectionName(alias, "gen-new")
	stale := generationCollectionName(alias, "gen-old")
	fake.collections[active] = &fakeCollection{points: 1}
	fake.collections[stale] = &fakeCollection{points: 1}
	fake.aliases[alias] = active
	catalog := newLifecycleCatalogFixture(
		GenerationRecord{
			Metadata:       GenerationMetadata{ID: "gen-new", CreatedAt: now.Add(-time.Hour), Owner: "agent-manager", Namespace: alias, Alias: alias},
			CollectionName: active, State: GenerationStateActive, UpdatedAt: now.Add(-time.Hour),
		},
		GenerationRecord{
			Metadata:       GenerationMetadata{ID: "gen-old", CreatedAt: now.Add(-96 * time.Hour), Owner: "agent-manager", Namespace: alias, Alias: alias},
			CollectionName: stale, State: GenerationStateActive, UpdatedAt: now.Add(-96 * time.Hour),
		},
	)
	_, store := newTestGenerationStore(t, fake, alias)
	store.catalog = catalog
	store.namespace = alias
	store.now = func() time.Time { return now }
	policy := DefaultGenerationRetentionPolicy()
	policy.PolicyRevision = "test-v1"
	policy.KeepRollback = 0
	policy.MaxGenerationCount = 10

	inspection, err := store.InspectGenerationLifecycle(context.Background(), policy)
	if err != nil {
		t.Fatal(err)
	}
	if len(inspection.Generations) != 2 {
		t.Fatalf("generations=%d, want 2", len(inspection.Generations))
	}
	for _, record := range inspection.Generations {
		if record.CollectionName == stale && record.State != GenerationStateExpired {
			t.Fatalf("stale catalog state=%q, want expired after retirement normalization", record.State)
		}
	}
	if len(inspection.Eligible) != 1 || inspection.Eligible[0] != stale {
		t.Fatalf("eligible=%v, want stale collection %q", inspection.Eligible, stale)
	}
}

func TestFailedBacklogPausesCopiesUntilPhysicalCleanup(t *testing.T) {
	fake := newFakeQdrant()
	const alias = "fixture_search"
	_, s := newTestGenerationStore(t, fake, alias)
	s.maxUnfinishedCollections = 1
	active := generationCollectionName(alias, "active")
	missing := generationCollectionName(alias, "historical")
	failed := generationCollectionName(alias, "failed")
	fake.aliases[alias] = active
	for _, name := range []string{active, failed, generationCollectionName(alias, "retired"), generationCollectionName("other", "failed")} {
		fake.collections[name] = &fakeCollection{points: 1}
	}
	s.catalog = newLifecycleCatalogFixture(
		GenerationRecord{Metadata: GenerationMetadata{ID: "active"}, CollectionName: active, State: GenerationStateActive},
		GenerationRecord{Metadata: GenerationMetadata{ID: "historical"}, CollectionName: missing, State: GenerationStateFailed},
		GenerationRecord{Metadata: GenerationMetadata{ID: "failed"}, CollectionName: failed, State: GenerationStateFailed},
	)
	if err := s.BeginGeneration(context.Background(), GenerationMetadata{ID: "next", Full: true}); err == nil {
		t.Fatal("allowed new copy at limit")
	}
	if len(s.candidates) != 0 || len(fake.deletes) != 0 {
		t.Fatal("admission changed generations")
	}
	delete(fake.collections, failed)
	if err := s.checkGenerationBacklog(context.Background(), active); err != nil {
		t.Fatal(err)
	}
}

func TestCleanupChecksEveryServingAliasAtDeletion(t *testing.T) {
	fake := newFakeQdrant()
	const alias = "fixture_search"
	_, s := newTestGenerationStore(t, fake, alias)
	active := generationCollectionName(alias, "active")
	other := generationCollectionName(alias, "other")
	fake.aliases[alias] = active
	fake.aliases["retained-reader"] = other
	fake.collections[active] = &fakeCollection{points: 1}
	fake.collections[other] = &fakeCollection{points: 1}
	s.catalog = newLifecycleCatalogFixture(GenerationRecord{Metadata: GenerationMetadata{ID: "other", CreatedAt: time.Now().Add(-24 * time.Hour)}, CollectionName: other, State: GenerationStateFailed})
	ctx := context.Background()
	plan, err := s.PreviewGenerationCleanup(ctx, DefaultGenerationRetentionPolicy(), "multi")
	if err != nil || len(plan.Candidates) != 0 || !containsString(plan.Protected, other) {
		t.Fatalf("preview %+v %v", plan, err)
	}
	if err := s.deleteGenerationCollection(ctx, other, active); err == nil {
		t.Fatal("allowed deletion of another serving alias")
	}
	delete(fake.aliases, "retained-reader")
	delete(fake.aliases, alias)
	if err := s.deleteGenerationCollection(ctx, other, active); err == nil {
		t.Fatal("allowed deletion after serving alias disappeared")
	}
	if len(fake.deletes) != 0 {
		t.Fatal(fake.deletes)
	}
}

func TestCandidateAccumulationStopsNewCopiesWithoutChangingCandidates(t *testing.T) {
	const alias = "fixture_search"
	fake := newFakeQdrant()
	_, s := newTestGenerationStore(t, fake, alias)
	s.maxUnfinishedCollections = 6
	active := generationCollectionName(alias, "live")
	fake.aliases[alias] = active
	fake.collections[active] = &fakeCollection{points: 7}
	records := []GenerationRecord{}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		name := generationCollectionName(alias, id)
		fake.collections[name] = &fakeCollection{}
		records = append(records, GenerationRecord{Metadata: GenerationMetadata{ID: id, CreatedAt: time.Now()}, CollectionName: name, State: GenerationStateCandidate})
	}
	s.catalog = newLifecycleCatalogFixture(records...)
	if err := s.BeginGeneration(context.Background(), GenerationMetadata{ID: "next", Full: true}); err == nil {
		t.Fatal("created another candidate with seven already present")
	}
	if len(s.candidates) != 0 || len(fake.deletes) != 0 || len(fake.collections) != 8 || fake.aliases[alias] != active {
		t.Fatal("pausing copies changed the live alias or its candidates")
	}
	delete(fake.collections, records[6].CollectionName)
	records[5].State = GenerationStateFailed
	s.catalog = newLifecycleCatalogFixture(records...)
	if err := s.checkGenerationBacklog(context.Background(), active); err == nil {
		t.Fatal("mixed backlog did not count toward limit")
	}
	records[5].State = GenerationStateRetired
	s.catalog = newLifecycleCatalogFixture(records...)
	if err := s.checkGenerationBacklog(context.Background(), active); err != nil {
		t.Fatal(err)
	}
}
