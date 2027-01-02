// Package tasks keeps one record for each task on any computer.
//
// The record holds what a person asked for. When a task starts, and what is
// happening to it, is decided by the queue of the computer it was sent to and
// is only ever read from there.
package tasks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/packages/capacity/kinds"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

const (
	person = "person"
	agent  = "agent"
	// ThisComputer names this computer without knowing its id.
	ThisComputer = "this"
	// SomeoneHere names a caller who gave no proof. Any program here can be
	// one, so it is never a person's name.
	SomeoneHere  = "Someone at this computer"
	someoneThere = "Someone at another computer"
)

// Caller is who asks. Request carries their own proof to other apps, and is
// nil when System Monitor looks by itself.
type Caller struct {
	Who     *tasksv1.Who
	Request *http.Request
}

func (c Caller) agent() bool { return c.Who.GetKind() == agent }

// Service answers for every task.
type Service struct {
	db        store
	fleet     Fleet
	compute   Compute
	sources   []Source
	installed func(string) bool
	kinds     KindLister
	folders   Folders
	now       func() time.Time

	locks sync.Map // task id -> *sync.Mutex
	wake  chan struct{}

	mu sync.Mutex
	// silent is when a computer last failed to answer, so a list does not wait
	// for it again at once.
	silent map[string]time.Time
	// computers is Compute Manager's id for each node, as last read.
	computers map[string]string
	// parked are the computers on their way to being parked or back, and which
	// of these it is, as last read.
	parked map[string]string
	// list is all Compute Manager last said about the computers, asked for at
	// listedAt. unlistedAt is when it last did not answer.
	list                 []*computersv1.Computer
	listedAt, unlistedAt time.Time
	apps                 map[string]appRows
	ends                 endings
}

// Options are the parts a Service works with. Now is time.Now unless set.
type Options struct {
	DB      *database.RoutedDB
	Fleet   Fleet
	Compute Compute
	Sources []Source
	// Installed answers whether this computer has another app. Without it, it
	// has them all.
	Installed func(app string) bool
	// Kinds are the ready-made kinds as this computer can run them.
	Kinds KindLister
	// Folders carries a task's folder there and back. Without it, tasks use
	// files that are already on their computer.
	Folders Folders
	Now     func() time.Time
}

// New makes a Service. Its queue work happens in Run.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Installed == nil {
		o.Installed = func(string) bool { return true }
	}
	return &Service{
		db: store{o.DB}, fleet: o.Fleet, compute: o.Compute, sources: o.Sources, installed: o.Installed, kinds: o.Kinds, folders: o.Folders, now: o.Now,
		wake: make(chan struct{}, 1), silent: map[string]time.Time{}, computers: map[string]string{}, apps: map[string]appRows{},
	}
}

func (s *Service) lock(taskID string) *sync.Mutex {
	mu, _ := s.locks.LoadOrStore(taskID, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

// soon asks the loop not to wait for its next turn.
func (s *Service) soon() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func invalid(format string, args ...any) error {
	return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf(format, args...))
}

func cannot(format string, args ...any) error {
	return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf(format, args...))
}

func denied(format string, args ...any) error {
	return connect.NewError(connect.CodePermissionDenied, fmt.Errorf(format, args...))
}

func away(format string, args ...any) error {
	return connect.NewError(connect.CodeUnavailable, fmt.Errorf(format, args...))
}

func newID(prefix string) string {
	var raw [10]byte
	_, _ = rand.Read(raw[:])
	return prefix + hex.EncodeToString(raw[:])
}

// ---- where ----

var (
	errAway = errors.New("is not answering")
	errGone = errors.New("is no longer connected")
)

// node finds how a place is reached now.
func (s *Service) node(ctx context.Context, p Place) (Node, error) {
	if p.Local {
		return Node{Local: true, Online: true}, nil
	}
	n, ok, err := s.fleet.Node(ctx, p.NodeID)
	switch {
	case err != nil:
		return Node{}, errAway
	case !ok:
		return Node{}, errGone
	}
	return n, nil
}

