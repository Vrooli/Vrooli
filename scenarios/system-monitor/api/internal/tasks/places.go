package tasks

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/kernel"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	placesPatience = 8 * time.Second
	// foresight is how far ahead a computer can say when it has room.
	foresight = 24 * time.Hour
)

// Places says where a task can run and from when, or what stands in the way.
// People ask while they are still choosing, so the task may be unfinished.
func (s *Service) Places(ctx context.Context, who Caller, req *tasksv1.FindPlacesRequest) ([]*tasksv1.Placement, error) {
	spec, err := s.outline(ctx, req.GetSpec())
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithTimeout(ctx, placesPatience)
	defer stop()
	computers := s.candidates(ctx, who)
	if leaving := req.GetLeavingComputerId(); leaving != "" {
		computers = slices.DeleteFunc(computers, func(c *computersv1.Computer) bool { return c.GetId() == leaving })
	}
	placements := make([]*tasksv1.Placement, len(computers))
	var offers []*tasksv1.Placement
	var wg sync.WaitGroup
	for i, c := range computers {
		wg.Go(func() { placements[i] = s.placement(ctx, who, spec, c) })
	}
	if req.GetIncludeOffers() && !who.agent() && s.compute != nil {
		wg.Go(func() { offers = s.offers(ctx, who, spec, req.GetTaskId()) })
	}
	wg.Wait()
	owned := map[string]bool{}
	never := map[string]bool{}
	for _, c := range computers {
		owned[c.GetId()] = c.GetTenure() == computersv1.Tenure_TENURE_OWNED
		never[c.GetId()] = c.GetPreferences().GetNeverSuggest()
	}
	rank(placements, offers, owned, never)
	return append(placements, offers...), nil
}

// candidates are the computers to ask. Without Compute Manager nobody knows
// what a person said about the others or when they end, so only this one can
// be offered.
func (s *Service) candidates(ctx context.Context, who Caller) []*computersv1.Computer {
	if s.compute != nil && !who.agent() {
		if list, err := s.compute.Computers(ctx, who); err == nil {
			return slices.DeleteFunc(slices.Clone(list), func(c *computersv1.Computer) bool {
				switch c.GetState() {
				case computersv1.ComputerState_COMPUTER_STATE_ENDED, computersv1.ComputerState_COMPUTER_STATE_ENDING, computersv1.ComputerState_COMPUTER_STATE_STILL_CHARGING,
					computersv1.ComputerState_COMPUTER_STATE_PARKING, computersv1.ComputerState_COMPUTER_STATE_PARKED, computersv1.ComputerState_COMPUTER_STATE_NEVER_STARTED:
					return true
				}
				return c.GetTenure() == computersv1.Tenure_TENURE_FOUND
			})
		}
	}
	here := s.here(ctx)
	out := []*computersv1.Computer{{Id: here.ComputerID, Name: here.Name, NodeId: here.NodeID, ThisComputer: true, HasSystemMonitor: true, Tenure: computersv1.Tenure_TENURE_OWNED}}
	nodes, _ := s.fleet.Nodes(ctx)
	for _, n := range nodes {
		if !n.Local {
			out = append(out, &computersv1.Computer{Id: "node:" + n.ID, Name: n.Name, NodeId: n.ID})
		}
	}
	return out
}

func (s *Service) placement(ctx context.Context, who Caller, spec *tasksv1.TaskSpec, c *computersv1.Computer) *tasksv1.Placement {
	out := &tasksv1.Placement{Id: c.GetId(), ComputerName: c.GetName()}
	short := func(kind, detail string) *tasksv1.Placement {
		out.Short = append(out.Short, &tasksv1.Shortage{Kind: kind, Detail: detail})
		return out
	}
	p := Place{ComputerID: c.GetId(), Name: c.GetName(), NodeID: c.GetNodeId(), Local: c.GetThisComputer()}
	switch {
	case who.agent() && !p.Local:
		return short("agents", "")
	case c.GetTenure() == computersv1.Tenure_TENURE_UNSPECIFIED:
		return short("unknown", "Compute Manager is not answering")
	case !p.Local && c.GetPreferences().GetNeverRunTasks():
		return short("set_to_never", "")
	case who.agent() && !p.Local && !c.GetPreferences().GetAgentsAllowed():
		return short("agents", "")
	case c.GetLeaving() != nil:
		return short("leaving", c.GetLeaving().GetHow())
	case !p.joined():
		return short("joined", "")
	}
	node, err := s.node(ctx, p)
	switch {
	case errors.Is(err, errGone):
		return short("joined", "")
	case err != nil || !node.Online:
		out.Short = append(out.Short, &tasksv1.Shortage{Kind: "answering", At: c.GetLastSeenAt()})
		return out
	case !node.may(effectOf(spec)):
		return short("permission", levelOf(spec))
	case !p.Local && !c.GetHasSystemMonitor() && !s.answers(ctx, p):
		return short("program", "System Monitor")
	}
	if missing := s.missing(ctx, p, spec); missing != nil {
		out.Short = append(out.Short, missing)
		return out
	}
	s.fit(ctx, p, spec, out)
	if !out.Fits {
		return out
	}
	s.checkEnd(spec, c, out)
	return out
}

