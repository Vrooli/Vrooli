package ai

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/adapters"
	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/capacity"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/opid"
)

func TestInstalledOnlyAfterReviewModelDisappears(t *testing.T) {
	engine, store, id := newTestEngine(t, opid.TextToImage, &fakeProvider{})
	forceNSFWCapable(t, engine, id, false)
	observed := &recordingStore{Store: store}
	engine.deps.Store = observed
	checks := 0
	engine.deps.ModelInstalled = func(name string) bool {
		if name == id {
			return true
		}
		checks++
		return checks == 1
	}
	engine.deps.ReviewModels = []string{"classifier"}
	engine.deps.ReviewOutput = batchReview(func(context.Context, []byte) (ScanVerdict, error) {
		t.Fatal("review without classifier")
		return ScanVerdict{}, nil
	})
	engine.deps.AcquireModel = func(context.Context, string, string, func(int, string)) error {
		t.Fatal("download after user refusal")
		return nil
	}
	payload := t2iPayload(id)
	payload.InstalledOnly = true
	_, err := runJobResult(t, engine, payload.Operation, payload)
	if !errors.Is(err, ErrSafetyUnavailable) || !errors.Is(err, ErrModelNotInstalled) || len(observed.deleted) != 1 {
		t.Fatalf("expected refusal and cleanup, got %v, deleted %v", err, observed.deleted)
	}
}

