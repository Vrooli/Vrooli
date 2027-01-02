package channelmanager

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"
)

const ProviderReleaseSnapshotContract = "channel-manager.provider-release-snapshot"

// ProviderReleaseSnapshot is the cross-owner internal_project_metadata view
// of Channel Manager's durable release ledger. Its exported fields are the
// source allowlist; provider reconciliation references stay only in owner
// state and are intentionally absent here.
type ProviderReleaseSnapshot struct {
	Contract            string                       `json:"contract"`
	Version             int                          `json:"version"`
	Source              string                       `json:"source"`
	SourceRevision      string                       `json:"source_revision"`
	ObservedAt          time.Time                    `json:"observed_at"`
	Freshness           string                       `json:"freshness"`
	ProviderFreshness   string                       `json:"provider_freshness"`
	Completeness        string                       `json:"completeness"`
	CompletenessNotes   []string                     `json:"completeness_notes"`
	Tombstones          []ProviderReleaseTombstone   `json:"tombstones"`
	TombstonesSupported bool                         `json:"tombstones_supported"`
	Releases            []ProviderReleaseOutcomeItem `json:"releases"`
}

// ProviderReleaseOutcomeItem contains only approved cross-owner fields.
// EvidenceReference is an opaque local locator and grants no dereference
// authority. No provider state is inferred.
type ProviderReleaseOutcomeItem struct {
	ID                   string    `json:"id"`
	Revision             string    `json:"revision"`
	DraftID              string    `json:"draft_id"`
	DraftRevisionID      string    `json:"draft_revision_id,omitempty"`
	DraftBinding         string    `json:"draft_binding"`
	Status               string    `json:"status"`
	ProviderState        string    `json:"provider_state"`
	ProviderScheduledFor time.Time `json:"provider_scheduled_for"`
	ProviderObservedAt   time.Time `json:"provider_observed_at"`
	OutcomeSource        string    `json:"outcome_source"`
	CompletedAt          time.Time `json:"completed_at"`
	EvidenceReference    string    `json:"evidence_reference"`
}

// ProviderReleaseTombstone is reserved for source-native withdrawals. The
// current Channel Manager receipt schema has no withdrawal or deletion event.
type ProviderReleaseTombstone struct {
	ID          string    `json:"id"`
	Revision    string    `json:"revision"`
	WithdrawnAt time.Time `json:"withdrawn_at"`
}

// BuildProviderReleaseSnapshot creates a deterministic, privacy-bounded view
// from durable receipts. observedAt is the time the local ledger was read; it
// makes no claim that provider state was checked at that time.
func BuildProviderReleaseSnapshot(receipts map[string]*ReleaseReceipt, observedAt time.Time) ProviderReleaseSnapshot {
	items := make([]ProviderReleaseOutcomeItem, 0, len(receipts))
	for _, receipt := range receipts {
		if receipt == nil || receipt.ID == "" || receipt.DraftID == "" {
			continue
		}
		item := ProviderReleaseOutcomeItem{
			ID: receipt.ID, DraftID: receipt.DraftID,
			DraftRevisionID: receipt.DraftRevisionID,
			DraftBinding:    "exact_approved_revision", Status: receipt.Status,
			ProviderState:        receipt.ProviderState,
			ProviderScheduledFor: receipt.ProviderScheduledFor.UTC(), ProviderObservedAt: receipt.ProviderObservedAt.UTC(),
			OutcomeSource: receipt.OutcomeSource, CompletedAt: receipt.CompletedAt.UTC(),
			EvidenceReference: "channel-manager:release-receipt/" + receipt.ID,
		}
		if receipt.DraftRevisionID == "" {
			item.DraftBinding = "draft_identity_only_revision_unavailable"
		}
		if item.ProviderState == "" {
			item.ProviderState = "unknown_not_reported"
		}
		if item.OutcomeSource == "" && receipt.Complete() {
			item.OutcomeSource = "unknown_legacy_receipt"
		}
		item.Revision = releaseOutcomeRevision(item)
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	observedAt = observedAt.UTC()
	projection := ProviderReleaseSnapshot{
		Contract: ProviderReleaseSnapshotContract, Version: 1, Source: "channel-manager",
		ObservedAt: observedAt, Freshness: "durable_ledger_read_now",
		ProviderFreshness: "unknown_no_provider_read",
		Completeness:      "partial",
		CompletenessNotes: []string{},
		Tombstones:        []ProviderReleaseTombstone{}, TombstonesSupported: false,
		Releases: items,
	}
	for _, item := range items {
		if item.DraftRevisionID == "" {
			projection.CompletenessNotes = append(projection.CompletenessNotes, "one or more legacy releases lack an exact approved draft revision")
			break
		}
	}
	for _, item := range items {
		if item.ProviderState == "unknown_not_reported" {
			projection.CompletenessNotes = append(projection.CompletenessNotes, "one or more releases have no reported provider-held or provider-scheduled state")
			break
		}
	}
	projection.CompletenessNotes = append(projection.CompletenessNotes, "provider freshness is unknown because this projection reads the local ledger only", "withdrawal tombstones are not supported by the current receipt schema")
	projection.SourceRevision = snapshotRevision(items)
	return projection
}

func releaseOutcomeRevision(item ProviderReleaseOutcomeItem) string {
	b, _ := json.Marshal(struct {
		ID, DraftID, DraftRevisionID, Status, ProviderState, ProviderScheduledFor, ProviderObservedAt, OutcomeSource, CompletedAt, EvidenceReference string
	}{item.ID, item.DraftID, item.DraftRevisionID, item.Status, item.ProviderState, item.ProviderScheduledFor.UTC().Format(time.RFC3339Nano), item.ProviderObservedAt.UTC().Format(time.RFC3339Nano), item.OutcomeSource, item.CompletedAt.UTC().Format(time.RFC3339Nano), item.EvidenceReference})
	return digest(b)
}

func snapshotRevision(items []ProviderReleaseOutcomeItem) string {
	b, _ := json.Marshal(items)
	return digest(b)
}

func digest(value []byte) string {
	h := sha256.Sum256(value)
	return hex.EncodeToString(h[:])
}
