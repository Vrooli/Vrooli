package maintenance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/testenv"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// seedCapacityClaim opens a temp ledger, records one resident VRAM claim with a
// tiny TTL (so it is immediately past its heartbeat deadline), and returns the
// db path + the claim id.
func seedCapacityClaim(t *testing.T, owner string) (string, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	store, err := capacity.NewSQLiteStore(context.Background(), capacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatalf("NewSQLiteStore() error = %v", err)
	}
	defer store.Close()
	gpu := 0
	created, err := store.CreateClaim(context.Background(), capacity.CapacityClaim{
		OwnerKind:    capacity.OwnerKindResource,
		OwnerID:      owner,
		ResourceKind: capacity.ResourceKindVRAM,
		GPUIndex:     &gpu,
		AmountBytes:  3 << 30,
		Priority:     capacity.PriorityService,
	}, time.Nanosecond)
	if err != nil {
		t.Fatalf("CreateClaim() error = %v", err)
	}
	return dbPath, created.ClaimID
}

// withCapacitySweepSeams swaps the injectable seams for the duration of a test
// and restores them after.
func withCapacitySweepSeams(t *testing.T, dbPath string, snap hostinventory.Snapshot, snapErr error, attr capacity.Attributor, now time.Time) {
	t.Helper()
	origOpen, origSnap, origAttr, origNow, origChoices := openCapacityStoreFn, capacitySnapshotFn, capacityAttributorFn, capacityNowFn, capacityChoicesFn
	openCapacityStoreFn = func(ctx context.Context, _ string) (capacitySweepStore, error) {
		return capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: dbPath})
	}
	capacitySnapshotFn = func(context.Context) (hostinventory.Snapshot, error) { return snap, snapErr }
	capacityAttributorFn = func() capacity.Attributor { return attr }
	capacityNowFn = func() time.Time { return now }
	capacityChoicesFn = func(context.Context, string, string) (map[string]capacity.FitResourceChoice, error) {
		return map[string]capacity.FitResourceChoice{}, nil
	}
	t.Cleanup(func() {
		openCapacityStoreFn, capacitySnapshotFn, capacityAttributorFn, capacityNowFn, capacityChoicesFn = origOpen, origSnap, origAttr, origNow, origChoices
	})
}

// The maintenance pass expires a dead resident's claim and surfaces it as a
// StopReport item.
func TestSweepCapacityClaimsExpiresDeadResident(t *testing.T) {
	ctx := context.Background()
	dbPath, claimID := seedCapacityClaim(t, "kyutai-stt")
	// A complete, successful empty process probe proves absence.
	now := time.Now() // seed TTL is one nanosecond; store and probe use the real clock.
	snapshot := hostinventory.Snapshot{ProbeStatuses: map[string]string{"nvidia_gpu": "ok", "nvidia_gpu_processes": "ok"}, FieldProvenance: map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: now}}}
	withCapacitySweepSeams(t, dbPath, snapshot, nil, fakeMaintAttributor{}, now)

	c := NewController(t.TempDir(), t.TempDir())
	items, err := c.sweepCapacityClaims(ctx)
	if err != nil {
		t.Fatalf("sweepCapacityClaims() error = %v", err)
	}
	if len(items.Observed) != 1 || items.Observed[0].Name != "kyutai-stt" || len(items.Stopped) != 0 {
		t.Fatalf("items = %+v, want one expired item for kyutai-stt (claim %s)", items, claimID)
	}
}

// A sensing failure is a clean no-op: the claim is NOT expired even though its
// deadline lapsed (never expire what we cannot verify on the GPU).
func TestSweepCapacityClaimsSensingDownNoExpiry(t *testing.T) {
	ctx := context.Background()
	dbPath, claimID := seedCapacityClaim(t, "whisper")
	withCapacitySweepSeams(t, dbPath, hostinventory.Snapshot{}, errMaintSensing, fakeMaintAttributor{}, time.Now().Add(time.Hour))

	c := NewController(t.TempDir(), t.TempDir())
	items, err := c.sweepCapacityClaims(ctx)
	if err != nil {
		t.Fatalf("sweepCapacityClaims() error = %v", err)
	}
	if len(items.Stopped) != 0 {
		t.Fatalf("items = %+v, want none (sensing down)", items)
	}
	// Confirm the claim survived.
	store, err := capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatalf("reopen store error = %v", err)
	}
	defer store.Close()
	got, err := store.GetClaim(ctx, claimID)
	if err != nil {
		t.Fatalf("GetClaim() error = %v", err)
	}
	if got.Status != capacity.StatusGranted {
		t.Errorf("status = %q, want granted (sensing-down must not expire)", got.Status)
	}
}

