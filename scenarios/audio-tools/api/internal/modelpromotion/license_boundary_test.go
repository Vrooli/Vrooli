package modelpromotion

import (
	"context"
	"slices"
	"strings"
	"testing"

	"audio-tools/internal/modelcatalog"
)

func TestProductPromotionRejectsDeclaredLicenseAsProof(t *testing.T) {
	model, ok := modelcatalog.Default().ByID("whisper-small")
	if !ok {
		t.Fatal("missing Whisper Small declaration")
	}
	if model.License != "MIT" || model.Commercial != modelcatalog.CommercialYes || model.Artifact == nil {
		t.Fatal("fixture must carry a permissive license label and an artifact reference")
	}
	// A status, artifact selector or upstream model card can nominate
	// evidence. The product still needs a trusted owner verification.
	for _, ref := range []string{
		"MIT",
		model.Artifact.Resource + "/" + model.Artifact.Name,
		"https://huggingface.co/ggerganov/whisper.cpp/tree/5359861c739e955e79d9a303bcbc70fb988958b1",
	} {
		t.Run(ref, func(t *testing.T) {
			candidate := model
			candidate.Promotion.License = modelcatalog.EvidenceFacet{Status: "qualified", Ref: ref}
			resolver := receiptResolverFunc(func(_ context.Context, facet, ref string, model modelcatalog.Model) (Receipt, error) {
				return Receipt{
					Reference: ref, Owner: "caller-supplied-license-review", Facet: facet,
					ModelID: model.ID, Capability: model.Capability, Passed: true,
				}, nil
			})
			result := Verify(context.Background(), candidate, map[string]Resolver{FacetLicense: resolver})
			if result.Qualified || result.VerifiedFor(candidate) || slices.Contains(result.VerifiedFacets, FacetLicense) {
				t.Fatalf("accepted self-issued license receipt for %q: %+v", ref, result)
			}
			if !slices.ContainsFunc(result.Blockers, func(blocker string) bool {
				return strings.HasPrefix(blocker, "license ")
			}) {
				t.Fatalf("license gate did not report a blocker for %q: %+v", ref, result)
			}
		})
	}
}
