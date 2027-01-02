package capacity

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/setpoint"

	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostpressure"
)

func testService(t *testing.T, snap hostinventory.Snapshot, attr engine.Attributor) Service {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	sourceRoot := t.TempDir()
	clk := func() time.Time { return time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC) }
	return Service{
		OpenStore: func(ctx context.Context) (Store, error) {
			return engine.NewSQLiteStore(ctx, engine.Config{DBPath: dbPath, Clock: clockFunc(clk)})
		},
		Source:     engine.StaticSource{Inventory: snap},
		Attributor: attr,
		Clock:      clk,
		SourceRoot: sourceRoot,
	}
}

type clockFunc func() time.Time

func (c clockFunc) Now() time.Time { return c() }

func gib(n int64) int64 { return n << 30 }

func gpuSnapshot(totalGiB, usedGiB int64) hostinventory.Snapshot {
	return hostinventory.Snapshot{GPUs: []hostinventory.GPU{{
		Index: 0, Name: "Test", Source: "nvidia-smi",
		VRAMBytes: uint64(gib(totalGiB)), VRAMUsedBytes: uint64(gib(usedGiB)),
		VRAMTotalStatus: "measured", VRAMUsedStatus: "measured",
	}}}
}

func TestServiceAdmitAnswersWithoutRecordingAClaim(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 4), nil)

	fits, err := svc.Admit(ctx, AdmitRequest{
		OwnerKind: engine.OwnerKindResource, OwnerID: "ollaya",
		ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(9), FloorBytes: gib(9),
		PriorityTier: "service",
	})
	if err != nil {
		t.Fatalf("Admit() error = %v", err)
	}
	if !fits.Admitted || fits.Verdict.Kind != engine.VerdictGrant {
		t.Fatalf("Admit() = %+v, want a grant on a 12 GiB free device", fits)
	}

	tooLarge, err := svc.Admit(ctx, AdmitRequest{
		OwnerKind: engine.OwnerKindResource, OwnerID: "ollaya",
		ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(20), FloorBytes: gib(20),
		PriorityTier: "service",
	})
	if err != nil {
		t.Fatalf("Admit() error = %v", err)
	}
	if tooLarge.Admitted || tooLarge.Verdict.Kind != engine.VerdictDeny {
		t.Fatalf("Admit() = %+v, want a deny for 20 GiB on a 12 GiB free device", tooLarge)
	}

	// A question must not become a claim.
	list, err := svc.List(ctx, ListRequest{AllHistory: true})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(list.Claims) != 0 {
		t.Fatalf("Admit recorded %d claim(s); a pre-flight question must be read-only", len(list.Claims))
	}
}

func TestServiceClaimGrantAndList(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 4), nil)

	out, err := svc.Claim(ctx, ClaimRequest{
		OwnerKind: engine.OwnerKindResource, OwnerID: "whisper",
		ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(7), FloorBytes: gib(1),
		PriorityTier: "service",
	})
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	if out.Verdict.Kind != engine.VerdictGrant {
		t.Errorf("verdict = %q, want grant (%s)", out.Verdict.Kind, out.Verdict.Reason)
	}
	if out.Enforce != engine.EnforceAdvisory {
		t.Errorf("enforce = %q, want advisory", out.Enforce)
	}

	list, err := svc.List(ctx, ListRequest{ActiveOnly: true})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(list.Claims) != 1 || list.Claims[0].OwnerID != "whisper" {
		t.Fatalf("list = %+v, want one whisper claim", list.Claims)
	}
	if got, want := list.Claims[0].CreatedAt, "2026-06-22T12:00:00Z"; got != want {
		t.Fatalf("created_at = %q, want %q", got, want)
	}
	if got, want := list.Claims[0].UpdatedAt, "2026-06-22T12:00:00Z"; got != want {
		t.Fatalf("updated_at = %q, want %q", got, want)
	}
}

func TestPlacementTableIsReadOnlyAndReportsUnmappedLiveClaims(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 4), nil)
	store, err := svc.openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := store.CreateClaim(ctx, engine.CapacityClaim{
		ClaimID: "unqualified", OwnerID: "ollama", ResourceKind: engine.ResourceKindVRAM,
		AmountBytes: gib(2), PreferredBytes: gib(4), FloorBytes: gib(1), Status: engine.StatusGranted,
	}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := svc.PlacementTable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Rows) != 1 || out.Rows[0].ClaimID != claim.ClaimID || out.Rows[0].Role != "unmapped:ollama" || out.Rows[0].EvidenceStatus != engine.PlacementEvidenceMissing {
		t.Fatalf("unqualified live claim should appear as an explicit evidence gap: %+v", out)
	}
}