type fixedOwnerMaintAttributor string

func (a fixedOwnerMaintAttributor) Attribute(context.Context, int) capacity.Attribution {
	return capacity.Attribution{OwnerID: string(a)}
}

func TestReconcileCapacityUsesSourceRootForAdoptionAndFailsClosedWithoutIt(t *testing.T) {
	for _, tc := range []struct {
		name       string
		hasRoot    bool
		wantClaims int
	}{
		{name: "declared owner with root is adopted", hasRoot: true, wantClaims: 1},
		{name: "empty root leaves unclaimed owner untouched", hasRoot: false, wantClaims: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC()
			db := filepath.Join(t.TempDir(), "capacity.db")
			root := ""
			if tc.hasRoot {
				root = t.TempDir()
				manifest := filepath.Join(root, "resources", "fixture", "resource.json")
				if err := os.MkdirAll(filepath.Dir(manifest), 0o755); err != nil {
					t.Fatal(err)
				}
				content := `{"acceleration":{"claim":{"resource_kind":"vram","default_preferred_bytes":1073741824,"floor_bytes":0,"default_priority":"service","confidence":"estimated","idle_unload_ttl_seconds":900}}}`
				if err := os.WriteFile(manifest, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			snapshot := hostinventory.Snapshot{GPUProcesses: []hostinventory.GPUProcess{{GPUIndex: 0, PID: 4242, UsedBytes: 1 << 30}}}
			withCapacitySweepSeams(t, db, snapshot, nil, fixedOwnerMaintAttributor("fixture"), now)

			if _, err := NewController(root, t.TempDir()).ReconcileCapacity(ctx); err != nil {
				t.Fatalf("ReconcileCapacity() error = %v", err)
			}
			store, err := capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: db})
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			claims, err := store.ListClaims(ctx, capacity.ClaimFilter{Statuses: capacity.ActiveClaimStatuses()})
			if err != nil {
				t.Fatal(err)
			}
			if len(claims) != tc.wantClaims {
				t.Fatalf("active claims = %d, want %d: %+v", len(claims), tc.wantClaims, claims)
			}
			if tc.wantClaims == 1 && (claims[0].OwnerID != "fixture" || claims[0].IdleUnloadTTL != 15*time.Minute) {
				t.Fatalf("adopted claim = %+v, want owner fixture with declared 15m idle TTL", claims[0])
			}
		})
	}
}

// A resident claim that already has sampled GPU usage must be rescued when its
// deadline lapses. This covers native model-server processes whose attribution
// is process-name based rather than container based (the reranker is one such
// resource); observed resident bytes are evidence to refresh, not a reason to
// expire the claim.
func TestSweepCapacityClaimsRefreshesObservedResident(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	store, err := capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatalf("NewSQLiteStore() error = %v", err)
	}
	observedAt := time.Now().UTC().Add(-time.Hour)
	gpu := 0
	created, err := store.CreateClaim(ctx, capacity.CapacityClaim{
		OwnerKind:     capacity.OwnerKindResource,
		OwnerID:       "reranker",
		ResourceKind:  capacity.ResourceKindVRAM,
		GPUIndex:      &gpu,
		AmountBytes:   3 << 30,
		Priority:      capacity.PriorityService,
		ObservedBytes: 3 << 30,
		ObservedAt:    &observedAt,
	}, time.Nanosecond)
	store.Close()
	if err != nil {
		t.Fatalf("CreateClaim() error = %v", err)
	}
	sweepAt := time.Now().UTC()

	withCapacitySweepSeams(t, dbPath, hostinventory.Snapshot{GPUProcesses: []hostinventory.GPUProcess{{
		GPUIndex: 0, PID: 1000, ProcessName: "reranker_linux_amd64", UsedBytes: 3 << 30,
	}}}, nil, fakeMaintAttributor{}, sweepAt)

	c := NewController(t.TempDir(), t.TempDir())
	items, err := c.sweepCapacityClaims(ctx)
	if err != nil {
		t.Fatalf("sweepCapacityClaims() error = %v", err)
	}
	if len(items.Stopped) != 0 {
		t.Fatalf("items = %+v, want no expiry for observed reranker claim %s", items, created.ClaimID)
	}

	store, err = capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatalf("reopen store error = %v", err)
	}
	defer store.Close()
	got, err := store.GetClaim(ctx, created.ClaimID)
	if err != nil {
		t.Fatalf("GetClaim() error = %v", err)
	}
	if got.Status != capacity.StatusGranted {
		t.Fatalf("status = %q, want granted", got.Status)
	}
	if got.HeartbeatDeadlineAt == nil || !got.HeartbeatDeadlineAt.After(sweepAt) {
		t.Fatalf("heartbeat deadline = %v, want refreshed beyond sweep time", got.HeartbeatDeadlineAt)
	}
}

