package modelpromotion

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"audio-tools/internal/modelcatalog"
	trustfloor "audio-tools/internal/qualification"

	"github.com/stretchr/testify/require"
)

func experimentReviewFS(t *testing.T, rows ...reviewedExperiment) fstest.MapFS {
	t.Helper()
	body, err := json.Marshal(map[string]any{"schema_version": 1, "reviews": rows})
	require.NoError(t, err)
	return fstest.MapFS{experimentReviewFile: {Data: body}}
}

func TestReviewedExperimentPromotionWorksInSeparateProductNamespace(t *testing.T) {
	ctx := context.Background()
	catalog := modelcatalog.Default()
	model, ok := catalog.ByID("sherpa-zipformer-en-2023-06-26-int8")
	require.True(t, ok)
	engine := model.EngineIDs[0]
	payload := latencyMachineJSON(t, model, 30, true)
	observedAt := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	review := reviewedExperiment{
		reviewedMeasurement: reviewedMeasurement{
			ReleaseRef: "sherpa-int8/release-latency-linux", ReceiptID: "exact-lab-receipt", MachineJSON: string(payload),
			MachineSHA256: fmt.Sprintf("%x", sha256.Sum256(payload)),
			ReviewRef:     "fixture:independent-review", ArtifactRef: "fixture:browser-run", ObservedAt: observedAt,
		},
		Facet: FacetLatency, EngineID: engine, ModelID: model.ID, Strategy: "passthrough", PolicyProfile: "default",
		Composition: model.RuntimeCompositionSHA256, ArtifactSHA256: strings.Repeat("1", 64), OS: "linux", Arch: "amd64", DeviceProfile: "D1",
	}
	resolver := ReviewedExperimentResolver{
		Register: experimentReviewFS(t, review), Catalog: catalog,
		Platform: modelcatalog.Platform{OS: "linux", Arch: "amd64"}, EngineID: engine, ProductBuild: experimentFixtureBuild,
	}
	got, err := resolver.ResolvePromotionReceipt(ctx, FacetLatency, review.ReleaseRef, model)
	require.NoError(t, err)
	require.Equal(t, review.ReleaseRef, got.Reference)
	require.True(t, got.Passed)
	t.Run("a different product build requires fresh evidence", func(t *testing.T) {
		copy := resolver
		copy.ProductBuild = strings.Repeat("3", 64)
		_, err := copy.ResolvePromotionReceipt(ctx, FacetLatency, review.ReleaseRef, model)
		require.ErrorContains(t, err, "product build")
	})

	t.Run("a canonical lab row without review remains diagnostic", func(t *testing.T) {
		copy := resolver
		copy.Register = experimentReviewFS(t)
		copy.Store = evidenceStoreFunc(func(context.Context, trustfloor.QualificationEvidenceFilter) ([]trustfloor.QualificationEvidence, error) {
			row, err := resolver.reviewedRow(review, model)
			require.NoError(t, err)
			return []trustfloor.QualificationEvidence{row}, nil
		})
		_, err := copy.ResolvePromotionReceipt(ctx, FacetLatency, review.ReleaseRef, model)
		require.ErrorContains(t, err, "entry is missing")
	})
	t.Run("a conflicting local row is refused", func(t *testing.T) {
		copy := resolver
		copy.Store = evidenceStoreFunc(func(_ context.Context, filter trustfloor.QualificationEvidenceFilter) ([]trustfloor.QualificationEvidence, error) {
			require.Equal(t, review.ReceiptID, filter.ID)
			row, err := resolver.reviewedRow(review, model)
			require.NoError(t, err)
			row.ObservedAt = row.ObservedAt.Add(time.Second)
			return []trustfloor.QualificationEvidence{row}, nil
		})
		_, err := copy.ResolvePromotionReceipt(ctx, FacetLatency, review.ReleaseRef, model)
		require.ErrorContains(t, err, "local qualification evidence differs")
	})

	for name, change := range map[string]func(*reviewedExperiment){
		"review body":     func(r *reviewedExperiment) { r.MachineJSON += " " },
		"composition":     func(r *reviewedExperiment) { r.Composition = strings.Repeat("f", 64) },
		"platform":        func(r *reviewedExperiment) { r.OS = "windows" },
		"device profile":  func(r *reviewedExperiment) { r.DeviceProfile = "D2" },
		"route":           func(r *reviewedExperiment) { r.EngineID = "whisper-local" },
		"artifact digest": func(r *reviewedExperiment) { r.ArtifactSHA256 = "fixture" },
		"empty review":    func(r *reviewedExperiment) { r.ReviewRef = "" },
		"cohort observations": func(r *reviewedExperiment) {
			r.MachineJSON = string(latencyMachineJSON(t, model, 29, true))
			r.MachineSHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(r.MachineJSON)))
		},
	} {
		t.Run(name, func(t *testing.T) {
			candidate := review
			change(&candidate)
			copy := resolver
			copy.Register = experimentReviewFS(t, candidate)
			_, err := copy.ResolvePromotionReceipt(ctx, FacetLatency, review.ReleaseRef, model)
			require.Error(t, err)
		})
	}
}