func TestServiceListShowsWarmAndColdIdleState(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	svc := Service{
		OpenStore: func(ctx context.Context) (Store, error) {
			return engine.NewSQLiteStore(ctx, engine.Config{DBPath: dbPath, Clock: clockFunc(func() time.Time { return now })})
		},
		Source: engine.StaticSource{Inventory: gpuSnapshot(16, 4)},
		Clock:  func() time.Time { return now },
	}

	claimed, err := svc.Claim(ctx, ClaimRequest{
		OwnerKind: engine.OwnerKindResource, OwnerID: "kyutai-stt",
		ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(3), FloorBytes: 0,
		PriorityTier: "service", YieldWhenIdle: true, IdleGrace: 15 * time.Minute,
		TTL: 30 * time.Minute,
	})
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	if claimed.Claim.IdleReclaimState != "warm_idle" {
		t.Fatalf("initial idle state = %q, want warm_idle", claimed.Claim.IdleReclaimState)
	}

	now = now.Add(16 * time.Minute)
	list, err := svc.List(ctx, ListRequest{ActiveOnly: true})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(list.Claims) != 1 {
		t.Fatalf("claims = %+v, want one", list.Claims)
	}
	if list.Claims[0].IdleGrace != "15m0s" {
		t.Fatalf("idle_grace = %q, want 15m0s", list.Claims[0].IdleGrace)
	}
	if list.Claims[0].IdleReclaimState != "cold_idle" {
		t.Fatalf("idle state = %q, want cold_idle", list.Claims[0].IdleReclaimState)
	}
}

// The claim verb records the idle-unload TTL the companion passes from the
// manifest, and the list view reports it next to the idle grace.
func TestServiceClaimStoresIdleUnloadTTL(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 4), nil)

	claimed, err := svc.Claim(ctx, ClaimRequest{
		OwnerKind: engine.OwnerKindResource, OwnerID: "ollama", ResourceKind: engine.ResourceKindVRAM,
		PreferredBytes: gib(3), PriorityTier: "service", YieldWhenIdle: true,
		IdleGrace: 15 * time.Minute, IdleUnloadTTL: 15 * time.Minute,
	})
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	if claimed.Claim.IdleUnloadTTL != "15m0s" || claimed.Claim.IdleGrace != "15m0s" {
		t.Fatalf("claim idle policy = grace %q / unload %q, want 15m0s for both", claimed.Claim.IdleGrace, claimed.Claim.IdleUnloadTTL)
	}
	list, err := svc.List(ctx, ListRequest{ActiveOnly: true})
	if err != nil || len(list.Claims) != 1 {
		t.Fatalf("List() = %+v, %v; want the stored claim", list.Claims, err)
	}
	if got := list.Claims[0].IdleUnloadTTL; got != "15m0s" {
		t.Fatalf("stored idle_unload_ttl = %q, want 15m0s", got)
	}
}

func TestServiceClaimDegradeInAdvisoryStillRecords(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 14), nil) // only 2 GiB free
	profile := `{"steps":[{"label":"large","amount_bytes":7516192768},{"label":"small","amount_bytes":1073741824}],"upshift":true}`

	out, err := svc.Claim(ctx, ClaimRequest{
		OwnerID: "whisper", ResourceKind: engine.ResourceKindVRAM,
		PreferredBytes: gib(7), FloorBytes: gib(1), PriorityTier: "service", ProfileJSON: profile,
	})
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	if out.Verdict.Kind != engine.VerdictDegrade || out.Verdict.Step != "small" {
		t.Errorf("verdict = %q/%q, want degrade/small (%s)", out.Verdict.Kind, out.Verdict.Step, out.Verdict.Reason)
	}
	if out.Claim.Status != engine.StatusDegraded {
		t.Errorf("recorded status = %q, want degraded", out.Claim.Status)
	}
}

func TestServiceAdvisoryDenialStillRecordsRequestedClaim(t *testing.T) {
	t.Setenv(engine.EnvEnforce, engine.EnforceAdvisory)
	svc := testService(t, gpuSnapshot(16, 16), nil)
	out, err := svc.Claim(context.Background(), ClaimRequest{
		OwnerKind: engine.OwnerKindScenario, OwnerID: "research", InstanceID: "experiment-1",
		ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(4), FloorBytes: gib(4),
		PriorityTier: "batch", Protected: true, YieldWhenIdle: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Enforce != engine.EnforceAdvisory || out.Verdict.Kind != engine.VerdictDeny || out.Verdict.GrantedBytes != 0 {
		t.Fatalf("expected advisory denial, got %+v", out)
	}
	if out.Claim.Status != engine.StatusReserved || out.Claim.AmountBytes != gib(4) || out.Claim.InstanceID != "experiment-1" || !out.Claim.Protected || !out.Claim.YieldWhenIdle {
		t.Fatalf("advisory claim lost requested reservation or identity: %+v", out.Claim)
	}
}

func TestServiceRequireAdmissionDoesNotRecordDeniedClaim(t *testing.T) {
	t.Setenv(engine.EnvEnforce, engine.EnforceAdvisory)
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 16), nil)
	req := ClaimRequest{OwnerKind: engine.OwnerKindOp, OwnerID: "research", ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(4), FloorBytes: gib(4), PriorityTier: "batch", NoReclaim: true, RequireAdmission: true}
	out, err := svc.Claim(ctx, req)
	if err != nil || out.Verdict.Kind != engine.VerdictDeny || out.Claim.ClaimID != "" {
		t.Fatalf("denied claim = %+v, %v", out, err)
	}
	list, err := svc.List(ctx, ListRequest{ActiveOnly: true})
	if err != nil || len(list.Claims) != 0 {
		t.Fatalf("denial left claims = %+v, %v", list, err)
	}
	req.NoReclaim = false
	if _, err := svc.Claim(ctx, req); err == nil {
		t.Fatal("require-admission without atomic no-reclaim accepted")
	}
}

