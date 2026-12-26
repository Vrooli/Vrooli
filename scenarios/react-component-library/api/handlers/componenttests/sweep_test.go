package componenttests

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	componenttestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests"

	handlerscomponents "react-component-library/handlers/components"
	"react-component-library/internal/components"
	domain "react-component-library/internal/componenttests"
	localdb "react-component-library/internal/database"
)

// sweepBench is a sweep over a fixed list of versions, tested by a fake that
// each test steers: a version is "held" until its gate opens, and every run is
// counted. The repository is the real SQLite one, so durability is the real
// thing.
type sweepBench struct {
	t        *testing.T
	database *sql.DB
	repo     *domain.SQLiteSweepRepository
	targets  []sweepTarget
	mu       sync.Mutex
	gates    map[string]chan struct{}
	verdict  map[string]domain.Verdict
	runs     []string
	probe    error
	// reached receives each key when its run starts.
	reached chan string
}

func newSweepBench(t *testing.T, keys ...string) *sweepBench {
	t.Helper()
	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(components.Schema)))
	bench := &sweepBench{t: t, database: database, repo: domain.NewSQLiteSweepRepository(database), gates: map[string]chan struct{}{}, verdict: map[string]domain.Verdict{}, reached: make(chan string, 64)}
	for _, key := range keys {
		bench.targets = append(bench.targets, sweepTarget{ComponentID: "id-" + key, LibraryID: key, Version: "1.0.0"})
	}
	return bench
}

// hold makes the run of key wait until release is called.
func (b *sweepBench) hold(key string) { b.gates[key+"@1.0.0"] = make(chan struct{}) }

func (b *sweepBench) release(key string) { close(b.gates[key+"@1.0.0"]) }

func (b *sweepBench) runner(ctx context.Context) *sweepRunner {
	return newSweepRunner(ctx, sweepDeps{
		repo:  b.repo,
		plan:  func(context.Context, string) ([]sweepTarget, error) { return b.targets, nil },
		probe: func(context.Context) error { return b.probe },
		run: func(ctx context.Context, target sweepTarget, _ bool) (domain.Report, error) {
			key := target.key()
			b.mu.Lock()
			b.runs = append(b.runs, key)
			gate := b.gates[key]
			verdict := b.verdict[key]
			b.mu.Unlock()
			b.reached <- key
			if gate != nil {
				select {
				case <-gate:
				case <-ctx.Done():
					return domain.Report{}, ctx.Err()
				}
			}
			if verdict == "" {
				verdict = domain.VerdictPassed
			}
			return domain.Report{Verdict: verdict}, nil
		},
		priorVerdict: func(context.Context, sweepTarget) (string, bool) { return "", false },
	})
}

func (b *sweepBench) ran() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.runs...)
}

func (b *sweepBench) awaitReached(key string) {
	b.t.Helper()
	select {
	case got := <-b.reached:
		require.Equal(b.t, key+"@1.0.0", got)
	case <-time.After(5 * time.Second):
		b.t.Fatalf("sweep never reached %s", key)
	}
}

