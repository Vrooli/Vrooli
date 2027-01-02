package tasks

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/schedule"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/durationpb"
)

const (
	// listPatience is how long a list waits for every computer together.
	listPatience = 2500 * time.Millisecond
	// silence is how long a list does not ask a computer that just failed to
	// answer. The loop keeps asking.
	silence = 15 * time.Second
	// recentDays is how long finished work stays on a list with no dates.
	recentDays = 7 * 24 * time.Hour
)

type answer struct {
	place Place
	queue *capacityv1.GetCapacityQueueResponse
	err   error
}

// List reads every computer's queue at once and shows what each last said.
// It never asks Compute Manager, which reads this list for its own.
func (s *Service) List(ctx context.Context, who Caller, req *tasksv1.ListTasksRequest) (*tasksv1.ListTasksResponse, error) {
	wait, stop := context.WithTimeout(ctx, listPatience)
	defer stop()
	var rows, theirs []*tasksv1.Task
	var unreadApps []string
	var apps sync.WaitGroup
	apps.Go(func() { theirs, unreadApps = s.elsewhere(wait, who) })
	open, err := s.db.runsWhere(ctx, `phase <> 'settled'`)
	if err != nil {
		return nil, err
	}
	answers, unread := s.ask(wait, open, true)
	ours := map[string]bool{}
	for _, r := range open {
		ours[r.ID] = true
	}
	for _, a := range answers {
		s.take(ctx, a, open)
		rows = append(rows, s.foreign(ctx, a, ours)...)
	}
	apps.Wait()
	rows = append(rows, theirs...)

	list, err := s.db.tasks(ctx)
	if err != nil {
		return nil, err
	}
	runs, err := s.db.recent(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := s.db.finished(ctx)
	if err != nil {
		return nil, err
	}
	silent := silentIn(unread)
	for _, t := range list {
		if hidden(t, runs[t.ID]) {
			continue
		}
		rows = append(rows, s.view(t, runs[t.ID], past(t, counts), silent))
	}
	out := &tasksv1.ListTasksResponse{UnreadApps: unreadApps, ObservedAt: stamp(s.now())}
	for _, p := range unread {
		out.UnreadComputerIds = append(out.UnreadComputerIds, s.computerID(p))
	}
	for _, a := range answers {
		out.ReadComputerIds = append(out.ReadComputerIds, s.computerID(a.place))
	}
	for _, row := range rows {
		if (req.GetComputerId() == "" || row.GetComputerId() == req.GetComputerId()) && s.within(row, req) {
			out.Tasks = append(out.Tasks, row)
		}
	}
	slices.SortStableFunc(out.Tasks, func(a, b *tasksv1.Task) int { return whenOf(a).Compare(whenOf(b)) })
	return out, nil
}

func silentIn(unread []Place) func(Place) bool {
	return func(p Place) bool { return slices.ContainsFunc(unread, p.same) }
}

// hidden is a task that was cancelled before it ever ran, or not made yet.
func hidden(t *task, runs []*run) bool {
	if t.renting() {
		return true
	}
	if !t.Canceled {
		return len(runs) > 0 && first(runs) == nil && t.Place.ComputerID != ""
	}
	return !slices.ContainsFunc(runs, func(r *run) bool { return r.Phase != settled || r.began() })
}

func past(t *task, counts map[string]int32) int32 {
	if t.repeats() {
		return counts["task:"+t.ID]
	}
	return counts["kind:"+t.Spec.GetKindId()]
}

func whenOf(t *tasksv1.Task) time.Time {
	for _, at := range []interface {
		IsValid() bool
		AsTime() time.Time
	}{t.GetStartedAt(), t.GetStartsAt(), t.GetCreatedAt()} {
		if at.IsValid() {
			return at.AsTime()
		}
	}
	return time.Time{}
}

// within keeps what overlaps the asked days. Work with no known end is always
// part of today.
func (s *Service) within(t *tasksv1.Task, req *tasksv1.ListTasksRequest) bool {
	var over time.Time
	if t.GetState() == tasksv1.TaskState_TASK_STATE_DONE || t.GetState() == tasksv1.TaskState_TASK_STATE_FAILED || t.GetState() == tasksv1.TaskState_TASK_STATE_STOPPED {
		over = whenOf(t)
		if t.GetFinishedAt() != nil {
			over = t.GetFinishedAt().AsTime()
		}
	}
	from := s.now().Add(-recentDays)
	if req.GetFrom() != nil {
		from = req.GetFrom().AsTime()
	}
	if !over.IsZero() && over.Before(from) {
		return false
	}
	if req.GetTo() == nil {
		return true
	}
	begins := t.GetStartedAt()
	if begins == nil {
		begins = t.GetStartsAt()
	}
	return begins == nil || begins.AsTime().Before(req.GetTo().AsTime())
}

// Get returns one task as its computer last described it.
func (s *Service) Get(ctx context.Context, _ Caller, id string) (*tasksv1.Task, error) {
	t, runs, err := s.known(ctx, id)
	if err != nil {
		return nil, err
	}
	silent := false
	if r := first(runs); r != nil && r.Phase != settled && t.Place.joined() {
		wait, stop := context.WithTimeout(ctx, listPatience)
		answers, _ := s.ask(wait, []*run{r}, false)
		stop()
		for _, a := range answers {
			s.take(ctx, a, []*run{r})
		}
		silent = len(answers) == 0
		if t, runs, err = s.known(ctx, id); err != nil {
			return nil, err
		}
	}
	counts, err := s.db.finished(ctx)
	if err != nil {
		return nil, err
	}
	return s.view(t, runs, past(t, counts), func(Place) bool { return silent }), nil
}

// ask reads many computers side by side: every one that is joined, or only
// those with a run in open. It returns the answers that came in time, and the
// computers that gave none.
func (s *Service) ask(ctx context.Context, open []*run, all bool) (answers []answer, unread []Place) {
	places := []Place{}
	byPlace := map[int][]string{}
	index := func(p Place) int {
		if i := slices.IndexFunc(places, p.same); i >= 0 {
			return i
		}
		places = append(places, p)
		return len(places) - 1
	}
	nodes, nodesErr := s.fleet.Nodes(ctx)
	if all {
		index(s.here(ctx))
		for _, n := range nodes {
			index(Place{ComputerID: "node:" + n.ID, Name: n.Name, NodeID: n.ID, Local: n.Local})
		}
	}
	for _, r := range open {
		p := r.Place
		if !p.joined() {
			continue
		}
		for _, n := range nodes {
			if !p.Local && slices.Contains(n.Replaces, p.NodeID) {
				p.NodeID = n.ID
			}
		}
		i := index(p)
		byPlace[i] = append(byPlace[i], r.ID)
	}
	replies := make(chan answer, len(places))
	asked := map[int]Place{}
	for i, p := range places {
		if !p.Local {
			n := slices.IndexFunc(nodes, func(n Node) bool { return n.ID == p.NodeID })
			if nodesErr != nil || n < 0 || !nodes[n].Online || !nodes[n].may(effectRead) || all && s.isSilent(p.NodeID) {
				unread = append(unread, p)
				continue
			}
		}
		asked[i] = p
		go func() {
			queue, err := s.read(ctx, p, byPlace[i])
			replies <- answer{p, queue, err}
		}()
	}
	for len(asked) > 0 {
		select {
		case a := <-replies:
			for i, p := range asked {
				if p.same(a.place) {
					delete(asked, i)
				}
			}
			s.heard(a.place, a.err == nil)
			if a.err != nil {
				unread = append(unread, a.place)
				continue
			}
			answers = append(answers, a)
		case <-ctx.Done():
			for _, p := range asked {
				s.heard(p, false)
				unread = append(unread, p)
			}
			return answers, unread
		}
	}
	return answers, unread
}

// replaced says a computer joined again under a new id. Its queue stayed.
func (s *Service) replaced(now, before Place) bool {
	nodes, err := s.fleet.Nodes(context.Background())
	return err == nil && slices.ContainsFunc(nodes, func(n Node) bool { return n.ID == now.NodeID && slices.Contains(n.Replaces, before.NodeID) })
}

func (s *Service) isSilent(nodeID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	since, ok := s.silent[nodeID]
	return ok && time.Since(since) < silence
}

func (s *Service) heard(p Place, answered bool) {
	if p.Local {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if answered {
		delete(s.silent, p.NodeID)
	} else {
		s.silent[p.NodeID] = time.Now()
	}
}

// take records an answer for the runs it is about. A task someone is changing
// right now is skipped: that change records the newer answer itself.
func (s *Service) take(ctx context.Context, a answer, open []*run) {
	for _, known := range open {
		if !known.mayBeThere() || !known.Place.same(a.place) && !s.replaced(a.place, known.Place) {
			continue
		}
		mu := s.lock(known.TaskID)
		if !mu.TryLock() {
			continue
		}
		if err := s.takeOne(ctx, a, known); err != nil {
			warn("a task's state could not be kept", err, "task", known.TaskID)
		}
		mu.Unlock()
	}
}

func (s *Service) takeOne(ctx context.Context, a answer, known *run) error {
	runs, err := s.db.runsWhere(ctx, `id = ? AND phase <> 'settled'`, known.ID)
	if err != nil || len(runs) == 0 || runs[0].Phase != known.Phase {
		// It was sent or ended after this answer was asked for.
		return err
	}
	t, err := s.db.task(ctx, known.TaskID)
	if err != nil {
		return err
	}
	return s.learn(ctx, t, runs[0], a.queue)
}

// foreign shows what else a computer's queue holds: work put there by hand, by
// another app, or by another computer's System Monitor.
func (s *Service) foreign(ctx context.Context, a answer, ours map[string]bool) []*tasksv1.Task {
	var out []*tasksv1.Task
	for _, job := range slices.Concat(a.queue.GetRunning(), a.queue.GetWaiting()) {
		if ours[job.GetId()] {
			continue
		}
		// A run this list did not ask about by id is a task planned a moment
		// ago, and is in the store.
		if id, _, err := s.sentAs(ctx, job.GetId()); err == nil && id != "" {
			continue
		}
		expected := time.Duration(job.GetRunSeconds() * float64(time.Second))
		row := &tasksv1.Task{
			Id: foreignID(a.place, job), OwnerApp: job.GetOwner(), ComputerId: s.computerID(a.place), ComputerName: a.place.Name,
			ObservedAt: stamp(s.now()), State: tasksv1.TaskState_TASK_STATE_PLANNED, Hold: holds[job.GetHold()], HoldDetail: holdDetail(job.GetHold(), job.GetReason()),
			Spec: &tasksv1.TaskSpec{Title: workOf(job), Need: &tasksv1.Need{Cores: float64(job.GetDemand().GetCpuMilli()) / 1000, MemoryBytes: job.GetDemand().GetRamBytes(), GpuMemoryBytes: job.GetDemand().GetVramBytes(), Expected: durationpb.New(expected)}},
		}
		if due := at(job.GetDue()); due.After(s.now()) {
			row.StartsAt = stamp(due)
		}
		if schedule.State(job.GetState()) == schedule.StateRunning {
			row.State, row.Hold, row.HoldDetail = tasksv1.TaskState_TASK_STATE_RUNNING, "", ""
			if began := at(job.GetStartedAt()); !began.IsZero() {
				row.StartedAt, row.EndsAt = stamp(began), stamp(began.Add(expected))
			}
		}
		out = append(out, row)
	}
	return out
}

// foreignID is the id on this list of work that has no task here.
func foreignID(p Place, job *capacityv1.DeferredJob) string {
	return "queue:" + p.NodeID + "/" + job.GetId()
}

// workOf names work that has no task here.
func workOf(job *capacityv1.DeferredJob) string {
	if job.GetSeries() != "" {
		return job.GetSeries()
	}
	return job.GetId()
}

// computerID is Compute Manager's id for a computer. A rented one keeps the id
// of its rental after it joins.
func (s *Service) computerID(p Place) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id := s.computers[p.NodeID]; id != "" && p.NodeID != "" {
		return id
	}
	return p.ComputerID
}