func TestServiceRequireAdmissionRecordsGrantedClaim(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 0), nil)
	out, err := svc.Claim(ctx, ClaimRequest{OwnerKind: engine.OwnerKindOp, OwnerID: "research", ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(4), FloorBytes: gib(4), PriorityTier: "batch", NoReclaim: true, RequireAdmission: true})
	if err != nil || out.Verdict.Kind != engine.VerdictGrant || out.Claim.ClaimID == "" {
		t.Fatalf("granted claim = %+v, %v", out, err)
	}
}

type recordingApplyExecutor struct {
	owner string
	verb  string
	argv  []string
}

func (r *recordingApplyExecutor) Apply(_ context.Context, owner, verb string, argv []string) error {
	r.owner, r.verb, r.argv = owner, verb, append([]string(nil), argv...)
	return nil
}

func TestServiceClaimEnforceActuatesIdleProfile(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	now := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)
	clk := func() time.Time { return now }
	exec := &recordingApplyExecutor{}
	svc := Service{
		OpenStore: func(ctx context.Context) (Store, error) {
			return engine.NewSQLiteStore(ctx, engine.Config{DBPath: dbPath, Clock: clockFunc(clk)})
		},
		// The reranker's process is attributed to it, so its use is read as part
		// of the 15.5 GiB the device shows and not charged a second time.
		Source: engine.StaticSource{Inventory: hostinventory.Snapshot{
			GPUs: []hostinventory.GPU{{
				Index: 0, Name: "Test", Source: "nvidia-smi", VRAMBytes: uint64(gib(16)), VRAMUsedBytes: uint64(15*gib(1) + gib(1)/2),
				VRAMTotalStatus: "measured", VRAMUsedStatus: "measured",
			}},
			GPUProcesses:    []hostinventory.GPUProcess{{GPUIndex: 0, PID: 77, ProcessName: "reranker", UsedBytes: 1447034880}},
			ProbeStatuses:   map[string]string{"nvidia_gpu": "ok", "nvidia_gpu_processes": "ok"},
			FieldProvenance: map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: now.Add(2 * time.Second)}},
		}},
		Attributor: stubAttributor{77: {OwnerID: "reranker"}},
		Exec:       exec,
		Clock:      clk,
	}
	profile := `{"steps":[{"label":"large","amount_bytes":1447034880},{"label":"small","amount_bytes":633339904}],"apply":{"verb":"models","argv":["activate","--model","{label}"]},"upshift":true}`
	t.Setenv("VROOLI_CAPACITY_ENFORCE", engine.EnforceOn)
	if _, err := svc.Claim(ctx, ClaimRequest{
		OwnerKind: engine.OwnerKindResource, OwnerID: "reranker", ResourceKind: engine.ResourceKindVRAM,
		PreferredBytes: 1447034880, FloorBytes: 633339904, PriorityTier: "service", YieldWhenIdle: true,
		IdleGrace: time.Second, ProfileJSON: profile,
	}); err != nil {
		t.Fatalf("seed reranker claim: %v", err)
	}
	now = now.Add(2 * time.Second)
	out, err := svc.Claim(ctx, ClaimRequest{
		OwnerKind: engine.OwnerKindScenario, OwnerID: "interactive-request", ResourceKind: engine.ResourceKindVRAM,
		PreferredBytes: 1600000000, FloorBytes: 1000000000, PriorityTier: "interactive",
	})
	if err != nil {
		t.Fatalf("enforced claim: %v", err)
	}
	if out.Verdict.ReclaimBytes <= 0 {
		t.Fatalf("verdict reclaim_bytes = %d, want positive", out.Verdict.ReclaimBytes)
	}
	if exec.owner != "reranker" || exec.verb != "models" || len(exec.argv) != 3 || exec.argv[0] != "activate" {
		t.Fatalf("actuator call = %s %s %#v, want reranker models activate <profile-label>", exec.owner, exec.verb, exec.argv)
	}
	if exec.argv[1] != "--model" || exec.argv[2] != "small" {
		t.Fatalf("actuator argv = %#v, want [activate --model small]", exec.argv)
	}
}

