package video

import "testing"

func TestGenerationRequestRejectsUnsupportedGeometryAndFrameCounts(t *testing.T) {
	valid := GenerationRequest{Prompt: "a boat on a blue pond", Width: 256, Height: 160, Frames: 17, FPS: 8, Steps: 12}
	if err := valid.ValidateWan(); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []GenerationRequest{
		{Prompt: valid.Prompt, Width: 255, Height: 160, Frames: 17, FPS: 8, Steps: 12},
		{Prompt: valid.Prompt, Width: 256, Height: 160, Frames: 16, FPS: 8, Steps: 12},
		{Prompt: " ", Width: 256, Height: 160, Frames: 17, FPS: 8, Steps: 12},
	} {
		if err := invalid.ValidateWan(); err == nil {
			t.Fatalf("accepted invalid request: %+v", invalid)
		}
	}
}

func TestWanNativeProfileAdmissionBoundary(t *testing.T) {
	preview := GenerationRequest{Prompt: "An orange paper boat", Width: 384, Height: 384, Frames: 33, FPS: 8, Steps: 12}
	native := GenerationRequest{Prompt: preview.Prompt, Width: 832, Height: 480, Frames: 49, FPS: 16, Steps: 30}
	for _, request := range []GenerationRequest{preview, native} {
		if err := request.ValidateWan(); err != nil {
			t.Fatalf("%dx%d: %v", request.Width, request.Height, err)
		}
	}
	if preview.WanNeedsGPU() || !native.WanNeedsGPU() {
		t.Fatal("preview must permit CPU fallback and native video must require GPU admission")
	}
	native.Height = 496
	if err := native.ValidateWan(); err == nil {
		t.Fatal("accepted a request above the qualified 480p area")
	}
}

func TestLTXParametersUseQualifiedCanvasAndAudioCadence(t *testing.T) {
	valid := GenerationRequest{Prompt: "A cyclist passes by", Width: 640, Height: 384, Frames: 49, FPS: 24, Steps: 8}
	if err := valid.ValidateLTX(); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []GenerationRequest{
		{Prompt: valid.Prompt, Width: 832, Height: 480, Frames: 49, FPS: 24, Steps: 8},
		{Prompt: valid.Prompt, Width: 640, Height: 384, Frames: 45, FPS: 24, Steps: 8},
		{Prompt: valid.Prompt, Width: 640, Height: 384, Frames: 49, FPS: 16, Steps: 8},
		{Prompt: valid.Prompt, NegativePrompt: "cuts", Width: 640, Height: 384, Frames: 49, FPS: 24, Steps: 8},
	} {
		if err := invalid.ValidateLTX(); err == nil {
			t.Errorf("accepted parameters outside the LTX profile: %+v", invalid)
		}
	}
}
