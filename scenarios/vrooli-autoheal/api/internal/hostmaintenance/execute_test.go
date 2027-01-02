package hostmaintenance

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

func executionFixture(t *testing.T) (*Service, *fakeStore, *[]string) {
	t.Helper()
	store := newFakeStore()
	svc := NewService(store)
	svc.SetClock(func() time.Time {
		return time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	})
	var calls []string
	svc.SetRebooter(func(_ context.Context, delay int, decisionID string, expiresAt time.Time) error {
		calls = append(calls, decisionID)
		if delay <= 0 {
			t.Errorf("rebooter called with non-positive delay %d", delay)
		}
		if want := svc.now().Add(24 * time.Hour); !expiresAt.Equal(want) {
			t.Errorf("rebooter got grant expiry %s, want %s", expiresAt, want)
		}
		return nil
	})
	return svc, store, &calls
}

// allowExecution is the policy a host with settings-enabled auto-heal and a
// usable broker reports.
func allowExecution(context.Context) (bool, string, string) { return true, "", "" }

func pendingGrant(t *testing.T, store *fakeStore, verdict Verdict, now time.Time) {
	t.Helper()
	if _, err := store.RecordMaintenanceGrant(context.Background(), Grant{
		GrantID: "grant-1", BootID: verdict.BootID, Fingerprint: verdict.Fingerprint,
		Generation: verdict.Generation, DecisionID: "ask-1",
		NotBefore: now.Add(-time.Minute), ExpiresAt: now.Add(24 * time.Hour),
		State: GrantStatePendingExecution, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
}

func maintenanceVerdict() Verdict {
	return Verdict{
		Fingerprint: Fingerprint, BootID: "boot-1", Generation: 2,
		Level: LevelMaintenanceRequired, Unreclaimable: 14 << 30, UsedBytes: 34 << 30,
	}
}

func TestExecuteIsOffUntilEnabled(t *testing.T) {
	svc, store, calls := executionFixture(t)
	verdict := maintenanceVerdict()
	pendingGrant(t, store, verdict, svc.now())
	// Observe reports the live grant on the verdict, which is what the disabled
	// path echoes back to the operator.
	verdict.GrantID = "grant-1"

	outcome, err := svc.ExecuteAuthorised(context.Background(), verdict)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.State != ExecutionDisabled || len(*calls) != 0 {
		t.Fatalf("disabled service acted: %+v calls=%v", outcome, *calls)
	}
	// The authorisation must be reported, not hidden, when execution is off.
	if outcome.GrantID == "" {
		t.Fatal("disabled execution hid the live grant")
	}
}

func TestExecuteWithoutAGrantDoesNothing(t *testing.T) {
	svc, _, calls := executionFixture(t)
	svc.SetExecutionPolicy(allowExecution)

	outcome, err := svc.ExecuteAuthorised(context.Background(), maintenanceVerdict())
	if err != nil {
		t.Fatal(err)
	}
	if outcome.State != ExecutionNoGrant || len(*calls) != 0 {
		t.Fatalf("acted without authority: %+v calls=%v", outcome, *calls)
	}
}

func TestExecuteRefusesWhenTheConditionNoLongerWarrantsIt(t *testing.T) {
	svc, store, calls := executionFixture(t)
	svc.SetExecutionPolicy(allowExecution)
	verdict := maintenanceVerdict()
	verdict.Level = LevelOK
	pendingGrant(t, store, verdict, svc.now())

	outcome, err := svc.ExecuteAuthorised(context.Background(), verdict)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.State != ExecutionNotAuthorised || len(*calls) != 0 {
		t.Fatalf("rebooted a recovered host: %+v calls=%v", outcome, *calls)
	}
}

func TestExecuteSchedulesConsumesAndSuppresses(t *testing.T) {
	svc, store, calls := executionFixture(t)
	svc.SetExecutionPolicy(allowExecution)
	verdict := maintenanceVerdict()
	pendingGrant(t, store, verdict, svc.now())

	outcome, err := svc.ExecuteAuthorised(context.Background(), verdict)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.State != ExecutionScheduled || outcome.DelayMinutes < int(RebootLead.Minutes()) {
		t.Fatalf("outcome = %+v", outcome)
	}
	if len(*calls) != 1 || (*calls)[0] != "grant-1" {
		t.Fatalf("rebooter calls = %v", *calls)
	}
	grant, _ := store.GetMaintenanceGrant(context.Background(), "grant-1")
	if grant == nil || grant.State != GrantStateConsumed {
		t.Fatalf("grant state = %+v", grant)
	}
	suppression, err := store.ActiveMaintenanceSuppression(context.Background(), verdict.Fingerprint, verdict.BootID, svc.now())
	if err != nil || suppression == nil {
		t.Fatalf("scheduled reboot left the ask open: %+v %v", suppression, err)
	}
}

func TestExecuteRejectsAGrantFromAnotherBoot(t *testing.T) {
	svc, store, calls := executionFixture(t)
	svc.SetExecutionPolicy(allowExecution)
	verdict := maintenanceVerdict()
	pendingGrant(t, store, verdict, svc.now())

	stale := verdict
	stale.BootID = "boot-2"
	outcome, err := svc.ExecuteAuthorised(context.Background(), stale)
	if err != nil {
		t.Fatal(err)
	}
	// The store scopes the lookup to the current boot, so a grant from another
	// boot is simply not found. Either answer is safe; what matters is that
	// nothing runs.
	if len(*calls) != 0 {
		t.Fatalf("stale boot executed: %+v calls=%v", outcome, *calls)
	}
	if outcome.State != ExecutionNoGrant && outcome.State != ExecutionGrantNotUsable {
		t.Fatalf("unexpected state for a stale boot: %+v", outcome)
	}
}

func TestExecuteKeepsTheGrantWhenTheActionFails(t *testing.T) {
	svc, store, _ := executionFixture(t)
	svc.SetExecutionPolicy(allowExecution)
	svc.SetRebooter(func(context.Context, int, string, time.Time) error { return errors.New("broker unavailable") })
	verdict := maintenanceVerdict()
	pendingGrant(t, store, verdict, svc.now())

	outcome, err := svc.ExecuteAuthorised(context.Background(), verdict)
	if err == nil || outcome.State != ExecutionFailed {
		t.Fatalf("failure was swallowed: %+v %v", outcome, err)
	}
	grant, _ := store.GetMaintenanceGrant(context.Background(), "grant-1")
	if grant == nil || grant.State != GrantStatePendingExecution {
		t.Fatalf("a transient failure must leave the grant retryable: %+v", grant)
	}
}

func TestDefaultRebootWindowPicksTheNextEarlyMorning(t *testing.T) {
	zone := time.FixedZone("UTC-5", -5*3600)
	cases := []struct {
		name string
		now  time.Time
		want time.Duration
	}{
		{"midday to next 03:00", time.Date(2026, 11, 24, 10, 0, 0, 0, zone), 17 * time.Hour},
		{"just before the window rolls a day", time.Date(2026, 11, 24, 2, 50, 0, 0, zone), 24*time.Hour + 10*time.Minute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rebootWindowIn(tc.now); got != tc.want {
				t.Fatalf("window = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestExecuteNeverSchedulesInsideTheMinimumNotice(t *testing.T) {
	svc, store, _ := executionFixture(t)
	svc.SetExecutionPolicy(allowExecution)
	svc.SetRebootWindow(func(time.Time) time.Duration { return time.Second })
	verdict := maintenanceVerdict()
	pendingGrant(t, store, verdict, svc.now())

	outcome, err := svc.ExecuteAuthorised(context.Background(), verdict)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.DelayMinutes < int(RebootLead.Minutes()) {
		t.Fatalf("delay below the minimum notice: %d", outcome.DelayMinutes)
	}
}

func TestExecuteReasonIsHumanReadable(t *testing.T) {
	svc, store, _ := executionFixture(t)
	svc.SetExecutionPolicy(allowExecution)
	verdict := maintenanceVerdict()
	pendingGrant(t, store, verdict, svc.now())

	outcome, _ := svc.ExecuteAuthorised(context.Background(), verdict)
	if !strings.Contains(outcome.Reason, "minutes") {
		t.Fatalf("reason = %q", outcome.Reason)
	}
}

// TestCheckReportsExecutionState proves the wiring: every observation reports
// what the execution half did, including "nothing, because it is off". Without
// this the operator sees a grant and no statement about why it did not run.
func TestCheckReportsExecutionState(t *testing.T) {
	svc := NewService(newFakeStore())
	svc.SetBarsResolver(func() (Bars, error) {
		return Bars{
			MaintenanceSharePercent: 10, CriticalGrowthBytesPerDay: 1 << 40,
			Sustain: 10 * time.Minute, Source: "test",
		}, nil
	})
	svc.SetClock(func() time.Time { return time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC) })
	svc.SetBootID(func() string { return "boot-1" })

	slab, total := uint64(14<<30), uint64(34<<30)
	check := NewCheck(
		WithService(svc),
		WithCheckBootID(func() string { return "boot-1" }),
		WithCheckClock(func() time.Time { return time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC) }),
		WithSnapshotReader(func(context.Context) (hostinventory.Snapshot, error) {
			return hostinventory.Snapshot{
				OS: "linux",
				Memory: hostinventory.Memory{
					TotalBytes: total, AvailableBytes: 0,
					SlabBytes: &slab, SlabUnreclaimableBytes: &slab,
				},
			}, nil
		}),
	)
	result := check.Run(context.Background())
	if got, _ := result.Details["executionState"].(string); got == "" {
		t.Fatalf("execution state missing: %+v", result.Details)
	}
	if _, ok := result.Details["unreclaimableBytes"]; !ok {
		t.Fatalf("reading missing: %+v", result.Details)
	}
}

func TestExecutionPolicyNamesTheRefusingGate(t *testing.T) {
	svc, store, calls := executionFixture(t)
	svc.SetExecutionPolicy(func(context.Context) (bool, string, string) {
		return false, ExecutionNeedsSetup, "privilege broker is not installed"
	})
	verdict := maintenanceVerdict()
	pendingGrant(t, store, verdict, svc.now())
	verdict.GrantID = "grant-1"

	outcome, err := svc.ExecuteAuthorised(context.Background(), verdict)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.State != ExecutionNeedsSetup || len(*calls) != 0 {
		t.Fatalf("gate not reported: %+v calls=%v", outcome, *calls)
	}
	if !strings.Contains(outcome.Reason, "broker") {
		t.Fatalf("reason = %q", outcome.Reason)
	}
}

func TestExecutionWithoutAPolicyStaysOff(t *testing.T) {
	svc, store, calls := executionFixture(t)
	verdict := maintenanceVerdict()
	pendingGrant(t, store, verdict, svc.now())

	outcome, err := svc.ExecuteAuthorised(context.Background(), verdict)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.State != ExecutionDisabled || len(*calls) != 0 {
		t.Fatalf("unconfigured build acted: %+v calls=%v", outcome, *calls)
	}
}

func TestExecutionPolicyLevelSettingIsTheOnlySwitch(t *testing.T) {
	// The check's settings default enables auto-heal; turning it off must stop
	// execution without hiding the reading or the grant.
	svc, store, calls := executionFixture(t)
	svc.SetExecutionPolicy(func(context.Context) (bool, string, string) {
		return false, ExecutionDisabled, "auto-heal is off for system-host-maintenance in settings"
	})
	verdict := maintenanceVerdict()
	pendingGrant(t, store, verdict, svc.now())

	outcome, _ := svc.ExecuteAuthorised(context.Background(), verdict)
	if len(*calls) != 0 || outcome.State != ExecutionDisabled {
		t.Fatalf("settings-off build acted: %+v calls=%v", outcome, *calls)
	}
}

func TestRebootWindowAcrossClockChanges(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		month time.Month
		day   int
		want  time.Duration
	}{
		{time.March, 7, 14 * time.Hour},
		{time.October, 31, 16 * time.Hour},
	} {
		now := time.Date(2026, tc.month, tc.day, 12, 0, 0, 0, zone)
		if got := rebootWindowIn(now); got != tc.want {
			t.Errorf("window from %s = %s, want %s", now, got, tc.want)
		}
	}
}

func TestExecuteRefusesWindowAtGrantExpiry(t *testing.T) {
	svc, store, calls := executionFixture(t)
	svc.SetExecutionPolicy(allowExecution)
	svc.SetRebootWindow(func(time.Time) time.Duration { return 24 * time.Hour })
	verdict := maintenanceVerdict()
	pendingGrant(t, store, verdict, svc.now())
	outcome, err := svc.ExecuteAuthorised(context.Background(), verdict)
	if err != nil || outcome.State != ExecutionGrantNotUsable || len(*calls) != 0 {
		t.Fatalf("window at expiry: %+v, calls=%v, err=%v", outcome, *calls, err)
	}
}

func TestProductionPolicyReportsMissingCoordinator(t *testing.T) {
	svc := NewService(newFakeStore())
	svc.SetExecutionPolicy(func(context.Context) (bool, string, string) {
		return false, ExecutionNeedsLifecycle, "scheduled reboot requires a host lifecycle coordinator"
	})
	verdict := maintenanceVerdict()
	verdict.GrantID = "grant-1"
	outcome, err := svc.ExecuteAuthorised(context.Background(), verdict)
	if err != nil || outcome.State != ExecutionNeedsLifecycle || outcome.GrantID != verdict.GrantID {
		t.Fatalf("missing coordinator: %+v, err=%v", outcome, err)
	}
}
