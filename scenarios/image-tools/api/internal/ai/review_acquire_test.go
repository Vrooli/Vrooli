package ai

import (
	"context"
	"errors"
	"strings"
	"testing"

	"image-tools/internal/opid"
)

// A caller who declined downloads must never receive unchecked output. The
// producer may be ready even when the local review tools are absent.
func TestDecliningDownloadsIncludesRequiredPictureChecks(t *testing.T) {
	eng, _, modelID := newTestEngine(t, opid.TextToImage, &fakeProvider{})
	eng.deps.ModelInstalled = func(id string) bool { return id == modelID }
	eng.deps.ReviewModels = []string{"classifier"}
	eng.deps.ReviewOutput = batchReview(func(context.Context, []byte) (ScanVerdict, error) {
		t.Fatal("cannot review without its model")
		return ScanVerdict{}, nil
	})
	eng.deps.AcquireModel = func(context.Context, string, string, func(int, string)) error {
		t.Fatal("silent safety download")
		return nil
	}
	no := false
	_, err := eng.Plan(context.Background(), PlanRequest{Operation: opid.TextToImage, ModelOverride: modelID, AutoAcquire: &no})
	if !errors.Is(err, ErrModelNotInstalled) || !strings.Contains(err.Error(), "classifier") {
		t.Fatalf("expected missing required model, got %v", err)
	}
}

func TestDecliningDownloadsAppliesToLatePictureChecks(t *testing.T) {
	eng, store, id := newTestEngine(t, opid.TextToImage, &fakeProvider{})
	forceNSFWCapable(t, eng, id, false)
	observed := &recordingStore{Store: store}
	eng.deps.Store = observed
	eng.deps.ModelInstalled = func(name string) bool { return name == id || name == "classifier" }
	eng.deps.ReviewModels = []string{"classifier"}
	eng.deps.ReviewOutput = batchReview(func(context.Context, []byte) (ScanVerdict, error) {
		return ScanVerdict{}, &ReviewWeightsMissing{IDs: []string{"age"}}
	})
	eng.deps.AcquireModel = func(context.Context, string, string, func(int, string)) error {
		t.Fatal("acquired late review dependency despite opt-out")
		return nil
	}
	payload := t2iPayload(id)
	payload.InstalledOnly = true
	_, err := runJobResult(t, eng, opid.TextToImage, payload)
	if !errors.Is(err, ErrSafetyUnavailable) || !errors.Is(err, ErrModelNotInstalled) || len(observed.deleted) != 1 {
		t.Fatalf("unreviewed result, error = %v, deleted %v", err, observed.deleted)
	}
}
