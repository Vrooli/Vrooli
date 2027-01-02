package opparams

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The decoders are generated, so these tests assert the contract the generator
// promises rather than re-listing every field: declared keys become typed
// values, absent keys stay nil (so operation defaults apply), nested JSON keeps
// its shape, and a malformed persisted value fails closed instead of being
// silently dropped.

func TestDecodeInpaintParams(t *testing.T) {
	got, err := DecodeInpaintParams(map[string]string{
		"inpaint_crop_to_mask":             "true",
		"inpaint_context_pixels":           "96",
		"inpaint_neutralize_masked_pixels": "false",
		"prompt":                           "ignored: shared field, not in this schema",
	})
	if err != nil {
		t.Fatalf("DecodeInpaintParams: %v", err)
	}
	if got.CropToMask == nil || !*got.CropToMask {
		t.Errorf("inpaint_crop_to_mask = %v, want true", got.CropToMask)
	}
	if got.ContextPixels == nil || *got.ContextPixels != 96 {
		t.Errorf("inpaint_context_pixels = %v, want 96", got.ContextPixels)
	}
	if got.NeutralizeMaskedPixels == nil || *got.NeutralizeMaskedPixels {
		t.Errorf("inpaint_neutralize_masked_pixels = %v, want false", got.NeutralizeMaskedPixels)
	}
	if got.MaxEdgePx != nil {
		t.Errorf("absent inpaint_max_edge_px = %v, want nil", *got.MaxEdgePx)
	}
}

func TestDecodeInpaintParamsRejectsMalformedValue(t *testing.T) {
	if _, err := DecodeInpaintParams(map[string]string{"inpaint_context_pixels": "wide"}); err == nil {
		t.Fatal("expected a malformed persisted value to fail closed")
	}
}

func TestDecodeObjectRemovalParamsPreservesNestedJSON(t *testing.T) {
	raw := `{"maskExpansionPixels":8,"removalRegions":[{"x":0.1,"y":0.2,"width":0.3,"height":0.4}]}`
	got, err := DecodeObjectRemovalParams(map[string]string{
		"grow_px":           "4",
		"halo_threshold":    "12",
		"background_repair": raw,
	})
	if err != nil {
		t.Fatalf("DecodeObjectRemovalParams: %v", err)
	}
	if got.BackgroundRepair == nil {
		t.Fatal("background_repair did not decode")
	}
	if got.BackgroundRepair.MaskExpansionPixels == nil || *got.BackgroundRepair.MaskExpansionPixels != 8 {
		t.Errorf("maskExpansionPixels = %v, want 8", got.BackgroundRepair.MaskExpansionPixels)
	}
	if len(got.BackgroundRepair.RemovalRegions) != 1 {
		t.Fatalf("removalRegions length = %d, want 1", len(got.BackgroundRepair.RemovalRegions))
	}
	region := got.BackgroundRepair.RemovalRegions[0]
	if region.X != 0.1 || region.Y != 0.2 || region.Width != 0.3 || region.Height != 0.4 {
		t.Errorf("region = %+v, want the declared rectangle", region)
	}
	if got.GrowPx == nil || *got.GrowPx != 4 {
		t.Errorf("grow_px = %v, want 4", got.GrowPx)
	}
	if got.HaloThreshold == nil || *got.HaloThreshold != 12 {
		t.Errorf("halo_threshold = %v, want 12", got.HaloThreshold)
	}
}

func TestDecodeSegmentParamsRoundTripsPrompts(t *testing.T) {
	got, err := DecodeSegmentParams(map[string]string{
		"segmentation": `{"points":[{"x":0.4,"y":0.6},{"x":0.1,"y":0.2,"negative":true}],"box":{"x":0.1,"y":0.1,"width":0.5,"height":0.5}}`,
	})
	if err != nil {
		t.Fatalf("DecodeSegmentParams: %v", err)
	}
	if got.Segmentation == nil || len(got.Segmentation.Points) != 2 {
		t.Fatalf("points did not decode: %+v", got.Segmentation)
	}
	if got.Segmentation.Points[1].Negative == nil || !*got.Segmentation.Points[1].Negative {
		t.Errorf("second point negative = %v, want true", got.Segmentation.Points[1].Negative)
	}
	if got.Segmentation.Box == nil || got.Segmentation.Box.Width != 0.5 {
		t.Errorf("box did not decode: %+v", got.Segmentation.Box)
	}
	roundTrip, err := json.Marshal(got.Segmentation)
	if err != nil {
		t.Fatalf("marshal decoded prompts: %v", err)
	}
	if !json.Valid(roundTrip) {
		t.Fatalf("re-encoded prompts are not valid JSON: %s", roundTrip)
	}
}

func TestDecodeImageToObjectParamsDefault(t *testing.T) {
	got, err := DecodeImageToObjectParams(nil)
	if err != nil {
		t.Fatalf("DecodeImageToObjectParams(nil): %v", err)
	}
	if got.MeshResolution != nil {
		t.Errorf("absent mesh_resolution = %v, want nil so the caller default applies", *got.MeshResolution)
	}
	got, err = DecodeImageToObjectParams(map[string]string{"mesh_resolution": "128"})
	if err != nil || got.MeshResolution == nil || *got.MeshResolution != 128 {
		t.Fatalf("mesh_resolution = %+v, err = %v, want 128", got.MeshResolution, err)
	}
}

