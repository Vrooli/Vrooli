package ai

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"image-tools/internal/capabilities"
	"image-tools/internal/capacity"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/video"
)

func TestLandmarkTrackingRequiresCalibratedFacePoseProfile(t *testing.T) {
	profile := ClipModelProfile{
		ModelID: "test", LandmarkTracking: true, MinimumSimilarity: 0.58, MinimumMargin: 0.39,
	}
	if err := profile.Validate(video.FaceSwapOperation); err == nil {
		t.Fatal("landmark tracking accepted a face profile without pose coverage")
	}
	profile.MinimumPoseSimilarity = 0.70
	profile.MinimumIOU = 0.82
	if err := profile.Validate(video.FaceSwapOperation); err != nil {
		t.Fatal(err)
	}
	if err := profile.Validate(video.SegmentOperation); err == nil {
		t.Fatal("landmark tracking accepted a segmentation profile")
	}
}

func TestReferenceClipGPUHonorsBrokerVerdict(t *testing.T) {
	for _, tc := range []struct {
		name       string
		refused    bool
		brokerErr  error
		wantDevice string
	}{
		{name: "grant", wantDevice: "cuda"},
		{name: "full", refused: true, wantDevice: "cpu"},
		{name: "broker failure", brokerErr: errors.New("ledger offline"), wantDevice: "cpu"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broker := &fakeBroker{degrade: tc.refused, claimErr: tc.brokerErr}
			engine, id := newCapacityTestEngine(t, "face_swap", &fakeProvider{}, broker)
			model, _ := engine.ModelByID(id)
			group := newLeaseGroup(context.Background())
			defer func() {
				if err := group.release(context.Background()); err != nil {
					t.Error(err)
				}
			}()
			meta := map[string]string{"execution_device": "cpu"}
			err := engine.admitSidecarClipGPU(group, jobs.Job{ID: "test", Operation: video.FaceSwapOperation}, model, meta)
			if err != tc.brokerErr || meta["execution_device"] != tc.wantDevice || broker.claimedOpts.GPUUUID != "GPU-test" {
				t.Fatalf("unexpected admission: err=%v metadata=%v claim=%+v", err, meta, broker.claimedOpts)
			}
			uuid, _ := group.ctx.Value(gpuDeviceContextKey{}).(string)
			budget, _ := group.ctx.Value(gpuBudgetContextKey{}).(int64)
			if tc.wantDevice == "cuda" && budget != modelVRAMClaimBytes(model) {
				t.Fatalf("GPU budget %d does not match grant %d", budget, modelVRAMClaimBytes(model))
			}
			if tc.wantDevice != "cuda" && budget != 0 {
				t.Fatalf("CPU fallback inherited GPU budget %d", budget)
			}
			if (uuid == "GPU-test") != (tc.wantDevice == "cuda") {
				t.Fatalf("unexpected CUDA binding %q", uuid)
			}
		})
	}
}

type multigpuClipBroker struct {
	fakeBroker
	claimed  []string
	released []string
}

func (b *multigpuClipBroker) Claim(_ context.Context, _ string, _ int64, opts capacity.ClaimOptions) (capacity.Lease, error) {
	b.claimed = append(b.claimed, opts.GPUUUID)
	return capacity.Lease{
		ClaimID:      opts.GPUUUID,
		DegradeToCPU: opts.GPUUUID == "GPU-busy",
	}, nil
}

func (b *multigpuClipBroker) Release(_ context.Context, lease capacity.Lease) error {
	b.released = append(b.released, lease.ClaimID)
	return nil
}