func TestServiceActivityAndHeartbeatLifecycle(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 0), nil)
	out, err := svc.Claim(ctx, ClaimRequest{OwnerID: "agent-manager", PreferredBytes: gib(2), FloorBytes: gib(1), PriorityTier: "interactive"})
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	id := out.Claim.ClaimID
	gen := out.Claim.Generation

	active, err := svc.Activity(ctx, Ref{ClaimID: id, Generation: gen, State: engine.ActivityActive})
	if err != nil {
		t.Fatalf("Activity() error = %v", err)
	}
	if !active.Protected || active.ActivityState != engine.ActivityActive {
		t.Errorf("active claim = %+v, want protected+active", active)
	}

	if _, err := svc.Release(ctx, Ref{ClaimID: id}); err != nil {
		t.Fatalf("Release() error = %v", err)
	}
}

func TestServicePolicyRoundTrip(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 0), nil)

	if _, err := svc.PolicySet(ctx, "idle_grace", "90s"); err != nil {
		t.Fatalf("PolicySet() error = %v", err)
	}
	got, err := svc.PolicyGet(ctx, "idle_grace")
	if err != nil {
		t.Fatalf("PolicyGet() error = %v", err)
	}
	if len(got.Entries) != 1 || got.Entries[0].Value != "1m30s" {
		t.Errorf("idle_grace = %+v, want 1m30s", got.Entries)
	}

	all, err := svc.PolicyGet(ctx, "")
	if err != nil {
		t.Fatalf("PolicyGet(all) error = %v", err)
	}
	if len(all.Entries) != len(engine.PolicyKeys) {
		t.Errorf("policy entries = %d, want %d", len(all.Entries), len(engine.PolicyKeys))
	}
}

func TestServiceReconcileNamesUnclaimedConsumers(t *testing.T) {
	ctx := context.Background()
	snap := hostinventory.Snapshot{
		GPUs:         []hostinventory.GPU{{Index: 0, Name: "Test", Source: "nvidia-smi", VRAMBytes: uint64(gib(16)), VRAMTotalStatus: "measured", VRAMUsedStatus: "measured"}},
		GPUProcesses: []hostinventory.GPUProcess{{GPUIndex: 0, PID: 4242, ProcessName: "python", UsedBytes: uint64(gib(7))}},
	}
	attr := stubAttributor{4242: engine.Attribution{ContainerName: "/vrooli-whisper-1", OwnerID: "whisper"}}
	svc := testService(t, snap, attr)

	out, err := svc.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if len(out.Findings) != 1 || out.Findings[0].Class != engine.FindingUnclaimed {
		t.Fatalf("findings = %+v, want one unclaimed", out.Findings)
	}
	if out.Findings[0].OwnerID != "whisper" {
		t.Errorf("owner = %q, want whisper", out.Findings[0].OwnerID)
	}
}

func TestProcessInventoryRequiresSensorOwnerAndDeviceAccounting(t *testing.T) {
	base := hostinventory.Snapshot{
		GPUs:            []hostinventory.GPU{{Index: 0, Name: "Test", VRAMBytes: 8 << 30, VRAMUsedBytes: 1024}},
		GPUProcesses:    []hostinventory.GPUProcess{{GPUIndex: 0, PID: 17, ProcessName: "/opt/artifacts/whisper/bin/python", UsedBytes: 1024}},
		ProbeStatuses:   map[string]string{"nvidia_gpu_processes": "ok"},
		FieldProvenance: map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)}},
	}
	owner := stubAttributor{17: engine.Attribution{OwnerKind: engine.OwnerKindResource, OwnerID: "whisper"}}
	complete := buildProcessInventory(context.Background(), base, owner)
	if !complete.Complete || !complete.OwnerAttributionComplete || !complete.DeviceAccountingComplete {
		t.Fatalf("complete inventory = %+v", complete)
	}
	if len(complete.Processes) != 1 || complete.Processes[0].OwnerID != "whisper" || complete.Devices[0].UnattributedDeviceBytes != 0 {
		t.Fatalf("owner/accounting rows = %+v", complete)
	}

	unknownOwnerSnapshot := base
	unknownOwnerSnapshot.GPUProcesses = append([]hostinventory.GPUProcess(nil), base.GPUProcesses...)
	unknownOwnerSnapshot.GPUProcesses[0].ProcessName = "python"
	unattributed := buildProcessInventory(context.Background(), unknownOwnerSnapshot, stubAttributor{})
	if unattributed.Complete || unattributed.OwnerAttributionComplete || unattributed.Processes[0].Attribution != "unattributed" {
		t.Fatalf("unknown process owner was accepted: %+v", unattributed)
	}

	residualSnapshot := base
	residualSnapshot.GPUs = append([]hostinventory.GPU(nil), base.GPUs...)
	residualSnapshot.GPUs[0].VRAMUsedBytes = 2048
	residual := buildProcessInventory(context.Background(), residualSnapshot, owner)
	if residual.Complete || !residual.OwnerAttributionComplete || residual.DeviceAccountingComplete || residual.Devices[0].UnattributedDeviceBytes != 1024 {
		t.Fatalf("unattributed device bytes were hidden: %+v", residual)
	}

	incompleteSnapshot := base
	incompleteSnapshot.ProbeStatuses = map[string]string{"nvidia_gpu_processes": "incomplete"}
	incomplete := buildProcessInventory(context.Background(), incompleteSnapshot, owner)
	if incomplete.Complete || incomplete.OwnerAttributionComplete || incomplete.Status != "incomplete" {
		t.Fatalf("incomplete sensor result was accepted: %+v", incomplete)
	}
}

