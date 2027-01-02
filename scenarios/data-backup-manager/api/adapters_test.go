package main

import (
	"context"
	"errors"
	"log"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"data-backup-manager/internal/destinationreadiness"
	destinations "data-backup-manager/internal/destinations"
	destmocks "data-backup-manager/internal/destinations/mocks"
	"data-backup-manager/internal/drills"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/failures"
	plans "data-backup-manager/internal/plans"
	planmocks "data-backup-manager/internal/plans/mocks"
	"data-backup-manager/internal/restores"
	restoremocks "data-backup-manager/internal/restores/mocks"
	runsint "data-backup-manager/internal/runs"
	runsmocks "data-backup-manager/internal/runs/mocks"
	"data-backup-manager/internal/targets"
	targetmocks "data-backup-manager/internal/targets/mocks"

	"github.com/stretchr/testify/require"
)

type adapterReadinessInspector struct {
	identity   destinationreadiness.DeviceIdentity
	inspection *destinationreadiness.Inspection
}

func (i adapterReadinessInspector) Inspect(context.Context, string) (destinationreadiness.Inspection, error) {
	if i.inspection != nil {
		return *i.inspection, nil
	}
	return destinationreadiness.Inspection{
		LocationExists:      true,
		LocationIsDirectory: true,
		Identity:            i.identity,
		FreeBytes:           1 << 40,
	}, nil
}

func TestPlanCriticalDestinationPolicyAssessReportsSharedRisk(t *testing.T) {
	targetsSvc := &targetmocks.FakeService{GetOut: targets.Target{ID: "target-1", Locator: "/source"}}
	destSvc := &destmocks.FakeService{GetOut: destinations.Destination{
		ID:          "destination-1",
		BackendKind: destinations.BackendFilesystem,
		Location:    "/backup",
	}}
	readiness := destinationreadiness.NewService(adapterReadinessInspector{
		identity: destinationreadiness.DeviceIdentity{DevicePath: "/dev/sdb1", Mountpoint: "/backup", UUID: "same-volume"},
	}, nil)
	policy := planCriticalDestinationPolicy{targets: targetsSvc, destinations: destSvc, readiness: readiness}

	report, err := policy.Assess(context.Background(), "critical_secondary", []string{"target-1"}, []string{"destination-1", "destination-2"})
	require.NoError(t, err)
	require.False(t, report.PhysicallyIndependent)
	require.Contains(t, strings.Join(report.Warnings, "\n"), "overlapping filesystem root")
	require.Contains(t, strings.Join(report.Warnings, "\n"), "stable volume identity")
	require.Contains(t, strings.Join(report.Warnings, "\n"), "placement could not be proven")
}

type drillSchedulerService struct {
	runDueCalls chan struct{}
}

func (s *drillSchedulerService) Preview(context.Context, string, string, string) (drills.Preview, error) {
	return drills.Preview{}, nil
}

func (s *drillSchedulerService) Run(context.Context, string, string, string, string, bool) (drills.Drill, error) {
	return drills.Drill{}, nil
}

func (s *drillSchedulerService) RunMigrationSnapshot(context.Context, string, string, string, string, string) (drills.Drill, error) {
	return drills.Drill{}, nil
}

func (s *drillSchedulerService) Get(context.Context, string) (drills.Drill, error) {
	return drills.Drill{}, nil
}

func (s *drillSchedulerService) Retire(context.Context, string, string) (drills.Drill, error) {
	return drills.Drill{}, nil
}

func (s *drillSchedulerService) List(context.Context, string, string, int) ([]drills.Drill, error) {
	return nil, nil
}

func (s *drillSchedulerService) ListPage(context.Context, string, string, int, string) (drills.DrillPage, error) {
	return drills.DrillPage{}, nil
}

func (s *drillSchedulerService) RunDue(context.Context) error {
	s.runDueCalls <- struct{}{}
	return nil
}
func (s *drillSchedulerService) Reconcile(context.Context) error { return nil }
func (s *drillSchedulerService) Shutdown(context.Context) error  { return nil }