func TestAdmissionBindsDegradedTier(t *testing.T) {
	fp := &fakeProvider{}
	engine, id := newCapacityTestEngine(t, opid.TextToImage, fp, &fakeBroker{degrade: true})
	payload := t2iPayload(id)
	payload.GPU = true
	payload.Tier = backends.TierLocalGPU.String()
	raw, err := marshalPinnedPayload(t, engine, payload.Operation, payload)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	job := jobs.Job{ID: "gpu-degrade", Operation: payload.Operation, Payload: raw}
	admission, err := engine.Admit(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	defer admission.Release(ctx)
	p := admission.Context.Value(executionAdmissionKey{}).(*preparedExecution)
	if p.payload.Tier != backends.TierLocalCPU.String() || p.payload.GPU || p.payload.GPUUUID != "" {
		t.Errorf("degraded admission still bound to %s, GPU=%v, device=%q", p.payload.Tier, p.payload.GPU, p.payload.GPUUUID)
	}
	_, err = engine.BuildRunners()[job.Operation](admission.Context, job, func(int, string) {})
	if err != nil || fp.lastReq.GPU || fp.lastReq.GPUUUID != "" {
		t.Errorf("degraded provider GPU=%v device=%q err=%v", fp.lastReq.GPU, fp.lastReq.GPUUUID, err)
	}
}

func TestDiskForecastIncludesReferenceMaterialization(t *testing.T) {
	payload := Payload{ReferenceKey: "reference"}
	_, temp, err := estimateDiskPeakForInputs(payload, []int64{640 * 480})
	if err != nil {
		t.Fatal(err)
	}
	_, base, err := estimateDiskPeak(Payload{})
	if err != nil {
		t.Fatal(err)
	}
	if want := base + (64 << 20) + 640*480*4; temp != want {
		t.Errorf("reference peak=%d, want %d", temp, want)
	}
	engine, _, _ := newTestEngine(t, opid.TextToImage, &fakeProvider{})
	if _, err := engine.diskInputPixelCounts(context.Background(), payload); err == nil {
		t.Error("missing reference accepted by disk admission")
	}
}

func TestReviewPreservesWorkerDeadlineAfterReleasingModel(t *testing.T) {
	engine, _, id := newTestEngine(t, opid.TextToImage, &fakeProvider{})
	payload := t2iPayload(id)
	raw, err := marshalPinnedPayload(t, engine, payload.Operation, payload)
	if err != nil {
		t.Fatal(err)
	}
	job := jobs.Job{ID: "job-deadline", Operation: payload.Operation, Payload: raw}
	admission, err := engine.Admit(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	defer admission.Release(context.Background())
	deadline := time.Now().Add(time.Minute)
	runCtx, stop := context.WithDeadline(admission.Context, deadline)
	defer stop()
	reviewed := false
	engine.deps.ReviewOutput = batchReview(func(ctx context.Context, _ []byte) (ScanVerdict, error) {
		reviewed = true
		if got, ok := ctx.Deadline(); !ok || !got.Equal(deadline) {
			t.Errorf("worker deadline lost after releasing model, got %v want %v", got, deadline)
		}
		return ScanVerdict{}, nil
	})
	_, err = engine.BuildRunners()[job.Operation](runCtx, job, func(int, string) {})
	if err != nil || !reviewed {
		t.Fatalf("reviewed=%v err=%v", reviewed, err)
	}
}

func TestFailureOnSecondVariationRemovesUnreviewedFirst(t *testing.T) {
	sentinel := errors.New("second variation failed")
	provider := &fakeProvider{failOn: 2, failWith: sentinel}
	engine, store, id := newTestEngine(t, opid.TextToImage, provider)
	observed := &recordingStore{Store: store}
	engine.deps.Store = observed
	engine.deps.ReviewOutput = batchReview(func(context.Context, []byte) (ScanVerdict, error) {
		t.Fatal("no completed batch to review")
		return ScanVerdict{}, nil
	})
	payload := t2iPayload(id)
	payload.Variations = 3
	result, err := runJobResult(t, engine, payload.Operation, payload)
	if !errors.Is(err, sentinel) || provider.execN != 2 || result.Ref != "" || len(observed.deleted) != 1 {
		t.Fatalf("error=%v executed=%d result=%q deleted=%v", err, provider.execN, result.Ref, observed.deleted)
	}
}

func TestPlanReadsOneRegistryForLocalAndRemote(t *testing.T) {
	reads := 0
	rig := newRouteRig(t, capabilities.Host{OS: "linux", Arch: "amd64", Cores: 8}, func(d *Deps) {
		d.CustomModels = func(context.Context) ([]models.Model, error) { reads++; return nil, nil }
	})
	plan := rig.plan(t, PlanRequest{Operation: opid.TextToImage, AllowBYOK: true})
	if plan.Tier != backends.TierBYOK.String() || reads != 1 {
		t.Fatalf("route=%s, %d catalog reads", plan.Tier, reads)
	}
}

func TestPlanCannotPromiseARequiredGPUWithoutABroker(t *testing.T) {
	rig := newRouteRig(t, gpuHost, func(d *Deps) { d.Capacity = nil })
	_, err := rig.engine.Plan(context.Background(), PlanRequest{Operation: opid.TextToImage, RequireGPU: true})
	if !errors.Is(err, ErrGPURequired) {
		t.Fatalf("absent broker must refuse a required device, got %v", err)
	}
}

func TestAdapterAdmissionUsesEachLockOnceAndKeepsPartialOwnership(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		busy, missing, noRelease bool
		wantReleases             int
	}{
		{"installed", false, false, false, 2},
		{"busy", true, false, false, 1},
		{"offloaded", false, true, false, 2},
		{"invalid lease", false, false, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var held, released []string
			engine := &Engine{deps: Deps{
				AcquireAdapterUse: func(id string) (func(), error) {
					if id == "second" {
						if tc.busy {
							return nil, sharedcapacity.ErrAssetInUse
						}
						if tc.noRelease {
							return nil, nil
						}
					}
					held = append(held, id)
					return func() { released = append(released, id) }, nil
				},
				AdapterInstalled: func(id string) bool { return id != "second" || !tc.missing },
				Memory:           func(context.Context, string, int64) (capacity.MemoryLease, error) { return &memoryTestLease{}, nil },
			}}
			a := workAdmission{engine: engine, job: jobs.Job{ID: "adapters"}, group: newLeaseGroup(t.Context()), meta: map[string]string{}}
			a.payload.Adapters = []adapters.ResolvedAdapter{
				{ID: "first", LicenseTermsAccepted: true, LicenseTermsVersion: "test", Preprocessor: adapters.PreprocessorPose},
				{ID: "first"},
				{ID: "second"},
			}
			err := a.reserveAdapters()
			if tc.busy != errors.Is(err, jobs.ErrCapacityBusy) || (tc.busy || tc.missing || tc.noRelease) != (err != nil) {
				t.Errorf("admission err=%v", err)
			}
			if len(released) != 0 || len(held) != tc.wantReleases {
				t.Errorf("locks=%v, released=%v before cleanup", held, released)
			}
			if a.meta["adapter.first.license_terms_version"] != "test" || a.meta["adapter.first.license_terms_accepted"] != "true" {
				t.Errorf("missing terms %v", a.meta)
			}
			if err == nil && a.meta["pose_preprocessor_ram_claim_bytes"] != "1073741824" {
				t.Errorf("missing pose RAM claim %v", a.meta)
			}
			if err := a.group.release(t.Context()); err != nil {
				t.Fatal(err)
			}
			slices.Reverse(held)
			if !slices.Equal(held, released) {
				t.Errorf("release order=%v want=%v", released, held)
			}
		})
	}
}
