package capacity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/testenv"
)

func gpu(i int) *int { return &i }

func TestDesktopLedgerStaysInRuntimeStorage(t *testing.T) {
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("APP_DATA_DIR", "relative")
	if _, err := DefaultDBPath(""); err == nil {
		t.Error("desktop with no private state root must not fall back to the host ledger")
	}
	root := t.TempDir()
	t.Setenv("APP_DATA_DIR", root)
	if path, err := DefaultDBPath(""); err != nil || path != filepath.Join(root, "state", "capacity.db") {
		t.Fatalf("desktop path %q (%v)", path, err)
	}
	if _, err := ResolveConfiguredDBPath(Config{}); err == nil {
		t.Fatal("desktop mode disabled the explicit test path requirement")
	}
}

func sampleClaim() CapacityClaim {
	return CapacityClaim{
		OwnerKind:      OwnerKindResource,
		OwnerID:        "whisper",
		ResourceKind:   ResourceKindVRAM,
		GPUIndex:       gpu(0),
		AmountBytes:    7 << 30,
		PreferredBytes: 7 << 30,
		FloorBytes:     1 << 30,
		Priority:       PriorityService,
	}
}

func TestCreateClaimDefaultsAndRead(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	created, err := store.CreateClaim(ctx, sampleClaim(), 0)
	if err != nil {
		t.Fatalf("CreateClaim() error = %v", err)
	}
	if created.ClaimID == "" {
		t.Fatal("expected generated claim id")
	}
	if created.Status != StatusGranted {
		t.Errorf("status = %q, want granted", created.Status)
	}
	if created.ActivityState != ActivityIdle {
		t.Errorf("activity = %q, want idle", created.ActivityState)
	}
	if created.Generation != 1 {
		t.Errorf("generation = %d, want 1", created.Generation)
	}
	if created.HeartbeatDeadlineAt == nil || !created.HeartbeatDeadlineAt.Equal(clk.Now().Add(DefaultHeartbeatTTL)) {
		t.Errorf("heartbeat deadline = %v, want %v", created.HeartbeatDeadlineAt, clk.Now().Add(DefaultHeartbeatTTL))
	}

	got, err := store.GetClaim(ctx, created.ClaimID)
	if err != nil {
		t.Fatalf("GetClaim() error = %v", err)
	}
	if got.OwnerID != "whisper" || got.AmountBytes != 7<<30 || *got.GPUIndex != 0 {
		t.Errorf("round-trip mismatch: %+v", got)
	}
}

func TestCreateClaimPersistsIdleGrace(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	claim := sampleClaim()
	claim.IdleUnloadTTL = 15 * time.Minute
	claim.IdleGrace = 15 * time.Minute
	created, err := store.CreateClaim(ctx, claim, 0)
	if err != nil {
		t.Fatalf("CreateClaim() error = %v", err)
	}
	got, err := store.GetClaim(ctx, created.ClaimID)
	if err != nil {
		t.Fatalf("GetClaim() error = %v", err)
	}
	if got.IdleUnloadTTL != 15*time.Minute {
		t.Fatalf("idle unload ttl = %s, want 15m", got.IdleUnloadTTL)
	}
	if got.IdleGrace != 15*time.Minute {
		t.Fatalf("idle grace = %s, want 15m", got.IdleGrace)
	}
}

func TestHeartbeatRenewsLivenessWithoutBumpingGeneration(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	created, err := store.CreateClaim(ctx, sampleClaim(), 10*time.Second)
	if err != nil {
		t.Fatalf("CreateClaim() error = %v", err)
	}
	clk.Advance(5 * time.Second)
	hb, err := store.HeartbeatClaim(ctx, created.ClaimID, created.Generation, 10*time.Second)
	if err != nil {
		t.Fatalf("HeartbeatClaim() error = %v", err)
	}
	if hb.Generation != created.Generation {
		t.Errorf("heartbeat bumped generation %d -> %d; want stable", created.Generation, hb.Generation)
	}
	want := clk.Now().Add(10 * time.Second)
	if hb.HeartbeatDeadlineAt == nil || !hb.HeartbeatDeadlineAt.Equal(want) {
		t.Errorf("deadline = %v, want %v", hb.HeartbeatDeadlineAt, want)
	}
}