func TestStartDrillSchedulerRunsDueWorkAtBootstrap(t *testing.T) {
	t.Setenv("DBM_DRILL_SCHEDULER_INTERVAL", "1h")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service := &drillSchedulerService{runDueCalls: make(chan struct{}, 1)}
	require.NoError(t, startDrillScheduler(ctx, service, log.Default()))

	select {
	case <-service.runDueCalls:
	case <-time.After(time.Second):
		t.Fatal("drill scheduler did not run due work during bootstrap")
	}
	cancel()
}

// With a single destination, host independence is vacuous. Coverage already
// says what a single copy does and does not protect against, so the plan must
// not repeat it as an independence warning.
func TestPlanCriticalDestinationPolicyDoesNotWarnAboutIndependenceWithOneDestination(t *testing.T) {
	targetsSvc := &targetmocks.FakeService{GetOut: targets.Target{ID: "target-1", Locator: "/source"}}
	destSvc := &destmocks.FakeService{GetOut: destinations.Destination{
		ID: "destination-1", BackendKind: destinations.BackendFilesystem, Location: "/backup",
	}}
	policy := planCriticalDestinationPolicy{targets: targetsSvc, destinations: destSvc, hostID: "host-1"}

	report, err := policy.Assess(context.Background(), plans.TierFullPrimary, []string{"target-1"}, []string{"destination-1"})
	require.NoError(t, err)
	require.False(t, report.PhysicallyIndependent, "one destination is one failure domain")
	for _, warning := range report.Warnings {
		require.NotContains(t, warning, "physical independence")
		require.NotContains(t, warning, "placement could not be proven")
	}
}

func TestPlanCriticalDestinationPolicyUsesObservedHostAndDeviceTopology(t *testing.T) {
	targetsSvc := &targetmocks.FakeService{GetOut: targets.Target{ID: "target-1", Locator: "/source"}}
	destSvc := &destmocks.FakeService{GetOut: destinations.Destination{
		ID: "destination", BackendKind: destinations.BackendFilesystem, Location: "/backup",
	}}
	readiness := destinationreadiness.NewService(adapterReadinessInspector{
		identity: destinationreadiness.DeviceIdentity{Serial: "physical-disk-7", UUID: "volume-7"},
	}, nil)
	policy := planCriticalDestinationPolicy{targets: targetsSvc, destinations: destSvc, readiness: readiness, hostID: "confirmed-host-1"}

	report, err := policy.Assess(context.Background(), plans.TierCriticalSecondary, nil, []string{"destination-a", "destination-b"})
	require.NoError(t, err)
	require.False(t, report.PhysicallyIndependent)
	require.Contains(t, strings.Join(report.Warnings, "\n"), "share one storage device")

	policy.hostID = ""
	report, err = policy.Assess(context.Background(), plans.TierCriticalSecondary, nil, []string{"destination-a", "destination-b"})
	require.NoError(t, err)
	require.False(t, report.PhysicallyIndependent)
	require.Contains(t, strings.Join(report.Warnings, "\n"), "placement could not be proven")
}

func TestPlanCriticalDestinationPolicyDoesNotInferS3Hosting(t *testing.T) {
	destSvc := &destmocks.FakeService{GetOut: destinations.Destination{
		ID: "s3", BackendKind: destinations.BackendS3, Location: "bucket/prefix",
	}}
	policy := planCriticalDestinationPolicy{destinations: destSvc, hostID: "confirmed-host-1"}
	report, err := policy.Assess(context.Background(), plans.TierCriticalPrimary, nil, []string{"s3"})
	require.NoError(t, err)
	require.False(t, report.PhysicallyIndependent)
	require.Contains(t, strings.Join(report.Warnings, "\n"), "endpoint hosting evidence is unavailable")
}