func TestServiceSweepRefreshesObservedResidentClaim(t *testing.T) {
	ctx := context.Background()
	snap := hostinventory.Snapshot{
		GPUs:         []hostinventory.GPU{{Index: 0, Name: "Test", Source: "nvidia-smi", VRAMBytes: uint64(gib(16)), VRAMTotalStatus: "measured", VRAMUsedStatus: "measured"}},
		GPUProcesses: []hostinventory.GPUProcess{{GPUIndex: 0, PID: 4242, ProcessName: "whisper", UsedBytes: uint64(gib(3))}},
	}
	attr := stubAttributor{4242: engine.Attribution{ContainerName: "/vrooli-whisper-1", OwnerID: "whisper"}}
	svc := testService(t, snap, attr)

	claimed, err := svc.Claim(ctx, ClaimRequest{
		OwnerKind: engine.OwnerKindResource, OwnerID: "whisper",
		ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(3), FloorBytes: gib(1),
		PriorityTier: "service",
	})
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}

	out, err := svc.Sweep(ctx)
	if err != nil {
		t.Fatalf("Sweep() error = %v", err)
	}
	if len(out.Refreshed) != 1 || out.Refreshed[0].ClaimID != claimed.Claim.ClaimID {
		t.Fatalf("refreshed = %+v, want [%s]", out.Refreshed, claimed.Claim.ClaimID)
	}
	if len(out.Expired) != 0 {
		t.Fatalf("expired = %+v, want none", out.Expired)
	}
}

func TestServiceActivityAutoResolvesGeneration(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 4), nil)

	claimed, err := svc.Claim(ctx, ClaimRequest{
		OwnerKind: engine.OwnerKindResource, OwnerID: "whisper",
		ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(3), FloorBytes: gib(1),
		PriorityTier: "interactive",
	})
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}

	// Report active WITHOUT supplying a generation — the service resolves the
	// current generation so the consumer never fights the concurrency guard.
	view, err := svc.Activity(ctx, Ref{ClaimID: claimed.Claim.ClaimID, State: engine.ActivityActive})
	if err != nil {
		t.Fatalf("Activity(active) error = %v", err)
	}
	if view.ActivityState != engine.ActivityActive {
		t.Errorf("activity = %q, want active", view.ActivityState)
	}
	// Interactive-tier active auto-sets protected.
	if !view.Protected {
		t.Error("interactive claim should be protected while active")
	}

	// A second report (after the generation bumped) still succeeds without a
	// supplied generation.
	idle, err := svc.Activity(ctx, Ref{ClaimID: claimed.Claim.ClaimID, State: engine.ActivityIdle})
	if err != nil {
		t.Fatalf("Activity(idle) error = %v", err)
	}
	if idle.ActivityState != engine.ActivityIdle || idle.Protected {
		t.Errorf("after idle: activity=%q protected=%v, want idle/false", idle.ActivityState, idle.Protected)
	}
}

type stubAttributor map[int]engine.Attribution

func (s stubAttributor) Attribute(_ context.Context, pid int) engine.Attribution {
	if a, ok := s[pid]; ok {
		a.PID = pid
		return a
	}
	return engine.Attribution{PID: pid, OwnerID: engine.OwnerUnknown}
}

