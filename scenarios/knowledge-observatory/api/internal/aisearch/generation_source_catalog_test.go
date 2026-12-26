package aisearch

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestSQLiteGenerationSourceInventoryRoundTripsBodyFreeManifest(t *testing.T) {
	catalog := newTestGenerationCatalog(t)
	ctx := context.Background()
	record := generationCatalogFixture("inventory-gen", "candidate", testGenerationTime())
	want := map[string]string{"doc:a": "sha-a", "doc:b": "sha-b"}
	record.Metadata.SourceDigest = inventoryDigest(want)
	record.Metadata.SourceCount = len(want)
	if err := catalog.SaveGenerationRecord(ctx, record); err != nil {
		t.Fatal(err)
	}
	inventory, err := NewSQLiteGenerationSourceInventory(catalog.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := inventory.SaveGenerationSourceInventory(ctx, record.Metadata.ID, want); err != nil {
		t.Fatal(err)
	}
	got, err := inventory.LoadGenerationSourceInventory(ctx, record.Metadata.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("manifest mismatch: want=%v got=%v", want, got)
	}
	if err := inventory.SaveGenerationSourceInventory(ctx, record.Metadata.ID, want); err != nil {
		t.Fatalf("identical manifest save should be idempotent: %v", err)
	}
	if err := inventory.SaveGenerationSourceInventory(ctx, record.Metadata.ID, map[string]string{"doc:c": "sha-c"}); err == nil {
		t.Fatal("mutating an immutable generation manifest succeeded")
	}
	got, err = inventory.LoadGenerationSourceInventory(ctx, record.Metadata.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rejected manifest update changed durable data: %v", got)
	}
}

func TestSQLiteGenerationSourceExclusionsRoundTripAndRemainImmutable(t *testing.T) {
	catalog := newTestGenerationCatalog(t)
	ctx := context.Background()
	record := generationCatalogFixture("exclusion-gen", "candidate", testGenerationTime())
	want := []SourceExclusion{
		{Scenario: "example", Path: "docs/missing.md", Maturity: "missing", Reason: "declared_maturity"},
		{Scenario: "example", Path: "docs/old.md", Maturity: "retired", Reason: "declared_maturity"},
	}
	record.Metadata.SourceExclusionDigest = snapshotExclusionDigest(want)
	record.Metadata.ExcludedSourceCount = len(want)
	if err := catalog.SaveGenerationRecord(ctx, record); err != nil {
		t.Fatal(err)
	}
	inventory, err := NewSQLiteGenerationSourceInventory(catalog.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := inventory.SaveGenerationSourceExclusions(ctx, record.Metadata.ID, want); err != nil {
		t.Fatal(err)
	}
	got, err := inventory.LoadGenerationSourceExclusions(ctx, record.Metadata.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("exclusion manifest mismatch: want=%v got=%v", want, got)
	}
	if err := inventory.SaveGenerationSourceExclusions(ctx, record.Metadata.ID, want); err != nil {
		t.Fatalf("identical exclusion save should be idempotent: %v", err)
	}
	changed := []SourceExclusion{{Scenario: "example", Path: "docs/other.md", Maturity: "deferred", Reason: "declared_maturity"}}
	if err := inventory.SaveGenerationSourceExclusions(ctx, record.Metadata.ID, changed); err == nil {
		t.Fatal("mutating an immutable generation exclusion manifest succeeded")
	}
	got, err = inventory.LoadGenerationSourceExclusions(ctx, record.Metadata.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rejected exclusion update changed durable data: %v", got)
	}
}

func TestSQLiteGenerationSourceExclusionsSealAnEmptyManifest(t *testing.T) {
	catalog := newTestGenerationCatalog(t)
	ctx := context.Background()
	record := generationCatalogFixture("empty-exclusion-gen", "candidate", testGenerationTime())
	record.Metadata.SourceExclusionDigest = snapshotExclusionDigest(nil)
	if err := catalog.SaveGenerationRecord(ctx, record); err != nil {
		t.Fatal(err)
	}
	inventory, err := NewSQLiteGenerationSourceInventory(catalog.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := inventory.SaveGenerationSourceExclusions(ctx, record.Metadata.ID, nil); err != nil {
		t.Fatal(err)
	}
	changed := []SourceExclusion{{Scenario: "example", Path: "docs/new.md", Maturity: "missing", Reason: "declared_maturity"}}
	if err := inventory.SaveGenerationSourceExclusions(ctx, record.Metadata.ID, changed); err == nil {
		t.Fatal("a sealed empty exclusion manifest accepted a later non-empty manifest")
	}
}

func testGenerationTime() (value time.Time) { return time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC) }
