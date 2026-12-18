package onboard_test

import (
	"context"
	"testing"
	"time"

	"vrooli-bridge/internal/onboard"
	onboardmocks "vrooli-bridge/internal/onboard/mocks"

	db "github.com/vrooli/api-core/databasetest"

	"github.com/vrooli/api-core/scheduletest"

	"github.com/stretchr/testify/require"
	apiDB "github.com/vrooli/api-core/database"
)

func TestEnrollmentAttemptTransitionOwnerRejectsTerminalReversal(t *testing.T) {
	for _, edge := range [][2]onboard.AttemptState{
		{onboard.AttemptCreated, onboard.AttemptSucceeded},
		{onboard.AttemptRunning, onboard.AttemptFailed},
		{onboard.AttemptCreated, onboard.AttemptInterrupted},
	} {
		attempt := onboard.EnrollmentAttempt{State: edge[0]}
		if err := attempt.TransitionState(edge[1]); err != nil || attempt.State != edge[1] {
			t.Fatalf("legal transition %q -> %q: state=%q err=%v", edge[0], edge[1], attempt.State, err)
		}
	}
	for _, edge := range [][2]onboard.AttemptState{
		{onboard.AttemptSucceeded, onboard.AttemptFailed},
		{onboard.AttemptFailed, onboard.AttemptRunning},
		{onboard.AttemptState("mystery"), onboard.AttemptSucceeded},
		{onboard.AttemptCreated, onboard.AttemptState("mystery")},
	} {
		attempt := onboard.EnrollmentAttempt{State: edge[0]}
		if err := attempt.TransitionState(edge[1]); err == nil || attempt.State != edge[0] {
			t.Errorf("invalid transition %q -> %q: state=%q err=%v", edge[0], edge[1], attempt.State, err)
		}
	}
}

func TestEnrollmentAttemptStoreRejectsInvalidInitialAndPersistedState(t *testing.T) {
	ctx := context.Background()
	d := db.NewSQLite(t)
	require.NoError(t, apiDB.EnsureSchemas(ctx, d, apiDB.SchemaProviderFunc(onboard.Schema)))
	store := onboard.NewSQLiteRepository(d, scheduletest.New(time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC))).(onboard.AttemptStore)
	invalid, err := onboard.NewAttempt("machine-1", nil)
	require.NoError(t, err)
	invalid.State = onboard.AttemptSucceeded
	_, err = store.CreateAttempt(ctx, invalid)
	require.Error(t, err)
	attempt, err := onboard.NewAttempt("machine-1", nil)
	require.NoError(t, err)
	attempt, err = store.CreateAttempt(ctx, attempt)
	require.NoError(t, err)
	_, err = d.ExecContext(ctx, `UPDATE enrollment_attempts SET state='mystery' WHERE id=?`, attempt.ID)
	require.NoError(t, err)
	_, err = store.GetAttempt(ctx, attempt.ID)
	var invalidState onboard.ErrInvalidAttemptState
	require.ErrorAs(t, err, &invalidState)
}

type recordingMachineLinker struct{ correlation, nodeID string }

func (l *recordingMachineLinker) LinkCorrelatedNode(_ context.Context, correlationID, nodeID string) error {
	l.correlation, l.nodeID = correlationID, nodeID
	return nil
}

func (l *recordingMachineLinker) RecordCorrelatedTrust(_ context.Context, _ string, _ onboard.Conn) error {
	return nil
}

// [REQ:BRG-MEC-002] Terminal enrollment attempts are immutable and retries
// preserve a linked historic record rather than reopening it.
func TestEnrollmentAttemptRetryIsImmutableAndLinked(t *testing.T) {
	ctx := context.Background()
	d := db.NewSQLite(t)
	require.NoError(t, apiDB.EnsureSchemas(ctx, d, apiDB.SchemaProviderFunc(onboard.Schema)))
	repo := onboard.NewSQLiteRepository(d, scheduletest.New(time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)))
	store := repo.(onboard.AttemptStore)
	first, err := onboard.NewAttempt("machine-1", map[string]string{"locator": "mac.local"})
	require.NoError(t, err)
	first, err = store.CreateAttempt(ctx, first)
	require.NoError(t, err)
	require.NoError(t, store.RecordCheckpoint(ctx, first.ID, "ssh_verified", "host key revalidated"))
	terminal, err := store.CompleteAttempt(ctx, first.ID, onboard.AttemptFailed, "service_install_failed", "launchd failure")
	require.NoError(t, err)
	require.Equal(t, onboard.AttemptFailed, terminal.State)
	_, err = store.CompleteAttempt(ctx, first.ID, onboard.AttemptSucceeded, "", "")
	require.Error(t, err)
	retry, err := store.RetryAttempt(ctx, first.ID, nil)
	require.NoError(t, err)
	require.NotEqual(t, first.ID, retry.ID)
	require.Equal(t, first.ID, retry.RetryOfAttemptID)
	require.Equal(t, first.InputSnapshot, retry.InputSnapshot)
}