func TestReportActivityBumpsGenerationAndAutoProtectsInteractive(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	claim := sampleClaim()
	claim.OwnerID = "agent-manager"
	claim.Priority = PriorityInteractive
	created, err := store.CreateClaim(ctx, claim, 0)
	if err != nil {
		t.Fatalf("CreateClaim() error = %v", err)
	}
	if created.Protected {
		t.Fatal("idle interactive claim should not start protected")
	}

	active, err := store.ReportActivity(ctx, created.ClaimID, created.Generation, ActivityActive)
	if err != nil {
		t.Fatalf("ReportActivity(active) error = %v", err)
	}
	if !active.Protected {
		t.Error("active interactive claim must be auto-protected")
	}
	if active.Generation != created.Generation+1 {
		t.Errorf("activity should bump generation %d -> %d", created.Generation, active.Generation)
	}
	if active.LastActiveAt == nil {
		t.Error("active should stamp last_active_at")
	}

	// A heartbeat with the now-stale generation must fail, signaling re-read.
	if _, err := store.HeartbeatClaim(ctx, created.ClaimID, created.Generation, 0); !errors.Is(err, ErrStaleGeneration) {
		t.Errorf("stale heartbeat error = %v, want ErrStaleGeneration", err)
	} else if want := fmt.Sprintf("at generation %d", active.Generation); !strings.Contains(err.Error(), want) {
		t.Errorf("stale heartbeat error %q should name the current generation (%s) so the caller can retry once", err, want)
	}

	idle, err := store.ReportActivity(ctx, active.ClaimID, active.Generation, ActivityIdle)
	if err != nil {
		t.Fatalf("ReportActivity(idle) error = %v", err)
	}
	if idle.Protected {
		t.Error("idle interactive claim must drop auto-protection")
	}
}

func TestReportActivityCannotChangeDemandDuringResidencyTransition(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})
	model := ModelIdentity{Name: "whisper-medium", Digest: "sha256:whisper-medium"}
	claim := sampleClaim()
	claim.DegradeProfile = &DegradeProfile{Model: model}
	created, err := store.CreateClaim(ctx, claim, 0)
	if err != nil {
		t.Fatalf("CreateClaim() error = %v", err)
	}
	startedAt := clk.Now()
	transition := ResidencyTransition{
		ID: "activity-transition-fence", Model: model,
		Desired: ResidencyPlacement{Backend: ResidencyBackendUnloaded, Known: true},
		Reason:  "idle_unload", StartedAt: startedAt,
	}
	if _, err := store.BeginResidencyTransition(ctx, created.ClaimID, created.Generation, transition); err != nil {
		t.Fatalf("BeginResidencyTransition() error = %v", err)
	}

	if _, err := store.ReportActivity(ctx, created.ClaimID, created.Generation, ActivityActive); !errors.Is(err, ErrResidencyTransitionOpen) {
		t.Fatalf("ReportActivity(active) during open transition = %v, want ErrResidencyTransitionOpen", err)
	}
	after, err := store.GetClaim(ctx, created.ClaimID)
	if err != nil {
		t.Fatalf("GetClaim() after rejected activity = %v", err)
	}
	if after.Generation != created.Generation || after.ActivityState != ActivityIdle || after.Protected {
		t.Fatalf("rejected demand changed claim state: before=%+v after=%+v", created, after)
	}
}

func TestDegradeClaimSetsAmountAndStatus(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	created, err := store.CreateClaim(ctx, sampleClaim(), 0)
	if err != nil {
		t.Fatalf("CreateClaim() error = %v", err)
	}
	degraded, err := store.DegradeClaim(ctx, created.ClaimID, created.Generation, "medium", 2<<30)
	if err != nil {
		t.Fatalf("DegradeClaim() error = %v", err)
	}
	if degraded.Status != StatusDegraded || degraded.AmountBytes != 2<<30 {
		t.Errorf("degraded = {%s, %d}, want {degraded, %d}", degraded.Status, degraded.AmountBytes, int64(2<<30))
	}
	if degraded.Generation != created.Generation+1 {
		t.Errorf("degrade should bump generation")
	}
	// Stale-generation degrade must fail.
	if _, err := store.DegradeClaim(ctx, created.ClaimID, created.Generation, "small", 1<<30); !errors.Is(err, ErrStaleGeneration) {
		t.Errorf("stale degrade error = %v, want ErrStaleGeneration", err)
	}
}

func TestReleaseIsTerminal(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	a, _ := store.CreateClaim(ctx, sampleClaim(), 0)
	released, err := store.ReleaseClaim(ctx, a.ClaimID)
	if err != nil {
		t.Fatalf("ReleaseClaim() error = %v", err)
	}
	if released.Status != StatusReleased {
		t.Errorf("status = %q, want released", released.Status)
	}
	// Heartbeating a released claim fails (not in active statuses).
	if _, err := store.HeartbeatClaim(ctx, a.ClaimID, released.Generation, 0); !errors.Is(err, ErrStaleGeneration) {
		t.Errorf("heartbeat on released = %v, want ErrStaleGeneration", err)
	}
}