func TestCoveragePlanCatalogUsesEnabledTargetDestinationPairs(t *testing.T) {
	svc := &planmocks.FakeService{ListOut: []plans.Plan{
		{ID: "enabled", Enabled: true, TargetIDs: []string{"t1", "t2"}, DestinationIDs: []string{"d1", "d2"}},
		{ID: "disabled", Enabled: false, TargetIDs: []string{"t1"}, DestinationIDs: []string{"d3"}},
	}}
	catalog := coveragePlanCatalog{svc: svc}
	planned, err := catalog.PlannedTargetIDs(context.Background())
	require.NoError(t, err)
	require.Contains(t, planned, "t1")
	require.Contains(t, planned, "t2")

	destinations, err := catalog.DestinationIDsByTarget(context.Background(), []string{"t1", "t2"})
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"t1": {"d1", "d2"}, "t2": {"d1", "d2"}}, destinations)
	filtered, err := catalog.DestinationIDsByTarget(context.Background(), []string{"t2"})
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"t2": {"d1", "d2"}}, filtered)
}

func TestVerifiedLookupRequiresEveryEnabledDestinationAndUsesOldestReceipt(t *testing.T) {
	base := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	planSvc := &planmocks.FakeService{ListOut: []plans.Plan{
		{ID: "enabled", Enabled: true, TargetIDs: []string{"t1"}, DestinationIDs: []string{"d1", "d2"}},
		{ID: "disabled", Enabled: false, TargetIDs: []string{"t1"}, DestinationIDs: []string{"d3"}},
	}}
	restoreSvc := &restoremocks.FakeService{VerifiedDestinationOut: []restores.DestinationVerifiedStatus{
		{TargetID: "t1", DestinationID: "d1", LastVerifiedAt: base, SnapshotID: "s1"},
		{TargetID: "t1", DestinationID: "d2", LastVerifiedAt: base.Add(time.Hour), SnapshotID: "s2"},
	}}
	lookup := verifiedLookup{svc: restoreSvc, plans: planSvc}
	got, err := lookup.LastVerifiedByTarget(context.Background())
	require.NoError(t, err)
	require.Equal(t, base, got["t1"].LastVerifiedAt, "freshness should reflect the oldest copy verification")
	require.Equal(t, "all-enabled-destinations", got["t1"].SnapshotID)

	restoreSvc.VerifiedDestinationOut = restoreSvc.VerifiedDestinationOut[:1]
	got, err = lookup.LastVerifiedByTarget(context.Background())
	require.NoError(t, err)
	require.NotContains(t, got, "t1", "one good copy cannot qualify an unverified destination")
}

func TestPlanCriticalDestinationPolicyRejectsOverlappingCriticalDestination(t *testing.T) {
	targetsSvc := &targetmocks.FakeService{GetOut: targets.Target{ID: "target-1", Critical: true, Locator: "/source"}}
	destSvc := &destmocks.FakeService{GetOut: destinations.Destination{
		ID:          "destination-1",
		BackendKind: destinations.BackendFilesystem,
		Location:    "/backup",
	}}
	policy := planCriticalDestinationPolicy{targets: targetsSvc, destinations: destSvc}

	err := policy.Validate(context.Background(), "critical_secondary", []string{"target-1"}, []string{"destination-1", "destination-2"})
	var invalid plans.ErrInvalidPlan
	require.ErrorAs(t, err, &invalid)
	require.Contains(t, invalid.Reason, "overlapping filesystem root")
}

func TestPlanCriticalDestinationPolicyUsesCriticalTargetLocator(t *testing.T) {
	targetsSvc := &targetmocks.FakeService{GetOut: targets.Target{ID: "target-1", Critical: true, Locator: "/backup/source"}}
	destSvc := &destmocks.FakeService{GetOut: destinations.Destination{
		ID:          "destination-1",
		BackendKind: destinations.BackendFilesystem,
		Location:    "/backup",
	}}
	policy := planCriticalDestinationPolicy{targets: targetsSvc, destinations: destSvc}

	err := policy.Validate(context.Background(), "critical_primary", []string{"target-1"}, []string{"destination-1"})
	var invalid plans.ErrInvalidPlan
	require.ErrorAs(t, err, &invalid)
	require.Contains(t, invalid.Reason, "overlaps critical target")
}

