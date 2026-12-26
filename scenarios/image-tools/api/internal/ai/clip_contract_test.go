package ai

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/capacity"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/opid"
	"image-tools/internal/technique"
	"image-tools/internal/video"
)

func TestClipAdmissionTakesOneSnapshotAndRejectsContradictoryDevices(t *testing.T) {
	engine, id := newCapacityTestEngine(t, opid.Deblur, &fakeProvider{}, &fakeBroker{})
	engine.deps.CPU = func(context.Context, string, int64) (capacity.MemoryLease, error) { return &memoryTestLease{}, nil }
	engine.deps.Memory = engine.deps.CPU
	engine.deps.AcquireModelUse = func(string) (func(), error) { return func() {}, nil }
	calls := 0
	engine.deps.CustomModels = func(context.Context) ([]models.Model, error) { calls++; return nil, nil }
	job := jobs.Job{ID: "clip", Operation: video.DeblurOperation}
	profile := ClipModelProfile{ModelID: id, ForceCPU: true}
	a, err := engine.AdmitClipModel(t.Context(), job, profile, ClipModelOptions{})
	if a.Release != nil {
		defer a.Release(t.Context())
	}
	if err != nil || calls != 1 {
		t.Errorf("snapshot reads=%d err=%v", calls, err)
	}
	b, err := engine.AdmitClipModel(t.Context(), job, profile, ClipModelOptions{RequireGPU: true})
	if b.Release != nil {
		defer b.Release(t.Context())
	}
	if err == nil {
		t.Error("accepted CPU-only worker for a GPU requirement")
	}
}