func TestServiceClaimMaintainsStaleLeasesBeforeDeciding(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "capacity.db")
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	svc := Service{OpenStore: func(ctx context.Context) (Store, error) {
		return engine.NewSQLiteStore(ctx, engine.Config{DBPath: db, Clock: clockFunc(func() time.Time { return now })})
	}, Source: engine.StaticSource{Inventory: hostinventory.Snapshot{GPUs: gpuSnapshot(16, 0).GPUs, ProbeStatuses: map[string]string{"nvidia_gpu": "ok", "nvidia_gpu_processes": "ok"}}}, Clock: func() time.Time { return now }}
	store, err := svc.openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	old, err := store.CreateClaim(ctx, engine.CapacityClaim{OwnerKind: engine.OwnerKindOp, OwnerID: "dead-job", ResourceKind: engine.ResourceKindVRAM, AmountBytes: gib(12), PreferredBytes: gib(12)}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	now = now.Add(2 * time.Minute)
	got, err := svc.Claim(ctx, ClaimRequest{OwnerKind: engine.OwnerKindOp, OwnerID: "new-job", ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(8), FloorBytes: gib(8), TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if got.Verdict.Kind != engine.VerdictGrant {
		t.Fatalf("stale lease blocked direct admission: %+v", got)
	}
	store, err = svc.openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	expired, err := store.GetClaim(ctx, old.ClaimID)
	if err != nil {
		t.Fatal(err)
	}
	if expired.Status != engine.StatusExpired {
		t.Fatalf("prior stale row was not expired: %+v", expired)
	}
}

type claimCountingSource struct {
	snapshot hostinventory.Snapshot
	calls    int
}

func (s *claimCountingSource) Snapshot(context.Context) (hostinventory.Snapshot, error) {
	s.calls++
	return s.snapshot, nil
}

func TestServiceClaimUsesPresenceBeforeResidentExpiry(t *testing.T) {
	for _, mode := range []string{"observed", "absent", "incomplete"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
			db := filepath.Join(t.TempDir(), "capacity.db")
			snap := gpuSnapshot(16, 0)
			snap.ProbeStatuses = map[string]string{"nvidia_gpu": "ok", "nvidia_gpu_processes": "ok"}
			if mode == "observed" {
				snap.GPUProcesses = []hostinventory.GPUProcess{{GPUIndex: 0, PID: 1, ProcessName: "/tmp/artifacts/whisper/runtime/bin/python", UsedBytes: 3 << 30}}
			}
			if mode == "incomplete" {
				snap.ProbeStatuses["nvidia_gpu_processes"] = "incomplete"
			}
			source := &claimCountingSource{snapshot: snap}
			svc := Service{OpenStore: func(ctx context.Context) (Store, error) {
				return engine.NewSQLiteStore(ctx, engine.Config{DBPath: db, Clock: clockFunc(func() time.Time { return now })})
			}, Source: source, Clock: func() time.Time { return now }}
			store, err := svc.openStore(ctx)
			if err != nil {
				t.Fatal(err)
			}
			old, err := store.CreateClaim(ctx, engine.CapacityClaim{OwnerKind: engine.OwnerKindResource, OwnerID: "whisper", ResourceKind: engine.ResourceKindVRAM, AmountBytes: gib(12), PreferredBytes: gib(12)}, time.Minute)
			store.Close()
			if err != nil {
				t.Fatal(err)
			}
			now = now.Add(2 * time.Minute)
			source.snapshot.FieldProvenance = map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: now}}
			got, err := svc.Claim(ctx, ClaimRequest{OwnerKind: engine.OwnerKindOp, OwnerID: "new", ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(8), FloorBytes: gib(8)})
			if err != nil {
				t.Fatal(err)
			}
			if source.calls != 1 {
				t.Fatalf("captured %d snapshots, want one shared reading", source.calls)
			}
			store, err = svc.openStore(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			after, err := store.GetClaim(ctx, old.ClaimID)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "absent" {
				if after.Status != engine.StatusExpired || got.Verdict.Kind != engine.VerdictGrant {
					t.Fatalf("confirmed stale resident blocked claim: %+v / %+v", after, got)
				}
			} else if after.Status != engine.StatusGranted || got.Verdict.Kind != engine.VerdictDeny {
				t.Fatalf("resident must remain committed: %+v / %+v", after, got)
			}
		})
	}
}

func TestDefaultVRAMClaimNativeJSONCarriesTheCanonicalDevice(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 0), nil)
	out, err := svc.Claim(ctx, ClaimRequest{OwnerKind: "resource", OwnerID: "model", ResourceKind: "vram", PreferredBytes: gib(4), FloorBytes: gib(4)})
	if err != nil {
		t.Fatal(err)
	}
	store, err := svc.openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetClaim(ctx, out.Claim.ClaimID)
	store.Close()
	if err != nil {
		t.Fatal(err)
	}
	if stored.GPUIndex != nil {
		t.Fatal("fixture must exercise real lifecycle-compatible nil device row")
	}
	list, err := svc.List(ctx, ListRequest{OwnerID: "model", ActiveOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Claims) != 1 || list.Claims[0].GPUIndex == nil || *list.Claims[0].GPUIndex != 0 {
		t.Fatalf("listing omitted the canonical device of a lifecycle row: %+v", list.Claims)
	}
	if out.Claim.GPUIndex == nil || *out.Claim.GPUIndex != 0 {
		t.Fatalf("claim mutation projection omitted canonical device: %+v", out.Claim)
	}
	for _, kind := range []string{"ram", "cpu"} {
		if got := viewClaim(engine.CapacityClaim{ResourceKind: kind}, engine.DefaultPolicy(), time.Now(), nil); got.GPUIndex != nil {
			t.Fatalf("%s unexpectedly gained GPU: %+v", kind, got)
		}
	}
	one := 1
	if got := viewClaim(engine.CapacityClaim{ResourceKind: "vram", GPUIndex: &one}, engine.DefaultPolicy(), time.Now(), nil); got.GPUIndex == nil || *got.GPUIndex != 1 {
		t.Fatalf("explicit device changed: %+v", got)
	}
}