func TestPlanCriticalDestinationPolicyRejectsKnownUnreadableDestination(t *testing.T) {
	targetsSvc := &targetmocks.FakeService{GetOut: targets.Target{ID: "target-1", Critical: true, Locator: "/source"}}
	destSvc := &destmocks.FakeService{GetOut: destinations.Destination{
		ID:          "destination-1",
		BackendKind: destinations.BackendFilesystem,
		Location:    "/backup",
	}}
	readiness := destinationreadiness.NewService(adapterReadinessInspector{
		inspection: &destinationreadiness.Inspection{
			LocationExists:      false,
			LocationIsDirectory: false,
			Identity: destinationreadiness.DeviceIdentity{
				DevicePath: "/dev/sdb1",
				Mountpoint: "/backup",
				Filesystem: "ntfs",
			},
		},
	}, nil)
	policy := planCriticalDestinationPolicy{targets: targetsSvc, destinations: destSvc, readiness: readiness}

	err := policy.Validate(context.Background(), plans.TierCriticalPrimary, []string{"target-1"}, []string{"destination-1"})
	var invalid plans.ErrInvalidPlan
	require.ErrorAs(t, err, &invalid)
	require.Contains(t, invalid.Reason, "destination_missing")
}

var postureNow = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

// postureOf is health's answer for targets in one enabled plan on d1.
func postureOf(t *testing.T, statuses map[string]runsint.TargetStatus, dests *destmocks.FakeService) (bool, string) {
	t.Helper()
	var list []targets.Target
	var out []runsint.TargetStatus
	covered := []string{}
	for _, id := range slices.Sorted(maps.Keys(statuses)) {
		app, name, _ := strings.Cut(id, "/")
		status := statuses[id]
		list = append(list, targets.Target{ID: "id-" + id, Owner: app, Name: name, CreatedAt: postureNow.AddDate(0, -1, 0)})
		covered = append(covered, "id-"+id)
		if status != (runsint.TargetStatus{}) {
			status.TargetID = "id-" + id
			out = append(out, status)
		}
	}
	dests.ListOut = []destinations.Destination{{ID: "d1", Name: "elements-local"}, {ID: "d2", Name: "unused"}}
	degraded, detail, err := (backupPosture{
		runs:    &runsmocks.FakeService{StatusOut: out},
		plans:   &planmocks.FakeService{ListOut: []plans.Plan{{ID: "p1", Enabled: true, TargetIDs: covered, DestinationIDs: []string{"d1"}}, {ID: "off", TargetIDs: []string{"other"}, DestinationIDs: []string{"d2"}}}},
		targets: &targetmocks.FakeService{ListOut: append(list, targets.Target{ID: "other", Owner: "switched-off"})}, destinations: dests,
		now: func() time.Time { return postureNow },
	}).OverdueOrFailed(t.Context())
	require.NoError(t, err)
	return degraded, detail
}

func TestHealthNamesTheAppsWhoseBackupsAreOldWithTheirAge(t *testing.T) {
	busy := func(days int) runsint.TargetStatus {
		return runsint.TargetStatus{LastRunStatus: runsint.RunFailed, LastFailureCategory: "destination", LastFailureCode: "destination_busy", Overdue: true, LastSuccessAt: postureNow.AddDate(0, 0, -days)}
	}
	degraded, detail := postureOf(t, map[string]runsint.TargetStatus{
		"mail/inbox": busy(8), "mail/drafts": busy(12), "notes/data": busy(7),
		"wallet/keys": {}, // Planned a month ago and never reached by a run.
		"clock/state": {LastRunStatus: runsint.RunCompleted, LastSuccessAt: postureNow.Add(-time.Hour)},
	}, &destmocks.FakeService{})
	require.True(t, degraded)
	require.Contains(t, detail, "3 apps without a recent good backup (age of the last one: wallet: never; mail: 12 days; notes: 7 days)")
	require.Contains(t, detail, "3 items last run failed (destination/destination_busy)")
	require.NotContains(t, detail, "clock")
	require.NotContains(t, detail, "switched-off", "a target no enabled plan covers has nothing to be late for")
	require.NotContains(t, detail, "id-", "opaque target ids tell the reader nothing")
}

