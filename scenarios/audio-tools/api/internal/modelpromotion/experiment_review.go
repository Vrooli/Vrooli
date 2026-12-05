package modelpromotion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"audio-tools/internal/modelcatalog"
	trustfloor "audio-tools/internal/qualification"
)

const experimentReviewFile = "model-experiment-promotion-reviews.json"

type reviewedExperiment struct {
	reviewedMeasurement
	Facet          string `json:"facet"`
	EngineID       string `json:"engine_id"`
	ModelID        string `json:"model_id"`
	Strategy       string `json:"strategy"`
	PolicyProfile  string `json:"policy_profile"`
	ProviderTier   string `json:"provider_tier"`
	Composition    string `json:"runtime_composition_sha256"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	DeviceProfile  string `json:"device_profile"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	Accelerated    bool   `json:"accelerated"`
}

// ReviewedExperimentResolver carries authoritative lab observations across
// deployment namespaces in the independently reviewed scenario register.
// Its optional store checks agreement with any locally retained copy.
type ReviewedExperimentResolver struct {
	Register     fs.FS
	Store        QualificationEvidenceStore
	Catalog      *modelcatalog.Catalog
	Platform     modelcatalog.Platform
	EngineID     string
	ProductBuild string
}

func (r ReviewedExperimentResolver) ResolvePromotionReceipt(ctx context.Context, facet, ref string, model modelcatalog.Model) (Receipt, error) {
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	if (facet != FacetCorpusQuality && facet != FacetLatency) || ref == "" || r.Register == nil || r.Catalog == nil {
		return Receipt{}, errors.New("model experiment promotion requires the reviewed scenario register and canonical catalog")
	}
	var register struct {
		Version int                  `json:"schema_version"`
		Reviews []reviewedExperiment `json:"reviews"`
	}
	if err := readRegisterFile(r.Register, experimentReviewFile, &register); err != nil {
		return Receipt{}, err
	}
	if register.Version != 1 {
		return Receipt{}, errors.New("unsupported model experiment review register version")
	}
	review, err := registerEntry(register.Reviews, func(entry reviewedExperiment) bool {
		return entry.ReleaseRef == ref && entry.Facet == facet
	})
	if err != nil {
		return Receipt{}, fmt.Errorf("model experiment promotion review: %w", err)
	}
	item, err := r.reviewedRow(review, model)
	if err != nil {
		return Receipt{}, err
	}
	receipt, err := verifyExperimentReceipt(r.Catalog, facet, item, model)
	if err != nil {
		return Receipt{}, err
	}
	if err := r.checkLocalCopy(ctx, item); err != nil {
		return Receipt{}, err
	}
	receipt.Reference = review.ReleaseRef
	return receipt, nil
}

func (r ReviewedExperimentResolver) reviewedRow(review reviewedExperiment, model modelcatalog.Model) (trustfloor.QualificationEvidence, error) {
	var empty trustfloor.QualificationEvidence
	payload, err := review.verifiedMachine()
	if err != nil {
		return empty, err
	}
	canonical, ok := r.Catalog.ByID(model.ID)
	if review.ReceiptID == "" || !ok || canonical.RuntimeCompositionSHA256 == "" || review.Composition != canonical.RuntimeCompositionSHA256 ||
		review.ModelID != model.ID || !modelcatalogHasEngine(canonical, review.EngineID) ||
		(r.EngineID != "" && r.EngineID != review.EngineID) || !deviceDigest(review.ArtifactSHA256) {
		return empty, errors.New("reviewed experiment does not match the exact model, runtime composition or route")
	}
	requested, requestedErr := declarationDigest(model)
	declared, declaredErr := declarationDigest(canonical)
	if requestedErr != nil || declaredErr != nil || requested != declared {
		return empty, errors.New("requested model declaration does not match the canonical model catalog")
	}
	if review.OS == "" || review.Arch == "" || !strings.EqualFold(r.Platform.OS, review.OS) ||
		!strings.EqualFold(r.Platform.Arch, review.Arch) || r.Platform.Accelerated != review.Accelerated {
		return empty, errors.New("reviewed experiment does not match the selected execution platform")
	}
	var measured struct {
		Build         string `json:"build"`
		DeviceProfile string `json:"device_profile"`
	}
	build := strings.TrimPrefix(r.ProductBuild, "sha256:")
	if err := json.Unmarshal(payload, &measured); err != nil || !deviceDigest(build) ||
		strings.TrimPrefix(measured.Build, "sha256:") != build ||
		review.DeviceProfile == "" || measured.DeviceProfile != review.DeviceProfile {
		return empty, errors.New("reviewed experiment does not match the product build or measured device profile")
	}
	kind := trustfloor.QualificationCorpusQuality
	if review.Facet == FacetLatency {
		kind = trustfloor.QualificationBrowserProductPath
	}
	return trustfloor.QualificationEvidence{
		ID: review.ReceiptID, EngineID: review.EngineID, ModelID: review.ModelID, Strategy: review.Strategy,
		PolicyProfile: review.PolicyProfile, ProviderTier: review.ProviderTier, Kind: kind, Passed: true,
		ArtifactRef: review.ArtifactRef, ObservedAt: review.ObservedAt, MachineJSON: payload,
	}, nil
}

func (r ReviewedExperimentResolver) checkLocalCopy(ctx context.Context, expected trustfloor.QualificationEvidence) error {
	if r.Store == nil {
		return nil
	}
	rows, err := r.Store.ListQualificationEvidence(ctx, trustfloor.QualificationEvidenceFilter{ID: expected.ID})
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.ID == expected.ID && (!bytes.Equal(row.MachineJSON, expected.MachineJSON) || !row.ObservedAt.Equal(expected.ObservedAt) ||
			row.EngineID != expected.EngineID || row.ModelID != expected.ModelID || row.Strategy != expected.Strategy ||
			row.PolicyProfile != expected.PolicyProfile || row.ProviderTier != expected.ProviderTier ||
			row.Kind != expected.Kind || row.ArtifactRef != expected.ArtifactRef || !row.Passed) {
			return errors.New("local qualification evidence differs from the reviewed release receipt")
		}
	}
	return nil
}