func TestEnrollmentAttemptListForMachineIsNewestFirstAndDoesNotMixMachines(t *testing.T) {
	ctx := context.Background()
	d := db.NewSQLite(t)
	require.NoError(t, apiDB.EnsureSchemas(ctx, d, apiDB.SchemaProviderFunc(onboard.Schema)))
	store := onboard.NewSQLiteRepository(d, scheduletest.New(time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC))).(onboard.AttemptStore)
	first, err := onboard.NewAttempt("machine-1", map[string]string{"host": "one"})
	require.NoError(t, err)
	first.CreatedAt = time.Date(2026, 7, 17, 10, 0, 0, 0, time.UTC)
	_, err = store.CreateAttempt(ctx, first)
	require.NoError(t, err)
	second, err := onboard.NewAttempt("machine-1", map[string]string{"host": "one"})
	require.NoError(t, err)
	second.CreatedAt = first.CreatedAt.Add(time.Minute)
	_, err = store.CreateAttempt(ctx, second)
	require.NoError(t, err)
	other, err := onboard.NewAttempt("machine-2", nil)
	require.NoError(t, err)
	_, err = store.CreateAttempt(ctx, other)
	require.NoError(t, err)

	listed, err := store.ListAttemptsForMachine(ctx, "machine-1")
	require.NoError(t, err)
	require.Equal(t, []string{second.ID, first.ID}, []string{listed[0].ID, listed[1].ID})
	for _, attempt := range listed {
		require.Equal(t, "machine-1", attempt.MachineID)
	}
}

func TestMachineEnrollmentCreatesAttemptBeforeSSHAndCompletesIt(t *testing.T) {
	ctx := context.Background()
	d := db.NewSQLite(t)
	require.NoError(t, apiDB.EnsureSchemas(ctx, d, apiDB.SchemaProviderFunc(onboard.Schema)))
	clk := scheduletest.New(time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC))
	repo := onboard.NewSQLiteRepository(d, clk)
	driver := &onboardmocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	svc := onboard.NewService(repo, driver, &onboardmocks.FakeCodeIssuer{Code: testCode}, &onboardmocks.FakeOnlineConfirmer{Online: true}, clk, onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}), onboard.WithRevisionResolver(&fakeRevResolver{}))
	decision, err := svc.StartMachineEnrollment(ctx, "machine-1", validInput())
	require.NoError(t, err)
	require.NotEmpty(t, decision.Attempt.ID)
	require.NotEmpty(t, decision.Attempt.CorrelationID)
	op := waitTerminal(t, svc, decision.Decision.OpID)
	require.Equal(t, decision.Attempt.CorrelationID, op.CorrelationID)
	store := repo.(onboard.AttemptStore)
	attempt, err := store.GetAttempt(ctx, decision.Attempt.ID)
	require.NoError(t, err)
	require.Equal(t, onboard.AttemptSucceeded, attempt.State)
	require.Equal(t, "paired", attempt.TerminalResult)
	require.Equal(t, "machine-machine-1", driver.CapturedKeyName)
}