// No ledger yet on the host → nothing to sweep, no error.
func TestSweepCapacityClaimsNoLedgerIsNoop(t *testing.T) {
	ctx := context.Background()
	c := NewController(t.TempDir(), t.TempDir())
	items, err := c.sweepCapacityClaims(ctx)
	if err != nil {
		t.Fatalf("sweepCapacityClaims() error = %v", err)
	}
	if len(items.Stopped) != 0 {
		t.Fatalf("items = %+v, want none (no ledger)", items)
	}
}

type fakeMaintAttributor struct{}

func (fakeMaintAttributor) Attribute(context.Context, int) capacity.Attribution {
	return capacity.Attribution{OwnerID: capacity.OwnerUnknown}
}

var errMaintSensing = maintSensingError("nvidia-smi unavailable")

type maintSensingError string

func (e maintSensingError) Error() string { return string(e) }

type maintenanceApplyFunc func(context.Context, string, string, []string) error

func (f maintenanceApplyFunc) Apply(ctx context.Context, owner, verb string, args []string) error {
	return f(ctx, owner, verb, args)
}

type activateOnReadStore struct {
	*capacity.SQLiteStore
	activateID string
	once       bool
}

func (s *activateOnReadStore) GetClaim(ctx context.Context, id string) (capacity.CapacityClaim, error) {
	if !s.once {
		s.once = true
		c, err := s.SQLiteStore.GetClaim(ctx, s.activateID)
		if err != nil {
			return c, err
		}
		if _, err := s.SQLiteStore.ReportActivity(ctx, c.ClaimID, c.Generation, capacity.ActivityActive); err != nil {
			return c, err
		}
	}
	return s.SQLiteStore.GetClaim(ctx, id)
}