func TestClipCUDATriesAnotherCompatibleDeviceAfterDenial(t *testing.T) {
	broker := &multigpuClipBroker{}
	engine, id := newCapacityTestEngine(t, "face_swap", &fakeProvider{}, broker)
	engine.deps.Probe = capabilities.FakeProbe{Host: capabilities.Host{GPUs: []capabilities.GPU{
		{Index: 0, UUID: "GPU-available", VRAMBytes: 16 << 30, VRAMUsedBytes: 6 << 30},
		{Index: 1, UUID: "GPU-busy", VRAMBytes: 16 << 30},
		{Index: 2, UUID: "non-cuda", VRAMBytes: 24 << 30},
	}}}
	model, _ := engine.ModelByID(id)
	group := newLeaseGroup(context.Background())
	meta := map[string]string{"execution_device": "cpu"}
	err := engine.admitSidecarClipGPU(group, jobs.Job{ID: "test", Operation: video.FaceSwapOperation}, model, meta)
	if err != nil {
		t.Error(err)
	}
	uuid, _ := group.ctx.Value(gpuDeviceContextKey{}).(string)
	if uuid != "GPU-available" || meta["gpu_uuid"] != uuid || meta["execution_device"] != "cuda" || meta["capacity_fallback"] != "" {
		t.Errorf("unexpected admission: CUDA binding %q, metadata %v", uuid, meta)
	}
	if !slices.Equal(broker.claimed, []string{"GPU-busy", "GPU-available"}) || !slices.Equal(broker.released, []string{"GPU-busy"}) {
		t.Errorf("unexpected lease sequence: claimed %v, released %v", broker.claimed, broker.released)
	}
	if err := group.release(context.Background()); err != nil {
		t.Error(err)
	}
	if !slices.Equal(broker.released, []string{"GPU-busy", "GPU-available"}) {
		t.Errorf("unexpected release sequence: %v", broker.released)
	}
}

