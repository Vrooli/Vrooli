package tasks_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/platform-go"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/handlers"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

const queueHome = "TASKS_TEST_QUEUE_HOME"

// longestQueue ends a queue process whose test hangs. Compute Manager's rehearsal
// runs this program too, and its longest story takes about 13 minutes.
const longestQueue = 30 * time.Minute

// TestMain lets this program also be one computer's queue process. The test
// holds the other end of its input, and every system closes that when a
// process ends, however it ends, so no queue process outlives its test.
func TestMain(m *testing.M) {
	if home := os.Getenv(queueHome); home != "" {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			os.Exit(0)
		}()
		time.AfterFunc(longestQueue, func() { os.Exit(1) })
		if _, err := capacityapp.RunDeferredQueue(context.Background(), capacityapp.DeferredQueueOptions{HomeDir: home}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

// machine is a computer with a queue, a ledger and a queue process of its own.
type machine struct {
	home    string
	reach   *tasks.Reach
	process *exec.Cmd
	online  bool
}

// ownReads answers a queue read from the machine's own home.
type ownReads struct {
	handlers.CapacityProvider
	home string
}

func (r ownReads) Queue(ctx context.Context) (capacityapp.QueueOutput, error) {
	return capacityapp.Service{}.Queue(ctx, r.home)
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	home := t.TempDir()
	path, err := engine.DefaultDBPath(home)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(path, home) {
		t.Fatalf("the test would use %s", path)
	}
	ledger, err := engine.NewSQLiteStore(context.Background(), engine.Config{DBPath: path})
	if err != nil {
		t.Fatal(err)
	}
	// Work hours all day: nothing deferred may start by itself now.
	soon := time.Now().Add(3*time.Hour).Format("15:04") + "-" + time.Now().Add(4*time.Hour).Format("15:04")
	if _, err := ledger.SetPolicyKey(context.Background(), "quiet_hours", soon); err != nil {
		t.Fatal(err)
	}
	_ = ledger.Close()
	mux := http.NewServeMux()
	mux.Handle(capacityconnect.NewCapacityServiceHandler(handlers.NewCapacityHandler(ownReads{home: home}, slog.Default()).WithQueue(capacityapp.Service{}, home)))
	return &machine{home: home, reach: &tasks.Reach{Here: mux}}
}

func (m *machine) start(t *testing.T) {
	t.Helper()
	m.process = exec.Command(os.Args[0])
	m.process.Env = append(os.Environ(), queueHome+"="+m.home, "HOME="+m.home, "VROOLI_HOME="+filepath.Join(m.home, ".vrooli"), "VROOLI_STORAGE_ROOT="+filepath.Join(m.home, "storage"))
	m.process.Stderr = os.Stderr
	if _, err := m.process.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := m.process.Start(); err != nil {
		t.Fatal(err)
	}
	m.online = true
}

func (m *machine) stop() {
	m.online = false
	if m.process != nil {
		_ = m.process.Process.Kill()
		_ = m.process.Wait()
		m.process = nil
	}
}

type pair map[string]*machine

func (p pair) Nodes(context.Context) ([]tasks.Node, error) {
	return []tasks.Node{{ID: "one", Name: "one", Local: true, Online: true}, {ID: "two", Name: "two", Online: p["two"].online, Scopes: full}}, nil
}

func (p pair) Node(ctx context.Context, id string) (tasks.Node, bool, error) {
	nodes, err := p.Nodes(ctx)
	n, ok := tasks.FindNode(nodes, id)
	return n, ok, err
}

func (p pair) Call(ctx context.Context, nodeID, procedure string, in, out proto.Message) error {
	m := p["one"]
	if nodeID != "" {
		m = p[nodeID]
	}
	if !m.online {
		return errors.New("no route")
	}
	return m.reach.Call(ctx, "", procedure, in, out)
}

// Two real queue processes, each with its own store, stand in for two
// computers. One goes away and comes back.
func TestTwoRealQueues(t *testing.T) {
	if testing.Short() {
		t.Skip("runs real processes")
	}
	if reason := platform.UserBusUnavailable(); reason != "" {
		t.Skip(reason)
	}
	w := newWorld(t)
	w.now = time.Now()
	two := pair{"one": newMachine(t), "two": newMachine(t)}
	two["one"].start(t)
	two["two"].start(t)
	t.Cleanup(two["one"].stop)
	t.Cleanup(two["two"].stop)
	w.service = tasks.New(tasks.Options{DB: w.db, Fleet: two, Kinds: capacityapp.Service{}})
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go w.service.Run(ctx)

	marks := t.TempDir()
	script := func(name, body string, start *tasksv1.When) *tasksv1.TaskSpec {
		return &tasksv1.TaskSpec{Title: name, When: start, Need: &tasksv1.Need{MemoryBytes: 64 << 20, Cores: 0.1, Expected: durationpb.New(time.Minute)},
			Command: &tasksv1.Command{Argv: []string{"sh", "-c", "echo run >> " + filepath.Join(marks, name) + "; " + body}}}
	}
	runs := func(name string) int {
		raw, _ := os.ReadFile(filepath.Join(marks, name))
		return strings.Count(string(raw), "run")
	}
	until := func(what string, limit time.Duration, ok func() bool) time.Duration {
		t.Helper()
		began := time.Now()
		for !ok() {
			if time.Since(began) > limit {
				t.Fatalf("not within %v: %s\n%v", limit, what, w.list())
			}
			time.Sleep(200 * time.Millisecond)
		}
		return time.Since(began)
	}

	quiet := w.plan("quiet", "node:one", script("quiet", "", &tasksv1.When{Start: &tasksv1.When_Quiet{Quiet: true}}))
	long := w.plan("long", "node:one", script("long", "sleep 20", now()))
	beside := w.plan("beside", "node:one", script("beside", "sleep 20", now()))
	took := until("both run at once", time.Minute, func() bool {
		return w.get(long.Id).State == running && w.get(beside.Id).State == running
	})
	t.Logf("two tasks asked for now ran side by side after %v", took.Round(time.Second))
	if got := w.get(quiet.Id); got.State != planned || runs("quiet") != 0 {
		t.Fatalf("the quiet one = %v %s, want it to wait", got.State, got.Hold)
	}
	began := time.Now()
	w.must(&tasksv1.UpdateTaskRequest{Id: beside.Id, Action: &tasksv1.UpdateTaskRequest_Stop{Stop: true}})
	until("the stop", 15*time.Second, func() bool { return w.get(beside.Id).State == stopped })
	t.Logf("a stop took %v", time.Since(began).Round(100*time.Millisecond))

	two["two"].stop()
	away := w.plan("away", "node:two", script("away", "", now()))
	if away.State != waitsFor {
		t.Fatalf("state for a computer that is off = %v", away.State)
	}
	list := w.list()
	if len(list.UnreadComputerIds) != 1 || list.UnreadComputerIds[0] != "node:two" {
		t.Fatalf("unread = %v", list.UnreadComputerIds)
	}
	two["two"].start(t)
	until("the waiting task runs", 90*time.Second, func() bool { return w.get(away.Id).State == done })
	if again := w.plan("away", "node:two", script("away", "", now())); again.Id != away.Id {
		t.Fatal("sent again after it finished, it is another task")
	}
	two["two"].stop()
	two["two"].start(t)
	until("the long one ends", time.Minute, func() bool { return w.get(long.Id).State == done })
	time.Sleep(12 * time.Second)
	for name, want := range map[string]int{"away": 1, "long": 1, "beside": 1, "quiet": 0} {
		if got := runs(name); got != want {
			t.Errorf("%s ran %d times, want %d", name, got, want)
		}
	}
}

// Two real queue processes again. One is cut off while it goes on running a
// task, and a person moves the task. The other runs it, System Monitor is
// restarted, and the old run is ended once its computer can be reached.
func TestARunningTaskStartsOverWhileItsComputerIsCutOff(t *testing.T) { // [REQ:MONITOR-TASKS-001]
	if testing.Short() {
		t.Skip("runs real processes")
	}
	if reason := platform.UserBusUnavailable(); reason != "" {
		t.Skip(reason)
	}
	w := newWorld(t)
	w.now = time.Now()
	two := pair{"one": newMachine(t), "two": newMachine(t)}
	for _, m := range two {
		m.start(t)
		t.Cleanup(m.stop)
	}
	start := func() context.CancelFunc {
		w.service = tasks.New(tasks.Options{DB: w.db, Fleet: two, Kinds: capacityapp.Service{}})
		ctx, stop := context.WithCancel(context.Background())
		returned := make(chan struct{})
		go func() { w.service.Run(ctx); close(returned) }()
		return func() { stop(); <-returned }
	}
	stop := start()
	until := func(what string, limit time.Duration, ok func() bool) {
		t.Helper()
		for began := time.Now(); !ok(); time.Sleep(200 * time.Millisecond) {
			if time.Since(began) > limit {
				t.Fatalf("not within %v: %s\n%v", limit, what, w.list())
			}
		}
	}

	marks := t.TempDir()
	// The first run goes on for ten minutes. The one after it ends at once.
	body := "cd " + marks + "; echo run >> runs; if mkdir first 2>/dev/null; then sleep 600; fi"
	task := w.plan("cut", "node:two", &tasksv1.TaskSpec{Title: "cut", When: now(), Need: &tasksv1.Need{MemoryBytes: 64 << 20, Cores: 0.1, Expected: durationpb.New(time.Minute)},
		Command: &tasksv1.Command{Argv: []string{"sh", "-c", body}}})
	runs := func() int {
		raw, _ := os.ReadFile(filepath.Join(marks, "runs"))
		return strings.Count(string(raw), "run")
	}
	until("it runs on two", time.Minute, func() bool { return runs() == 1 && w.get(task.Id).State == running })
	oldState := func() string {
		out := &capacityv1.GetCapacityQueueResponse{}
		if err := two["two"].reach.Call(context.Background(), "", capacityconnect.CapacityServiceGetCapacityQueueProcedure, &capacityv1.GetCapacityQueueRequest{Ids: []string{task.Id + ".1"}}, out); err != nil || len(out.Jobs) != 1 {
			t.Fatalf("two's record of the old run: %v %v", out, err)
		}
		return out.Jobs[0].State
	}

	two["two"].online = false // Its queue and the task go on. Nothing reaches it.
	stop()
	w.service = tasks.New(tasks.Options{DB: w.db, Fleet: two, Kinds: capacityapp.Service{}})
	w.must(moveTo(task.Id, "node:one"))
	stop = start()
	until("it finishes on one", time.Minute, func() bool { return w.get(task.Id).State == done })
	if got := w.get(task.Id); got.ComputerId != "node:one" || got.PastRuns != 1 {
		t.Fatalf("on %s with %d finished runs", got.ComputerId, got.PastRuns)
	}
	if state := oldState(); state != "running" || runs() != 2 {
		t.Fatalf("old run %s, started %d times, want it still going and one replacement", state, runs())
	}
	stop() // System Monitor stops with the request still to be carried out.
	two["two"].online = true
	stop = start()
	defer stop()
	until("the old run is ended", time.Minute, func() bool { return oldState() == "canceled" })
	if got := w.get(task.Id); got.State != done || got.PastRuns != 1 || runs() != 2 {
		t.Fatalf("%v with %d finished runs, started %d times", got.State, got.PastRuns, runs())
	}
}