// A restart commits the op interruption and the Machine attempt separately.
// If attempt persistence is unavailable after the op update, a later startup
// must repair the correlated attempt and allow a linked retry.
func TestResumeInterruptedRepairsMachineAttemptAfterSeededPersistenceFailure(t *testing.T) {
	ctx := context.Background()
	d := db.NewSQLite(t)
	require.NoError(t, apiDB.EnsureSchemas(ctx, d, apiDB.SchemaProviderFunc(onboard.Schema)))
	clk := scheduletest.New(time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC))
	repo := onboard.NewSQLiteRepository(d, clk)
	store := repo.(onboard.AttemptStore)

	attempt, err := onboard.NewAttempt("machine-1", map[string]string{"host": "machine-1.example.test"})
	require.NoError(t, err)
	attempt, err = store.CreateAttempt(ctx, attempt)
	require.NoError(t, err)
	op, err := repo.Create(ctx, onboard.Op{
		ID: "orphan-machine-enrollment", Host: "machine-1.example.test", CorrelationID: attempt.CorrelationID,
	})
	require.NoError(t, err)
	op.State = onboard.StateBootstrapping
	op.StartedAt = clk.Now().Add(-time.Minute)
	_, err = repo.Update(ctx, op)
	require.NoError(t, err)

	_, err = d.ExecContext(ctx, `CREATE TRIGGER seeded_attempt_write_failure
		BEFORE UPDATE OF state ON enrollment_attempts
		WHEN NEW.state = 'interrupted'
		BEGIN SELECT RAISE(ABORT, 'seeded attempt persistence failure'); END`)
	require.NoError(t, err)
	svc := onboard.NewService(repo, &onboardmocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}, &onboardmocks.FakeCodeIssuer{Code: testCode}, &onboardmocks.FakeOnlineConfirmer{Online: true}, clk, onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}), onboard.WithRevisionResolver(&fakeRevResolver{}))

	count, err := svc.ResumeInterrupted(ctx)
	require.Equal(t, 1, count)
	require.ErrorContains(t, err, "seeded attempt persistence failure")
	interruptedOp, _, err := svc.GetOp(ctx, op.ID)
	require.NoError(t, err)
	require.Equal(t, onboard.StateFailed, interruptedOp.State)
	require.Equal(t, onboard.FailureInterrupted, interruptedOp.FailureReason)
	stillCreated, err := store.GetAttempt(ctx, attempt.ID)
	require.NoError(t, err)
	require.Equal(t, onboard.AttemptCreated, stillCreated.State)

	_, err = d.ExecContext(ctx, `DROP TRIGGER seeded_attempt_write_failure`)
	require.NoError(t, err)
	count, err = svc.ResumeInterrupted(ctx)
	require.NoError(t, err)
	require.Zero(t, count, "the op was already terminal; this pass repairs its paired attempt")
	recovered, err := store.GetAttempt(ctx, attempt.ID)
	require.NoError(t, err)
	require.Equal(t, onboard.AttemptInterrupted, recovered.State)
	require.Equal(t, "control_plane_restart", recovered.TerminalResult)

	retry, err := svc.RetryMachineEnrollment(ctx, "machine-1", attempt.ID, validInput())
	require.NoError(t, err)
	require.Equal(t, attempt.ID, retry.Attempt.RetryOfAttemptID)
	_ = waitTerminal(t, svc, retry.Decision.OpID)
	completedRetry, err := store.GetAttempt(ctx, retry.Attempt.ID)
	require.NoError(t, err)
	require.Equal(t, onboard.AttemptSucceeded, completedRetry.State)
}

func TestRetryMachineEnrollmentCreatesLinkedFreshAttempt(t *testing.T) {
	ctx := context.Background()
	d := db.NewSQLite(t)
	require.NoError(t, apiDB.EnsureSchemas(ctx, d, apiDB.SchemaProviderFunc(onboard.Schema)))
	clk := scheduletest.New(time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC))
	repo := onboard.NewSQLiteRepository(d, clk)
	svc := onboard.NewService(repo, &onboardmocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}, &onboardmocks.FakeCodeIssuer{Code: testCode}, &onboardmocks.FakeOnlineConfirmer{Online: true}, clk, onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}), onboard.WithRevisionResolver(&fakeRevResolver{}))
	first, err := svc.StartMachineEnrollment(ctx, "machine-1", validInput())
	require.NoError(t, err)
	_ = waitTerminal(t, svc, first.Decision.OpID)

	retry, err := svc.RetryMachineEnrollment(ctx, "machine-1", first.Attempt.ID, validInput())
	require.NoError(t, err)
	require.NotEqual(t, first.Attempt.ID, retry.Attempt.ID)
	require.Equal(t, first.Attempt.ID, retry.Attempt.RetryOfAttemptID)
	_ = waitTerminal(t, svc, retry.Decision.OpID)

	store := repo.(onboard.AttemptStore)
	prior, err := store.GetAttempt(ctx, first.Attempt.ID)
	require.NoError(t, err)
	current, err := store.GetAttempt(ctx, retry.Attempt.ID)
	require.NoError(t, err)
	require.Equal(t, onboard.AttemptSucceeded, prior.State)
	require.Equal(t, onboard.AttemptSucceeded, current.State)
}

