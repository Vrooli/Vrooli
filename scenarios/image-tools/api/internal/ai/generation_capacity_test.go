package ai

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	testdb "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/capacity"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/opid"
	"image-tools/internal/technique"
)

func generationJob(t *testing.T, e *Engine, width, height string) jobs.Job {
	t.Helper()
	p := Payload{
		ModelID: "flux-2-klein-4b", Operation: opid.TextToImage, Backend: "diffusers",
		GPU: true, RequireGPU: true, CapacityPriority: "interactive", AllowReclaim: true,
		Params: map[string]string{"width": width, "height": height, "prompt": "kite"},
	}
	raw, err := marshalPinnedPayload(t, e, p.Operation, p)
	if err != nil {
		t.Fatal(err)
	}
	return jobs.Job{ID: "gen", Operation: p.Operation, Payload: raw, Lane: jobs.LaneGPU}
}

func TestGenerationProfileControlsEachAdmissionAndTheBoundChild(t *testing.T) {
	t.Setenv("IMAGE_TOOLS_GPU_PLACEMENT", "resident")
	const gib = int64(1 << 30)
	for _, tc := range []struct {
		name, width, height string
		free, available     int64
		claims              []int64
		mode                string
	}{
		{"default with idle grants", "", "", 9 * gib, 3993 << 20, []int64{12 * gib, 3584 << 20}, "streamed"},
		{"broker decides after probe", "1024", "1024", 16 * gib, 3584 << 20, []int64{12 * gib, 3584 << 20}, "streamed"},
		{"larger floor", "1536", "1536", 9 * gib, 8 * gib, []int64{63 * gib / 4, 29 * gib / 4}, "streamed"},
		{"resident despite stale usage", "", "", 2 * gib, 16 * gib, []int64{12 * gib}, "resident"},
		{"wait", "", "", 16 * gib, (3584 << 20) - 1, []int64{12 * gib, 3584 << 20}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broker := &scriptedBroker{denyAbove: tc.available}
			eng, _ := newCapacityTestEngineForModel(t, opid.TextToImage, models.Model{Backend: models.BackendDiffusers}, &fakeProvider{}, broker)
			eng.deps.Probe = capabilities.FakeProbe{Host: capabilities.Host{OS: "linux", Arch: "amd64", GPUs: []capabilities.GPU{{UUID: testGPU, VRAMBytes: 16 << 30, VRAMUsedBytes: uint64(16*gib - tc.free)}}}}
			adm, err := eng.Admit(t.Context(), generationJob(t, eng, tc.width, tc.height))
			if adm.Release == nil {
				t.Fatalf("no cleanup: %v", err)
			}
			defer func() {
				if err := adm.Release(context.Background()); err != nil {
					t.Error(err)
				}
			}()
			if !slices.Equal(broker.claims, tc.claims) {
				t.Fatalf("claims=%v want %v: %v", broker.claims, tc.claims, err)
			}
			if tc.mode == "" {
				if !errors.Is(err, jobs.ErrCapacityBusy) || !strings.Contains(err.Error(), "3.50 GiB streamed") || !strings.Contains(err.Error(), "grace") || adm.Meta["gpu_claim_bytes"] != "" || adm.Meta["gpu_residency"] != "" {
					t.Fatalf("wrong wait or phantom grant: %v %+v", err, adm.Meta)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			grant := tc.claims[len(tc.claims)-1]
			wantBytes := strconv.FormatInt(grant, 10)
			if adm.Meta["gpu_residency"] != tc.mode || adm.Meta["gpu_claim_bytes"] != wantBytes || adm.Meta["gpu_uuid"] != testGPU {
				t.Fatalf("incorrect binding: %+v", adm.Meta)
			}
			env := inferenceCommand(adm.Context, "/bin/true").Env
			for _, want := range []string{"IMAGE_TOOLS_GPU_PLACEMENT=" + tc.mode, "IMAGE_TOOLS_GPU_BUDGET_BYTES=" + wantBytes} {
				if !slices.Contains(env, want) {
					t.Errorf("missing %s", want)
				}
			}
		})
	}
	if !slices.Contains(inferenceCommand(t.Context(), "/bin/true").Env, "IMAGE_TOOLS_GPU_PLACEMENT=") {
		t.Fatal("unrelated child inherited the service's GPU placement")
	}
}

type budgetedBroker struct{ scriptedBroker }

func (b *budgetedBroker) Claim(ctx context.Context, owner string, amount int64, options capacity.ClaimOptions) (capacity.Lease, error) {
	lease, err := b.scriptedBroker.Claim(ctx, owner, amount, options)
	lease.Budget = &sharedcapacity.PoolBudget{
		Total: 16376 << 20, Observed: 6625 << 20, Reserve: 441 << 20,
		Free: 3993 << 20, Unobserved: 5317 << 20, Requested: amount,
	}
	return lease, err
}

func TestGenerationBudgetSeparatesDriverAndOutstandingGrants(t *testing.T) {
	broker := &budgetedBroker{scriptedBroker{denyAbove: 3993 << 20}}
	e, _ := newCapacityTestEngineForModel(t, opid.TextToImage, models.Model{Backend: models.BackendDiffusers}, &fakeProvider{}, broker)
	a, err := e.Admit(t.Context(), generationJob(t, e, "", ""))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	for field, mib := range map[string]int64{
		"gpu_claim_bytes": 3584, "gpu_driver_reserved_bytes": 441, "gpu_observed_free_bytes": 9310,
		"gpu_unobserved_grants_bytes": 5317, "gpu_available_before_claim_bytes": 3993,
	} {
		if got := a.Meta[field]; got != strconv.FormatInt(mib<<20, 10) {
			t.Errorf("%s=%q, want %d MiB", field, got, mib)
		}
	}
}

func TestGenerationWaitExplainsMeasuredShortfallWithoutHostIdentifiers(t *testing.T) {
	broker := &budgetedBroker{scriptedBroker{denyAbove: 3993 << 20}}
	e, _ := newCapacityTestEngineForModel(t, opid.TextToImage, models.Model{Backend: models.BackendDiffusers}, &fakeProvider{}, broker)
	a, err := e.Admit(t.Context(), generationJob(t, e, "1536", "1536"))
	if !errors.Is(err, jobs.ErrCapacityBusy) || !strings.Contains(err.Error(), "7.25 GiB of streamed GPU memory") ||
		!strings.Contains(err.Error(), "3993 MiB available") || strings.Contains(err.Error(), testGPU) {
		t.Fatalf("expected a quantified retry, got %v", err)
	}
	if err := a.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestGenerationDoesNotRunUnderTheWrongGrant(t *testing.T) {
	for _, tc := range []struct {
		name, width, height string
		retry               bool
		wantClaims          []int64
	}{
		{"large image", "1536", "1536", false, []int64{16128 << 20, 7424 << 20}},
		{"native after OOM", "", "", true, []int64{6144 << 20}},
		{"larger after OOM", "1536", "1536", true, []int64{9984 << 20}},
		{"invalid dimension", "-1", "1024", false, nil},
		{"malformed dimension", "oops", "1024", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &fakeProvider{}
			broker := &scriptedBroker{denyAbove: 3584 << 20}
			e, _ := newCapacityTestEngineForModel(t, opid.TextToImage, models.Model{Backend: models.BackendDiffusers}, provider, broker)
			job := generationJob(t, e, tc.width, tc.height)
			if tc.retry {
				job.Meta = map[string]string{jobs.MetaCapacityRetryDevice: "gpu"}
			}
			_, err := e.BuildRunners()[opid.TextToImage](t.Context(), job, func(int, string) {})
			if err == nil || provider.execN != 0 || !slices.Equal(broker.claims, tc.wantClaims) || errors.Is(err, jobs.ErrCapacityBusy) != (tc.wantClaims != nil) {
				t.Fatalf("claims=%v, calls=%d, error=%v", broker.claims, provider.execN, err)
			}
		})
	}
}

func TestGenerationPlanCannotFitLargeCanvasOnSmallGPU(t *testing.T) {
	e, _ := newCapacityTestEngineForModel(t, opid.TextToImage, models.Model{Backend: models.BackendDiffusers}, &fakeProvider{}, &fakeBroker{})
	e.deps.Probe = capabilities.FakeProbe{Host: capabilities.Host{OS: "linux", Arch: "amd64", GPUs: []capabilities.GPU{{UUID: testGPU, VRAMBytes: 3584 << 20}}}}
	req := PlanRequest{Operation: opid.TextToImage, RequireGPU: true, ModelOverride: "flux-2-klein-4b"}
	if plan, err := e.Plan(t.Context(), req); err != nil || !plan.GPUViable {
		t.Fatalf("native plan: %+v %v", plan, err)
	}
	req.Canvas = models.Canvas{Width: 1536, Height: 1536}
	if _, err := e.Plan(t.Context(), req); !errors.Is(err, models.ErrOverrideInvalid) {
		t.Fatalf("oversized plan: %v", err)
	}
	a, err := e.Admit(t.Context(), generationJob(t, e, "1536", "1536"))
	if err == nil || errors.Is(err, jobs.ErrCapacityBusy) {
		t.Fatalf("oversized admission must stop, got %v", err)
	}
	if err := a.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestGenerationRetryNeedsDeviceAttributionAndProfile(t *testing.T) {
	p := &execProvider{gpuHolders: func(context.Context) []gpuHolder { return nil }}
	stream := context.WithValue(t.Context(), gpuPlacementContextKey{}, "streamed")
	for _, tc := range []struct {
		name     string
		ctx      context.Context
		err      error
		streamed bool
	}{
		{"profiled CUDA OOM", stream, errors.New("CUDA out of memory"), true},
		{"host OOM", stream, errors.New("out of memory"), false},
		{"different operation", t.Context(), errors.New("CUDA out of memory"), false},
		{"cleanup uncertain", stream, errors.Join(errors.New("CUDA out of memory"), jobs.ErrReleaseLeaksWork), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.afterGPUError(tc.ctx, backends.Request{GPU: true}, "", nil, tc.err)
			if errors.Is(err, jobs.ErrRetryOnStreamedGPU) != tc.streamed || errors.Is(err, jobs.ErrRetryOnCPU) {
				t.Fatalf("unexpected retry device: %v", err)
			}
		})
	}
}

// A real durable scheduler drives the provider with a synthetic CUDA failure.
// Its second process must use a new GPU grant, even if the card now looks empty.
func TestGenerationOOMReleasesBeforeConservativeStreamedRetry(t *testing.T) {
	for _, first := range []int64{3584, 12288} {
		t.Run(fmt.Sprintf("initial_%d_MiB", first), func(t *testing.T) {
			broker := &scriptedBroker{denyAbove: first << 20}
			e, _ := newCapacityTestEngineForModel(t, opid.TextToImage, models.Model{Backend: models.BackendDiffusers}, &fakeProvider{}, broker)
			calls := 0
			p := &execProvider{backendProcess: backendProcess{
				name: "diffusers", program: "/bin/true", gpuCapable: true,
				run: func(ctx context.Context, name string, args []string) error {
					calls++
					cmd := inferenceCommand(ctx, name, args...)
					if !slices.Contains(cmd.Env, "CUDA_VISIBLE_DEVICES="+testGPU) || !slices.Contains(args, "cuda") {
						return errors.New("lost leased GPU binding")
					}
					if calls == 1 {
						broker.denyAbove = 16 << 30
						return errors.New("CUDA out of memory")
					}
					if !slices.Equal(broker.released, []string{fmt.Sprintf("clm-%d", first<<20)}) || !slices.Contains(cmd.Env, "IMAGE_TOOLS_GPU_PLACEMENT=streamed") || !slices.Contains(cmd.Env, "IMAGE_TOOLS_GPU_BUDGET_BYTES=6442450944") {
						return fmt.Errorf("no fresh streamed grant: claims %v releases %v", broker.claims, broker.released)
					}
					return os.WriteFile(args[slices.Index(args, "--out")+1], []byte("generated"), 0600)
				},
			}, techniques: technique.Single(opid.TextToImage, technique.DiffusersText2Image), gpuHolders: func(context.Context) []gpuHolder { return nil }}
			e.deps.Backends = backends.New()
			if err := e.deps.Backends.Register(p); err != nil {
				t.Fatal(err)
			}
			db := testdb.NewSQLite(t)
			if _, err := db.ExecContext(t.Context(), jobs.Schema()); err != nil {
				t.Fatal(err)
			}
			clock := schedule.NewFake(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
			queued := make(chan struct{}, 1)
			manager := jobs.New(db, jobs.Config{Clock: clock, Admit: e.Admit, Runner: e.BuildRunners()[opid.TextToImage], OnChange: func(j jobs.Job) {
				if j.State == jobs.StateQueued && j.Meta[jobs.MetaCapacityRetryDevice] == "gpu" {
					select {
					case queued <- struct{}{}:
					default:
					}
				}
			}})
			if err := manager.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer manager.Close()
			job := generationJob(t, e, "", "")
			submitted, err := manager.Submit(t.Context(), jobs.Spec{Operation: job.Operation, Payload: job.Payload, Lane: job.Lane})
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-queued:
				// The manager publishes a change while holding its queue lock.
				// Read the completed transition before advancing the fake clock.
				if _, err := manager.Get(t.Context(), submitted.ID); err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				current, _ := manager.Get(t.Context(), submitted.ID)
				t.Fatalf("no retry: %+v", current)
			}
			clock.Advance(20 * time.Second)
			clock.Tick()
			ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
			defer stop()
			result, err := manager.Wait(ctx, submitted.ID)
			if err != nil || result.State != jobs.StateSucceeded || result.Meta[jobs.MetaCapacityRetries] != "1" || result.Meta["gpu_residency"] != "streamed" || result.Meta[jobs.MetaCapacityRetryDevice] != "gpu" || result.Meta[MetaExecutionDevice] != "gpu" {
				t.Fatalf("wanted one GPU retry: %+v %v", result, err)
			}
			if calls != 2 || len(broker.released) != 2 || broker.released[1] != "clm-6442450944" {
				t.Fatalf("calls=%d, releases=%v", calls, broker.released)
			}
		})
	}
}

type noGPUClaim struct{ fakeBroker }

func (*noGPUClaim) Claim(context.Context, string, int64, capacity.ClaimOptions) (capacity.Lease, error) {
	return capacity.Lease{}, nil
}

func TestEmptyGPUGrantNeverReachesAWorker(t *testing.T) {
	provider := &fakeProvider{}
	e, _ := newCapacityTestEngineForModel(t, opid.TextToImage, models.Model{Backend: models.BackendDiffusers}, provider, &noGPUClaim{})
	_, err := e.BuildRunners()[opid.TextToImage](t.Context(), generationJob(t, e, "", ""), func(int, string) {})
	if err == nil || !strings.Contains(err.Error(), "returned no claim") || provider.execN != 0 {
		t.Fatalf("worker called without lease: %v, calls=%d", err, provider.execN)
	}
}

type failedHandoffBroker struct{ scriptedBroker }

func (b *failedHandoffBroker) Claim(ctx context.Context, owner string, bytes int64, opts capacity.ClaimOptions) (capacity.Lease, error) {
	if opts.AllowReclaim {
		b.options = append(b.options, opts)
		return capacity.Lease{DegradeToCPU: true, ReclaimFailed: true}, nil
	}
	return b.scriptedBroker.Claim(ctx, owner, bytes, opts)
}

func TestFailedHandoffWaitsForFreeCapacityWithoutRepeatedRestarts(t *testing.T) {
	broker := &failedHandoffBroker{}
	e, _ := newCapacityTestEngineForModel(t, opid.TextToImage, models.Model{Backend: models.BackendDiffusers}, &fakeProvider{}, broker)
	job := generationJob(t, e, "", "")
	first, err := e.Admit(t.Context(), job)
	var wait jobs.CapacityWait
	if !errors.As(err, &wait) || !wait.ReclaimFailed || !strings.Contains(wait.Reason, "idle service") || len(broker.options) != 2 {
		t.Fatalf("handoff refusal lost: %v %+v", err, broker.options)
	}
	if err := first.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	job.Meta = map[string]string{jobs.MetaReclaimFailed: "true"}
	broker.denyAbove = 3584 << 20
	again, err := e.Admit(t.Context(), job)
	if err != nil || len(broker.options) != 4 || broker.options[3].AllowReclaim || again.Meta["gpu_residency"] != "streamed" {
		t.Fatalf("expected fresh free-only grant: %v %+v", err, broker.options)
	}
	if err := again.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
}
