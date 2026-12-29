package tasks_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

const gib = int64(1) << 30

// computer is another machine's queue: it remembers every id, and answers only
// while it is on.
type computer struct {
	node tasks.Node
	jobs map[string]*capacityv1.QueuedJob
	// starts counts how often each id was newly queued.
	starts map[string]int
	// deaf: it does what it is asked and its answer is lost.
	deaf bool
	// bare: Vrooli Bridge reaches it, and System Monitor is not there.
	bare bool
	// hangs: it looks online and never answers.
	hangs bool
	// askedBy is who the last new job was for, as told.
	askedBy string
	// dir is the folder the last new job was to run in.
	dir string
	// refuses is its own no to new work.
	refuses string
	memory  int64
	free    int64
	// cpu and ram change what its engine says about each.
	cpu, ram func(*capacityv1.JobPoolDecision)
}

type world struct {
	t         *testing.T
	now       time.Time
	computers map[string]*computer
	compute   *renter
	// away is a parked computer, whose disk is only an image now.
	away    *computer
	service *tasks.Service
	db      *database.RoutedDB
}

var full = []string{"system-monitor:*", "vrooli-bridge:*"}

func newWorld(t *testing.T, others ...string) *world {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "tasks.db"), storage.SQLiteTuning{BusyTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.EnsureSchemas(context.Background(), db.Primary(), database.SchemaProviderFunc(tasks.Schema)); err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, now: time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC), computers: map[string]*computer{}, db: db}
	w.add("here", true)
	for _, id := range others {
		w.add(id, false)
	}
	w.compute = &renter{w: w}
	w.restart()
	return w
}

func (w *world) add(id string, local bool) *computer {
	c := &computer{node: tasks.Node{ID: id, Name: id, Local: local, Online: true, Scopes: full}, jobs: map[string]*capacityv1.QueuedJob{}, starts: map[string]int{}, memory: 32 * gib, free: 32 * gib}
	w.computers[id] = c
	return c
}

// restart is System Monitor stopping and starting again on the same database.
func (w *world) restart(sources ...tasks.Source) {
	w.with(w.compute, sources...)
}

func (w *world) with(compute tasks.Compute, sources ...tasks.Source) {
	w.service = tasks.New(tasks.Options{DB: w.db, Fleet: w, Compute: compute, Sources: sources, Kinds: capacityapp.Service{}, Now: func() time.Time { return w.now }})
}

func (w *world) Nodes(context.Context) ([]tasks.Node, error) {
	var out []tasks.Node
	for _, c := range w.computers {
		out = append(out, c.node)
	}
	return out, nil
}

func (w *world) Node(ctx context.Context, id string) (tasks.Node, bool, error) {
	nodes, err := w.Nodes(ctx)
	n, ok := tasks.FindNode(nodes, id)
	return n, ok, err
}

func (w *world) Call(ctx context.Context, nodeID, procedure string, in, out proto.Message) error {
	if nodeID == "" {
		nodeID = "here"
	}
	c := w.computers[nodeID]
	if c == nil || !c.node.Online {
		return errors.New("no route")
	}
	if c.bare {
		return errors.New("scenario_not_running")
	}
	if c.hangs {
		<-ctx.Done()
		return ctx.Err()
	}
	if err := c.serve(w.now, procedure, in, out); err != nil {
		return err
	}
	if c.deaf {
		proto.Reset(out)
		return context.DeadlineExceeded
	}
	return nil
}