func TestCapacityMaintenanceReportsActualOutcomes(t *testing.T) {
	for _, kind := range []string{"unload", "upshift"} {
		for _, mode := range []string{"advisory", "applied", "failed", "debounced", "stale"} {
			t.Run(kind+"/"+mode, func(t *testing.T) {
				ctx := context.Background()
				clk := testenv.NewClock(time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC))
				db := filepath.Join(t.TempDir(), "capacity.db")
				store, err := capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: db, Clock: clk})
				if err != nil {
					t.Fatal(err)
				}
				gpu := 0
				amount := int64(8 << 30)
				status := capacity.StatusGranted
				ttl := time.Second
				if kind == "upshift" {
					amount = 4 << 30
					status = capacity.StatusDegraded
					ttl = 0
				}
				if mode == "debounced" {
					status = capacity.StatusDegraded
				}
				c, err := store.CreateClaim(ctx, capacity.CapacityClaim{OwnerKind: "resource", OwnerID: "fixture", ResourceKind: "vram", GPUIndex: &gpu, AmountBytes: amount, PreferredBytes: 8 << 30, FloorBytes: 2 << 30, Priority: capacity.PriorityService, Status: status, IdleUnloadTTL: ttl, DegradeProfile: &capacity.DegradeProfile{Steps: []capacity.DegradeStep{{Label: "large", AmountBytes: 8 << 30}, {Label: "medium", AmountBytes: 4 << 30}, {Label: "small", AmountBytes: 2 << 30}}, Upshift: kind == "upshift", Apply: capacity.DegradeApply{Verb: "fixture", Argv: []string{"{label}"}}}}, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				store.Close()
				clk.Advance(time.Minute)
				withCapacitySweepSeams(t, db, hostinventory.Snapshot{GPUs: []hostinventory.GPU{{Index: 0, VRAMBytes: 16 << 30, VRAMUsedBytes: uint64(amount), VRAMTotalStatus: "measured", VRAMUsedStatus: "measured"}}}, nil, fakeMaintAttributor{}, clk.Now())
				oldSweep, oldExec, oldEnforce, oldOpen := capacitySweepFn, capacityExecFn, capacityEnforceFn, openCapacityStoreFn
				t.Cleanup(func() {
					capacitySweepFn, capacityExecFn, capacityEnforceFn, openCapacityStoreFn = oldSweep, oldExec, oldEnforce, oldOpen
				})
				capacitySweepFn = func(context.Context, capacity.ClaimRepository, hostinventory.Snapshot, capacity.Attributor, capacity.Policy, time.Time, capacity.FootprintResolver) (capacity.SweepResult, error) {
					return capacity.SweepResult{}, nil
				}
				openCapacityStoreFn = func(ctx context.Context, _ string) (capacitySweepStore, error) {
					s, err := capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: db, Clock: clk})
					if err != nil {
						return nil, err
					}
					if mode == "debounced" {
						if _, err := s.SetPolicyKey(ctx, "degrade_debounce", "2m"); err != nil {
							t.Fatal(err)
						}
					}
					if mode == "stale" {
						return &activateOnReadStore{SQLiteStore: s, activateID: c.ClaimID}, nil
					}
					return s, nil
				}
				capacityEnforceFn = func(capacity.Policy) string {
					if mode == "advisory" {
						return capacity.EnforceAdvisory
					}
					return capacity.EnforceOn
				}
				calls := 0
				capacityExecFn = func() capacity.ApplyExecutor {
					return maintenanceApplyFunc(func(context.Context, string, string, []string) error {
						calls++
						if mode == "failed" {
							return errors.New("desired fake resize failure")
						}
						return nil
					})
				}
				report, err := NewController(t.TempDir(), t.TempDir()).ReconcileCapacity(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if mode == "failed" {
					if len(report.Failed) != 1 || !strings.Contains(report.Failed[0].Error, "desired fake resize failure") {
						t.Fatalf("failed callback presented as success: %+v", report)
					}
				} else if mode == "applied" && kind == "unload" {
					if len(report.Stopped) != 1 || !strings.Contains(report.Stopped[0].Message, "idle-unloaded") {
						t.Fatalf("applied unload missing: %+v", report)
					}
				} else {
					if len(report.Observed) != 1 {
						t.Fatalf("non-stop outcome not observed: %+v", report)
					}
				}
				wantCalls := 0
				if mode == "failed" || mode == "applied" {
					wantCalls = 1
				}
				if calls != wantCalls {
					t.Fatalf("callbacks=%d want=%d", calls, wantCalls)
				}
				if !(mode == "applied" && kind == "unload") && len(report.Stopped) != 0 {
					t.Fatalf("non-stop outcome counted stopped: %+v", report)
				}
			})
		}
	}
}

func TestCleanStaleLocksDoesNotCountLedgerObservationAsStop(t *testing.T) {
	db, _ := seedCapacityClaim(t, "gone")
	now := time.Now()
	snap := hostinventory.Snapshot{ProbeStatuses: map[string]string{"nvidia_gpu": "ok", "nvidia_gpu_processes": "ok"}, FieldProvenance: map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: now}}}
	withCapacitySweepSeams(t, db, snap, nil, fakeMaintAttributor{}, now)
	stubListenerSnapshot(t, true, nil)
	report, err := NewController(t.TempDir(), t.TempDir()).CleanStaleLocks()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Stopped) != 0 || len(report.Failed) != 0 || len(report.Observed) != 1 || !strings.Contains(report.Message, "Stopped 0 targets, 0 failed") {
		t.Fatalf("ledger observation became physical stop: %+v", report)
	}
}

