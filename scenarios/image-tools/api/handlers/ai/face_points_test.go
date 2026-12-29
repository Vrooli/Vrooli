package ai

import (
	"testing"

	"image-tools/internal/opid"
	"image-tools/internal/opparams"
	"image-tools/internal/steps"
)

func TestFacePointSettingsReachWorker(t *testing.T) {
	p, err := stepParams(steps.Submission{Operation: opid.FaceSwap, Params: []byte(`{"source_point":"0.5,0.4","target_point":"0.875,0.52","all_faces":false}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err = validateOpParams(opid.FaceSwap, p); err != nil {
		t.Fatal(err)
	}
	got, err := opparams.DecodeFaceSwapParams(paramsMap(p))
	if err != nil || got.SourcePoint == nil || *got.SourcePoint != "0.5,0.4" || got.TargetPoint == nil || *got.TargetPoint != "0.875,0.52" {
		t.Fatalf("points lost: %+v, %v", got, err)
	}
	p.OpParams = opParamsStruct(t, map[string]any{"target_point": "1.5,0"})
	if err = validateOpParams(opid.FaceSwap, p); err == nil {
		t.Fatal("accepted out of bounds point")
	}
}