func (c *computer) serve(now time.Time, procedure string, in, out proto.Message) error {
	switch req := in.(type) {
	case *capacityv1.QueueJobRequest:
		job, err := c.queue(now, req)
		if err != nil {
			return err
		}
		out.(*capacityv1.QueueJobResponse).Job = job
	case *capacityv1.QueueKindJobRequest:
		job, err := c.queue(now, req.Job)
		if err != nil {
			return err
		}
		out.(*capacityv1.QueueKindJobResponse).Job = job
	case *capacityv1.GetCapacityQueueRequest:
		reply := out.(*capacityv1.GetCapacityQueueResponse)
		for _, id := range c.left() {
			job := &capacityv1.DeferredJob{Id: id, State: c.jobs[id].State}
			if job.State == "running" {
				reply.Running = append(reply.Running, job)
			} else {
				reply.Waiting = append(reply.Waiting, job)
			}
		}
		for _, id := range req.Ids {
			if job := c.jobs[id]; job != nil {
				reply.Jobs = append(reply.Jobs, proto.Clone(job).(*capacityv1.QueuedJob))
			}
		}
	case *capacityv1.ControlJobRequest:
		job := c.jobs[req.Id]
		if job == nil {
			return &tasks.Refusal{Detail: "no such job"}
		}
		switch over := job.CompletedAt != ""; req.Action {
		case "withdraw":
			if job.State != "queued" && job.State != "canceled" {
				return &tasks.Refusal{Detail: "it has started"}
			}
			job.State, job.CompletedAt = "canceled", now.Format(time.RFC3339)
		case "cancel":
			if !over {
				job.State, job.CompletedAt = "canceled", now.Format(time.RFC3339)
			}
		case "extend":
			job.LimitSeconds = req.LimitSeconds
		case "start_now", "reschedule":
			if job.State != "queued" {
				return &tasks.Refusal{Detail: "it has started"}
			}
			if job.Due = req.NotBefore; job.Due == "" {
				job.Due = now.Format(time.RFC3339)
			}
		}
		out.(*capacityv1.ControlJobResponse).Job = proto.Clone(job).(*capacityv1.QueuedJob)
	case *capacityv1.CheckJobFitRequest:
		needs := int64(req.MemoryMib) << 20
		verdict := "grant"
		if needs > c.free {
			verdict = "refuse"
		}
		reply := out.(*capacityv1.CheckJobFitResponse)
		cpu := &capacityv1.JobPoolDecision{ResourceKind: "cpu", Verdict: "grant", Needs: int64(req.CpuMillis), Free: proto.Int64(8000), Total: proto.Int64(8000)}
		ram := &capacityv1.JobPoolDecision{ResourceKind: "ram", Verdict: verdict, Needs: needs, Free: proto.Int64(c.free), Total: proto.Int64(c.memory)}
		if c.cpu != nil {
			c.cpu(cpu)
		}
		if c.ram != nil {
			c.ram(ram)
		}
		reply.Fits = cpu.Verdict == "grant" && ram.Verdict == "grant" && len(cpu.Warnings) == 0
		if reply.Fits {
			reply.Windows = []*capacityv1.JobWindow{{Start: now.Format(time.RFC3339), End: now.Add(24 * time.Hour).Format(time.RFC3339), Outlook: "room"}}
		}
		reply.Decisions = []*capacityv1.JobPoolDecision{cpu, ram}
	default:
		return errors.New("not served: " + procedure)
	}
	return nil
}

func (c *computer) queue(now time.Time, req *capacityv1.QueueJobRequest) (*capacityv1.QueuedJob, error) {
	if known := c.jobs[req.Id]; known != nil {
		return proto.Clone(known).(*capacityv1.QueuedJob), nil
	}
	if c.refuses != "" {
		return nil, &tasks.Refusal{Detail: c.refuses}
	}
	job := &capacityv1.QueuedJob{Id: req.Id, State: "queued", Hold: "notDue", Demand: req.Demand, RunSeconds: req.RunSeconds, LimitSeconds: req.LimitSeconds, Due: req.NotBefore}
	if job.Due == "" {
		job.Due = now.Format(time.RFC3339)
	}
	c.jobs[req.Id] = job
	c.starts[req.Id]++
	c.askedBy, c.dir = req.AskedBy, req.Dir
	return proto.Clone(job).(*capacityv1.QueuedJob), nil
}

// work lets a computer start what is due and finish what is running.
func (c *computer) work(now time.Time, outcome func(*capacityv1.QueuedJob)) (ran []string) {
	for id, job := range c.jobs {
		due, _ := time.Parse(time.RFC3339, job.Due)
		if job.State != "queued" || due.After(now) {
			continue
		}
		job.State, job.StartedAt, job.CompletedAt = "completed", now.Format(time.RFC3339), now.Add(time.Minute).Format(time.RFC3339)
		if outcome != nil {
			outcome(job)
		}
		ran = append(ran, id)
	}
	return ran
}

func (c *computer) begin(now time.Time) {
	for _, job := range c.jobs {
		if job.State == "queued" {
			job.State, job.StartedAt = "running", now.Format(time.RFC3339)
		}
	}
}

// ---- what people do ----

var someone = tasks.Caller{Who: &tasksv1.Who{Kind: "person"}}

func now() *tasksv1.When { return &tasksv1.When{Start: &tasksv1.When_Now{Now: true}} }
func when(at time.Time) *tasksv1.When {
	return &tasksv1.When{Start: &tasksv1.When_At{At: timestamppb.New(at)}}
}

func command(start *tasksv1.When) *tasksv1.TaskSpec {
	return &tasksv1.TaskSpec{Title: "Count", Command: &tasksv1.Command{Argv: []string{"count"}}, When: start,
		Need: &tasksv1.Need{Cores: 1, MemoryBytes: 4 * gib, Expected: durationpb.New(10 * time.Minute)}}
}

func (w *world) plan(key, computerID string, spec *tasksv1.TaskSpec) *tasksv1.Task {
	w.t.Helper()
	task, err := w.service.Plan(context.Background(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: key, Spec: spec, ComputerId: computerID})
	if err != nil {
		w.t.Fatalf("plan: %v", err)
	}
	return task
}