// answers asks a computer itself for its queue. Compute Manager may not have
// heard yet that System Monitor runs there.
func (s *Service) answers(ctx context.Context, p Place) bool {
	_, err := s.read(ctx, p, nil)
	return err == nil
}

// missing says what a computer lacks to run this kind, or nil.
func (s *Service) missing(ctx context.Context, p Place, spec *tasksv1.TaskSpec) *tasksv1.Shortage {
	if typed(spec) {
		return nil
	}
	listed, err := s.Kinds(ctx)
	if !p.Local {
		reply := &tasksv1.ListKindsResponse{}
		err = s.fleet.Call(ctx, p.NodeID, tasks_v1connect.TaskServiceListKindsProcedure, &tasksv1.ListKindsRequest{}, reply)
		listed = reply.GetKinds()
	}
	if err != nil {
		return &tasksv1.Shortage{Kind: "unknown", Detail: "it did not say what is installed there"}
	}
	i := slices.IndexFunc(listed, func(k *tasksv1.TaskKind) bool { return k.GetId() == spec.GetKindId() })
	if i < 0 {
		return &tasksv1.Shortage{Kind: "program", Detail: "a newer System Monitor"}
	}
	if listed[i].GetInstall() != "" {
		return &tasksv1.Shortage{Kind: "program", Detail: listed[i].GetInstall()}
	}
	for _, input := range listed[i].GetInputs() {
		value := spec.GetInputs()[input.GetId()]
		if input.GetType() == "choice" && value != "" && !slices.ContainsFunc(input.GetChoices(), func(c *tasksv1.KindChoice) bool { return c.GetId() == value }) {
			return &tasksv1.Shortage{Kind: "choice", Detail: value}
		}
	}
	return nil
}

