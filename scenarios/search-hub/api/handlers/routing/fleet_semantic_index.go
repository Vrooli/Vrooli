package routing

import (
	"context"
	"fmt"

	aisearch "github.com/vrooli/ai-go/search"
	internalrouting "search-hub/internal/routing"
)

// fleetSemanticDescriptionIndex forwards the complete trusted caller envelope
// to the owner-bound shared store. It does not embed text or choose a recipe;
// those checks and admission happen inside FleetSemanticStore.
type fleetSemanticDescriptionIndex struct {
	store aisearch.FleetSemanticStore
}

var _ internalrouting.ProviderDescriptionIndex = (*fleetSemanticDescriptionIndex)(nil)

func newFleetSemanticDescriptionIndex(store aisearch.FleetSemanticStore) (*fleetSemanticDescriptionIndex, error) {
	if store == nil {
		return nil, fmt.Errorf("fleet semantic store is unavailable")
	}
	return &fleetSemanticDescriptionIndex{store: store}, nil
}

func (i *fleetSemanticDescriptionIndex) Shortlist(ctx context.Context, request internalrouting.ProviderDescriptionQuery, profiles []internalrouting.ProviderProfile) ([]internalrouting.ProviderProfile, internalrouting.DescriptionIndexResult) {
	result := internalrouting.DescriptionIndexResult{Total: len(profiles)}
	if i == nil || i.store == nil || !request.Valid() {
		result.Reason = "routing_identity_unavailable"
		return nil, result
	}
	queryResult, err := i.store.QueryActive(ctx, aisearch.FleetSemanticQueryRequest{
		OperationID: request.OperationID,
		TenantID:    request.TenantID,
		ArmID:       request.ArmID,
		RecipeID:    request.RecipeID,
		Text:        request.Text,
		Limit:       request.Limit,
		Attribution: aisearch.FleetSemanticAttribution{
			CallerID:              request.Attribution.CallerID,
			RightsEvidenceURI:     request.Attribution.RightsEvidenceURI,
			RightsEvidenceSHA256:  request.Attribution.RightsEvidenceSHA256,
			QualityEvidenceURI:    request.Attribution.QualityEvidenceURI,
			QualityEvidenceSHA256: request.Attribution.QualityEvidenceSHA256,
		},
	})
	if err != nil {
		result.Reason = "fleet_semantic_unavailable"
		return nil, result
	}
	return internalrouting.RankFleetDescriptions(request, profiles, queryResult.Results)
}