// place turns a computer id into where work goes.
func (s *Service) place(ctx context.Context, who Caller, id string) (Place, error) {
	if id == ThisComputer {
		return s.here(ctx), nil
	}
	if nodeID, ok := strings.CutPrefix(id, "node:"); ok {
		n, ok, err := s.fleet.Node(ctx, nodeID)
		switch {
		case err != nil:
			return Place{}, away("Bridge is not answering, so that computer cannot be found just now")
		case !ok:
			return Place{}, cannot("that computer is no longer connected")
		}
		return Place{ComputerID: id, Name: n.Name, NodeID: n.ID, Local: n.Local}, nil
	}
	if s.compute == nil {
		return Place{}, cannot("that computer is not known")
	}
	list, err := s.compute.Computers(ctx, who)
	if err != nil {
		return Place{}, away("Compute Manager is not answering, so that computer cannot be found just now")
	}
	for _, c := range list {
		if c.GetId() == id {
			return Place{ComputerID: id, Name: c.GetName(), NodeID: c.GetNodeId(), Local: c.GetThisComputer()}, nil
		}
	}
	return Place{}, cannot("that computer is not known")
}

// here is this computer. It is usable without Bridge, which only names it.
func (s *Service) here(ctx context.Context) Place {
	p := Place{ComputerID: ThisComputer, Name: "This computer", Local: true}
	nodes, err := s.fleet.Nodes(ctx)
	if err != nil {
		return p
	}
	for _, n := range nodes {
		if n.Local {
			return Place{ComputerID: "node:" + n.ID, Name: n.Name, NodeID: n.ID, Local: true}
		}
	}
	return p
}

// ---- what ----

func typed(spec *tasksv1.TaskSpec) bool {
	kind, ok := kinds.Get(spec.GetKindId())
	return spec.GetKindId() == "" || ok && kind.Typed
}

// check is for a task that will run: everything in it is chosen and right.
func (s *Service) check(ctx context.Context, spec *tasksv1.TaskSpec) (*tasksv1.TaskSpec, error) {
	kind, _ := kinds.Get(spec.GetKindId())
	if typed(spec) {
		if argv := spec.GetCommand().GetArgv(); len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
			return nil, invalid("type a command to run")
		}
	}
	for _, input := range kind.Inputs {
		if input.Required && input.Default == "" && strings.TrimSpace(spec.GetInputs()[input.ID]) == "" {
			return nil, invalid("choose: %s", input.Label)
		}
	}
	// What runs all the time has no better moment to begin than now.
	if spec.GetWhen().GetStart() == nil && !spec.GetAlwaysOn() && !kind.AlwaysOn {
		return nil, errNoStart
	}
	return s.outline(ctx, spec)
}

// outline checks what is known of a task that may still be missing its
// command, its choices or its time. That is enough to say where it fits.
func (s *Service) outline(ctx context.Context, spec *tasksv1.TaskSpec) (*tasksv1.TaskSpec, error) {
	if spec == nil {
		return nil, invalid("say what to run")
	}
	spec = proto.Clone(spec).(*tasksv1.TaskSpec)
	if typed(spec) {
		if len(spec.GetInputs()) > 0 {
			return nil, invalid("a typed command takes no other inputs")
		}
	} else {
		kind, ok := kinds.Get(spec.GetKindId())
		if !ok {
			return nil, invalid("there is no such kind of task")
		}
		if spec.GetCommand() != nil {
			return nil, invalid("%s brings its own command", kind.Name)
		}
		spec.AlwaysOn = spec.AlwaysOn || kind.AlwaysOn
	}
	if spec.Title = strings.TrimSpace(spec.Title); spec.Title == "" {
		spec.Title = titleOf(spec)
	}
	if len(spec.Title) > 200 {
		return nil, invalid("the name is too long")
	}
	if err := s.checkFiles(ctx, spec); err != nil {
		return nil, err
	}
	need := spec.GetNeed()
	if need == nil {
		var err error
		if need, err = s.estimate(ctx, spec); err != nil {
			return nil, err
		}
		spec.Need = need
	}
	if !(need.GetCores() >= 0 && need.GetCores() <= 1<<16) || need.GetMemoryBytes() < 0 || need.GetGpuMemoryBytes() < 0 || need.GetMemoryBytes() > 1<<50 || need.GetGpuMemoryBytes() > 1<<50 ||
		need.GetCores() == 0 && need.GetMemoryBytes() == 0 && need.GetGpuMemoryBytes() == 0 {
		return nil, invalid("say how much memory, processor or graphics memory it needs")
	}
	if spec.AlwaysOn {
		spec.TimeLimit = nil
		if spec.GetRepeat() != nil {
			return nil, invalid("something that runs all the time cannot also repeat")
		}
	} else if expected := need.GetExpected(); expected.AsDuration() <= 0 || expected.AsDuration() > 366*24*time.Hour {
		return nil, invalid("say how long it should take")
	}
	if spec.GetTimeLimit() != nil && spec.GetTimeLimit().AsDuration() <= 0 {
		return nil, invalid("the time limit is not a time")
	}
	if spec.GetWhen().GetStart() == nil {
		spec.When = &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}
	}
	if err := checkWhen(spec.GetWhen()); err != nil {
		return nil, err
	}
	if spec.GetRepeat().GetRule() == 0 {
		spec.Repeat = nil
	} else if _, err := newRule(spec.GetRepeat(), s.now()); err != nil {
		return nil, invalid("%s", err)
	}
	return spec, nil
}