// fit asks a computer for the first start with room.
func (s *Service) fit(ctx context.Context, p Place, spec *tasksv1.TaskSpec, out *tasksv1.Placement) {
	need, long := spec.GetNeed(), takes(spec, false)
	if spec.GetAlwaysOn() {
		long = foresight
	}
	ask := &capacityv1.CheckJobFitRequest{
		CpuMillis: int32(min(need.GetCores()*1000, math.MaxInt32)), MemoryMib: mebibytes(need.GetMemoryBytes()), GpuMemoryMib: mebibytes(need.GetGpuMemoryBytes()),
		DurationMinutes: int32(min(max(math.Ceil(long.Minutes()), 1), foresight.Minutes())),
	}
	reply := &capacityv1.CheckJobFitResponse{}
	if err := s.fleet.Call(ctx, target(p), capacityconnect.CapacityServiceCheckJobFitProcedure, ask, reply); err != nil {
		out.Short = append(out.Short, &tasksv1.Shortage{Kind: "unknown", Detail: "it did not say how much room it has"})
		return
	}
	answered, full, roomNow := map[string]bool{}, []*tasksv1.Shortage(nil), true
	for _, d := range reply.GetDecisions() {
		answered[d.GetResourceKind()] = d.GetVerdict() != ""
		if d.GetVerdict() == "grant" {
			// The queue there starts work on a grant. A warning only says how the
			// room was measured, on a Mac for example from its load.
			continue
		}
		roomNow = false
		kind := map[string]string{"cpu": "cores", "ram": "memory", "vram": "gpu_memory"}[d.GetResourceKind()]
		unit := 1.0
		if kind == "cores" {
			unit = 1000
		}
		switch {
		case d.Total == nil || d.Free == nil || d.GetRefusal() == string(kernel.Unsensed):
			out.Short = append(out.Short, &tasksv1.Shortage{Kind: "unknown", Detail: kind})
		case d.GetTotal() == 0:
			out.Short = append(out.Short, &tasksv1.Shortage{Kind: "graphics_card", Needs: float64(d.GetNeeds())})
		case d.GetNeeds() > d.GetTotal():
			out.Short = append(out.Short, &tasksv1.Shortage{Kind: kind, Needs: float64(d.GetNeeds()) / unit, Has: float64(d.GetTotal()) / unit})
		case d.GetNeeds() <= d.GetFree() && d.GetRefusal() == string(kernel.Pressured):
			// Enough is free, but programs there are held up waiting for memory.
			full = append(full, &tasksv1.Shortage{Kind: "memory_pressure"})
		case d.GetNeeds() <= d.GetFree():
			out.Short = append(out.Short, &tasksv1.Shortage{Kind: "unknown", Detail: kind})
		default:
			full = append(full, &tasksv1.Shortage{Kind: kind, Needs: float64(d.GetNeeds()) / unit, Has: float64(d.GetFree()) / unit})
		}
	}
	for pool, asked := range map[string]bool{"cpu": ask.CpuMillis > 0, "ram": ask.MemoryMib > 0, "vram": ask.GpuMemoryMib > 0} {
		if _, ok := answered[pool]; asked && !ok {
			out.Short = append(out.Short, &tasksv1.Shortage{Kind: "unknown", Detail: pool})
		}
	}
	if len(out.Short) > 0 {
		return
	}
	now := s.now()
	_, from := startOf(spec.GetWhen(), now)
	from = latest(from, now)
	start := time.Time{}
	switch {
	case from.Sub(now) >= foresight:
		// Nobody can see that far. It is big enough, and it waits for room.
		start = from
	case roomNow && !from.After(now):
		start = now
	default:
		for _, w := range reply.GetWindows() {
			begins, ends := at(w.GetStart()), at(w.GetEnd())
			if w.GetOutlook() == "room" && !begins.IsZero() && ends.After(from) && !ends.Before(latest(begins, from).Add(min(long, ends.Sub(begins)))) {
				start = latest(begins, from)
				break
			}
		}
	}
	if start.IsZero() {
		if out.Short = full; len(full) == 0 {
			// There is room now, but not at the time that was asked for, or
			// nobody can say.
			out.Short = []*tasksv1.Shortage{{Kind: "unknown", Detail: "whether it has room then", At: stamp(from)}}
		}
		return
	}
	out.Fits, out.StartsAt = true, stamp(start)
	if !spec.GetAlwaysOn() {
		out.EndsAt = stamp(start.Add(need.GetExpected().AsDuration()))
	}
}

func mebibytes(bytes int64) int32 {
	const mib = 1 << 20
	return int32(min((bytes+mib-1)/mib, math.MaxInt32))
}

// checkEnd compares a start with when a rented computer ends.
func (s *Service) checkEnd(spec *tasksv1.TaskSpec, c *computersv1.Computer, out *tasksv1.Placement) {
	end := endOf(c)
	if end.IsZero() {
		return
	}
	if spec.GetRepeat() != nil {
		out.Fits = false
		out.Short = append(out.Short, &tasksv1.Shortage{Kind: "ends_and_repeats", At: stamp(end)})
		return
	}
	if spec.GetAlwaysOn() {
		out.Fits = false
		out.Short = append(out.Short, &tasksv1.Shortage{Kind: "ends_first", At: stamp(end)})
		return
	}
	if change := longer(c, out.StartsAt.AsTime().Add(takes(spec, true))); change != nil {
		out.Short = append(out.Short, &tasksv1.Shortage{Kind: "ends_first", At: stamp(end)})
		out.RentalChange = change
	}
}