func TestHealthDoesNotDegradeForAFileAnAppDoesNotHave(t *testing.T) {
	missing := runsint.TargetStatus{LastRunStatus: runsint.RunFailed, LastFailureCategory: "source", LastFailureCode: failures.SourceMissing}
	gone := missing
	gone.Overdue, gone.LastSuccessAt = true, postureNow.AddDate(0, 0, -23)
	fine := runsint.TargetStatus{LastRunStatus: runsint.RunCompleted, LastSuccessAt: postureNow.Add(-time.Hour)}

	degraded, detail := postureOf(t, map[string]runsint.TargetStatus{"mail/report": missing, "notes/report": gone, "notes/data": fine}, &destmocks.FakeService{})
	require.False(t, degraded, detail)

	late := fine
	late.Overdue, late.LastSuccessAt = true, postureNow.AddDate(0, 0, -9)
	degraded, detail = postureOf(t, map[string]runsint.TargetStatus{"notes/report": gone, "notes/data": late}, &destmocks.FakeService{})
	require.True(t, degraded)
	require.Contains(t, detail, "notes: 9 days")
	require.Contains(t, detail, "1 item is empty or no longer there")
}

func TestHealthTellsAnAbsentOrDamagedStoreFromASlowOne(t *testing.T) {
	fine := map[string]runsint.TargetStatus{"notes/data": {LastRunStatus: runsint.RunCompleted, LastSuccessAt: postureNow}}
	degraded, detail := postureOf(t, fine, &destmocks.FakeService{ResolveErr: context.DeadlineExceeded})
	require.False(t, degraded, detail)

	degraded, detail = postureOf(t, fine, &destmocks.FakeService{ResolveErr: errors.New("not mounted: /media/secret-path")})
	require.True(t, degraded)
	require.Equal(t, "destination elements-local is not available", detail)

	degraded, detail = postureOf(t, fine, &destmocks.FakeService{MeasurementOut: destinations.Measurement{Damage: "1 pack file cannot be read", DamageAt: postureNow}})
	require.True(t, degraded)
	require.Equal(t, "repository elements-local has unreadable data since at least 26 Dec", detail)
}

// A rebuild waits for a quiet host. Only one that stays undone is worth telling.
func TestAnOldBackupProgramIsToldAfterSomeHours(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		old  *engine.Outdated
		told bool
	}{
		"up to date":          {},
		"just changed":        {old: &engine.Outdated{File: "repo.go", Changed: now.Add(-time.Hour)}},
		"old for a day":       {old: &engine.Outdated{File: "repo.go", Changed: now.Add(-24 * time.Hour)}, told: true},
		"source file is gone": {old: &engine.Outdated{File: "repo.go"}, told: true},
	} {
		t.Run(name, func(t *testing.T) {
			told, detail, err := backupProgram{find: func() (*engine.Outdated, error) { return tc.old, nil }, now: func() time.Time { return now }}.OverdueOrFailed(t.Context())
			if err != nil || told != tc.told || told && !strings.Contains(detail, "repo.go") {
				t.Fatalf("told %v %q, %v", told, detail, err)
			}
		})
	}
}

type listedRuns struct {
	runsint.Service
	newestFirst []runsint.Run
}

