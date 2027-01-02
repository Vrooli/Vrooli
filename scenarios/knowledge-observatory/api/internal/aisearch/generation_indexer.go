package aisearch

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	search "github.com/vrooli/ai-go/search"
)

// GenerationIndexerOptions wires the KO-owned immutable generation pipeline.
// Source and generation lifecycle dependencies are injected so the same owner
// logic can be tested without Qdrant or a live database.
type GenerationIndexerOptions struct {
	Embedder        search.Embedder
	Store           search.GenerationStore
	Catalog         search.GenerationCatalog
	Inventory       SourceInventory
	Source          search.Source
	ScenariosRoot   string
	Embedding       search.EmbeddingPolicy
	Parallelism     int
	PageSize        int
	Metadata        search.GenerationMetadata
	Clock           func() time.Time
	NewGenerationID func() string
}

// GenerationRunStatus is a bounded, body-free view for API/status integration.
type GenerationRunStatus struct {
	State               string            `json:"state"`
	Stage               string            `json:"stage,omitempty"`
	GenerationID        string            `json:"generation_id,omitempty"`
	SourceDigest        string            `json:"source_digest,omitempty"`
	SourceCount         int               `json:"source_count,omitempty"`
	FinishedAt          time.Time         `json:"finished_at,omitempty"`
	Processed           int               `json:"processed,omitempty"`
	ExcludedSourceCount int               `json:"excluded_source_count,omitempty"`
	ExclusionDigest     string            `json:"exclusion_digest,omitempty"`
	Exclusions          []SourceExclusion `json:"exclusions,omitempty"`
	Changed             int               `json:"changed,omitempty"`
	Deleted             int               `json:"deleted,omitempty"`
	Embedded            int               `json:"embedded,omitempty"`
	Reused              int               `json:"reused,omitempty"`
	Promoted            bool              `json:"promoted"`
	StartedAt           time.Time         `json:"started_at,omitempty"`
	UpdatedAt           time.Time         `json:"updated_at,omitempty"`
	Error               string            `json:"error,omitempty"`
}

// GenerationPlan reports source-level work and explicit manifest exclusions
// without exposing source document bodies. It is used by reindex dry-run.
type GenerationPlan struct {
	GenerationID        string            `json:"generation_id,omitempty"`
	SourceDigest        string            `json:"source_digest"`
	SourceCount         int               `json:"source_count"`
	ExcludedSourceCount int               `json:"excluded_source_count"`
	ExclusionDigest     string            `json:"exclusion_digest"`
	Exclusions          []SourceExclusion `json:"exclusions,omitempty"`
	Changed             int               `json:"changed_sources"`
	Deleted             int               `json:"deleted_sources"`
	Full                bool              `json:"full_rebuild"`
	Noop                bool              `json:"noop"`
}

// GenerationSourceReceipt is the durable, body-free source coverage contract
// attached to an immutable generation. Older generations without exclusion
// metadata are reported as unknown instead of inferred complete.
type GenerationSourceReceipt struct {
	GenerationID        string            `json:"generation_id"`
	GenerationState     string            `json:"generation_state"`
	CoverageState       string            `json:"coverage_state"`
	SourceDigest        string            `json:"source_digest"`
	SourceCount         int               `json:"source_count"`
	ExcludedSourceCount int               `json:"excluded_source_count"`
	ExclusionDigest     string            `json:"exclusion_digest,omitempty"`
	Exclusions          []SourceExclusion `json:"exclusions,omitempty"`
}

// GenerationIndexer owns KO's immutable full and source-delta generation builds.
// It is independent from the legacy mutable Indexer and never changes its path.
type GenerationIndexer struct {
	embedder   search.Embedder
	store      search.GenerationStore
	catalog    search.GenerationCatalog
	inventory  SourceInventory
	source     search.Source
	reconciler *search.StreamingReconciler
	binding    search.StreamingBinding
	metadata   search.GenerationMetadata
	clock      func() time.Time
	newID      func() string
	runMu      sync.Mutex
	mu         sync.RWMutex
	status     GenerationRunStatus
	cancel     context.CancelFunc
}