// offers are computers to rent, each with the change to review for it.
func (s *Service) offers(ctx context.Context, who Caller, spec *tasksv1.TaskSpec, taskID string) []*tasksv1.Placement {
	need := spec.GetNeed()
	if taskID == "" {
		// The rental ends with this task, so the task has its name before
		// either exists.
		taskID = newID("task-")
	}
	now := s.now()
	_, from := startOf(spec.GetWhen(), now)
	var rounds []*timestamppb.Timestamp
	if spec.GetRepeat() != nil {
		if rule, err := newRule(spec.GetRepeat(), from); err == nil {
			if from.Before(now.Truncate(time.Second)) {
				// The clock time was meant, not a day that has passed.
				from = rule.after(now)
			}
			rounds = rule.between(from.Add(time.Second), monthEnd(from))
		}
	}
	// What is asked here is what will be reviewed, so that both name one price.
	req := &rentalv1.ListOffersRequest{
		Need: &rentalv1.Need{Cores: need.GetCores(), MemoryBytes: need.GetMemoryBytes(), GpuMemoryBytes: need.GetGpuMemoryBytes()},
		Keep: spec.GetAlwaysOn(), IncludeUnconnected: true,
	}
	if !req.Keep {
		req.ForTasks = &rentalv1.ForTasks{TaskIds: []string{taskID}, Expected: need.GetExpected(), AtMost: durationpb.New(takes(spec, true)), Repeats: spec.GetRepeat() != nil}
	}
	if from.After(now.Add(time.Minute)) {
		req.StartAt = stamp(from)
	}
	list, err := s.compute.Offers(ctx, who, req)
	if err != nil {
		return []*tasksv1.Placement{{ComputerName: "Rented computers", Short: []*tasksv1.Shortage{{Kind: "unknown", Detail: "Compute Manager is not answering"}}}}
	}
	var out []*tasksv1.Placement
	for _, offer := range list {
		rent := &rentalv1.Rent{OfferId: offer.GetId(), Name: spec.GetTitle(), Rounds: rounds, StartAt: req.StartAt, Term: &rentalv1.Rent_Keep{Keep: true}}
		if !req.Keep {
			rent.Term = &rentalv1.Rent_ForTasks{ForTasks: req.ForTasks}
		}
		p := &tasksv1.Placement{
			Id: offer.GetId(), ComputerName: offer.GetName(), Offer: offer, About: offer.GetAbout(), AtMost: offer.GetAtMost(),
			Fits:         offer.GetGate() == rentalv1.Gate_GATE_UNSPECIFIED && offer.GetStock() != rentalv1.Stock_STOCK_SOLD_OUT,
			RentalChange: &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: rent}},
			// The computer is started early enough for a later task to be on time.
			StartsAt: stamp(latest(from, now.Add(offer.GetUsuallyReadyIn().AsDuration()))),
		}
		if !spec.GetAlwaysOn() {
			p.EndsAt = stamp(p.StartsAt.AsTime().Add(need.GetExpected().AsDuration()))
		}
		out = append(out, p)
	}
	return out
}

// rank marks the cheapest, the soonest and the one to choose. Paying is never
// suggested while something free works.
func rank(computers, offers []*tasksv1.Placement, owned, never map[string]bool) {
	soonest := func(list []*tasksv1.Placement) *tasksv1.Placement {
		var best *tasksv1.Placement
		for _, p := range list {
			if p.GetFits() && (best == nil || starts(p).Before(starts(best))) {
				best = p
			}
		}
		return best
	}
	var free, wanted, mine []*tasksv1.Placement
	for _, p := range computers {
		if !p.GetFits() || p.GetRentalChange() != nil {
			continue
		}
		p.About, p.AtMost = &sharedv1.Money{}, &sharedv1.Money{}
		free = append(free, p)
		if !never[p.GetId()] {
			wanted = append(wanted, p)
			if owned[p.GetId()] {
				mine = append(mine, p)
			}
		}
	}
	if p := soonest(slices.Concat(computers, offers)); p != nil {
		p.Soonest = true
	}
	// Offers come cheapest first from the app that knows the exchange rates.
	paid := slices.IndexFunc(offers, func(p *tasksv1.Placement) bool { return p.GetFits() })
	switch {
	case len(free) > 0:
		soonest(free).Cheapest = true
	case paid >= 0:
		offers[paid].Cheapest = true
	}
	switch {
	case len(mine) > 0:
		soonest(mine).Suggested = true
	case len(wanted) > 0:
		soonest(wanted).Suggested = true
	case len(free) == 0 && paid >= 0:
		offers[paid].Suggested = true
	}
}

func starts(p *tasksv1.Placement) time.Time {
	if p.GetStartsAt() == nil {
		return time.Time{}
	}
	return p.GetStartsAt().AsTime()
}