var errNoStart = invalid("say when: now, when it is quiet, or at a time")

func checkWhen(when *tasksv1.When) error {
	switch start := when.GetStart().(type) {
	case *tasksv1.When_Now:
		if start.Now {
			return nil
		}
	case *tasksv1.When_Quiet:
		if start.Quiet {
			return nil
		}
	case *tasksv1.When_At:
		if start.At.IsValid() && start.At.AsTime().Year() >= 2000 {
			return nil
		}
	}
	return errNoStart
}

func titleOf(spec *tasksv1.TaskSpec) string {
	if !typed(spec) {
		kind, _ := kinds.Get(spec.GetKindId())
		return kind.Name
	}
	title := strings.Join(spec.GetCommand().GetArgv(), " ")
	if len(title) > 60 {
		title = strings.ToValidUTF8(title[:57], "") + "..."
	}
	return title
}

// startOf is how the first run starts.
func startOf(when *tasksv1.When, now time.Time) (string, time.Time) {
	now = now.Truncate(time.Second)
	switch start := when.GetStart().(type) {
	case *tasksv1.When_At:
		return string(schedule.StartAt), start.At.AsTime().Truncate(time.Second)
	case *tasksv1.When_Quiet:
		return string(schedule.StartQuiet), now
	}
	return string(schedule.StartNow), now
}

// ---- plan ----

// Plan records a task and sends it. A second send with the same key returns
// the first task.
func (s *Service) Plan(ctx context.Context, who Caller, req *tasksv1.PlanTaskRequest) (*tasksv1.Task, error) {
	key := strings.TrimSpace(req.GetIdempotencyKey())
	if key == "" || len(key) > 200 {
		return nil, invalid("a new task needs a key, so pressing twice makes one task")
	}
	mu := s.lock("plan:" + key)
	mu.Lock()
	defer mu.Unlock()
	defer s.locks.Delete("plan:" + key)
	asked := proto.Clone(req).(*tasksv1.PlanTaskRequest)
	digest := digestOf(asked, who.Who)
	t, err := s.db.taskByKey(ctx, key)
	switch {
	case err == nil && t.Digest != digest:
		return nil, invalid("that key belongs to another task")
	case err == nil && !t.renting():
		return s.Get(ctx, who, t.ID)
	case err != nil && !errors.Is(err, errNotFound):
		return nil, err
	}
	if t == nil {
		spec, err := s.check(ctx, req.GetSpec())
		if err != nil {
			return nil, err
		}
		now := s.now()
		t = &task{ID: newID("task-"), Key: key, Digest: digest, Spec: spec, Who: who.Who, CreatedAt: now}
		if req.GetRentalDigest() != "" {
			return s.planWithRental(ctx, who, t, req.GetComputerId(), req.GetRentalDigest())
		}
	} else {
		return s.planWithRental(ctx, who, t, req.GetComputerId(), req.GetRentalDigest())
	}
	if req.GetComputerId() != "" {
		if t.Place, err = s.place(ctx, who, req.GetComputerId()); err != nil {
			return nil, err
		}
		if err := s.welcome(ctx, who, t.Spec, t.Place); err != nil {
			return nil, err
		}
	}
	return s.begin(ctx, who, t, "")
}