func NewGenerationIndexer(opts GenerationIndexerOptions) (*GenerationIndexer, error) {
	if opts.Store == nil {
		return nil, errors.New("aisearch: generation store is required")
	}
	if opts.Catalog == nil {
		return nil, errors.New("aisearch: generation catalog is required")
	}
	if opts.Inventory == nil {
		return nil, errors.New("aisearch: generation source inventory is required")
	}
	if opts.Embedder == nil {
		return nil, errors.New("aisearch: embedder is required")
	}
	source := opts.Source
	if source == nil {
		var err error
		source, err = NewDocSource(opts.ScenariosRoot)
		if err != nil {
			return nil, err
		}
	}
	if opts.Embedding.Dimensions <= 0 || strings.TrimSpace(opts.Embedding.Model) == "" {
		return nil, errors.New("aisearch: resolved embedding dimensions and model are required")
	}
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	newID := opts.NewGenerationID
	if newID == nil {
		newID = func() string { return uuid.NewString() }
	}
	metadata := opts.Metadata
	metadata.Owner = defaultString(metadata.Owner, "knowledge-observatory")
	metadata.Namespace = defaultString(metadata.Namespace, DefaultCollection)
	metadata.Alias = defaultString(metadata.Alias, DefaultCollection)
	metadata.Model = opts.Embedding.Model
	metadata.EmbeddingDimensions = opts.Embedding.Dimensions
	if metadata.EmbeddingRole == "" {
		metadata.EmbeddingRole = opts.Embedding.Role
	}
	if metadata.ChunkPolicy == "" {
		metadata.ChunkPolicy = "markdown-contextual-v1"
	}
	binding := search.StreamingBinding{
		Kind: DocKind, Store: opts.Store,
		Chunker: search.NewMarkdownChunker(), Composer: search.NewContextualComposer(),
		Sparse: search.NewBM25SparseEncoder(), IDPrefix: IDPrefix,
		PageSize: opts.PageSize, EmbedConcurrency: opts.Parallelism,
	}
	return &GenerationIndexer{
		embedder: opts.Embedder, store: opts.Store, catalog: opts.Catalog, inventory: opts.Inventory,
		source: source, reconciler: search.NewStreamingReconciler(opts.Embedder), binding: binding,
		metadata: metadata, clock: clock, newID: newID,
		status: GenerationRunStatus{State: "idle"},
	}, nil
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

// Status returns a bounded snapshot with no source IDs, bodies, or per-document errors.
func (i *GenerationIndexer) Status() GenerationRunStatus {
	if i == nil {
		return GenerationRunStatus{State: "unavailable"}
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	status := i.status
	status.Exclusions = cloneExclusions(i.status.Exclusions)
	return status
}

// Plan computes source-level work against the catalogued active generation.
// An absent or invalid old manifest forces a full rebuild so deletions cannot
// be omitted from a delta.
func (i *GenerationIndexer) Plan(ctx context.Context) (GenerationPlan, error) {
	if i == nil {
		return GenerationPlan{}, errors.New("aisearch: generation indexer is not configured")
	}
	snapshot, err := NewDocumentSnapshot(ctx, i.source)
	if err != nil {
		return GenerationPlan{}, err
	}
	receipt := snapshot.Receipt()
	plan := GenerationPlan{
		SourceDigest:        receipt.Digest,
		SourceCount:         receipt.DocumentCount,
		ExcludedSourceCount: receipt.ExcludedSourceCount,
		ExclusionDigest:     receipt.ExclusionDigest,
		Exclusions:          receipt.Exclusions,
		Full:                true,
	}
	records, err := i.catalog.ListGenerationRecords(ctx, i.metadata.Namespace, i.metadata.Alias)
	if err != nil {
		return GenerationPlan{}, fmt.Errorf("list active generations: %w", err)
	}
	var active *search.GenerationRecord
	for n := range records {
		if records[n].State != search.GenerationStateActive {
			continue
		}
		if active != nil {
			return GenerationPlan{}, errors.New("aisearch: multiple active generations are recorded")
		}
		active = &records[n]
	}
	if active == nil {
		plan.Changed = receipt.DocumentCount
		return plan, nil
	}
	plan.GenerationID = active.Metadata.ID
	coverageMatches, err := i.activeCoverageMatches(ctx, active.Metadata, receipt)
	if err != nil {
		return GenerationPlan{}, fmt.Errorf("verify active exclusion receipt: %w", err)
	}
	previous, err := i.inventory.LoadGenerationSourceInventory(ctx, active.Metadata.ID)
	if err != nil {
		return GenerationPlan{}, fmt.Errorf("load active source inventory: %w", err)
	}
	if coverageMatches && inventoryDigest(previous) == active.Metadata.SourceDigest && active.Metadata.SourceDigest == receipt.Digest {
		plan.Full = false
		plan.Noop = true
		return plan, nil
	}
	if inventoryDigest(previous) != active.Metadata.SourceDigest {
		plan.Changed = receipt.DocumentCount
		return plan, nil
	}
	plan.Full = false
	changes := diffSourceInventory(snapshot, previous)
	for _, change := range changes {
		if change.Operation == search.ChangeDelete {
			plan.Deleted++
		} else {
			plan.Changed++
		}
	}
	return plan, nil
}

// SourceReceipt resolves a stored per-generation omission manifest and checks
// it against the digest/count sealed into generation metadata.
func (i *GenerationIndexer) SourceReceipt(ctx context.Context, generationID string) (GenerationSourceReceipt, error) {
	if i == nil {
		return GenerationSourceReceipt{}, errors.New("aisearch: generation indexer is not configured")
	}
	generationID = strings.TrimSpace(generationID)
	if generationID == "" {
		return GenerationSourceReceipt{}, errors.New("aisearch: generation ID is required")
	}
	records, err := i.catalog.ListGenerationRecords(ctx, i.metadata.Namespace, i.metadata.Alias)
	if err != nil {
		return GenerationSourceReceipt{}, fmt.Errorf("list generation records: %w", err)
	}
	for _, record := range records {
		if record.Metadata.ID != generationID {
			continue
		}
		receipt := GenerationSourceReceipt{
			GenerationID: generationID, GenerationState: string(record.State),
			CoverageState: "unknown", SourceDigest: record.Metadata.SourceDigest,
			SourceCount:         record.Metadata.SourceCount,
			ExcludedSourceCount: record.Metadata.ExcludedSourceCount,
			ExclusionDigest:     record.Metadata.SourceExclusionDigest,
		}
		inventory, err := i.inventory.LoadGenerationSourceInventory(ctx, generationID)
		if err != nil {
			return GenerationSourceReceipt{}, fmt.Errorf("load generation source inventory: %w", err)
		}
		if inventoryDigest(inventory) != record.Metadata.SourceDigest || (record.Metadata.SourceCount > 0 && len(inventory) != record.Metadata.SourceCount) {
			return GenerationSourceReceipt{}, fmt.Errorf("generation %q source inventory does not match sealed metadata", generationID)
		}
		if record.Metadata.SourceExclusionDigest == "" {
			receipt.SourceCount = len(inventory)
			return receipt, nil
		}
		exclusions, err := i.inventory.LoadGenerationSourceExclusions(ctx, generationID)
		if err != nil {
			return GenerationSourceReceipt{}, fmt.Errorf("load generation source exclusions: %w", err)
		}
		if len(exclusions) != record.Metadata.ExcludedSourceCount || snapshotExclusionDigest(exclusions) != record.Metadata.SourceExclusionDigest {
			return GenerationSourceReceipt{}, fmt.Errorf("generation %q source exclusion receipt does not match sealed metadata", generationID)
		}
		receipt.CoverageState = "complete"
		receipt.Exclusions = cloneExclusions(exclusions)
		return receipt, nil
	}
	return GenerationSourceReceipt{}, fmt.Errorf("%w: %s", ErrGenerationNotFound, generationID)
}

// Reindex reads a complete immutable snapshot, no-ops when its digest is
// already active, otherwise stages a full or source-level delta generation.
var ErrGenerationIndexBusy = errors.New("aisearch: generation reindex already running")
var ErrGenerationNotFound = errors.New("aisearch: generation not found")

func (i *GenerationIndexer) Reindex(ctx context.Context) (*search.StreamingResult, error) {
	if i == nil {
		return nil, errors.New("aisearch: generation indexer is not configured")
	}
	if !i.runMu.TryLock() {
		return nil, ErrGenerationIndexBusy
	}
	defer i.runMu.Unlock()
	runCtx, cancel := context.WithCancel(ctx)
	i.mu.Lock()
	i.cancel = cancel
	now := i.clock().UTC()
	i.status = GenerationRunStatus{State: "running", Stage: "snapshot", StartedAt: now, UpdatedAt: now}
	i.mu.Unlock()
	defer func() {
		cancel()
		i.mu.Lock()
		i.cancel = nil
		i.mu.Unlock()
	}()
	result, err := i.reindex(runCtx)
	if err != nil {
		previous := i.Status()
		if errors.Is(err, context.Canceled) {
			previous.State = "cancelled"
		} else {
			previous.State = "failed"
		}
		previous.Error = boundedError(err)
		previous.UpdatedAt = i.clock().UTC()
		previous.FinishedAt = previous.UpdatedAt
		i.setStatus(previous)
		return result, err
	}
	previous := i.Status()
	status := GenerationRunStatus{
		State:               previous.State,
		Stage:               "complete",
		StartedAt:           previous.StartedAt,
		ExcludedSourceCount: previous.ExcludedSourceCount,
		ExclusionDigest:     previous.ExclusionDigest,
		Exclusions:          previous.Exclusions,
		UpdatedAt:           i.clock().UTC(),
	}
	status.FinishedAt = status.UpdatedAt
	if status.State == "running" {
		status.State = "active"
	}
	if result != nil {
		status.GenerationID = result.Generation.ID
		status.SourceDigest = result.Generation.SourceDigest
		// SourceCount describes the sealed source snapshot. The vector store's
		// validation count can be smaller when a source document yields no indexed
		// vectors, so it must not replace the coverage denominator in run status.
		status.SourceCount = result.Generation.SourceCount
		status.Processed = result.Sources
		status.Changed = result.Sources
		if !result.Promoted {
			status.Changed = 0
		}
		status.Embedded = result.Embedded
		status.Reused = result.Reused
		status.Deleted = result.Deleted
		status.Promoted = result.Promoted
		if !result.Promoted {
			status.State = "noop"
		}
	}
	i.setStatus(status)
	return result, nil
}

func (i *GenerationIndexer) reindex(ctx context.Context) (*search.StreamingResult, error) {
	i.setStage("snapshot")
	snapshot, err := NewDocumentSnapshot(ctx, i.source)
	if err != nil {
		return nil, err
	}
	receipt := snapshot.Receipt()
	i.mu.Lock()
	i.status.ExcludedSourceCount = receipt.ExcludedSourceCount
	i.status.ExclusionDigest = receipt.ExclusionDigest
	i.status.Exclusions = receipt.Exclusions
	i.status.SourceCount = receipt.DocumentCount
	i.status.SourceDigest = receipt.Digest
	i.mu.Unlock()
	i.setStage("catalog")
	records, err := i.catalog.ListGenerationRecords(ctx, i.metadata.Namespace, i.metadata.Alias)
	if err != nil {
		return nil, fmt.Errorf("list active generations: %w", err)
	}
	var active *search.GenerationRecord
	for n := range records {
		if records[n].State != search.GenerationStateActive {
			continue
		}
		if active != nil {
			return nil, errors.New("aisearch: multiple active generations are recorded")
		}
		active = &records[n]
	}
	if active != nil {
		i.mu.Lock()
		i.status.GenerationID = active.Metadata.ID
		i.mu.Unlock()
		i.setStage("active_coverage")
		coverageMatches, coverageErr := i.activeCoverageMatches(ctx, active.Metadata, receipt)
		if coverageErr != nil {
			return nil, fmt.Errorf("verify active exclusion receipt: %w", coverageErr)
		}
		i.setStage("active_inventory")
		activeInventory, inventoryErr := i.inventory.LoadGenerationSourceInventory(ctx, active.Metadata.ID)
		if inventoryErr != nil {
			return nil, fmt.Errorf("load active source inventory: %w", inventoryErr)
		}
		if coverageMatches && inventoryDigest(activeInventory) == active.Metadata.SourceDigest && active.Metadata.SourceDigest == receipt.Digest {
			return &search.StreamingResult{Generation: active.Metadata, Sources: receipt.DocumentCount, Validation: search.GenerationValidation{SourceCount: receipt.DocumentCount, Valid: true}, Promoted: false}, nil
		}
	}

	metadata := i.metadata
	metadata.ID = strings.TrimSpace(i.newID())
	if metadata.ID == "" {
		return nil, errors.New("aisearch: generated generation ID is empty")
	}
	metadata.CreatedAt = i.clock().UTC()
	metadata.SourceDigest = receipt.Digest
	metadata.SourceCount = receipt.DocumentCount
	metadata.SourceExclusionDigest = receipt.ExclusionDigest
	metadata.ExcludedSourceCount = receipt.ExcludedSourceCount
	metadata.Full = active == nil
	metadata.ContentIdentity = "source-snapshot-v1"
	metadata.EmbeddingRole = defaultString(metadata.EmbeddingRole, i.metadata.EmbeddingRole)
	i.mu.Lock()
	i.status.GenerationID = metadata.ID
	i.status.SourceDigest = metadata.SourceDigest
	i.status.SourceCount = metadata.SourceCount
	i.mu.Unlock()

	i.setStage("source_delta")
	changes := make([]search.SourceChange, 0)
	full := active == nil
	if active != nil {
		previous, loadErr := i.inventory.LoadGenerationSourceInventory(ctx, active.Metadata.ID)
		if loadErr != nil {
			return nil, fmt.Errorf("load active source inventory: %w", loadErr)
		}
		if inventoryDigest(previous) == active.Metadata.SourceDigest {
			changes = diffSourceInventory(snapshot, previous)
		} else {
			// Missing or corrupt owner manifest means no safe deletion delta. A full
			// shadow rebuild re-establishes complete source coverage instead.
			full = true
		}
	}

	currentSnapshot := snapshot
	binding := i.binding
	binding.OnProgress = func(progress search.StreamingProgress) {
		i.mu.Lock()
		i.status.Stage = "processing_sources"
		i.status.Processed = progress.Processed
		i.status.Embedded = progress.Embedded
		i.status.Reused = progress.Reused
		i.status.Deleted = progress.Deleted
		i.status.UpdatedAt = i.clock().UTC()
		i.mu.Unlock()
	}
	binding.Source = snapshot
	binding.BeforePromote = func(checkCtx context.Context) error {
		i.setStage("pre_promotion_check")
		latest, scanErr := NewDocumentSnapshot(checkCtx, i.source)
		if scanErr != nil {
			return fmt.Errorf("rescan source before promotion: %w", scanErr)
		}
		latestReceipt := latest.Receipt()
		if latestReceipt.Digest != receipt.Digest || latestReceipt.ExclusionDigest != receipt.ExclusionDigest {
			return fmt.Errorf("source changed before promotion (built documents=%s exclusions=%s, current documents=%s exclusions=%s)", receipt.Digest, receipt.ExclusionDigest, latestReceipt.Digest, latestReceipt.ExclusionDigest)
		}
		// Inventory is durable before alias cutover, but remains non-authoritative
		// until the generation catalog identifies this candidate as active.
		if err := i.inventory.SaveGenerationSourceInventory(checkCtx, metadata.ID, currentSnapshot.sourceInventory()); err != nil {
			return err
		}
		return i.inventory.SaveGenerationSourceExclusions(checkCtx, metadata.ID, latestReceipt.Exclusions)
	}

	var run *search.StreamingResult
	i.setStage("begin_generation")
	if full {
		run, err = i.reconciler.RunFull(ctx, binding, metadata)
	} else {
		run, err = i.reconciler.RunChanges(ctx, binding, metadata, search.ChangeSet{Changes: changes})
	}
	if err != nil {
		return run, err
	}
	return run, nil
}

func generationCoverageMatches(metadata search.GenerationMetadata, receipt SnapshotReceipt) bool {
	return metadata.SourceDigest == receipt.Digest &&
		metadata.SourceExclusionDigest == receipt.ExclusionDigest &&
		metadata.ExcludedSourceCount == receipt.ExcludedSourceCount
}

func (i *GenerationIndexer) activeCoverageMatches(ctx context.Context, metadata search.GenerationMetadata, receipt SnapshotReceipt) (bool, error) {
	if !generationCoverageMatches(metadata, receipt) {
		return false, nil
	}
	stored, err := i.inventory.LoadGenerationSourceExclusions(ctx, metadata.ID)
	if err != nil {
		return false, err
	}
	return len(stored) == metadata.ExcludedSourceCount && snapshotExclusionDigest(stored) == metadata.SourceExclusionDigest, nil
}

// Cancel stops the active build. The shared reconciler observes cancellation
// and rolls back its candidate before Reindex returns. It reports whether a run
// was active when the request arrived.
func (i *GenerationIndexer) Cancel() bool {
	if i == nil {
		return false
	}
	i.mu.RLock()
	cancel := i.cancel
	i.mu.RUnlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

func (i *GenerationIndexer) setStatus(status GenerationRunStatus) {
	i.mu.Lock()
	defer i.mu.Unlock()
	status.Exclusions = cloneExclusions(status.Exclusions)
	i.status = status
}

func (i *GenerationIndexer) setStage(stage string) {
	if i == nil {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.status.Stage = strings.TrimSpace(stage)
	i.status.UpdatedAt = i.clock().UTC()
}

func boundedError(err error) string {
	if err == nil {
		return ""
	}
	text := strings.TrimSpace(err.Error())
	if len(text) > 512 {
		text = text[:512]
	}
	return text
}

func inventoryDigest(inventory map[string]string) string {
	docs := make([]search.SourceDoc, 0, len(inventory))
	for id, hash := range inventory {
		docs = append(docs, search.SourceDoc{ID: id, ContentHash: hash})
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].ID < docs[j].ID })
	digest, _ := snapshotDigest(context.Background(), docs)
	return digest
}

func diffSourceInventory(snapshot *DocumentSnapshot, previous map[string]string) []search.SourceChange {
	changes := make([]search.SourceChange, 0)
	current := snapshot.sourceInventory()
	for _, doc := range snapshot.docs {
		if oldHash, ok := previous[doc.ID]; !ok || oldHash != doc.ContentHash {
			changes = append(changes, search.SourceChange{Operation: search.ChangeUpsert, SourceID: doc.ID, Document: cloneSourceDoc(doc)})
		}
	}
	deleted := make([]string, 0)
	for id := range previous {
		if _, ok := current[id]; !ok {
			deleted = append(deleted, id)
		}
	}
	// Snapshot documents are ID-sorted and deleted IDs are sorted, so diff order
	// is stable and bounded by the complete source manifest.
	sort.Strings(deleted)
	for _, id := range deleted {
		changes = append(changes, search.SourceChange{Operation: search.ChangeDelete, SourceID: id})
	}
	return changes
}