func TestExpireStaleClaimsSweep(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	live, _ := store.CreateClaim(ctx, sampleClaim(), 60*time.Second)
	stale, _ := store.CreateClaim(ctx, sampleClaim(), 10*time.Second)

	clk.Advance(30 * time.Second)
	expired, err := store.ExpireStaleClaims(ctx, clk.Now(), AbsenceProofs{stale.ClaimID: {Generation: stale.Generation, ObservedAt: clk.Now()}})
	if err != nil {
		t.Fatalf("ExpireStaleClaims() error = %v", err)
	}
	if len(expired) != 1 || expired[0].ClaimID != stale.ClaimID {
		t.Fatalf("expired = %+v, want only %s", expired, stale.ClaimID)
	}

	got, _ := store.GetClaim(ctx, stale.ClaimID)
	if got.Status != StatusExpired {
		t.Errorf("stale claim status = %q, want expired", got.Status)
	}
	gotLive, _ := store.GetClaim(ctx, live.ClaimID)
	if gotLive.Status != StatusGranted {
		t.Errorf("live claim status = %q, want still granted", gotLive.Status)
	}
}

func TestListClaimsFilter(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	w := sampleClaim()
	w.OwnerID = "whisper"
	o := sampleClaim()
	o.OwnerID = "ollama"
	r := sampleClaim()
	r.OwnerID = "test-genie:run-1:phase"
	r.ResourceKind = ResourceKindRAM
	if _, err := store.CreateClaim(ctx, w, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateClaim(ctx, o, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateClaim(ctx, r, 0); err != nil {
		t.Fatal(err)
	}

	all, err := store.ListClaims(ctx, ClaimFilter{ResourceKind: ResourceKindVRAM, Statuses: ActiveClaimStatuses()})
	if err != nil {
		t.Fatalf("ListClaims() error = %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("len(all) = %d, want 2", len(all))
	}
	only, err := store.ListClaims(ctx, ClaimFilter{OwnerID: "ollama"})
	if err != nil {
		t.Fatalf("ListClaims(owner) error = %v", err)
	}
	if len(only) != 1 || only[0].OwnerID != "ollama" {
		t.Errorf("owner filter = %+v, want only ollama", only)
	}
	prefixed, err := store.ListClaims(ctx, ClaimFilter{OwnerIDPrefix: "test-genie:run-1:"})
	if err != nil || len(prefixed) != 1 || prefixed[0].OwnerID != r.OwnerID {
		t.Fatalf("owner prefix filter = %+v err=%v, want run-1 claim", prefixed, err)
	}
	other, err := store.ListClaims(ctx, ClaimFilter{OwnerIDPrefix: "test-genie:run-2:"})
	if err != nil || len(other) != 0 {
		t.Fatalf("other owner prefix = %+v err=%v, want no claims", other, err)
	}
}

func TestProfileRoundTrip(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	claim := sampleClaim()
	claim.DegradeProfile = &DegradeProfile{
		Steps: []DegradeStep{
			{Label: "large-v3", AmountBytes: 7 << 30},
			{Label: "medium", AmountBytes: 2 << 30},
			{Label: "small", AmountBytes: 1 << 30},
		},
		Apply:   DegradeApply{Verb: "capacity-degrade", Argv: []string{"--to", "{label}"}},
		Upshift: true,
	}
	created, err := store.CreateClaim(ctx, claim, 0)
	if err != nil {
		t.Fatalf("CreateClaim() error = %v", err)
	}
	got, _ := store.GetClaim(ctx, created.ClaimID)
	if got.DegradeProfile == nil || len(got.DegradeProfile.Steps) != 3 {
		t.Fatalf("profile not round-tripped: %+v", got.DegradeProfile)
	}
	if got.DegradeProfile.Steps[1].Label != "medium" || !got.DegradeProfile.Upshift {
		t.Errorf("profile mismatch: %+v", got.DegradeProfile)
	}
}

func TestNotFound(t *testing.T) {
	ctx := context.Background()
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))})
	})
	if _, err := store.GetClaim(ctx, "clm-missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetClaim(missing) = %v, want ErrNotFound", err)
	}
}

func TestPolicyGetSetRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))})
	})

	def, err := store.GetPolicy(ctx)
	if err != nil {
		t.Fatalf("GetPolicy() error = %v", err)
	}
	if def.Enforce != EnforceAdvisory || def.DiskFloorBytes != DiskJobFloorBytes {
		t.Errorf("default policy = %+v, want advisory and the default disk floor", def)
	}

	if _, err := store.SetPolicyKey(ctx, "idle_grace", "120s"); err != nil {
		t.Fatalf("SetPolicyKey(idle_grace) error = %v", err)
	}
	if _, err := store.SetPolicyKey(ctx, "enforce", "on"); err != nil {
		t.Fatalf("SetPolicyKey(enforce) error = %v", err)
	}
	// Rows for levers that no longer exist stay readable: they are ignored, and
	// they can no longer be set.
	for _, removed := range []string{"auto_stop_allowlist", "default_heartbeat_ttl", "preempt_enabled"} {
		if _, err := store.db.ExecContext(ctx, `INSERT INTO capacity_policy(key,value,updated_at) VALUES(?,?,?)`, removed, "x", formatTime(time.Now())); err != nil {
			t.Fatal(err)
		}
		if _, err := store.SetPolicyKey(ctx, removed, "1"); !errors.Is(err, ErrInvalidClaim) {
			t.Errorf("SetPolicyKey(%s) = %v, want ErrInvalidClaim", removed, err)
		}
	}

	got, err := store.GetPolicy(ctx)
	if err != nil {
		t.Fatalf("GetPolicy() error = %v", err)
	}
	if got.IdleGrace != 120*time.Second {
		t.Errorf("idle_grace = %v, want 120s", got.IdleGrace)
	}
	if got.Enforce != EnforceOn {
		t.Errorf("enforce = %q, want on", got.Enforce)
	}

	// Invalid values are rejected.
	if _, err := store.SetPolicyKey(ctx, "enforce", "maybe"); !errors.Is(err, ErrInvalidClaim) {
		t.Errorf("SetPolicyKey(invalid enforce) = %v, want ErrInvalidClaim", err)
	}
}

func TestConcurrentHeartbeatsAreSerializedSafely(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	created, err := store.CreateClaim(ctx, sampleClaim(), 30*time.Second)
	if err != nil {
		t.Fatalf("CreateClaim() error = %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, hbErr := store.HeartbeatClaim(ctx, created.ClaimID, created.Generation, 30*time.Second); hbErr != nil {
				errCh <- hbErr
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent heartbeat error = %v", err)
	}
}

// TestRejectsStampedOlderVersion proves there is no in-code migration ladder:
// a ledger stamped at any older version is a hard error pointing at the
// one-shot conversion path, never auto-migrated or recreated.
func TestRejectsStampedOlderVersion(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	testenv.StampSQLiteUserVersion(t, dbPath, SchemaVersion-1)

	_, err := NewSQLiteStore(context.Background(), Config{DBPath: dbPath})
	if err == nil {
		t.Fatalf("NewSQLiteStore should reject an older stamped schema version")
	}
	if !strings.Contains(err.Error(), "operator-run temporary conversion script") {
		t.Fatalf("NewSQLiteStore error = %v, want one-shot conversion guidance", err)
	}
}

// TestRejectsNewerDatabase covers the other direction: an old binary must
// refuse a ledger written by a newer one.
func TestRejectsNewerDatabase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "capacity.db")
	testenv.StampSQLiteUserVersion(t, dbPath, SchemaVersion+1)

	_, err := NewSQLiteStore(context.Background(), Config{DBPath: dbPath})
	if err == nil {
		t.Fatalf("NewSQLiteStore should reject a newer database")
	}
	if !strings.Contains(err.Error(), "binary is older than database") {
		t.Fatalf("NewSQLiteStore error = %v, want older-binary guard", err)
	}
}

// TestFreshInstallAppliesFullSchema asserts the declarative schemaSQL is the
// complete current shape, including every column that used to arrive via the
// (now removed) additive migrations.
func TestFreshInstallAppliesFullSchema(t *testing.T) {
	ctx := context.Background()
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: testenv.NewClock(time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC))})
	})

	var version int
	if err := store.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if version != SchemaVersion {
		t.Fatalf("fresh install user_version = %d, want %d", version, SchemaVersion)
	}

	cols := map[string]bool{}
	rows, err := store.db.QueryContext(ctx, `PRAGMA table_info(capacity_claims)`)
	if err != nil {
		t.Fatalf("table_info(capacity_claims): %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid, notNull, pk int
			name, ctype      string
			dflt             sql.NullString
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			t.Fatalf("scan table_info: %v", err)
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate table_info: %v", err)
	}
	for _, col := range []string{
		"yield_when_idle",
		"observed_bytes", "observed_peak_bytes", "observed_at", "idle_unload_ttl_seconds",
		"idle_grace_seconds",
	} {
		if !cols[col] {
			t.Fatalf("fresh install capacity_claims missing column %s (schemaSQL drifted from current shape)", col)
		}
	}

	var policyTable string
	if err := store.db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name='capacity_policy'`).Scan(&policyTable); err != nil {
		t.Fatalf("fresh install missing capacity_policy table: %v", err)
	}
}