// begin records a task and tries to send it. A computer that refuses it at
// once leaves no task behind: the person is told instead.
func (s *Service) begin(ctx context.Context, who Caller, t *task, drop string) (*tasksv1.Task, error) {
	mu := s.lock(t.ID)
	mu.Lock()
	v := saving{task: t, drop: drop}
	start, round := startOf(t.Spec.GetWhen(), s.now())
	if t.repeats() {
		if t.FirstRound.IsZero() {
			t.FirstRound = round
		}
		if start == string(schedule.StartAt) && round.Before(s.now()) {
			// The clock time was meant, not a day that has passed.
			if rule, err := newRule(t.Spec.GetRepeat(), round); err == nil {
				round = rule.after(s.now())
			}
		}
	}
	var r *run
	if t.Place.ComputerID != "" {
		r = s.newRun(t, nil, start, round)
		v.runs = []*run{r}
	}
	err := s.db.save(ctx, s.now(), v)
	if err == nil && r != nil && t.Place.joined() {
		var refused *Refusal
		if err = s.send(ctx, t, r); errors.As(err, &refused) && t.OperationID == "" {
			err = errors.Join(s.db.save(ctx, s.now(), saving{drop: t.ID}))
			if err == nil {
				err = cannot("%s: %s", t.Place.Name, refused.Detail)
			}
		} else {
			// Anything else is told by the task itself, and tried again.
			err = nil
		}
	}
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	s.soon()
	return s.Get(ctx, who, t.ID)
}

// welcome checks what can be known before anything is recorded.
func (s *Service) welcome(ctx context.Context, who Caller, spec *tasksv1.TaskSpec, p Place) error {
	if who.agent() && !p.Local {
		return denied("agents cannot send tasks to other computers yet")
	}
	if !p.joined() {
		return cannot("%s has not joined yet, so it cannot run tasks", p.Name)
	}
	node, err := s.node(ctx, p)
	if errors.Is(err, errGone) {
		return cannot("%s is no longer connected", p.Name)
	}
	if no := s.allowed(ctx, who.Who, p, 0); no != nil {
		return hears(p, no)
	}
	if err != nil {
		// Unknown is not a no: the task waits here until it answers.
		return nil
	}
	if !node.may(effectOf(spec)) {
		return denied("%s", needsLevel(p, spec))
	}
	return nil
}

func effectOf(spec *tasksv1.TaskSpec) string {
	if typed(spec) {
		return effectTyped
	}
	return effectKind
}

func levelOf(spec *tasksv1.TaskSpec) string {
	if typed(spec) {
		return "full"
	}
	return "operate"
}

func needsLevel(p Place, spec *tasksv1.TaskSpec) string {
	if typed(spec) {
		return p.Name + " only takes typed commands when it is connected with full control"
	}
	return p.Name + " is connected for looking only. Let it run tasks first"
}

func (s *Service) newRun(t *task, previous *run, start string, round time.Time) *run {
	seq := 1
	if previous != nil {
		seq = previous.Seq + 1
	}
	return &run{ID: fmt.Sprintf("%s.%d", t.ID, seq), TaskID: t.ID, Seq: seq, Place: t.Place, Start: start, Round: round, Phase: waiting, CreatedAt: s.now()}
}

// limitOf is how long it may run. On a computer rented for it, a task that
// never ends would use up the rental, so one is always set there.
func limitOf(spec *tasksv1.TaskSpec, rented bool) *durationpb.Duration {
	if spec.GetTimeLimit() != nil || spec.GetAlwaysOn() || !rented {
		return spec.GetTimeLimit()
	}
	return durationpb.New(spec.GetNeed().GetExpected().AsDuration() * 5 / 4)
}

func warn(msg string, err error, args ...any) {
	slog.Warn(msg, append(args, "error", err)...)
}

func notFound() error {
	return connect.NewError(connect.CodeNotFound, errors.New("there is no such task"))
}
