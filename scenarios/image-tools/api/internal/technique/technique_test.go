package technique

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"image-tools/internal/adapters"
	"image-tools/internal/backends"
	"image-tools/internal/models"
	"image-tools/internal/storage"
)

// TestArgBuilders pins each technique's argv assembly (the part testable without
// the real binary).
func TestArgBuilders(t *testing.T) {
	// CPU requests select a software Vulkan device; device selection has its
	// own more detailed tests.
	withDevices(t, []VulkanDevice{{Index: 2, Name: "software", Software: true}}, nil)
	req := func(op string, in []string, params map[string]string) backends.Request {
		return backends.Request{
			Operation: op,
			Model:     models.Model{ID: "m1", Architecture: "sd15"},
			ModelDir:  "/models/m1",
			InputKeys: in,
			Output:    storage.OutputTarget{LocalPath: "/out.png"},
			Params:    params,
		}
	}
	cases := []struct {
		name string
		args []string
		err  bool
		want []string // substrings that must appear in argv
	}{
		{
			name: "sd text",
			args: mustArgs(t, StableDiffusionCpp, req("text_to_image", nil, map[string]string{"prompt": "cat", "steps": "30"})),
			want: []string{"-m", "/models/m1", "-p", "cat", "--steps", "30", "-o", "/out.png"},
		},
		{
			name: "sd img2img needs input",
			err:  argErr(StableDiffusionCpp, req("image_to_image", nil, map[string]string{"prompt": "x"})),
		},
		{
			name: "iopaint needs mask",
			err:  argErr(Iopaint, req("object_removal", []string{"/in.png"}, nil)),
		},
		{
			name: "realesrgan scale",
			// Uses the release's bundled model name (resolved relative to the
			// binary), not a -m dir or the image-tools model id.
			args: mustArgs(t, Realesrgan, req("upscale", []string{"/in.png"}, map[string]string{"scale": "2"})),
			want: []string{"-i", "/in.png", "-o", "/out.png", "-s", "2", "-n", "realesr-animevideov3"},
		},
		{
			name: "realesrgan 4x upscale uses the perceptually best bundled model",
			args: mustArgs(t, Realesrgan, req("upscale", []string{"/in.png"}, nil)),
			want: []string{"-i", "/in.png", "-o", "/out.png", "-s", "4", "-n", "realesrgan-x4plus"},
		},
		{
			name: "realesrgan denoise",
			args: mustArgs(t, Realesrgan, req("denoise", []string{"/in.png"}, map[string]string{"denoise": "3"})),
			want: []string{"-i", "/in.png", "-o", "/out.png", "-s", "4", "-n", "realesr-animevideov3"},
		},
		{
			name: "rembg",
			args: mustArgs(t, Rembg, req("background_removal", []string{"/in.png"}, nil)),
			want: []string{"i", "-m", "m1", "/in.png", "/out.png"},
		},
		{
			name: "rembg background_replace",
			args: mustArgs(t, Rembg, req("background_replace", []string{"/in.png"}, map[string]string{"background_color": "240,240,240,255"})),
			want: []string{"i", "-m", "m1", "--bgcolor", "240,240,240,255", "/in.png", "/out.png"},
		},
		{
			name: "rembg background_replace needs color",
			err:  argErr(Rembg, req("background_replace", []string{"/in.png"}, nil)),
		},
		{
			name: "llama.cpp caption",
			args: mustArgs(t, LlamaCppCaption, func() backends.Request {
				r := req("caption", []string{"/in.png"}, map[string]string{"prompt": "alt text", "max_tokens": "48", "temperature": "0.2"})
				r.Model.Source.Assets = []models.Asset{
					{Filename: "model.gguf", Kind: models.ArtifactGGUF},
					{Filename: "mmproj-model.gguf", Kind: models.ArtifactGGUF},
				}
				return r
			}()),
			want: []string{"--verbosity", "0", "-m", "/models/m1/model.gguf", "--mmproj", "/models/m1/mmproj-model.gguf", "--image", "/in.png", "-p", "alt text", "-n", "48", "--temp", "0.2"},
		},
		{
			name: "llama.cpp caption needs mmproj",
			err: func() bool {
				r := req("caption", []string{"/in.png"}, nil)
				r.Model.Source.Assets = []models.Asset{{Filename: "model.gguf", Kind: models.ArtifactGGUF}}
				return argErr(LlamaCppCaption, r)
			}(),
		},
		{
			name: "diffusers edit_instruct",
			args: mustArgs(t, DiffusersEditInstruct, func() backends.Request {
				r := req("edit_instruct", []string{"/in.png"}, map[string]string{"prompt": "make it winter", "cfg_scale": "7.5", "strength": "1.5", "seed": "42", "steps": "30", "negative_prompt": "blurry", "width": "896", "height": "1152"})
				r.Model.Runtime.Family = "instruct-pix2pix"
				return r
			}()),
			// The pipeline class is selected by --family, not hardcoded. --steps and
			// --negative-prompt are passed only when explicitly requested.
			want: []string{"-m", "image_tools_sidecar.edit_instruct", "--model", "/models/m1", "--family", "instruct-pix2pix", "--image", "/in.png", "--prompt", "make it winter", "--out", "/out.png", "--width", "896", "--height", "1152", "--steps", "30", "--guidance", "7.5", "--image-guidance", "1.5", "--negative-prompt", "blurry", "--seed", "42"},
		},
		{
			name: "diffusers edit_instruct needs input",
			err: func() bool {
				r := req("edit_instruct", nil, map[string]string{"prompt": "x"})
				r.Model.Runtime.Family = "instruct-pix2pix"
				return argErr(DiffusersEditInstruct, r)
			}(),
		},
		{
			name: "diffusers edit_instruct needs a runtime family",
			err:  argErr(DiffusersEditInstruct, req("edit_instruct", []string{"/in.png"}, map[string]string{"prompt": "x"})),
		},
		{
			name: "diffusers face_swap sends target then face with the default instruction",
			args: mustArgs(t, DiffusersFaceSwapInstruct, func() backends.Request {
				r := req("face_swap", []string{"/target.png", "", "/face.png"}, map[string]string{"seed": "5"})
				r.Model.Runtime.Family = "flux-2-klein"
				return r
			}()),
			want: []string{"-m", "image_tools_sidecar.edit_instruct", "--model", "/models/m1", "--family", "flux-2-klein", "--image", "/target.png", "--image", "/face.png", "--prompt", FaceSwapInstruction, "--out", "/out.png", "--seed", "5"},
		},
		{
			name: "diffusers face_swap keeps a caller prompt and needs a face image",
			err: func() bool {
				r := req("face_swap", []string{"/target.png"}, map[string]string{"prompt": "x"})
				r.Model.Runtime.Family = "flux-2-klein"
				return argErr(DiffusersFaceSwapInstruct, r)
			}(),
		},
		{
			name: "diffusers txt2img",
			args: mustArgs(t, DiffusersText2Image, req("text_to_image", nil, map[string]string{
				"prompt": "a castle", "width": "512", "height": "768", "steps": "28", "cfg_scale": "6.0", "negative_prompt": "blurry", "seed": "42",
			})),
			want: []string{"-m", "image_tools_sidecar.text_to_image", "--model", "/models/m1", "--architecture", "sd15", "--prompt", "a castle", "--out", "/out.png", "--width", "512", "--height", "768", "--steps", "28", "--guidance", "6.0", "--negative-prompt", "blurry", "--seed", "42"},
		},
		{
			name: "diffusers txt2img needs a model architecture",
			err: func() bool {
				r := req("text_to_image", nil, map[string]string{"prompt": "x"})
				r.Model.Architecture = ""
				return argErr(DiffusersText2Image, r)
			}(),
		},
		{
			name: "diffusers img2img threads strength",
			args: mustArgs(t, DiffusersImg2Img, req("image_to_image", []string{"/in.png"}, map[string]string{
				"prompt": "make it autumn", "strength": "0.5", "seed": "7",
			})),
			want: []string{"-m", "image_tools_sidecar.image_to_image", "--model", "/models/m1", "--architecture", "sd15", "--image", "/in.png", "--prompt", "make it autumn", "--out", "/out.png", "--strength", "0.5", "--seed", "7"},
		},
		{
			name: "diffusers img2img needs input",
			err:  argErr(DiffusersImg2Img, req("image_to_image", nil, map[string]string{"prompt": "x"})),
		},
		{
			name: "diffusers inpaint",
			args: mustArgs(t, DiffusersInpaint, req("inpaint", []string{"/in.png", "/mask.png"}, map[string]string{"prompt": "sky"})),
			want: []string{"-m", "image_tools_sidecar.inpaint", "--architecture", "sd15", "--image", "/in.png", "--mask", "/mask.png", "--prompt", "sky", "--out", "/out.png"},
		},
		{
			name: "diffusers inpaint threads strength + generation params",
			args: mustArgs(t, DiffusersInpaint, req("inpaint", []string{"/in.png", "/mask.png"}, map[string]string{
				"prompt": "sky", "strength": "0.6", "steps": "28", "cfg_scale": "6.0", "negative_prompt": "blurry", "seed": "42",
			})),
			want: []string{"--strength", "0.6", "--steps", "28", "--guidance", "6.0", "--negative-prompt", "blurry", "--seed", "42"},
		},
		{
			name: "diffusers inpaint needs a model architecture",
			err: func() bool {
				r := req("inpaint", []string{"/in.png", "/mask.png"}, map[string]string{"prompt": "x"})
				r.Model.Architecture = ""
				return argErr(DiffusersInpaint, r)
			}(),
		},
		{
			name: "diffusers outpaint reuses the inpaint sidecar",
			args: mustArgs(t, DiffusersInpaint, req("outpaint", []string{"/in.png", "/mask.png"}, map[string]string{"prompt": "extend the beach"})),
			want: []string{"-m", "image_tools_sidecar.inpaint", "--mask", "/mask.png", "--prompt", "extend the beach"},
		},
		{
			name: "diffusers background_replace reuses the inpaint sidecar",
			args: mustArgs(t, DiffusersInpaint, req("background_replace", []string{"/in.png", "/mask.png"}, map[string]string{"prompt": "a studio backdrop"})),
			want: []string{"-m", "image_tools_sidecar.inpaint", "--mask", "/mask.png", "--prompt", "a studio backdrop"},
		},
		{
			name: "diffusers inpaint needs a mask",
			err:  argErr(DiffusersInpaint, req("outpaint", []string{"/in.png"}, map[string]string{"prompt": "x"})),
		},
		{
			name: "onnx colorize sidecar dispatch",
			args: mustArgs(t, OnnxSidecar, req("colorize", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.colorize", "--image", "/in.png", "--out", "/out.png"},
		},
		{
			name: "onnx depth sidecar dispatch",
			args: mustArgs(t, OnnxSidecar, req("depth_map", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.depth", "--image", "/in.png", "--out", "/out.png"},
		},
		{
			name: "MoGe scene geometry sidecar dispatches pinned model artifact",
			args: mustArgs(t, OnnxSidecar, func() backends.Request {
				r := req("scene_geometry", []string{"/in.png"}, map[string]string{"support_roi": `{"x":0,"y":0.8,"width":1,"height":0.2}`})
				r.Model.Source.Assets = []models.Asset{{Filename: "model.onnx", Kind: models.ArtifactONNX}}
				return r
			}()),
			want: []string{"-m", "image_tools_sidecar.geometry", "--model", "/models/m1/model.onnx", "--image", "/in.png", "--out", "/out.png", "--model-id", "m1", "--support-roi", `{"height":0.2,"width":1,"x":0,"y":0.8}`},
		},
		{
			name: "onnx deblur sidecar dispatch",
			args: mustArgs(t, OnnxSidecar, req("deblur", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.deblur", "--image", "/in.png", "--out", "/out.png"},
		},
		{
			name: "onnx detection sidecar dispatch",
			args: mustArgs(t, OnnxSidecar, req("object_detection", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.detect", "--image", "/in.png", "--out", "/out.png"},
		},
		{
			name: "onnx segment sidecar dispatch",
			args: mustArgs(t, OnnxSidecar, req("segment", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.segment", "--model", "/models/m1", "--image", "/in.png", "--out", "/out.png"},
		},
		{
			name: "onnx tagging sidecar dispatch",
			args: mustArgs(t, OnnxSidecar, req("tagging", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.tagging", "--image", "/in.png", "--out", "/out.png"},
		},
		{
			name: "onnx nsfw sidecar dispatch",
			args: mustArgs(t, OnnxSidecar, req("nsfw_classify", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.nsfw", "--image", "/in.png", "--out", "/out.png"},
		},
		{
			// The age head needs its config.json (bin names) beside the ONNX file, so the
			// sidecar receives the model directory.
			name: "onnx age estimate sidecar dispatch",
			args: mustArgs(t, OnnxSidecar, req("age_estimate", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.age_estimate", "--model", "/models/m1", "--image", "/in.png", "--out", "/out.png", "--device", "cpu"},
		},
		{
			name: "onnx embedding sidecar dispatch",
			args: mustArgs(t, OnnxSidecar, req("embedding", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.embedding", "--image", "/in.png", "--out", "/out.png"},
		},
		{
			name: "python-sidecar colorize dispatch",
			args: mustArgs(t, PythonSidecar, req("colorize", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.colorize", "--model", "/models/m1", "--image", "/in.png", "--out", "/out.png"},
		},
		{
			// The restorer and its face detector live in one model dir; the
			// sidecar receives the dir, not a single ONNX file.
			name: "onnx face restore dispatch",
			args: mustArgs(t, OnnxSidecar, req("face_restore", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.face_restore", "--model", "/models/m1", "--image", "/in.png", "--out", "/out.png", "--device", "cpu"},
		},
		{
			name: "onnx face restore forwards the fidelity knob",
			args: mustArgs(t, OnnxSidecar, req("face_restore", []string{"/in.png"}, map[string]string{"fidelity": "0.9", "score_threshold": "0.4"})),
			want: []string{"-m", "image_tools_sidecar.face_restore", "--model", "/models/m1", "--image", "/in.png", "--out", "/out.png", "--device", "cpu", "--fidelity", "0.9", "--score-threshold", "0.4"},
		},
		{
			// The swapper, embedder, detector and occluder share one model dir; the
			// face comes from the third input (after the empty mask slot) and the
			// typed options travel as JSON.
			name: "onnx face swap dispatch",
			args: mustArgs(t, OnnxSidecar, req("face_swap", []string{"/in.png", "", "/face.png"}, map[string]string{"all_faces": "true", "color_match": "0.5"})),
			want: []string{"-m", "image_tools_sidecar.face_swap", "--model", "/models/m1", "--image", "/in.png", "--out", "/out.png", "--device", "cpu", "--reference", "/face.png", "--params", `{"all_faces":true,"color_match":0.5}`},
		},
		{
			name: "onnx face swap without a reference face",
			err:  argErr(OnnxSidecar, req("face_swap", []string{"/in.png"}, nil)),
		},
		{
			name: "python-sidecar old photo restore dispatch",
			args: mustArgs(t, PythonSidecar, req("old_photo_restore", []string{"/in.png"}, nil)),
			want: []string{"-m", "image_tools_sidecar.restore", "--model", "/models/m1", "--image", "/in.png", "--out", "/out.png"},
		},
		{
			name: "sam2 transformers segment dispatches normalized prompt on cpu",
			args: mustArgs(t, SAM2Sidecar, req("segment", []string{"/in.png"}, map[string]string{"segmentation": `{"points":[{"x":0.4,"y":0.7}]}`})),
			want: []string{"-m", "image_tools_sidecar.sam2", "--model", "/models/m1", "--image", "/in.png", "--out", "/out.png", "--device", "cpu", "--prompts", `{"points":[{"x":0.4,"y":0.7}]}`},
		},
		{
			name: "onnx rejects unknown op",
			err:  argErr(OnnxSidecar, req("text_to_image", []string{"/in.png"}, nil)),
		},
		{
			name: "python-sidecar rejects unknown op",
			err:  argErr(PythonSidecar, req("text_to_image", []string{"/in.png"}, nil)),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err {
				return // error path asserted by argErr
			}
			for _, w := range tc.want {
				if !slices.Contains(tc.args, w) {
					t.Errorf("argv %v missing %q", tc.args, w)
				}
			}
		})
	}
}

func TestOnnxModelPathResolution(t *testing.T) {
	req := backends.Request{Model: models.Model{Source: models.Source{Assets: []models.Asset{
		{Filename: "fallback.bin", Kind: models.ArtifactGeneric},
		{Filename: "model.onnx", Kind: models.ArtifactONNX},
	}}}}
	if got := OnnxModelPath(req, "/models/m1"); got != filepath.Join("/models/m1", "model.onnx") {
		t.Fatalf("onnx path = %q", got)
	}
	req.Model.Source.Assets = []models.Asset{{Filename: "first.bin"}}
	if got := OnnxModelPath(req, "/models/m1"); got != filepath.Join("/models/m1", "first.bin") {
		t.Fatalf("fallback asset path = %q", got)
	}
	req.Model.Source.Assets = nil
	if got := OnnxModelPath(req, "/models/m1"); got != "/models/m1" {
		t.Fatalf("empty assets path = %q", got)
	}
}

// TestNewSetRejectsDuplicateOp proves a backend cannot register two techniques
// for one op (a programming error surfaced at construction).
func TestNewSetRejectsDuplicateOp(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic on duplicate op")
		}
	}()
	NewSet(
		Technique{Name: "a", Op: "inpaint", Build: DiffusersInpaint},
		Technique{Name: "b", Op: "inpaint", Build: DiffusersInpaint},
	)
}

func TestStableDiffusionCppCPUFallbackPinsComputeAndWeights(t *testing.T) {
	args, err := StableDiffusionCpp(backends.Request{Operation: "text_to_image", GPU: false}, "/model")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(args, " ")
	for _, want := range []string{"--backend cpu", "--params-backend cpu"} {
		if !strings.Contains(got, want) {
			t.Fatalf("CPU fallback missing %q: %v", want, args)
		}
	}
}

func TestStableDiffusionCppBindsSeparatePinnedStillImageWeights(t *testing.T) {
	parts := &models.NativeImageArtifacts{Diffusion: "diffusion.gguf", TextEncoder: "encoder.gguf", VAE: "vae.safetensors"}
	req := backends.Request{Operation: "text_to_image", Model: models.Model{
		Backend: "stable-diffusion.cpp", Operations: []string{"text_to_image"},
		Runtime: models.Runtime{ImageArtifacts: parts},
		Source: models.Source{Assets: []models.Asset{
			{Filename: parts.Diffusion, Kind: models.ArtifactGGUF, SHA256: strings.Repeat("a", 64), MinBytes: 1},
			{Filename: parts.TextEncoder, Kind: models.ArtifactGGUF, SHA256: strings.Repeat("b", 64), MinBytes: 1},
			{Filename: parts.VAE, Kind: models.ArtifactSafetensors, SHA256: strings.Repeat("c", 64), MinBytes: 1},
		}},
	}}
	root := t.TempDir()
	args, err := StableDiffusionCpp(req, root)
	want := []string{"--diffusion-model", filepath.Join(root, parts.Diffusion), "--llm", filepath.Join(root, parts.TextEncoder), "--vae", filepath.Join(root, parts.VAE)}
	if err != nil || len(args) < len(want) || !slices.Equal(args[:len(want)], want) || slices.Contains(args, "-m") {
		t.Fatalf("component invocation = %v, %v", args, err)
	}
	req.Model.Source.Assets[2].SHA256 = ""
	if _, err := StableDiffusionCpp(req, root); err == nil {
		t.Fatal("accepted an unpinned VAE")
	}
}

func TestStableDiffusionCppUsesNativeImageSamplingDefaults(t *testing.T) {
	req := backends.Request{
		Operation: "text_to_image",
		Model: models.Model{
			Backend: "stable-diffusion.cpp", Operations: []string{"text_to_image"},
			Runtime: models.Runtime{ImageSampling: &models.NativeImageSampling{Steps: 8, CFGScale: 1}},
		},
	}
	for _, tc := range []struct {
		params map[string]string
		want   string
	}{
		{nil, "--cfg-scale 1 --steps 8"},
		{map[string]string{"steps": "12", "cfg_scale": "2.5"}, "--cfg-scale 2.5 --steps 12"},
	} {
		req.Params = tc.params
		args, err := StableDiffusionCpp(req, "/model")
		if err != nil || !strings.Contains(strings.Join(args, " "), tc.want) {
			t.Fatalf("argv = %v, %v, want %q", args, err, tc.want)
		}
	}
	req.Model.Runtime.ImageSampling.Steps = 0
	if _, err := StableDiffusionCpp(req, "/model"); err == nil {
		t.Fatal("accepted invalid image sampling")
	}
}

func TestStableDiffusionCppGatesImageGPUOptionsOnGPUExecution(t *testing.T) {
	registry, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	model, ok := registry.ByID("z-image-turbo-q3k")
	if !ok || model.Enabled {
		t.Fatal("expected disabled catalog candidate")
	}
	for _, gpu := range []bool{false, true} {
		args, err := StableDiffusionCpp(backends.Request{Operation: "text_to_image", Model: model, GPU: gpu}, "/model")
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(args, "--offload-to-cpu") != gpu || slices.Contains(args, "--diffusion-fa") != gpu {
			t.Fatalf("GPU=%t produced unexpected argv %v", gpu, args)
		}
	}
}

// sd-cli defaults to one compute thread per physical core, so a CPU job must
// pass its admitted thread budget or it runs far beyond the CPU it was granted.
func TestStableDiffusionCppCPUBindsAdmittedThreadBudget(t *testing.T) {
	args, err := StableDiffusionCpp(backends.Request{Operation: "text_to_image", CPUThreads: 4}, "/model")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(args, " "); !strings.Contains(got, " -t 4") {
		t.Fatalf("CPU sd-cli argv does not bind the admitted 4-thread budget: %v", args)
	}
	gpuArgs, err := StableDiffusionCpp(backends.Request{Operation: "text_to_image", GPU: true, CPUThreads: 4}, "/model")
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range gpuArgs {
		if arg == "-t" {
			t.Fatalf("GPU sd-cli argv must not take the CPU thread budget: %v", gpuArgs)
		}
	}
}

func mustArgs(t *testing.T, b ArgBuilder, req backends.Request) []string {
	t.Helper()
	args, err := b(req, req.ModelDir)
	if err != nil {
		t.Fatalf("build args: %v", err)
	}
	return args
}

func argErr(b ArgBuilder, req backends.Request) bool {
	_, err := b(req, req.ModelDir)
	return err != nil
}

// TestLoRAArgs covers the Phase 4 LoRA flag assembly: repeatable --lora
// <path>:<scale> from the request's conditioning stack, skipping non-LoRA
// adapters, and failing closed when a LoRA declares no weight file.
func TestLoRAArgs(t *testing.T) {
	dir := t.TempDir()
	weight := filepath.Join(dir, "lcm.safetensors")
	if err := os.WriteFile(weight, []byte("x"), 0o644); err != nil {
		t.Fatalf("write weight: %v", err)
	}

	req := backends.Request{
		Operation: "text_to_image",
		Adapters: []adapters.ResolvedAdapter{
			{ID: "lcm", Kind: adapters.KindLoRA, Scale: 0.8, Dir: dir},
			{ID: "cn", Kind: adapters.KindControlNet, Scale: 1.0, Dir: dir}, // skipped (not lora)
		},
	}
	args, err := LoRAArgs(req)
	if err != nil {
		t.Fatalf("LoRAArgs: %v", err)
	}
	want := []string{"--lora", weight + ":0.8"}
	if !slices.Equal(args, want) {
		t.Fatalf("LoRAArgs = %v, want %v", args, want)
	}

	// Fail closed when a LoRA adapter has no weight file in its dir.
	empty := t.TempDir()
	_, err = LoRAArgs(backends.Request{Adapters: []adapters.ResolvedAdapter{{ID: "x", Kind: adapters.KindLoRA, Dir: empty}}})
	if err == nil {
		t.Fatal("expected error for a LoRA with no weight file")
	}
}

// TestControlNetArgs covers the Phase 5 ControlNet flag assembly: repeatable
// --controlnet <dir>:<scale>:<image>, skipping non-ControlNet adapters, and
// failing closed on a missing dir or conditioning image.
func TestControlNetArgs(t *testing.T) {
	dir := t.TempDir()
	req := backends.Request{
		Operation: "text_to_image",
		Adapters: []adapters.ResolvedAdapter{
			{ID: "cn", Kind: adapters.KindControlNet, Scale: 0.9, Dir: dir, ConditioningImageKey: "/tmp/cond-0.png"},
			{ID: "lcm", Kind: adapters.KindLoRA, Scale: 1.0, Dir: dir}, // skipped (not controlnet)
		},
	}
	args, err := ControlNetArgs(req)
	if err != nil {
		t.Fatalf("ControlNetArgs: %v", err)
	}
	want := []string{"--controlnet", dir + ":0.9:/tmp/cond-0.png"}
	if !slices.Equal(args, want) {
		t.Fatalf("ControlNetArgs = %v, want %v", args, want)
	}
	// Fail closed when a ControlNet has no conditioning image.
	_, err = ControlNetArgs(backends.Request{Adapters: []adapters.ResolvedAdapter{{ID: "cn", Kind: adapters.KindControlNet, Dir: dir}}})
	if err == nil {
		t.Fatal("expected error for a controlnet with no conditioning image")
	}
	// Fail closed when a ControlNet has no installed dir.
	_, err = ControlNetArgs(backends.Request{Adapters: []adapters.ResolvedAdapter{{ID: "cn", Kind: adapters.KindControlNet, ConditioningImageKey: "/x.png"}}})
	if err == nil {
		t.Fatal("expected error for a controlnet with no installed dir")
	}
}

// TestIPAdapterArgs covers the Phase 6 IP-Adapter flag assembly: repeatable
// --ip-adapter <weightfile>:<scale>:<ref>, skipping other kinds, failing closed on
// a missing weight file or reference image.
func TestIPAdapterArgs(t *testing.T) {
	dir := t.TempDir()
	weight := filepath.Join(dir, "ip.safetensors")
	if err := os.WriteFile(weight, []byte("x"), 0o644); err != nil {
		t.Fatalf("write weight: %v", err)
	}
	req := backends.Request{
		Adapters: []adapters.ResolvedAdapter{
			{ID: "ip", Kind: adapters.KindIPAdapter, Scale: 0.6, Dir: dir, ConditioningImageKey: "/tmp/ref.png"},
		},
	}
	args, err := IPAdapterArgs(req)
	if err != nil {
		t.Fatalf("IPAdapterArgs: %v", err)
	}
	want := []string{"--ip-adapter", weight + ":0.6:/tmp/ref.png"}
	if !slices.Equal(args, want) {
		t.Fatalf("IPAdapterArgs = %v, want %v", args, want)
	}
	// Fail closed when the reference image is missing.
	_, err = IPAdapterArgs(backends.Request{Adapters: []adapters.ResolvedAdapter{{ID: "ip", Kind: adapters.KindIPAdapter, Dir: dir}}})
	if err == nil {
		t.Fatal("expected error for an ip-adapter with no reference image")
	}
}

// TestDiffusersBuildersEmitConditioning asserts the txt2img/img2img builders
// thread ControlNet + IP-Adapter flags through alongside LoRA.
func TestDiffusersBuildersEmitConditioning(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ip.safetensors"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write weight: %v", err)
	}
	req := backends.Request{
		Operation: "text_to_image",
		Model:     models.Model{ID: "m", Architecture: "sd15"},
		Params:    map[string]string{"prompt": "p"},
		Output:    storage.OutputTarget{LocalPath: "/out.png"},
		Adapters: []adapters.ResolvedAdapter{
			{ID: "cn", Kind: adapters.KindControlNet, Scale: 1, Dir: dir, ConditioningImageKey: "/cond.png"},
			{ID: "ip", Kind: adapters.KindIPAdapter, Scale: 0.6, Dir: dir, ConditioningImageKey: "/ref.png"},
		},
	}
	args, err := DiffusersText2Image(req, "/models/m")
	if err != nil {
		t.Fatalf("t2i: %v", err)
	}
	if !slices.Contains(args, "--controlnet") || !slices.Contains(args, "--ip-adapter") {
		t.Fatalf("text2image missing conditioning flags: %v", args)
	}
}

// TestStableDiffusionCppRejectsAdapters asserts sd.cpp fails closed on a
// conditioned request (adapters run on the diffusers sidecar).
func TestStableDiffusionCppRejectsAdapters(t *testing.T) {
	req := backends.Request{
		Operation: "text_to_image",
		Params:    map[string]string{"prompt": "x"},
		Adapters:  []adapters.ResolvedAdapter{{ID: "lcm", Kind: adapters.KindLoRA}},
	}
	if _, err := StableDiffusionCpp(req, "/models/m"); err == nil {
		t.Fatal("expected sd.cpp to reject conditioning adapters")
	}
}

// TestDiffusersBuildersEmitLoRA asserts the diffusers generate/img2img/inpaint
// builders thread the --lora flag through.
func TestDiffusersBuildersEmitLoRA(t *testing.T) {
	dir := t.TempDir()
	weight := filepath.Join(dir, "l.safetensors")
	if err := os.WriteFile(weight, []byte("x"), 0o644); err != nil {
		t.Fatalf("write weight: %v", err)
	}
	mk := func(op string, in []string) backends.Request {
		return backends.Request{
			Operation: op,
			Model:     models.Model{ID: "m", Architecture: "sd15"},
			InputKeys: in,
			Params:    map[string]string{"prompt": "p"},
			Output:    storage.OutputTarget{LocalPath: "/out.png"},
			Adapters:  []adapters.ResolvedAdapter{{ID: "l", Kind: adapters.KindLoRA, Scale: 1, Dir: dir}},
		}
	}
	t2i, err := DiffusersText2Image(mk("text_to_image", nil), "/models/m")
	if err != nil {
		t.Fatalf("t2i: %v", err)
	}
	if !slices.Contains(t2i, "--lora") {
		t.Fatalf("text2image missing --lora: %v", t2i)
	}
	i2i, err := DiffusersImg2Img(mk("image_to_image", []string{"/in.png"}), "/models/m")
	if err != nil {
		t.Fatalf("i2i: %v", err)
	}
	if !slices.Contains(i2i, "--lora") {
		t.Fatalf("img2img missing --lora: %v", i2i)
	}
	inp, err := DiffusersInpaint(mk("inpaint", []string{"/in.png", "/mask.png"}), "/models/m")
	if err != nil {
		t.Fatalf("inpaint: %v", err)
	}
	if !slices.Contains(inp, "--lora") {
		t.Fatalf("inpaint missing --lora: %v", inp)
	}
}

// A repo that ships only reduced-precision files (Juggernaut XL's fp16 variant)
// cannot be loaded without the variant selector, so every architecture-resolved
// generate path must pass the registry's declared variant, and a model with none
// must not gain one.
func TestDiffusersGeneratePathsPassTheDeclaredWeightVariant(t *testing.T) {
	mk := func(op string, in []string, variant string) backends.Request {
		return backends.Request{
			Operation: op,
			Model:     models.Model{ID: "juggernaut-xl-v9", Architecture: "sdxl", Runtime: models.Runtime{Variant: variant}},
			InputKeys: in,
			Params:    map[string]string{"prompt": "p"},
			Output:    storage.OutputTarget{LocalPath: "/out.png"},
		}
	}
	for _, tc := range []struct {
		name  string
		build func(variant string) ([]string, error)
	}{
		{"text_to_image", func(v string) ([]string, error) {
			return DiffusersText2Image(mk("text_to_image", nil, v), "/models/m")
		}},
		{"image_to_image", func(v string) ([]string, error) {
			return DiffusersImg2Img(mk("image_to_image", []string{"/in.png"}, v), "/models/m")
		}},
	} {
		with, err := tc.build("fp16")
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		i := slices.Index(with, "--variant")
		if i < 0 || i+1 >= len(with) || with[i+1] != "fp16" {
			t.Errorf("%s: want --variant fp16, got %v", tc.name, with)
		}
		without, err := tc.build("")
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if slices.Contains(without, "--variant") {
			t.Errorf("%s: a model with no declared variant must not pass one: %v", tc.name, without)
		}
	}
}

func TestDiffusersInpaintPinsRepoRevisionAndWeightVariant(t *testing.T) {
	r := backends.Request{
		Operation: "inpaint",
		Model: models.Model{
			ID: "sdxl-inpainting-0.1", Architecture: "sdxl",
			Runtime: models.Runtime{Variant: "fp16"},
			Source:  models.Source{Repo: models.RepoSource{RepoID: "diffusers/stable-diffusion-xl-1.0-inpainting-0.1", Revision: "115134f363124c53c7d878647567d04daf26e41e"}},
		},
		InputKeys: []string{"/source.png", "/mask.png"},
		Output:    storage.OutputTarget{LocalPath: "/out.png"},
		Params: map[string]string{
			"prompt": "empty stone table", "inpaint_crop_to_mask": "true",
			"inpaint_context_pixels": "96", "inpaint_max_edge_px": "1024",
			"inpaint_neutralize_masked_pixels": "true",
		},
	}
	args, err := DiffusersInpaint(r, "/models/sdxl-inpainting-0.1")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(args, " ")
	for _, want := range []string{
		"--variant fp16", "--model-revision 115134f363124c53c7d878647567d04daf26e41e",
		"--crop-to-mask", "--crop-context-pixels 96", "--crop-max-edge-px 1024",
		"--neutralize-masked-pixels",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("repo inpaint args %q missing %q", got, want)
		}
	}
}

func TestEditInstructThreadsLoRA(t *testing.T) {
	dir := t.TempDir()
	weight := filepath.Join(dir, "uncensored.safetensors")
	if err := os.WriteFile(weight, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := backends.Request{
		Operation: "edit_instruct",
		Model:     models.Model{ID: "flux-2-klein-4b", Architecture: "flux", Runtime: models.Runtime{Family: "flux-2-klein"}},
		InputKeys: []string{"/in.png"},
		Output:    storage.OutputTarget{LocalPath: "/out.png"},
		Params:    map[string]string{"prompt": "remove her top"},
		Adapters:  []adapters.ResolvedAdapter{{ID: "uncensored", Kind: adapters.KindLoRA, Dir: dir, Scale: 0.9}},
	}
	args, err := DiffusersEditInstruct(r, "/models/flux-2-klein-4b")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(args, "--lora") || !slices.Contains(args, weight+":0.9") {
		t.Fatalf("edit_instruct must thread the LoRA stack to the sidecar: %v", args)
	}
}

func TestInpaintOnInstructionFamilyRunsTheMaskedEdit(t *testing.T) {
	r := backends.Request{
		Operation: "inpaint",
		Model:     models.Model{ID: "flux-2-klein-4b", Architecture: "flux", Runtime: models.Runtime{Family: "flux-2-klein"}},
		InputKeys: []string{"/source.png", "/mask.png"},
		Output:    storage.OutputTarget{LocalPath: "/out.png"},
		Params: map[string]string{
			"prompt": "replace the book with a tablet", "seed": "7",
			"inpaint_grow_px": "8", "inpaint_feather_px": "20",
		},
	}
	args, err := DiffusersInpaint(r, "/models/flux-2-klein-4b")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(args, " ")
	for _, want := range []string{
		"-m image_tools_sidecar.masked_edit", "--family flux-2-klein", "--mask /mask.png",
		"--prompt replace the book with a tablet", "--grow-px 8", "--feather-px 20", "--seed 7",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("masked-edit args %q missing %q", got, want)
		}
	}
	if strings.Contains(got, "--full-frame") || strings.Contains(got, "image_tools_sidecar.inpaint") {
		t.Fatalf("a family inpaint must crop by default and never use the base-checkpoint inpaint module: %s", got)
	}
	r.Params["inpaint_crop_to_mask"] = "false"
	args, err = DiffusersInpaint(r, "/models/flux-2-klein-4b")
	if err != nil || !slices.Contains(args, "--full-frame") {
		t.Fatalf("crop_to_mask=false must request the full frame: %v %v", args, err)
	}
	r.Adapters = []adapters.ResolvedAdapter{{ID: "any-lora", Kind: adapters.KindLoRA}}
	if _, err := DiffusersInpaint(r, "/models/flux-2-klein-4b"); err == nil {
		t.Fatal("a LoRA with no resolvable weight file must be refused, not dropped")
	}
	dir := t.TempDir()
	weight := filepath.Join(dir, "style.safetensors")
	if err := os.WriteFile(weight, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.Adapters = []adapters.ResolvedAdapter{{ID: "style", Kind: adapters.KindLoRA, Dir: dir, Scale: 0.8}}
	args, err = DiffusersInpaint(r, "/models/flux-2-klein-4b")
	if err != nil || !slices.Contains(args, "--lora") || !slices.Contains(args, weight+":0.8") {
		t.Fatalf("a LoRA on a masked family edit must reach the sidecar: %v %v", args, err)
	}
	r.Adapters = []adapters.ResolvedAdapter{{ID: "cn", Kind: adapters.KindControlNet}}
	if _, err := DiffusersInpaint(r, "/models/flux-2-klein-4b"); err == nil {
		t.Fatal("ControlNet on an instruction family must be refused, not dropped")
	}
}

func TestSegmentTextPromptUsesTheGroundedAdapter(t *testing.T) {
	segment := func(prompt string) []string {
		t.Helper()
		args, err := SAM2Sidecar(backends.Request{
			Operation: "segment", InputKeys: []string{"/in.png"},
			Output: storage.OutputTarget{LocalPath: "/mask.png"},
			Params: map[string]string{"segmentation": prompt},
		}, "/models/grounded-sam-2")
		if err != nil {
			t.Fatal(err)
		}
		return args
	}
	text := strings.Join(segment(`{"text":"the jacket"}`), " ")
	if !strings.Contains(text, "-m image_tools_sidecar.grounded_segment") || !strings.Contains(text, `{"text":"the jacket"}`) {
		t.Fatalf("text prompt args: %s", text)
	}
	if point := strings.Join(segment(`{"points":[{"x":0.4,"y":0.7}]}`), " "); !strings.Contains(point, "-m image_tools_sidecar.sam2") {
		t.Fatalf("point prompt must stay on the SAM 2.1 adapter: %s", point)
	}
}

func TestSemanticSegmentUsesTheParserAdapterForTextAndPoints(t *testing.T) {
	for _, prompt := range []string{`{"text":"her hair"}`, `{"points":[{"x":0.4,"y":0.7}]}`} {
		args, err := SemanticSegmentSidecar(backends.Request{
			Operation: "segment", GPU: true, InputKeys: []string{"/in.png"},
			Output: storage.OutputTarget{LocalPath: "/mask.png"},
			Params: map[string]string{"segmentation": prompt},
		}, "/models/segformer-b2-clothes")
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(args, " ")
		want := "-m image_tools_sidecar.semantic_segment --model /models/segformer-b2-clothes --image /in.png --out /mask.png --device cuda --prompts " + prompt
		if got != want {
			t.Fatalf("args for %s:\n got %s\nwant %s", prompt, got, want)
		}
	}
}

func TestOnnxRepairRequiresAndRetainsRemovalMask(t *testing.T) {
	r := backends.Request{Operation: "object_removal", InputKeys: []string{"/source.png", "/mask.png"}, Output: storage.OutputTarget{LocalPath: "/repaired.png"}}
	args, err := OnnxSidecar(r, "/models/big-lama")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(args, " ")
	if !strings.Contains(got, "-m image_tools_sidecar.lama") || !strings.Contains(got, "--mask /mask.png") {
		t.Fatalf("repair lost mask or ONNX adapter: %s", got)
	}
	r.InputKeys = r.InputKeys[:1]
	if _, err := OnnxSidecar(r, "/models/big-lama"); err == nil {
		t.Fatal("repair accepted missing mask")
	}
}

func TestOnnxSidecarReceivesExplicitAdmittedDevice(t *testing.T) {
	for _, tc := range []struct {
		gpu  bool
		want string
	}{{false, "cpu"}, {true, "cuda"}} {
		req := backends.Request{Operation: "background_removal", GPU: tc.gpu, InputKeys: []string{"/source.png"}, Output: storage.OutputTarget{LocalPath: "/out.png"}}
		args, err := OnnxSidecar(req, "/models/isnet")
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(args, " ")
		if !strings.Contains(got, "--device "+tc.want) {
			t.Errorf("GPU=%t args %q missing explicit --device %s", tc.gpu, got, tc.want)
		}
	}
}

func TestOnnxModelPathUsesValidatedBuildProfileOutput(t *testing.T) {
	req := backends.Request{Model: models.Model{
		ID:           "big-lama-1024-export",
		BuildProfile: &models.BuildProfile{Kind: "lama-onnx-fixed", OutputFilename: "lama_1024.onnx"},
		Source: models.Source{Assets: []models.Asset{
			{Filename: "lama-source.zip", Kind: models.ArtifactBinary},
			{Filename: "big-lama.safetensors", Kind: models.ArtifactSafetensors},
		}},
	}}
	if got, want := OnnxModelPath(req, "/models/big-lama-1024-export"), "/models/big-lama-1024-export/lama_1024.onnx"; got != want {
		t.Fatalf("derived ONNX path = %q, want %q", got, want)
	}
}

// TestDiffusersFamilyModelsRouteGenerateAndTransformThroughTheirAdapter pins that
// a unified family model (runtime.family, e.g. FLUX.2 [klein]) runs text_to_image
// and image_to_image through its family adapter (--family), never the
// base-checkpoint --architecture path whose AutoPipeline cannot resolve it, and
// that conditioning adapters are refused on that route rather than dropped.
func TestDiffusersFamilyModelsRouteGenerateAndTransformThroughTheirAdapter(t *testing.T) {
	mk := func(op string, in []string, params map[string]string) backends.Request {
		return backends.Request{
			Operation: op,
			Model: models.Model{
				ID: "flux-2-klein-4b", Architecture: models.ArchFlux,
				Runtime: models.Runtime{Family: "flux-2-klein"},
			},
			InputKeys: in,
			Output:    storage.OutputTarget{LocalPath: "/out.png"},
			Params:    params,
		}
	}
	t2i, err := DiffusersText2Image(mk("text_to_image", nil, map[string]string{
		"prompt": "a fox", "width": "1024", "height": "768", "steps": "4", "seed": "7",
	}), "/models/klein")
	if err != nil {
		t.Fatalf("text_to_image: %v", err)
	}
	wantT2I := []string{
		"-m", "image_tools_sidecar.text_to_image", "--model", "/models/klein", "--family", "flux-2-klein",
		"--prompt", "a fox", "--out", "/out.png", "--width", "1024", "--height", "768", "--steps", "4", "--seed", "7",
	}
	if !slices.Equal(t2i, wantT2I) {
		t.Fatalf("text_to_image argv\n got %v\nwant %v", t2i, wantT2I)
	}

	i2i, err := DiffusersImg2Img(mk("image_to_image", []string{"/in.png"}, map[string]string{"prompt": "anime style"}), "/models/klein")
	if err != nil {
		t.Fatalf("image_to_image: %v", err)
	}
	wantI2I := []string{
		"-m", "image_tools_sidecar.image_to_image", "--model", "/models/klein", "--family", "flux-2-klein",
		"--image", "/in.png", "--prompt", "anime style", "--out", "/out.png",
	}
	if !slices.Equal(i2i, wantI2I) {
		t.Fatalf("image_to_image argv\n got %v\nwant %v", i2i, wantI2I)
	}

	conditioned := mk("text_to_image", nil, map[string]string{"prompt": "x"})
	conditioned.Adapters = []adapters.ResolvedAdapter{{ID: "style", Kind: adapters.KindLoRA, Dir: t.TempDir()}}
	if _, err := DiffusersText2Image(conditioned, "/models/klein"); err == nil || !strings.Contains(err.Error(), "not supported on family") {
		t.Fatalf("family route must refuse conditioning adapters, got %v", err)
	}
}