func (l listedRuns) ListRuns(context.Context, string, int) ([]runsint.Run, error) {
	return l.newestFirst, nil
}

// A retry backs up only what was missing, so it alone is not the last safety
// copy of an app.
func TestTheLastSafetyCopyIsThePlannedRunAndItsRetries(t *testing.T) {
	run := func(id string, trigger runsint.TriggerSource, status runsint.RunStatus, copies map[string]string) runsint.Run {
		r := runsint.Run{ID: id, PlanID: "plan", Trigger: trigger, Status: status}
		for target, snapshot := range copies {
			o := runsint.TargetOutcome{TargetID: target, DestinationID: "safe", SnapshotID: snapshot, Status: runsint.OutcomeSucceeded}
			if snapshot == "" {
				o.Status = runsint.OutcomeFailed
			}
			r.Outcomes = append(r.Outcomes, o)
		}
		return r
	}
	planned := run("planned", runsint.TriggerManual, runsint.RunPartialFailed, map[string]string{"db": "db-1", "files": "", "keys": ""})
	older := run("older", runsint.TriggerManual, runsint.RunCompleted, map[string]string{"db": "db-0", "files": "files-0", "keys": "keys-0"})
	retry := run("retry", runsint.TriggerRetry, runsint.RunPartialFailed, map[string]string{"files": "files-2", "keys": ""})
	running := run("running", runsint.TriggerRetry, runsint.RunCapturing, nil)

	for name, c := range map[string]struct {
		runs []runsint.Run
		id   string
		want map[string]string
	}{
		"retried":                {[]runsint.Run{running, retry, planned, older}, "retry", map[string]string{"db": "db-1", "files": "files-2"}},
		"not retried":            {[]runsint.Run{planned, older}, "planned", map[string]string{"db": "db-1"}},
		"planned one still runs": {[]runsint.Run{run("now", runsint.TriggerManual, runsint.RunCapturing, nil), older}, "older", map[string]string{"db": "db-0", "files": "files-0", "keys": "keys-0"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok, err := safetyRuns{svc: listedRuns{newestFirst: c.runs}}.LatestTerminalRun(t.Context(), "plan")
			require.NoError(t, err)
			require.True(t, ok)
			copies := map[string]string{}
			for _, o := range got.Outcomes {
				if o.Succeeded {
					copies[o.TargetID] = o.SnapshotID
				}
			}
			require.Equal(t, c.id, got.ID)
			require.Equal(t, c.want, copies)
		})
	}
}

func TestHealthNamesWhatSuddenlyBecameMuchSmaller(t *testing.T) {
	unit := func(target, destination string) runsint.Shrunk {
		return runsint.Shrunk{Unit: runsint.Unit{TargetID: target, DestinationID: destination}, Since: postureNow, Before: 1 << 20, Now: 1 << 10}
	}
	degraded, detail, err := (backupPosture{
		runs:         &runsmocks.FakeService{ShrunkOut: []runsint.Shrunk{unit("t1", "d1"), unit("t1", "d2"), unit("withdrawn", "d1")}, StatusOut: []runsint.TargetStatus{{TargetID: "t1", LastSuccessAt: postureNow}}},
		plans:        &planmocks.FakeService{ListOut: []plans.Plan{{ID: "p1", Enabled: true, TargetIDs: []string{"t1"}}}},
		targets:      &targetmocks.FakeService{GetOut: targets.Target{ID: "t1", Owner: "ledger", Name: "data"}, ListOut: []targets.Target{{ID: "t1", Owner: "ledger", Name: "data"}}},
		destinations: &destmocks.FakeService{}, now: func() time.Time { return postureNow },
	}).OverdueOrFailed(t.Context())
	require.NoError(t, err)
	require.True(t, degraded)
	require.Equal(t, "1 item is suddenly much smaller, look whether data was lost. No earlier backup of it is removed meanwhile: ledger/data since 26 Dec, 1024 KB before and 1 KB now", detail)
}