func (w *world) change(req *tasksv1.UpdateTaskRequest) (*tasksv1.Task, error) {
	if req.IdempotencyKey == "" {
		req.IdempotencyKey = w.t.Name() + time.Now().String()
	}
	return w.service.Update(context.Background(), someone, req)
}

func (w *world) must(req *tasksv1.UpdateTaskRequest) *tasksv1.Task {
	w.t.Helper()
	task, err := w.change(req)
	if err != nil {
		w.t.Fatalf("%T: %v", req.Action, err)
	}
	return task
}

func (w *world) get(id string) *tasksv1.Task {
	w.t.Helper()
	task, err := w.service.Get(context.Background(), someone, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return task
}

func (w *world) list() *tasksv1.ListTasksResponse {
	w.t.Helper()
	list, err := w.service.List(context.Background(), someone, &tasksv1.ListTasksRequest{})
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

// turn is the loop's next look, a little later.
func (w *world) turn() {
	w.now = w.now.Add(30 * time.Second)
	w.service.Turn(context.Background())
}

func (w *world) state(id string, want tasksv1.TaskState) *tasksv1.Task {
	w.t.Helper()
	task := w.get(id)
	if task.State != want {
		w.t.Fatalf("state = %v (%s), want %v", task.State, task.HoldDetail, want)
	}
	return task
}

// ---- renting ----

type renter struct {
	asked      *rentalv1.ListOffersRequest
	w          *world
	computers  []*computersv1.Computer
	offers     []*rentalv1.Offer
	operations map[string]*rentalv1.Operation
	applied    int
	next       *rentalv1.Operation
	refuse     string
	moved      bool
	silent     bool
	// set is what a person set for a computer. Unlisted is Compute Manager not
	// answering.
	set      map[string]*computersv1.Preferences
	unlisted error
	// ended is what became of rentals that are off the list. An error is
	// Compute Manager not saying.
	ended map[string]computersv1.ComputerState
	// movedTo is the computer that took over from one that is off the list.
	movedTo map[string]string
	mute    error
	// gone is what a receipt says of the servers a rental had.
	gone []*rentalv1.GoneFact
	// endedBy is what its receipt says ended it.
	endedBy string
}

func (r *renter) Receipt(_ context.Context, _ tasks.Caller, id string) (*rentalv1.Receipt, error) {
	if r.mute != nil {
		return nil, r.mute
	}
	return &rentalv1.Receipt{RentalId: id, Gone: r.gone, EndedBy: r.endedBy}, nil
}

func (r *renter) Computer(_ context.Context, _ tasks.Caller, id string) (*computersv1.Computer, error) {
	if state, ok := r.ended[id]; ok && r.mute == nil {
		return &computersv1.Computer{Id: id, State: state, MovedToId: r.movedTo[id]}, nil
	}
	if i := slices.IndexFunc(r.computers, func(c *computersv1.Computer) bool { return c.Id == id }); i >= 0 && r.mute == nil {
		return r.computers[i], nil
	}
	return nil, r.mute
}

func (r *renter) Computers(context.Context, tasks.Caller) ([]*computersv1.Computer, error) {
	if r.unlisted != nil {
		return nil, r.unlisted
	}
	if r.computers == nil {
		var out []*computersv1.Computer
		for id, c := range r.w.computers {
			out = append(out, &computersv1.Computer{Id: "node:" + id, Name: id, NodeId: id, Tenure: computersv1.Tenure_TENURE_OWNED, ThisComputer: c.node.Local, HasSystemMonitor: true, Preferences: r.set[id]})
		}
		return out, nil
	}
	return r.computers, nil
}

func (r *renter) Offers(_ context.Context, _ tasks.Caller, req *rentalv1.ListOffersRequest) ([]*rentalv1.Offer, error) {
	r.asked = req
	return r.offers, nil
}

func (r *renter) Review(context.Context, tasks.Caller, *rentalv1.Change) (*rentalv1.Review, error) {
	return nil, errors.New("nothing here is rented in rounds")
}

func (r *renter) Apply(_ context.Context, _ tasks.Caller, digest, key string) (*rentalv1.Operation, error) {
	if r.refuse != "" {
		return nil, &tasks.Refusal{Detail: r.refuse}
	}
	if r.moved {
		return nil, connect.NewError(connect.CodeAborted, errors.New("look again"))
	}
	if r.operations == nil {
		r.operations = map[string]*rentalv1.Operation{}
	}
	if r.operations[key] == nil {
		r.applied++
		r.operations[key] = r.next
	}
	if r.silent {
		return nil, context.DeadlineExceeded
	}
	return r.operations[key], nil
}

func (r *renter) Operation(_ context.Context, _ tasks.Caller, req *rentalv1.GetOperationRequest) (*rentalv1.Operation, error) {
	if key := req.GetIdempotencyKey(); key != "" {
		return r.operations[key], nil
	}
	for _, o := range r.operations {
		if o.Id == req.GetId() {
			return o, nil
		}
	}
	return nil, nil
}