func TestServiceClaimUsesFreshMemoryPSI(t *testing.T) {
	for _, tc := range []struct {
		name string
		psi  hostpressure.Reading
		free uint64
		want string
	}{
		{"occupied swap with zero PSI", hostpressure.NewRead(0, "fixture"), 20, engine.VerdictGrant},
		{"active pressure with low swap", hostpressure.NewRead(99, "fixture"), 90, engine.VerdictDeny},
		{"unread PSI retains fallback", hostpressure.NewUnread("fixture", "unavailable"), 20, engine.VerdictDeny},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := testService(t, hostinventory.Snapshot{Memory: hostinventory.Memory{TotalBytes: 100, AvailableBytes: 90}, Swap: hostinventory.Swap{TotalBytes: 100, FreeBytes: tc.free}}, nil)
			svc.MemoryPressure = func() hostpressure.Reading { return tc.psi }
			got, err := svc.Claim(context.Background(), ClaimRequest{OwnerKind: engine.OwnerKindOp, OwnerID: "pressure-regression", ResourceKind: engine.ResourceKindRAM, PreferredBytes: 10, FloorBytes: 10, NoReclaim: true})
			if err != nil {
				t.Fatal(err)
			}
			if got.Verdict.Kind != tc.want {
				t.Fatalf("verdict=%+v, want %s", got.Verdict, tc.want)
			}
		})
	}
}

