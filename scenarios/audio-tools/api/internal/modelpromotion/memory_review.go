package modelpromotion

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"audio-tools/internal/modelcatalog"
	trustfloor "audio-tools/internal/qualification"
)

const (
	modelMemoryReviewFile  = "model-memory-promotion-reviews.json"
	modelMemoryReviewOwner = "audio-tools.model_memory.reviewed_observation"
)

type reviewedMeasurement struct {
	ReleaseRef    string    `json:"release_ref"`
	ReceiptID     string    `json:"receipt_id"`
	MachineJSON   string    `json:"machine_json"`
	MachineSHA256 string    `json:"machine_sha256"`
	ArtifactRef   string    `json:"artifact_ref"`
	ObservedAt    time.Time `json:"observed_at"`
	ReviewRef     string    `json:"review_ref"`
}

func (r reviewedMeasurement) verifiedMachine() ([]byte, error) {
	machine := []byte(r.MachineJSON)
	if strings.TrimSpace(r.ReceiptID) == "" || strings.TrimSpace(r.ReviewRef) == "" || strings.TrimSpace(r.ArtifactRef) == "" || r.ObservedAt.IsZero() ||
		r.MachineSHA256 != fmt.Sprintf("%x", sha256.Sum256(machine)) {
		return nil, errors.New("observation does not match the reviewed receipt")
	}
	return machine, nil
}

// MemoryResolver reads the independently reviewed observation. Raw experiment
// rows are diagnostic even if an external runner submitted a valid measurement.
type MemoryResolver struct {
	Register fs.FS
	Catalog  *modelcatalog.Catalog
	Platform modelcatalog.Platform
	EngineID string
}

func (r MemoryResolver) ResolvePromotionReceipt(ctx context.Context, facet, ref string, model modelcatalog.Model) (Receipt, error) {
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	if facet != FacetMemory || ref == "" || r.Register == nil || r.Catalog == nil {
		return Receipt{}, errors.New("model-memory promotion requires the reviewed scenario register and canonical catalog")
	}
	var reviews struct {
		Version int                   `json:"schema_version"`
		Reviews []reviewedMeasurement `json:"reviews"`
	}
	if err := readRegisterFile(r.Register, modelMemoryReviewFile, &reviews); err != nil {
		return Receipt{}, err
	}
	if reviews.Version != 1 {
		return Receipt{}, errors.New("unsupported model-memory review register version")
	}
	review, err := registerEntry(reviews.Reviews, func(r reviewedMeasurement) bool { return r.ReleaseRef == ref })
	if err != nil {
		return Receipt{}, fmt.Errorf("model-memory promotion review: %w", err)
	}
	machine, err := review.verifiedMachine()
	if err != nil {
		return Receipt{}, fmt.Errorf("model-memory %w", err)
	}
	receipt, err := trustfloor.ParseModelMemoryReceipt(machine, true)
	if err != nil {
		return Receipt{}, err
	}
	if review.ArtifactRef != memoryMeasurementArtifactRef(receipt, review.ObservedAt) {
		return Receipt{}, errors.New("model-memory artifact reference does not bind the model digest and observation time")
	}
	canonical, ok := r.Catalog.ByID(model.ID)
	if !ok {
		return Receipt{}, errors.New("requested model does not match the canonical model catalog")
	}
	if err := r.matchReceipt(receipt, model, canonical); err != nil {
		return Receipt{}, err
	}
	return Receipt{
		Reference: ref, Owner: modelMemoryReviewOwner, Facet: FacetMemory,
		ModelID: model.ID, Capability: model.Capability, Passed: true,
	}, nil
}

func (r MemoryResolver) matchReceipt(receipt trustfloor.ModelMemoryReceipt, requested, canonical modelcatalog.Model) error {
	requestedDigest, requestedErr := declarationDigest(requested)
	canonicalDigest, canonicalErr := declarationDigest(canonical)
	if requestedErr != nil || canonicalErr != nil || requestedDigest != canonicalDigest {
		return errors.New("requested model declaration does not match the canonical model catalog")
	}
	cell := receipt.ProviderCell
	if cell.ModelID != canonical.ID || cell.Capability != string(canonical.Capability) {
		return errors.New("model-memory provider_cell identity does not match the canonical model")
	}
	if !modelcatalogHasEngine(canonical, cell.EngineID) || (r.EngineID != "" && r.EngineID != cell.EngineID) {
		return fmt.Errorf("receipt engine %q is not declared for the selected model route %q", cell.EngineID, canonical.ID)
	}
	if canonical.Runtime == "" || canonical.Artifact == nil {
		return errors.New("canonical model lacks the runtime model or pinned artifact identity required for memory qualification")
	}
	model := receipt.Model
	expectedRuntimeModelID := canonical.RuntimeModelID
	if expectedRuntimeModelID == "" {
		expectedRuntimeModelID = canonical.ID
	}
	if model.Runtime != canonical.Runtime || model.RuntimeModelID != expectedRuntimeModelID ||
		model.ArtifactResource != canonical.Artifact.Resource || model.ArtifactName != canonical.Artifact.Name ||
		(canonical.RuntimeCompositionSHA256 != "" && model.RuntimeComposition != canonical.RuntimeCompositionSHA256) {
		return errors.New("model-memory runtime, composition, or artifact identity does not match the canonical model catalog")
	}
	if canonical.Hardware.MinRAMGB <= 0 || int64(canonical.Hardware.MinRAMGB) > int64(^uint64(0)>>1)/(1<<30) {
		return errors.New("canonical model has no valid declared min_ram_gb budget")
	}
	expectedBudget := int64(canonical.Hardware.MinRAMGB) * (1 << 30)
	if receipt.Execution.MemoryBudgetBytes != expectedBudget {
		return fmt.Errorf("model-memory budget %d does not equal canonical min_ram_gb budget %d", receipt.Execution.MemoryBudgetBytes, expectedBudget)
	}
	if r.Platform.OS == "" || r.Platform.Arch == "" || r.Platform.Accelerated ||
		!strings.EqualFold(r.Platform.OS, receipt.Execution.OS) || !strings.EqualFold(r.Platform.Arch, receipt.Execution.Arch) {
		return errors.New("reviewed model-memory execution does not match the selected CPU platform")
	}
	return nil
}

func memoryMeasurementArtifactRef(receipt trustfloor.ModelMemoryReceipt, observedAt time.Time) string {
	return fmt.Sprintf("audio-tools:model-memory:%s:%s:%s", receipt.ProviderCell.ModelID, receipt.Model.ArtifactSHA256, observedAt.UTC().Format(time.RFC3339Nano))
}