// The maintenance pass is the footprint writer: an attributed resident's
// sample folds into the durable footprint of its rung on every pass, with no
// `capacity list` call.
// seedFixtureResident declares resource "fixture" (gpu 2 GiB, cpu 0) under a
// temp source root and records its resident claim at the gpu rung.
func seedFixtureResident(t *testing.T) (root, dbPath string) {
	t.Helper()
	ctx := context.Background()
	root = t.TempDir()
	manifest := filepath.Join(root, "resources", "fixture", "resource.json")
	if err := os.MkdirAll(filepath.Dir(manifest), 0o755); err != nil {
		t.Fatal(err)
	}
	content := `{"acceleration":{"backends":["cuda","cpu"],"claim":{"resource_kind":"vram","default_preferred_bytes":2147483648,"floor_bytes":0,"default_priority":"service","confidence":"estimated","profile":{"steps":[{"label":"gpu","default_amount_bytes":2147483648},{"label":"cpu","default_amount_bytes":0}]}}}}`
	if err := os.WriteFile(manifest, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	dbPath = filepath.Join(t.TempDir(), "capacity.db")
	store, err := capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	gpu := 0
	profile := &capacity.DegradeProfile{Steps: []capacity.DegradeStep{{Label: "gpu", AmountBytes: 2 << 30}, {Label: "cpu", AmountBytes: 0}}}
	if _, err := store.CreateClaim(ctx, capacity.CapacityClaim{
		OwnerKind: capacity.OwnerKindResource, OwnerID: "fixture", ResourceKind: capacity.ResourceKindVRAM,
		GPUIndex: &gpu, AmountBytes: 2 << 30, PreferredBytes: 2 << 30, Priority: capacity.PriorityService, DegradeProfile: profile,
	}, time.Hour); err != nil {
		t.Fatal(err)
	}
	return root, dbPath
}

func TestSweepCapacityClaimsRecordsFootprintForAttributedResident(t *testing.T) {
	ctx := context.Background()
	root, dbPath := seedFixtureResident(t)
	// The footprint is recorded once the claim has held its rung for the
	// degrade debounce.
	now := time.Now().UTC().Add(capacity.DefaultDegradeDebounce + time.Second)
	withCapacitySweepSeams(t, dbPath, hostinventory.Snapshot{GPUProcesses: []hostinventory.GPUProcess{{GPUIndex: 0, PID: 4242, UsedBytes: 3 << 30}}}, nil, fixedOwnerMaintAttributor("fixture"), now)

	if _, err := NewController(root, t.TempDir()).sweepCapacityClaims(ctx); err != nil {
		t.Fatalf("sweepCapacityClaims() error = %v", err)
	}
	store, err := capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rows, err := store.ListFootprints(ctx, capacity.FootprintFilter{Resource: "fixture"})
	if err != nil || len(rows) != 1 || rows[0].Rung != "gpu" || rows[0].PeakBytes != 3<<30 || rows[0].Source != capacity.FootprintSourceMeasured || rows[0].Samples != 1 {
		t.Fatalf("footprints = %+v, %v; want one measured 3 GiB sample on the gpu rung", rows, err)
	}
}

// The maintenance pass sizes a live resident from its settled footprint: the
// claim follows the measurement without a restart.
func TestSweepCapacityClaimsSizesAResidentFromItsFootprint(t *testing.T) {
	ctx := context.Background()
	root, dbPath := seedFixtureResident(t)
	store, err := capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetPolicyKey(ctx, "sizing_settle_samples", "2"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := store.RecordFootprint(ctx, capacity.FootprintObservation{Resource: "fixture", Rung: "gpu", Bytes: 3 << 30, Source: capacity.FootprintSourceMeasured}); err != nil {
			t.Fatal(err)
		}
	}
	store.Close()
	withCapacitySweepSeams(t, dbPath, hostinventory.Snapshot{GPUProcesses: []hostinventory.GPUProcess{{GPUIndex: 0, PID: 4242, UsedBytes: 3 << 30}}}, nil, fixedOwnerMaintAttributor("fixture"), time.Now().UTC())

	report, err := NewController(root, t.TempDir()).sweepCapacityClaims(ctx)
	if err != nil {
		t.Fatalf("sweepCapacityClaims() error = %v", err)
	}
	store, err = capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	claims, err := store.ListClaims(ctx, capacity.ClaimFilter{OwnerID: "fixture", Statuses: capacity.ActiveClaimStatuses()})
	want := kernel.WithHeadroom(capacity.DefaultSizingHeadroomPct, 3<<30)
	if err != nil || len(claims) != 1 || claims[0].AmountBytes != want || capacity.ClaimRung(claims[0]) != "gpu" {
		t.Fatalf("claims = %+v, %v; want the resident sized to %d at gpu", claims, err, want)
	}
	found := false
	for _, item := range report.Observed {
		found = found || strings.Contains(item.Message, "Sized resident claim")
	}
	if !found {
		t.Fatalf("report = %+v; want the sizing reported", report.Observed)
	}
}