func TestServiceClaimFailsVisibleWithInvalidPressureSetpoint(t *testing.T) {
	p := filepath.Join(t.TempDir(), "invalid-setpoint.json")
	if err := os.WriteFile(p, []byte(`{"bad":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(setpoint.PathEnv, p)
	svc := testService(t, hostinventory.Snapshot{Memory: hostinventory.Memory{TotalBytes: 100, AvailableBytes: 90}}, nil)
	svc.MemoryPressure = func() hostpressure.Reading { return hostpressure.NewRead(0, "fixture") }
	got, err := svc.Claim(context.Background(), ClaimRequest{OwnerKind: engine.OwnerKindOp, OwnerID: "invalid-pressure-regression", ResourceKind: engine.ResourceKindRAM, PreferredBytes: 10, FloorBytes: 10, NoReclaim: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Verdict.Kind != engine.VerdictDeny || !strings.Contains(got.Verdict.Reason, "threshold unavailable") {
		t.Fatalf("verdict=%+v", got.Verdict)
	}
}

func TestServiceClaimUnknownSensingDoesNotGrant(t *testing.T) {
	svc := testService(t, gpuSnapshot(16, 0), nil)
	svc.Source = engine.StaticSource{Err: fmt.Errorf("sensor unavailable")}
	out, err := svc.Claim(context.Background(), ClaimRequest{OwnerKind: engine.OwnerKindOp, OwnerID: "bounded-research", ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(4), FloorBytes: gib(4), NoReclaim: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Verdict.Kind != engine.VerdictDeny || out.Claim.Status != engine.StatusReserved {
		t.Fatalf("unknown sensing became grant: %+v", out)
	}
}

// --holder-pid binds the claim to a long-running producer: the claim records
// that process as its holder and the JSON view shows holder_pid only when set.
func TestServiceClaimRecordsAHolderOnlyWhenAsked(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 4), nil)
	held, err := svc.Claim(ctx, ClaimRequest{
		OwnerKind: engine.OwnerKindOp, OwnerID: "image-tools:job-1", ResourceKind: engine.ResourceKindVRAM,
		PreferredBytes: gib(2), FloorBytes: gib(2), HolderPID: os.Getpid(),
	})
	if err != nil {
		t.Fatalf("Claim() with holder: %v", err)
	}
	if held.Claim.HolderPID != os.Getpid() {
		t.Fatalf("holder_pid = %d, want %d", held.Claim.HolderPID, os.Getpid())
	}
	plain, err := svc.Claim(ctx, ClaimRequest{
		OwnerKind: engine.OwnerKindOp, OwnerID: "image-tools:job-2", ResourceKind: engine.ResourceKindVRAM,
		PreferredBytes: gib(2), FloorBytes: gib(2),
	})
	if err != nil {
		t.Fatalf("Claim() without holder: %v", err)
	}
	if plain.Claim.HolderPID != 0 {
		t.Fatalf("claim without --holder-pid recorded holder %d", plain.Claim.HolderPID)
	}
	list, err := svc.List(ctx, ListRequest{ActiveOnly: true})
	if err != nil || len(list.Claims) != 2 {
		t.Fatalf("List() = %+v, %v", list.Claims, err)
	}
	for _, view := range list.Claims {
		raw, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		want := view.OwnerID == "image-tools:job-1"
		if got := strings.Contains(string(raw), fmt.Sprintf(`"holder_pid":%d`, os.Getpid())); got != want {
			t.Fatalf("%s JSON = %s; holder_pid shown=%t, want %t", view.OwnerID, raw, got, want)
		}
		if !want && strings.Contains(string(raw), "holder_pid") {
			t.Fatalf("%s JSON shows an unset holder: %s", view.OwnerID, raw)
		}
	}
	if _, err := svc.Claim(ctx, ClaimRequest{
		OwnerKind: engine.OwnerKindOp, OwnerID: "image-tools:job-3", ResourceKind: engine.ResourceKindVRAM,
		PreferredBytes: gib(2), FloorBytes: gib(2), HolderPID: 1<<31 - 1,
	}); err == nil || !strings.Contains(err.Error(), "--holder-pid") {
		t.Fatalf("Claim() with an unreadable holder pid = %v, want a --holder-pid error", err)
	}
}

func TestCheckJobFitRequiresEveryPoolAndNeverClaims(t *testing.T) {
	ctx := context.Background()
	snap := gpuSnapshot(16, 4)
	snap.CPU.Cores = 8
	snap.CPU.Utilization = &hostinventory.CPUUtilization{Busy: 0.25}
	snap.Memory.TotalBytes = 32 << 30
	snap.Memory.AvailableBytes = 16 << 30
	svc := testService(t, snap, nil)
	index := int32(0)
	job := JobDemand{CPUMillis: 4000, MemoryMiB: 8192, GPUMemoryMiB: 12288, GPUIndex: &index}
	check := func(want bool) JobFit {
		t.Helper()
		fit, err := svc.CheckJobFit(ctx, job)
		if err != nil || fit.Fits != want || len(fit.Decisions) != 3 {
			t.Fatalf("fit=%+v error=%v want %t", fit, err, want)
		}
		return fit
	}
	check(true)
	job.GPUMemoryMiB++
	if got := check(false); got.Decisions[2].Verdict.Refusal != "insufficient" {
		t.Fatal(got)
	}
	index = 3
	if got := check(false); got.Decisions[2].Verdict.Refusal != "unsensed" {
		t.Fatal(got)
	}
	index = 0
	job.GPUMemoryMiB = 4096
	snap.GPUs[0].VRAMUsedStatus = "unsupported"
	svc.Source = engine.StaticSource{Inventory: snap}
	if got := check(false); got.Decisions[2].Verdict.Refusal != "unsensed" {
		t.Fatal(got)
	}
	snap.GPUs[0].VRAMUsedStatus = "measured"
	snap.CPU.Utilization = nil
	svc.Source = engine.StaticSource{Inventory: snap}
	if got := check(false); len(got.Decisions[0].Verdict.Warnings) == 0 {
		t.Fatal(got)
	}
	job.GPUIndex = nil
	job.GPUMemoryMiB = 12289
	if got := check(false).Decisions[2]; got.Verdict.Refusal != "insufficient" || got.Free == nil || *got.Free != 12<<30 || *got.Total != 16<<30 || got.Needs != 12289<<20 {
		t.Fatalf("no GPU named = %+v; want this host's own GPU asked, and what is free of it", got)
	}
	list, err := svc.List(ctx, ListRequest{AllHistory: true})
	if err != nil || len(list.Claims) != 0 {
		t.Fatalf("preview changed claims: %+v %v", list, err)
	}
}

func TestJobFitLaterWindowDoesNotOverrideLiveDenial(t *testing.T) {
	ctx := context.Background()
	snap := gpuSnapshot(16, 4)
	snap.CPU.Cores = 4
	snap.CPU.Utilization = &hostinventory.CPUUtilization{Busy: 0.25}
	snap.Memory.TotalBytes = 16 << 30
	snap.Memory.AvailableBytes = 1 << 30
	svc := testService(t, snap, nil)
	store, err := svc.OpenStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	usage := store.(engine.UsageRepository)
	for i := 1; i <= 3; i++ {
		at := svc.Clock().Add(time.Duration(i-168) * time.Hour)
		ram := int64(8 << 30)
		if i == 1 {
			ram++
		}
		if err := usage.RecordUsage(ctx, []engine.UsageSample{
			{Pool: "cpu", At: at, Total: 4000, Used: 2000, Firm: 2000},
			{Pool: "ram", At: at, Total: 16 << 30, Used: ram, Firm: ram},
		}); err != nil {
			t.Fatal(err)
		}
	}
	store.Close()
	job := JobDemand{CPUMillis: 2000, MemoryMiB: 8192, DurationMinutes: 120}
	fit, err := svc.CheckJobFit(ctx, job)
	if err != nil || fit.Fits || len(fit.Windows) != 23 || fit.Windows[0].Outlook != "tight" || fit.Windows[1].Outlook != "room" || fit.Windows[2].Outlook != "unknown" {
		t.Fatalf("live and later answers: %+v %v", fit, err)
	}
	job.DurationMinutes = 1441
	if _, err := svc.CheckJobFit(ctx, job); err == nil {
		t.Fatal("accepted duration past horizon")
	}
}