func TestPersistedParametersPreserveZeroAndListOrder(t *testing.T) {
	swap, err := DecodeFaceSwapParams(map[string]string{
		"all_faces": "false", "color_match": "0", "seed": "0", "prompt": "keep edges",
		"match": `["skin","hair_colour"]`, "extent": "", "unused": "ignored",
	})
	if err != nil || swap.AllFaces == nil || *swap.AllFaces || swap.ColorMatch == nil || *swap.ColorMatch != 0 || swap.Seed == nil || *swap.Seed != 0 || swap.Prompt == nil || *swap.Prompt != "keep edges" || swap.Extent != nil || !slices.Equal(swap.Match, []string{"skin", "hair_colour"}) {
		t.Fatalf("decode face controls = %#v, %v", swap, err)
	}
	pose, err := DecodePoseExtractParams(map[string]string{"box": "[0,0.4,1,0.9]", "max_people": "2", "prepare": "auto"})
	if err != nil || !slices.Equal(pose.Box, []float64{0, 0.4, 1, 0.9}) || *pose.MaxPeople != 2 || *pose.Prepare != "auto" {
		t.Fatalf("pose controls = %#v, %v", pose, err)
	}
}

func TestPersistedParametersRejectCorruptValuesWithContext(t *testing.T) {
	for key, raw := range map[string]string{"color_match": "NaN", "face_strength": "+Inf", "all_faces": "maybe", "match": "one", "seed": "1.5"} {
		if _, err := DecodeFaceSwapParams(map[string]string{key: raw}); err == nil || !strings.Contains(err.Error(), "face_swap: "+key+":") {
			t.Errorf("wanted field error for %s=%q, got %v", key, raw, err)
		}
	}
	if _, err := DecodeSegmentParams(map[string]string{"segmentation": "{"}); err == nil || !strings.Contains(err.Error(), "segment: segmentation:") {
		t.Errorf("got %v", err)
	}
}

func TestGeneratedParameterViewsRoundTrip(t *testing.T) {
	assertView(t, DecodeGarmentReplaceParams, map[string]string{"inpaint_feather_px": "2", "inpaint_grow_px": "0"}, `{"inpaint_feather_px":2,"inpaint_grow_px":0}`)
	assertView(t, DecodeColorTransferParams, map[string]string{"feather_px": "0.75", "flatten": "0", "luminance": "0.7", "strength": "0.5"}, `{"feather_px":0.75,"flatten":0,"luminance":0.7,"strength":0.5}`)
	assertView(t, DecodePoseChartSplitParams, map[string]string{"grid": "2x2", "gap": "0", "padding": "0.1"}, `{"gap":0,"grid":"2x2","padding":0.1}`)
	assertView(t, DecodePoseGenerateParams, map[string]string{"pose_cell": "3", "pose_grid": "2x2", "pose_strength": "0.25", "pose_prepare": "auto", "character_strength": "0.6"}, `{"character_strength":0.6,"pose_cell":3,"pose_grid":"2x2","pose_prepare":"auto","pose_strength":0.25}`)
	assertView(t, DecodeMaskCompositeParams, map[string]string{"feather_px": "0.5", "grow_px": "1"}, `{"feather_px":0.5,"grow_px":1}`)
	assertView(t, DecodeFaceRestoreParams, map[string]string{"fidelity": "0.6", "score_threshold": "0"}, `{"fidelity":0.6,"score_threshold":0}`)
	assertView(t, DecodeSceneGeometryParams, map[string]string{"support_roi": `{"x":0.1,"y":0.2,"width":0.4,"height":0.5}`}, `{"support_roi":{"height":0.5,"width":0.4,"x":0.1,"y":0.2}}`)
}

func assertView[T any](t *testing.T, decode func(map[string]string) (T, error), persisted map[string]string, want string) {
	t.Helper()
	view, err := decode(persisted)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(view)
	if err != nil || string(raw) != want {
		t.Errorf("%T round trip = %s, %v, want %s", view, raw, err, want)
	}
}

func TestRequiredFieldsUseValueAndStopOnError(t *testing.T) {
	d := decoder{op: "synthetic", values: map[string]string{"count": "7", "points": "[1,2.5]", "bad": "bad", "after": "4"}}
	var count, after int
	var points []float64
	read(&d, "count", &count, strconv.Atoi)
	read(&d, "points", &points, parseJSON)
	read(&d, "bad", &after, strconv.Atoi)
	read(&d, "after", &after, strconv.Atoi)
	if count != 7 || !slices.Equal(points, []float64{1, 2.5}) || after != 0 || d.err == nil || !strings.Contains(d.err.Error(), "synthetic: bad:") {
		t.Fatalf("values %d, %v, %d, error %v", count, points, after, d.err)
	}
}
