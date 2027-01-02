package channelmanager

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestProviderReleaseSnapshotReplaysOutcomesAndReportsEvidenceLimits(t *testing.T) {
	completedAt := time.Date(2026, 12, 1, 12, 30, 0, 0, time.UTC)
	receipts := map[string]*ReleaseReceipt{
		"completed":  {ID: "rel-completed", DraftID: "draft-17", DraftRevisionID: "rev-17", IdentityID: "private-account", ActionID: "private-action", Status: "published", OutcomeSource: "verified_provider_receipt", PlatformPostID: "provider-post-private", PublishedURL: "https://example.test/@private/post", FirstCommentEvidence: "private-evidence", AssetIDs: []string{"private-asset"}, CompletedAt: completedAt},
		"partial":    {ID: "rel-partial", DraftID: "draft-18", DraftRevisionID: "rev-18", Status: "partial", OutcomeSource: "manual_owner_report", CompletedAt: completedAt.Add(time.Minute)},
		"queued":     {ID: "rel-queued", DraftID: "draft-19", DraftRevisionID: "rev-19", Status: "queued", CreatedAt: completedAt},
		"scheduled":  {ID: "rel-scheduled", DraftID: "draft-16", DraftRevisionID: "rev-16", Status: "queued", ProviderState: "provider_scheduled", ProviderScheduleID: "provider-schedule-private", ProviderObservedAt: completedAt.Add(-time.Minute), CreatedAt: completedAt},
		"incomplete": {ID: "rel-no-time", DraftID: "draft-20", Status: "published"},
	}
	observedAt := completedAt.Add(24 * time.Hour)
	first := BuildProviderReleaseSnapshot(receipts, observedAt)
	second := BuildProviderReleaseSnapshot(map[string]*ReleaseReceipt{
		"partial": receipts["partial"], "incomplete": receipts["incomplete"], "queued": receipts["queued"], "completed": receipts["completed"], "scheduled": receipts["scheduled"],
	}, observedAt)
	if first.SourceRevision != second.SourceRevision || first.Releases[0].Revision != second.Releases[0].Revision {
		t.Fatal("receipt projection must be replay-stable independent of map order")
	}
	if first.ObservedAt != observedAt || first.Freshness != "durable_ledger_read_now" || first.ProviderFreshness != "unknown_no_provider_read" || first.Completeness != "partial" {
		t.Fatalf("snapshot freshness/completeness=%+v", first)
	}
	if len(first.Releases) != 5 || first.Releases[0].ID != "rel-completed" || first.Releases[1].ID != "rel-no-time" || first.Releases[2].ID != "rel-partial" || first.Releases[3].ID != "rel-queued" || first.Releases[4].ID != "rel-scheduled" {
		t.Fatalf("snapshot should include admitted releases, reported provider state, and outcome receipts: %+v", first.Releases)
	}
	if first.Releases[0].DraftID != "draft-17" || first.Releases[0].DraftRevisionID != "rev-17" || first.Releases[0].DraftBinding != "exact_approved_revision" || first.Releases[0].OutcomeSource != "verified_provider_receipt" {
		t.Fatalf("verified outcome should retain its exact approved revision and source: %+v", first.Releases[0])
	}
	if first.Releases[4].ProviderState != "provider_scheduled" || first.Releases[4].EvidenceReference != "channel-manager:release-receipt/rel-scheduled" {
		t.Fatalf("reported provider schedule missing: %+v", first.Releases[4])
	}
	if first.TombstonesSupported || len(first.Tombstones) != 0 {
		t.Fatalf("withdrawals are not supported by this receipt source: %+v", first.Tombstones)
	}
	raw, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"private-account", "private-action", "provider-post-private", "provider-schedule-private", "provider_reference", "@private", "private-evidence", "private-asset"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("projection leaked receipt detail %q: %s", forbidden, raw)
		}
	}

	changedOwnerReference := *receipts["scheduled"]
	changedOwnerReference.ProviderScheduleID = "another-provider-schedule-private"
	filteredReplay := BuildProviderReleaseSnapshot(map[string]*ReleaseReceipt{
		"partial": receipts["partial"], "incomplete": receipts["incomplete"], "queued": receipts["queued"], "completed": receipts["completed"], "scheduled": &changedOwnerReference,
	}, observedAt)
	if filteredReplay.SourceRevision != first.SourceRevision {
		t.Fatal("consumer source revision changed when only an owner-only provider reference changed")
	}
	filteredRaw, err := json.Marshal(filteredReplay)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(filteredRaw), "another-provider-schedule-private") || strings.Contains(string(filteredRaw), "provider_reference") {
		t.Fatalf("replay exposed an owner-only provider reference: %s", filteredRaw)
	}
}

func TestProviderReleaseSnapshotUsesSuppliedObservationTime(t *testing.T) {
	snapshot := BuildProviderReleaseSnapshot(nil, time.Time{})
	if !snapshot.ObservedAt.IsZero() {
		t.Fatalf("zero observation time was replaced by an implicit wall-clock read: %s", snapshot.ObservedAt)
	}
}