func TestRetryMachineEnrollmentRejectsNonTerminalOrForeignAttempt(t *testing.T) {
	ctx := context.Background()
	d := db.NewSQLite(t)
	require.NoError(t, apiDB.EnsureSchemas(ctx, d, apiDB.SchemaProviderFunc(onboard.Schema)))
	clk := scheduletest.New(time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC))
	repo := onboard.NewSQLiteRepository(d, clk)
	store := repo.(onboard.AttemptStore)
	pending, err := onboard.NewAttempt("machine-1", nil)
	require.NoError(t, err)
	pending, err = store.CreateAttempt(ctx, pending)
	require.NoError(t, err)
	svc := onboard.NewService(repo, &onboardmocks.FakeSSHDriver{}, &onboardmocks.FakeCodeIssuer{}, &onboardmocks.FakeOnlineConfirmer{}, clk, onboard.WithRevisionResolver(&fakeRevResolver{}))
	_, err = svc.RetryMachineEnrollment(ctx, "machine-1", pending.ID, validInput())
	require.ErrorContains(t, err, "must be terminal")
	_, err = svc.RetryMachineEnrollment(ctx, "machine-2", pending.ID, validInput())
	require.ErrorContains(t, err, "does not belong")
}

// [REQ:BRG-MEC-003] Pairing identity is persisted before a later service
// installation failure becomes terminal, so recovery never consumes marker text.
func TestPairedThenBootstrapFailureKeepsCorrelatedMachineLineage(t *testing.T) {
	ctx := context.Background()
	d := db.NewSQLite(t)
	require.NoError(t, apiDB.EnsureSchemas(ctx, d, apiDB.SchemaProviderFunc(onboard.Schema)))
	clk := scheduletest.New(time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC))
	repo := onboard.NewSQLiteRepository(d, clk)
	linker := &recordingMachineLinker{}
	svc := onboard.NewService(repo,
		&onboardmocks.FakeSSHDriver{RunBootstrapExit: 1, RunBootstrapDiagnostics: "service install failed"},
		&onboardmocks.FakeCodeIssuer{Code: testCode}, &onboardmocks.FakeOnlineConfirmer{Online: false}, clk,
		onboard.WithEnrollmentResolver(onboard.EnrollmentResolverFunc(func(context.Context, string) (string, bool, error) { return testNodeID, true, nil })),
		onboard.WithMachineLinker(linker), onboard.WithRevisionResolver(&fakeRevResolver{}))
	decision, err := svc.StartMachineEnrollment(ctx, "machine-1", validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, decision.Decision.OpID)
	require.Equal(t, onboard.StateFailed, op.State)
	require.Equal(t, onboard.FailureBootstrap, op.FailureReason)
	require.Equal(t, decision.Attempt.CorrelationID, linker.correlation)
	require.Equal(t, testNodeID, linker.nodeID)
	store := repo.(onboard.AttemptStore)
	attempt, err := store.GetAttempt(ctx, decision.Attempt.ID)
	require.NoError(t, err)
	require.Equal(t, onboard.AttemptFailed, attempt.State)
	require.Equal(t, string(onboard.FailureBootstrap), attempt.TerminalResult)
}

func TestDesktopLinkStartsOnceAgainstDurablePairing(t *testing.T) {
	for _, paired := range []bool{true, false} {
		t.Run(map[bool]string{true: "enrolled", false: "no authoritative pairing"}[paired], func(t *testing.T) {
			ctx := t.Context()
			d := db.NewSQLite(t)
			require.NoError(t, apiDB.EnsureSchemas(ctx, d, apiDB.SchemaProviderFunc(onboard.Schema)))
			clk := scheduletest.New(time.Now())
			repo := onboard.NewSQLiteRepository(d, clk)
			driver := &onboardmocks.FakeSSHDriver{DetectedPlatform: onboard.NodePlatform{OS: "darwin", Arch: "arm64"}, RunBootstrapMarkers: successMarkers("untrusted-output")}
			linker := &recordingMachineLinker{}
			var bound []string
			svc := onboard.NewService(repo, driver, &onboardmocks.FakeCodeIssuer{Code: testCode}, &onboardmocks.FakeOnlineConfirmer{Online: true}, clk,
				onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: paired}),
				onboard.WithRevisionResolver(&fakeRevResolver{}),
				onboard.WithMachineLinker(linker),
				onboard.WithDesktopLink(func(_ context.Context, machine, correlation string) error {
					bound = append(bound, machine, correlation, linker.nodeID)
					return nil
				}))
			in := validInput()
			in.DesktopCompanion, in.DesktopLink = true, true
			decision, err := svc.StartMachineEnrollment(ctx, "mac", in)
			require.NoError(t, err)
			op := waitTerminal(t, svc, decision.Decision.OpID)
			require.Contains(t, driver.CapturedArgs, "--desktop-link")
			if !paired {
				require.Empty(t, bound)
				require.Equal(t, onboard.StateFailed, op.State)
				return
			}
			require.Equal(t, []string{"mac", decision.Attempt.CorrelationID, testNodeID}, bound)
			require.Equal(t, onboard.StatePaired, op.State)
		})
	}
}