func TestClipCUDAYieldsOnlyIdleLocalWeightsWhenAllDevicesAreBusy(t *testing.T) {
	broker := &ledgerBroker{total: 12 << 30}
	engine, registry := newYieldEngine(broker)
	idle := addResident(t, registry, broker, "sam2", "sam2-large", testGPU, 3<<30, time.Now())
	busy := addResident(t, registry, broker, "florence", "florence-2", testGPU, 2<<30, time.Now())
	busy.runner.gate <- struct{}{}
	defer func() { <-busy.runner.gate }()
	holdForAnotherOwner(t, broker, 2<<30)
	host := capabilities.Host{GPUs: []capabilities.GPU{{Index: 0, UUID: testGPU, VRAMBytes: 12 << 30}}}
	job := jobs.Job{ID: "clip-needs-vram", Operation: video.FaceSwapOperation}
	group := newLeaseGroup(t.Context())
	defer func() {
		if err := group.release(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	meta := map[string]string{"execution_device": "cpu"}
	granted, err := engine.admitClipCUDA(group, job, host, 7<<30, meta)
	if err != nil || !granted || ClipGPUUUID(group.ctx) != testGPU {
		t.Fatalf("clip grant = %t, error = %v, metadata = %v", granted, err, meta)
	}
	if idle.loaded() || !busy.loaded() || meta[evictedResidentsMetadataKey] != "sam2-large" ||
		meta["capacity_fallback"] != "" || broker.granted["resource/ollama"] != 2<<30 {
		t.Fatalf("idle = %t, busy = %t, metadata = %v, claims = %v", idle.loaded(), busy.loaded(), meta, broker.granted)
	}
}

func TestNativeVideoReadinessChecksVideoSupportBeforeAcquisition(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture executable uses a POSIX script")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	registry, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	model, _ := registry.ByID("wan21-t2v-13b-q8")
	probe := capabilities.FakeProbe{Host: capabilities.Host{OS: runtime.GOOS}}
	writeCLI := func(help string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, "sd"), []byte("#!/bin/sh\nprintf '%s\\n' '"+help+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeCLI("img_gen --backend --output-begin-idx --video-frames --diffusion-model --t5xxl --vae")
	if err := NativeVideoRuntimeReady(t.Context(), model, probe); err == nil {
		t.Fatal("image-only runtime passed video installation readiness")
	}
	writeCLI("vid_gen --backend --output-begin-idx --video-frames --diffusion-model --t5xxl --vae")
	if err := NativeVideoRuntimeReady(t.Context(), model, probe); err != nil {
		t.Fatal(err)
	}
}

func TestWanModelUsesItsPinnedDiffusionVariant(t *testing.T) {
	registry, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []struct{ id, filename string }{
		{"wan21-t2v-13b-q4", "Wan2.1-T2V-1.3B-Q4_K_S.gguf"},
		{"wan21-t2v-13b-q8", "Wan2.1-T2V-1.3B-Q8_0.gguf"},
	} {
		model, ok := registry.ByID(variant.id)
		if !ok {
			t.Fatalf("%s is missing", variant.id)
		}
		weights, err := wanModelWeights(model, t.TempDir())
		if err != nil || filepath.Base(weights.Diffusion) != variant.filename {
			t.Fatalf("%s resolves to %+v, %v", variant.id, weights, err)
		}
	}
}

func TestWanStagedWeightsRequireDistinctPinnedComponents(t *testing.T) {
	registry, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	model, _ := registry.ByID("wan21-t2v-13b-q8")
	legacy, err := wanModelWeights(model, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	model.Runtime.VideoArtifacts = map[string]string{
		"diffusion":            filepath.Base(legacy.Diffusion),
		"text_encoder":         filepath.Base(legacy.TextEncoder),
		"video_vae":            filepath.Base(legacy.VAE),
		"high_noise_diffusion": "high.gguf",
	}
	high := model.Source.Assets[0]
	high.Filename = "high.gguf"
	high.Kind = models.ArtifactGGUF
	high.SHA256 = "d03b2280e996172e55d91e8c41cc8a0c28fd89afc6ddbdb0572caa97fd8cc5a6"
	model.Source.Assets = append(model.Source.Assets, high)
	weights, err := wanModelWeights(model, t.TempDir())
	if err != nil || filepath.Base(weights.HighNoise) != high.Filename {
		t.Fatalf("staged weights = %+v, %v", weights, err)
	}
	model.Source.LocalPath = t.TempDir()
	model.Source.Checksum.Value = high.SHA256 // An external source can pin its whole directory separately.
	weights, err = wanModelWeights(model, t.TempDir())
	if err != nil || weights.HighNoise != filepath.Join(model.Source.LocalPath, high.Filename) ||
		weights.Diffusion != filepath.Join(model.Source.LocalPath, filepath.Base(legacy.Diffusion)) {
		t.Fatalf("external staged weights = %+v, %v", weights, err)
	}
	model.Runtime.VideoArtifacts["high_noise_diffusion"] = model.Runtime.VideoArtifacts["diffusion"]
	if _, err := wanModelWeights(model, t.TempDir()); err == nil {
		t.Fatal("accepted one file for both denoisers")
	}
}

func TestBoundedVideoOCRReleasesCUDAForCPURetry(t *testing.T) {
	broker := &fakeBroker{}
	registry, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	model, ok := registry.ByID("paddleocr")
	if !ok {
		t.Fatal("paddleocr is required for the CUDA qualification")
	}
	engine, _ := newCapacityTestEngineForModel(t, "ocr", model, &fakeProvider{}, broker)
	job := jobs.Job{ID: "bounded-ocr", Operation: video.OCROperation}
	admission, err := engine.AdmitClipOCRGPU(t.Context(), job, 4<<30)
	if err != nil || ClipGPUUUID(admission.Context) != "GPU-test" || broker.claimedPref != 4<<30 ||
		broker.claimedOpts.AllowReclaim {
		t.Fatalf("OCR CUDA admission = %+v, %v", admission, err)
	}
	release := admission.Release
	defer func() {
		if err := release(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	unrelated := errors.New("read sample: file missing")
	if retry, err := RetryClipOnCPU(admission.Context, unrelated); retry || err != unrelated {
		t.Fatalf("unrelated error retry: %v, %v", retry, err)
	}
	if retry, err := RetryClipOnCPU(admission.Context, errors.New("CUDA out of memory")); !retry || err != nil {
		t.Fatalf("allocation error retry: %v, %v", retry, err)
	}
	if admission.Context.Err() != nil {
		t.Fatalf("CPU retry lost its context: %v", admission.Context.Err())
	}

	broker.degrade = true
	admission, err = engine.AdmitClipOCRGPU(t.Context(), job, 4<<30)
	if err != nil || ClipGPUUUID(admission.Context) != "" || admission.Meta["capacity_fallback"] != "gpu_capacity_unavailable" {
		t.Fatalf("OCR CUDA denial = %+v, %v", admission, err)
	}
}

func TestLTXUsesPinnedComponentRoles(t *testing.T) {
	registry, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	model, ok := registry.ByID("ltx23-distilled-22b-q4")
	if !ok {
		t.Fatal("LTX is absent from the model registry")
	}
	weights, err := ltxModelWeights(model, t.TempDir())
	if err != nil || filepath.Base(weights.TextEncoder) != "gemma-3-12b-it-Q4_K_M.gguf" ||
		filepath.Base(weights.AudioVAE) != "ltx-2.3-22b-distilled_audio_vae.safetensors" {
		t.Fatalf("component mapping = %+v, %v", weights, err)
	}
	model.Runtime.VideoArtifacts["audio_vae"] = model.Runtime.VideoArtifacts["video_vae"]
	if _, err := ltxModelWeights(model, t.TempDir()); err == nil {
		t.Fatal("accepted duplicate video and audio decoder")
	}
}

func TestModeledClipAdmissionHoldsEscalationForInputRegardlessOfModelLabel(t *testing.T) {
	engine, id := newCapacityTestEngine(t, "face_swap", &fakeProvider{}, &fakeBroker{})
	engine.deps.ReviewModels = []string{"classifier"}
	engine.deps.ReviewEscalationModels = []string{"face-review", "age-review"}
	engine.deps.ModelInstalled = func(string) bool { return true }
	var held, released []string
	engine.deps.AcquireModelUse = func(id string) (func(), error) {
		held = append(held, id)
		return func() { released = append(released, id) }, nil
	}
	profile := ClipModelProfile{ModelID: id, MinimumSimilarity: 0.6, MinimumMargin: 0.2, ForceCPU: true}
	admission, err := engine.AdmitClipModel(context.Background(), jobs.Job{ID: "video", Operation: video.FaceSwapOperation}, profile, ClipModelOptions{})
	if admission.Release != nil {
		defer func() { _ = admission.Release(context.Background()) }()
	}
	if err == nil || !strings.Contains(err.Error(), "CPU, RAM and model-use admission") {
		t.Fatalf("expected deliberate missing CPU/RAM after review holds, got %v", err)
	}
	if !slices.Equal(held, []string{"classifier", "face-review", "age-review"}) {
		t.Fatalf("review holds=%v", held)
	}
	if err := admission.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(released, []string{"age-review", "face-review", "classifier"}) {
		t.Fatalf("releases=%v", released)
	}
}

func TestModeledClipCPUFallbackRequiresQualifiedModelAndReleasesGPU(t *testing.T) {
	for _, tc := range []struct {
		name      string
		capable   bool
		failure   error
		wantRetry bool
	}{
		{"eligible OOM", true, errors.New("CUDA out of memory"), true},
		{"no CPU path", false, errors.New("CUDA out of memory"), false},
		{"unrelated error", true, errors.New("invalid input"), false},
		{"unattributed host memory failure", true, errors.New("out of memory"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			released := 0
			meta := map[string]string{"execution_device": "cuda"}
			ctx := context.WithValue(context.Background(), gpuDeviceContextKey{}, "GPU-test")
			ctx = context.WithValue(ctx, gpuBudgetContextKey{}, int64(6<<30))
			ctx = context.WithValue(ctx, clipGPUReleaseKey{}, func(context.Context) error { released++; return nil })
			ctx = context.WithValue(ctx, clipModelKey{}, admittedClipModel{cpuCapable: tc.capable, meta: meta})
			cpuCtx, retry, err := RetryModeledClipOnCPU(ctx, tc.failure)
			if retry != tc.wantRetry {
				t.Fatalf("retry=%t err=%v", retry, err)
			}
			if tc.wantRetry {
				if err != nil || released != 1 || ClipGPUUUID(cpuCtx) != "" || cpuCtx.Value(gpuBudgetContextKey{}).(int64) != 0 || meta["execution_device"] != "cpu" || meta["capacity_fallback"] != "cpu_after_oom" {
					t.Fatalf("fallback err=%v releases=%d meta=%v", err, released, meta)
				}
			} else if !errors.Is(err, tc.failure) || released != 0 {
				t.Fatalf("unqualified retry err=%v releases=%d", err, released)
			}
		})
	}
}

func TestModeledClipCPUFallbackDoesNotRunAfterReleaseFailure(t *testing.T) {
	releaseErr := errors.New("GPU release failed")
	ctx := context.WithValue(context.Background(), gpuDeviceContextKey{}, "GPU-test")
	ctx = context.WithValue(ctx, clipGPUReleaseKey{}, func(context.Context) error { return releaseErr })
	ctx = context.WithValue(ctx, clipModelKey{}, admittedClipModel{cpuCapable: true})
	_, retry, err := RetryModeledClipOnCPU(ctx, errors.New("CUDA out of memory"))
	if retry || !errors.Is(err, releaseErr) {
		t.Fatalf("retry=%t err=%v", retry, err)
	}
}
