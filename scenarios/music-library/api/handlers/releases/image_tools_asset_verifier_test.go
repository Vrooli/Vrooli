package releases

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	domain "music-library/internal/releases"
)

func TestImageToolsAssetVerifierRejectsUnboundAssetsBeforeOwnerLookup(t *testing.T) {
	lookups := 0
	verifier := &imageToolsAssetVerifier{baseURL: func(context.Context) (string, error) {
		lookups++
		return "http://127.0.0.1:1234", nil
	}}
	asset := domain.Asset{
		OwnerScenario: "image-tools", Ref: "out/cover.png", SHA256: "not-a-hash",
		OperationID: "job-1", ModelID: "model-1", LicenseLane: "MIT",
		RightsStatus: "personal_use", ProvenanceRef: "another-owner:job-1",
	}
	verified, err := verifier.VerifyAsset(context.Background(), asset)
	require.NoError(t, err)
	require.False(t, verified)
	require.Zero(t, lookups, "an unbound provenance reference must be rejected without contacting the owner")

	asset.ProvenanceRef = "image-tools:job-1"
	asset.Ref = "out/../private/cover.png"
	verified, err = verifier.VerifyAsset(context.Background(), asset)
	require.NoError(t, err)
	require.False(t, verified)
	require.Zero(t, lookups, "path traversal must be rejected before any owner request")
}

func TestImageToolsAssetVerifierFailsClosedWhenOwnerDiscoveryIsUnavailable(t *testing.T) {
	verifier := &imageToolsAssetVerifier{baseURL: func(context.Context) (string, error) {
		return "", errors.New("owner unavailable")
	}}
	verified, err := verifier.VerifyAsset(context.Background(), domain.Asset{
		OwnerScenario: "image-tools", Ref: "out/cover.png", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		OperationID: "job-1", ModelID: "model-1", LicenseLane: "MIT",
		RightsStatus: "personal_use", ProvenanceRef: "image-tools:job-1",
	})
	require.NoError(t, err)
	require.False(t, verified, "an unqueryable owner cannot turn a proposed reference into evidence")
}

func TestImageToolsVerifierRecognizesManagedOutputKeys(t *testing.T) {
	lookups := 0
	v := &imageToolsAssetVerifier{baseURL: func(context.Context) (string, error) {
		lookups++
		return "", errors.New("test stops at discovery")
	}}
	asset := domain.Asset{OwnerScenario: "image-tools", OperationID: "job", ModelID: "model", LicenseLane: "MIT", ProvenanceRef: "image-tools:job"}
	for _, ref := range []string{"out/example.png", "out/../private/file", "outputs/job/cover.png", "inputs/example.png", "out/.owners/a/file", "out/", "out/file?query", "out/%2e%2e/file"} {
		asset.Ref = ref
		lookups = 0
		_, _ = v.VerifyAsset(t.Context(), asset)
		want := 0
		if ref == "out/example.png" {
			want = 1
		}
		require.Equal(t, want, lookups, ref)
	}

}
