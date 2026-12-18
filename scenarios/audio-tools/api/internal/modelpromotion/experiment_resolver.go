package modelpromotion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"audio-tools/internal/modelcatalog"
	trustfloor "audio-tools/internal/qualification"
)

// QualificationEvidenceStore is a product-facing reader over the lab-owned
// evidence repository. Its types belong to qualification, not experiment.
type QualificationEvidenceStore interface {
	ListQualificationEvidence(context.Context, trustfloor.QualificationEvidenceFilter) ([]trustfloor.QualificationEvidence, error)
}

type ExperimentResolver struct {
	Store   QualificationEvidenceStore
	Catalog *modelcatalog.Catalog
}

func (r ExperimentResolver) ResolvePromotionReceipt(ctx context.Context, facet, reference string, model modelcatalog.Model) (Receipt, error) {
	if facet != FacetCorpusQuality && facet != FacetLatency {
		return Receipt{}, fmt.Errorf("experiment store does not own facet %q", facet)
	}
	if r.Store == nil || r.Catalog == nil {
		return Receipt{}, errors.New("experiment receipt store or model catalog is unavailable")
	}
	items, err := r.Store.ListQualificationEvidence(ctx, trustfloor.QualificationEvidenceFilter{ID: reference, ModelID: model.ID})
	if err != nil {
		return Receipt{}, err
	}
	for _, item := range items {
		if item.ID != reference {
			continue
		}
		return verifyExperimentReceipt(r.Catalog, facet, item, model)
	}
	return Receipt{}, fmt.Errorf("owner receipt id %q not found for model %q", reference, model.ID)
}

func verifyExperimentReceipt(catalog *modelcatalog.Catalog, facet string, item trustfloor.QualificationEvidence, model modelcatalog.Model) (Receipt, error) {
	canonical, ok := catalog.ByID(item.ModelID)
	if !ok || canonical.ID != model.ID || canonical.Capability != model.Capability {
		return Receipt{}, errors.New("receipt model capability does not match the canonical model catalog")
	}
	if facet == FacetCorpusQuality && item.Kind != trustfloor.QualificationCorpusQuality {
		return Receipt{}, fmt.Errorf("receipt kind %q is not corpus_quality", item.Kind)
	}
	if facet == FacetLatency {
		if err := validateLatencyReceipt(item, model); err != nil {
			return Receipt{}, err
		}
	}
	if !item.Passed {
		return Receipt{}, errors.New("owner receipt outcome is failed")
	}
	if !modelcatalogHasEngine(model, item.EngineID) {
		return Receipt{}, fmt.Errorf("receipt engine %q is not declared for model %q", item.EngineID, model.ID)
	}
	if facet == FacetCorpusQuality {
		if err := trustfloor.ValidateCorpusQuality(item, string(model.Capability)); err != nil {
			return Receipt{}, err
		}
	}
	owner, _ := ownerForFacet(facet)
	return Receipt{
		Reference: item.ID, Owner: owner, Facet: facet,
		ModelID: item.ModelID, Capability: canonical.Capability, Passed: true,
	}, nil
}

// validateLatencyReceipt accepts only the persisted browser product-path
// receipt whose owner measured the interactive-latency gate. A replay report
// with timing numbers alone does not qualify: the soak owner requires at
// least 30 realtime attempts and passing latency assertions before writing
// this claim.
func validateLatencyReceipt(item trustfloor.QualificationEvidence, model modelcatalog.Model) error {
	if !item.Passed {
		return errors.New("owner receipt outcome is failed")
	}
	if item.Kind != "browser_product_path" {
		return fmt.Errorf("receipt kind %q is not browser_product_path", item.Kind)
	}
	var payload struct {
		Lane         string                          `json:"lane"`
		RunID        string                          `json:"run_id"`
		Browser      bool                            `json:"browser_product_path"`
		Proof        trustfloor.RealtimeLatencyProof `json:"audio_tools_realtime_latency"`
		ProviderCell struct {
			EngineID string `json:"engine_id"`
			ModelID  string `json:"model_id"`
			Strategy string `json:"strategy"`
		} `json:"provider_cell"`
		Acceptance map[string]struct {
			InBand                 bool `json:"in_band"`
			NegativeControlsPassed bool `json:"negative_controls_passed"`
			Attempts               int  `json:"attempts"`
		} `json:"acceptance"`
	}
	if err := json.Unmarshal(item.MachineJSON, &payload); err != nil {
		return fmt.Errorf("parse owner latency receipt: %w", err)
	}
	claim := payload.Acceptance["interactive-latency"]
	if payload.Lane != "realtime" || payload.RunID == "" || !payload.Browser || item.ArtifactRef == "" ||
		item.ModelID != model.ID || item.EngineID == "" || item.Strategy == "" || item.PolicyProfile == "" ||
		!modelcatalogHasEngine(model, item.EngineID) || !claim.InBand || !claim.NegativeControlsPassed ||
		!payload.Proof.Complete() || claim.Attempts != payload.Proof.Attempts ||
		payload.ProviderCell.EngineID != item.EngineID || payload.ProviderCell.ModelID != item.ModelID ||
		payload.ProviderCell.Strategy != item.Strategy {
		return errors.New("owner latency receipt lacks a passing, identity-matched realtime interactive-latency claim")
	}
	return nil
}

func modelcatalogHasEngine(model modelcatalog.Model, engineID string) bool {
	for _, id := range model.EngineIDs {
		if id == engineID {
			return true
		}
	}
	return false
}