func awaitState(t *testing.T, runner *sweepRunner, id, want string) sweepSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		snapshot, err := runner.Status(context.Background(), id)
		require.NoError(t, err)
		if snapshot.state() == want {
			return snapshot
		}
		if time.Now().After(deadline) {
			t.Fatalf("sweep %s is %s, want %s", id, snapshot.state(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A client that gives up (the CLI's HTTP timeout) cancels its request context.
// The sweep belongs to the server, so it keeps going and finishes.
func TestSweepOutlivesTheRequestThatStartedIt(t *testing.T) {
	bench := newSweepBench(t, "a", "b")
	bench.hold("a")
	runner := bench.runner(context.Background())
	defer runner.Stop()

	request, cancelRequest := context.WithCancel(context.Background())
	started, joined, err := runner.Start(request, "", false, false)
	require.NoError(t, err)
	require.False(t, joined)
	bench.awaitReached("a")
	cancelRequest()

	snapshot, err := runner.Status(context.Background(), started.Sweep.ID)
	require.NoError(t, err)
	require.Equal(t, "running", snapshot.state(), "a cancelled client must not stop the sweep")
	require.Equal(t, "a@1.0.0", snapshot.Current)

	bench.release("a")
	done := awaitState(t, runner, started.Sweep.ID, "complete")
	require.Equal(t, []string{"a@1.0.0", "b@1.0.0"}, bench.ran())
	require.Equal(t, 2, countSweep(done.Sweep).passed)
}

func TestSweepStatusReportsProgress(t *testing.T) {
	bench := newSweepBench(t, "a", "b", "c")
	bench.verdict["a@1.0.0"] = domain.VerdictFailed
	bench.hold("b")
	runner := bench.runner(context.Background())
	defer runner.Stop()

	started, _, err := runner.Start(context.Background(), "", false, false)
	require.NoError(t, err)
	bench.awaitReached("a")
	bench.awaitReached("b")
	proto := awaitDone(t, runner, started.Sweep.ID, 1).toProto()
	require.Equal(t, int32(3), proto.Planned)
	require.Equal(t, int32(1), proto.Done)
	require.Equal(t, int32(1), proto.Failed)
	require.Equal(t, "b@1.0.0", proto.Current)
	require.Equal(t, "running", proto.State)
	require.Equal(t, []string{"a@1.0.0: failed"}, proto.Failures)

	bench.release("b")
	final := awaitState(t, runner, started.Sweep.ID, "failed").toProto()
	require.Equal(t, int32(3), final.Done)
	require.Empty(t, final.Current)
	require.NotNil(t, final.CompletedAt)
}

func awaitDone(t *testing.T, runner *sweepRunner, id string, done int) sweepSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		snapshot, err := runner.Status(context.Background(), id)
		require.NoError(t, err)
		if len(snapshot.Sweep.Results) >= done {
			return snapshot
		}
		if time.Now().After(deadline) {
			t.Fatalf("sweep %s has %d result(s), want %d", id, len(snapshot.Sweep.Results), done)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSweepCancelStopsAfterTheVersionInFlightAndResumes(t *testing.T) {
	bench := newSweepBench(t, "a", "b", "c")
	bench.hold("b")
	runner := bench.runner(context.Background())
	defer runner.Stop()

	started, _, err := runner.Start(context.Background(), "", false, false)
	require.NoError(t, err)
	bench.awaitReached("a")
	bench.awaitReached("b")
	cancelled, err := runner.Cancel(context.Background(), started.Sweep.ID)
	require.NoError(t, err)
	require.Equal(t, "cancelled", cancelled.state())
	require.Equal(t, map[string]string{"a@1.0.0": "passed"}, cancelled.Sweep.Results, "the version stopped mid-run has no verdict")
	require.Equal(t, []string{"a@1.0.0", "b@1.0.0"}, bench.ran(), "c is never started")

	bench.release("b")
	resumed, joined, err := runner.Start(context.Background(), "", true, false)
	require.NoError(t, err)
	require.False(t, joined)
	require.Equal(t, started.Sweep.ID, resumed.Sweep.ID, "resume continues the cancelled sweep")
	awaitState(t, runner, started.Sweep.ID, "complete")
	require.Equal(t, []string{"a@1.0.0", "b@1.0.0", "b@1.0.0", "c@1.0.0"}, bench.ran(), "a is not tested again")
}

// A server that dies leaves its sweep marked running with no worker. The next
// server reports it as interrupted and a resume carries on from the durable
// results rather than from the start.
func TestSweepResumesAfterARestart(t *testing.T) {
	bench := newSweepBench(t, "a", "b", "c")
	before := bench.runner(context.Background())
	sweep, err := bench.repo.Start(context.Background(), "", false, "")
	require.NoError(t, err)
	sweep.Results["a@1.0.0"] = "passed"
	sweep.Results["b@1.0.0"] = "blocked"
	require.NoError(t, bench.repo.Save(context.Background(), sweep))
	_ = before // the runner that "died" never touched the record

	after := bench.runner(context.Background())
	defer after.Stop()
	snapshot, err := after.Status(context.Background(), "")
	require.NoError(t, err)
	require.Equal(t, sweepInterrupted, snapshot.state())
	require.Equal(t, int32(2), snapshot.toProto().Done)

	resumed, _, err := after.Start(context.Background(), "", true, false)
	require.NoError(t, err)
	require.Equal(t, sweep.ID, resumed.Sweep.ID)
	awaitState(t, after, sweep.ID, "complete")
	require.Equal(t, []string{"b@1.0.0", "c@1.0.0"}, bench.ran(), "a passed before the restart; the blocked b is retried")
}

func TestSweepStartJoinsTheOneAlreadyRunning(t *testing.T) {
	bench := newSweepBench(t, "a")
	bench.hold("a")
	runner := bench.runner(context.Background())
	defer runner.Stop()

	first, _, err := runner.Start(context.Background(), "", false, false)
	require.NoError(t, err)
	bench.awaitReached("a")
	second, joined, err := runner.Start(context.Background(), "", false, false)
	require.NoError(t, err)
	require.True(t, joined)
	require.Equal(t, first.Sweep.ID, second.Sweep.ID)
	bench.release("a")
	awaitState(t, runner, first.Sweep.ID, "complete")
	require.Equal(t, []string{"a@1.0.0"}, bench.ran())
}

func TestSweepCancelMarksAnOrphanedRunningSweepCancelled(t *testing.T) {
	bench := newSweepBench(t, "a")
	runner := bench.runner(context.Background())
	defer runner.Stop()
	sweep, err := bench.repo.Start(context.Background(), "", false, "")
	require.NoError(t, err)

	cancelled, err := runner.Cancel(context.Background(), sweep.ID)
	require.NoError(t, err)
	require.Equal(t, "cancelled", cancelled.state())
	require.Empty(t, bench.ran())
}

func TestSweepRefusesToStartWhenTheBrowserBoundaryIsDown(t *testing.T) {
	bench := newSweepBench(t, "a")
	bench.probe = errors.New("bas unreachable")
	runner := bench.runner(context.Background())
	defer runner.Stop()
	_, _, err := runner.Start(context.Background(), "", false, false)
	require.ErrorContains(t, err, "refusing to start component sweep")
	_, err = bench.repo.Latest(context.Background())
	require.Error(t, err, "no sweep record is left behind")
}

func TestSweepShutdownLeavesItResumableNotComplete(t *testing.T) {
	bench := newSweepBench(t, "a", "b")
	bench.hold("a")
	runner := bench.runner(context.Background())
	started, _, err := runner.Start(context.Background(), "", false, false)
	require.NoError(t, err)
	bench.awaitReached("a")
	runner.Stop()
	stored, err := bench.repo.Get(context.Background(), started.Sweep.ID)
	require.NoError(t, err)
	require.Equal(t, domain.SweepCancelled, stored.Status)
	require.Empty(t, stored.Results)
}

func TestSweepRPCsNeedTheRegistryAndAnId(t *testing.T) {
	var connectErr *connect.Error
	unwired := &connectHandler{}
	_, err := unwired.SweepComponentTests(context.Background(), connect.NewRequest(&componenttestsv1.SweepComponentTestsRequest{}))
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeFailedPrecondition, connectErr.Code())
	_, err = unwired.GetComponentTestSweep(context.Background(), connect.NewRequest(&componenttestsv1.GetComponentTestSweepRequest{}))
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeFailedPrecondition, connectErr.Code())
	_, err = unwired.CancelComponentTestSweep(context.Background(), connect.NewRequest(&componenttestsv1.CancelComponentTestSweepRequest{SweepId: "x"}))
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeFailedPrecondition, connectErr.Code())

	bench := newSweepBench(t, "a")
	assets, _ := handlerscomponents.BuildService(bench.database, schedule.System(), t.TempDir())
	wired := &connectHandler{assets: assets, sweeper: bench.runner(context.Background())}
	_, err = wired.CancelComponentTestSweep(context.Background(), connect.NewRequest(&componenttestsv1.CancelComponentTestSweepRequest{}))
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeInvalidArgument, connectErr.Code())

	response, err := wired.SweepComponentTests(context.Background(), connect.NewRequest(&componenttestsv1.SweepComponentTestsRequest{}))
	require.NoError(t, err)
	status := response.Msg.GetSweep()
	require.NotEmpty(t, status.GetId())
	require.Equal(t, int32(1), status.GetPlanned())
	got, err := wired.GetComponentTestSweep(context.Background(), connect.NewRequest(&componenttestsv1.GetComponentTestSweepRequest{SweepId: status.GetId()}))
	require.NoError(t, err)
	require.Equal(t, status.GetId(), got.Msg.GetSweep().GetId())
	wired.sweeper.Stop()
}