// Build command lines only. A reference must reach the worker in exactly
// the role its profile authorized.
func TestClipWorkerBindsInputsAndRechecksModels(t *testing.T) {
	registry, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	const vace = "wan21-vace-13b"
	generator, _ := registry.ByID(vace)
	eng := &Engine{deps: Deps{Registry: registry, RightsEvaluator: allowRightsForTest, ModelsRoot: t.TempDir()}}
	segment := &video.SegmentRequest{Points: []video.SegmentPoint{{X: 0.2, Y: 0.4}}, FPS: 12, Mode: "cutout", UseBackgroundImage: true}
	track := ClipModelProfile{ModelID: "hyperswap-1a-256", MinimumSimilarity: 0.8, MinimumMargin: 0.2, MinimumPoseSimilarity: 0.9, MinimumIOU: 0.6, LandmarkTracking: true, MotionCompensation: true}
	for _, tc := range []struct {
		name, op, ref string
		profile       ClipModelProfile
		params        ClipWorkerParams
		aux           models.Model
		gpu           bool
		want          []string
	}{
		{"animation", video.AnimateOperation, "picture", ClipModelProfile{ModelID: vace}, ClipWorkerParams{Prompt: "blue", Seed: 42}, models.Model{}, true, []string{"--image", "picture", "--seed", "42", "--prompt=blue"}},
		{"continuation", video.ContinueOperation, "", ClipModelProfile{ModelID: vace}, ClipWorkerParams{}, models.Model{}, true, []string{"image_tools_sidecar.clip_continue"}},
		{"missing CUDA", video.ContinueOperation, "", ClipModelProfile{ModelID: vace}, ClipWorkerParams{}, models.Model{}, false, nil},
		{"missing still", video.AnimateOperation, "", ClipModelProfile{ModelID: vace}, ClipWorkerParams{}, models.Model{}, true, nil},
		{"segmentation", video.SegmentOperation, "wall", ClipModelProfile{ModelID: "segformer-b2-clothes"}, ClipWorkerParams{Segment: segment}, models.Model{}, false, []string{"--background-image", "wall", "cpu"}},
		{"missing background", video.SegmentOperation, "", ClipModelProfile{ModelID: "segformer-b2-clothes"}, ClipWorkerParams{Segment: segment}, models.Model{}, false, nil},
		{"missing points", video.SegmentOperation, "", ClipModelProfile{ModelID: "segformer-b2-clothes"}, ClipWorkerParams{}, models.Model{}, false, nil},
		{"invalid points", video.SegmentOperation, "", ClipModelProfile{ModelID: "segformer-b2-clothes"}, ClipWorkerParams{Segment: &video.SegmentRequest{}}, models.Model{}, false, nil},
		{"tracking", video.FaceSwapOperation, "source", track, ClipWorkerParams{}, models.Model{}, false, []string{"--reference", "source", "--track-iou", "--motion-compensation", "--landmark-tracking"}},
		{"appearance", video.AppearanceOperation, "", ClipModelProfile{ModelID: "segformer-b2-clothes", AppearanceMethod: "vace"}, ClipWorkerParams{Parts: []string{"hat", "shirt"}}, generator, true, []string{"--method", "vace", "--part", "hat", "shirt", "--generator-model", "cuda"}},
		{"removed generator", video.AppearanceOperation, "", ClipModelProfile{ModelID: "segformer-b2-clothes"}, ClipWorkerParams{}, models.Model{ID: "gone"}, true, nil},
		{"removed model", video.DeblurOperation, "", ClipModelProfile{ModelID: "gone"}, ClipWorkerParams{}, models.Model{}, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(t.Context(), clipModelKey{}, admittedClipModel{profile: tc.profile, operation: tc.op, generator: tc.aux, use: models.RightsUseLocalInference})
			if tc.gpu {
				ctx = context.WithValue(ctx, gpuDeviceContextKey{}, "GPU-fake")
			}
			build, err := eng.ClipModelWorker(ctx, "/test/python", tc.ref, tc.params)
			if tc.want == nil {
				if err == nil || build != nil {
					t.Fatal("worker accepted invalid inputs")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			args := build(ctx).Args
			for _, value := range tc.want {
				if !slices.Contains(args, value) {
					t.Errorf("expected %q in %v", value, args)
				}
			}
			if tc.op != video.FaceSwapOperation && slices.Contains(args, "--reference") {
				t.Errorf("duplicated reference in %v", args)
			}
		})
	}
}

func TestClipProfileRejectsInvalidBoundsAndMissingGenerators(t *testing.T) {
	p := ClipModelProfile{ModelID: "model", MinimumIOU: 0.8, AppearanceMethod: "vace", AppearanceGeneratorID: "generator"}
	if err := p.Validate(video.AppearanceOperation); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []ClipModelProfile{{}, {ModelID: "m"}, {ModelID: "m", MinimumIOU: 2}, {ModelID: "m", MinimumIOU: 1, AppearanceMethod: "bad"}, {ModelID: "m", MinimumIOU: 1, AppearanceMethod: "vace"}} {
		if err := bad.Validate(video.AppearanceOperation); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if p.Validate(video.FaceSwapOperation) == nil {
		t.Fatal("accepted undefined tracking thresholds")
	}
	p.MinimumMargin, p.MinimumSimilarity, p.MinimumPoseSimilarity = 0.2, 0.8, 0.7
	if p.Validate(video.FaceSwapOperation) == nil {
		t.Fatal("accepted weaker pose threshold")
	}
	p.ForceCPU = true
	if p.Validate(video.ContinueOperation) == nil || p.Validate(video.AppearanceOperation) == nil {
		t.Fatal("accepted CPU-only conditioning")
	}
}

func TestVACEAdmissionRequiresEnabledModelAndSufficientVRAM(t *testing.T) {
	rig := newRouteRig(t, gpuHost, func(d *Deps) {
		d.Enabled = func(context.Context) (map[string]bool, error) { return map[string]bool{"wan21-vace-13b": true}, nil }
		d.Probe = capabilities.FakeProbe{Host: capabilities.Host{OS: "linux", Arch: "amd64", GPUs: []capabilities.GPU{{UUID: "GPU-test", VRAMBytes: 64 << 30}}}}
	})
	engine := rig.engine
	job := jobs.Job{Operation: video.ContinueOperation}
	const id = "wan21-vace-13b"
	m, _, err := engine.planClipModel(t.Context(), job, id)
	if err != nil || m.ID != id {
		t.Fatalf("plan id=%s err=%v", m.ID, err)
	}
	if _, _, err = engine.planClipModel(t.Context(), job, "missing"); err == nil {
		t.Fatal("accepted missing VACE model")
	}
	engine.deps.Enabled = func(context.Context) (map[string]bool, error) { return map[string]bool{id: false}, nil }
	if _, _, err = engine.planClipModel(t.Context(), job, id); err == nil {
		t.Fatal("accepted disabled model")
	}
	engine.deps.Probe = capabilities.FakeProbe{Host: noGPUHost}
	if _, _, err = engine.planClipModel(t.Context(), job, id); err == nil || !strings.Contains(err.Error(), "VRAM") {
		t.Fatalf("missing VRAM: %v", err)
	}
}

func TestNativeClipRequiresReservedAcceleratorBeforeWorker(t *testing.T) {
	rig := newRouteRig(t, noGPUHost, func(d *Deps) {
		d.Capacity = &fakeBroker{}
		d.CPU = func(context.Context, string, int64) (capacity.MemoryLease, error) { return &memoryTestLease{}, nil }
		d.Memory = d.CPU
		d.AcquireModelUse = func(string) (func(), error) { return func() {}, nil }
		d.Enabled = func(context.Context) (map[string]bool, error) { return map[string]bool{"wan22-ti2v-5b-q8": true}, nil }
	})
	e := rig.engine
	profile := ClipModelProfile{ModelID: "wan22-ti2v-5b-q8"}
	a, err := e.AdmitClipModel(t.Context(), jobs.Job{ID: "clip", Operation: video.GenerateOperation}, profile, ClipModelOptions{RequireGPU: true})
	if a.Release != nil {
		defer a.Release(t.Context())
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.PrepareClipInference(a.Context); err == nil || a.Meta["capacity_fallback"] != "gpu_not_observed" {
		t.Fatalf("required GPU without observed hardware: err=%v meta=%v", err, a.Meta)
	}
}

func TestTwoModelClipDefersDeviceAndReleasesBothModelsBeforeReview(t *testing.T) {
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprintf("busy=%v", busy), func(t *testing.T) {
			registry, err := models.Load()
			if err != nil {
				t.Fatal(err)
			}
			const parser, generator = "segformer-b2-clothes", "wan21-vace-13b"
			model, ok := registry.ByID(parser)
			if !ok {
				t.Fatal("test parser missing")
			}
			broker := &fakeBroker{degrade: busy}
			e, _ := newCapacityTestEngineForModel(t, opid.Segment, model, &fakeProvider{}, broker)
			provider := &execProvider{
				backendProcess: backendProcess{name: models.BackendDiffusers, program: "stub", gpuCapable: true, lookPath: func(string) (string, error) { return "/test/python", nil }},
				techniques: technique.Single(opid.TextToImage, func(backends.Request, string) ([]string, error) {
					t.Fatal("admission must never execute a model")
					return nil, nil
				}),
			}
			if err := e.deps.Backends.Register(provider); err != nil {
				t.Fatal(err)
			}
			e.deps.Enabled = func(context.Context) (map[string]bool, error) {
				return map[string]bool{parser: true, generator: true}, nil
			}
			e.deps.CPU = func(context.Context, string, int64) (capacity.MemoryLease, error) { return &memoryTestLease{}, nil }
			e.deps.Memory = e.deps.CPU
			var locks, releases []string
			e.deps.AcquireModelUse = func(id string) (func(), error) {
				locks = append(locks, id)
				return func() { releases = append(releases, id) }, nil
			}
			p := ClipModelProfile{ModelID: parser, MinimumIOU: 0.65, AppearanceMethod: "vace", AppearanceGeneratorID: generator}
			job := jobs.Job{ID: "appearance", Operation: video.AppearanceOperation}
			a, err := e.AdmitClipModel(t.Context(), job, p, ClipModelOptions{})
			if a.Release != nil {
				defer a.Release(t.Context())
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(locks, []string{parser, generator}) || len(releases) != 0 || broker.claimN != 0 {
				t.Fatalf("before preparation: held=%v released=%v claims=%d", locks, releases, broker.claimN)
			}
			prepared, err := e.PrepareClipInference(a.Context)
			if busy {
				if !errors.Is(err, jobs.ErrPreparedAdmissionBusy) {
					t.Fatalf("expected deferral on denied device, got %v", err)
				}
			} else if err != nil || ClipGPUUUID(prepared) != "GPU-test" {
				t.Fatalf("prepared err=%v device metadata=%v", err, a.Meta)
			}
			if err := ReleaseClipInference(a.Context); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(releases, []string{generator, parser}) || broker.released != "clm-test" {
				t.Fatalf("released=%v device=%q", releases, broker.released)
			}
			if err := a.Release(t.Context()); err != nil || len(releases) != 2 {
				t.Fatalf("terminal release %v err=%v", releases, err)
			}
		})
	}
}
