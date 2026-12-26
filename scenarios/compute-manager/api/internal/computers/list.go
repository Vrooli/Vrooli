package computers

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"sync"
	"time"

	"compute-manager/internal/plain"
	"compute-manager/internal/rental"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	// sourceWait is how long a request waits for each source. They are read at
	// once, so it also bounds the whole list.
	sourceWait = 220 * time.Millisecond
	// A rental that never started stays listed this long.
	neverStartedFor = 24 * time.Hour
	nodePrefix      = "node:"
	rentalPrefix    = "rental:"
	foundPrefix     = "found:"
)

// Names of the sources in a SourceProblem. A provider's own problem carries the
// provider id.
const (
	sourceBridge  = "bridge"
	sourceTasks   = "system-monitor"
	sourceRentals = "rentals"
	sourceScreens = "device-control"
	sourceFound   = "found"
	sourceCosts   = "costs"
)

// Config is everything the read model reads. A nil source has nothing to say.
type Config struct {
	DB        *sql.DB
	Fleet     Fleet
	Readings  Readings
	Rentals   Rentals
	Names     Names
	Found     Found
	Tasks     Tasks
	Screens   Screens
	Watcher   Watcher
	Forgetter Forgetter
	Installer Installer
	// Courier is absent until Bridge can carry a finished program.
	Courier   Courier
	Monitored Monitored
	Apps      Apps
	Costs     Costs
	Links     Links
	// Record notes what a person did here.
	Record func(ctx context.Context, kind, computerID, name string) error
	Now    func() time.Time
	// Wait overrides how long a request waits for each source.
	Wait time.Duration
}

// Service is the list of every computer.
type Service struct {
	Config
	store store

	nodes    latest[[]Node]
	readings latest[map[string]NodeReadings]
	rentals  latest[[]Rental]
	found    latest[foundAnswer]
	tasks    latest[TaskList]
	screens  latest[[]Screen]
	watcher  latest[rental.Watching]
	monitors latest[map[string]bool]
	spend    latest[spent]
	idMu     sync.Mutex
	setupMu  sync.Mutex
}

type spent struct {
	total *sharedv1.Money
	// By computer id.
	rows map[string]*sharedv1.Money
}

type foundAnswer struct {
	servers  []FoundServer
	problems []Problem
}

// New builds the service.
func New(c Config) *Service {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Wait == 0 {
		c.Wait = sourceWait
	}
	return &Service{Config: c, store: store{db: c.DB}}
}

// View is the whole list at one moment.
type View struct {
	Computers  []*computersv1.Computer
	Problems   []Problem
	MonthSoFar *sharedv1.Money
	Ended      int
	ObservedAt time.Time
	JoinURL    string

	ended []*computersv1.Computer
	// keys maps every id a computer is known by to the id it is listed under.
	keys map[string]string
}

// hostID reads "this", System Monitor's name for its own host while it cannot
// ask Bridge, as the control-plane node.
func hostID(id string, nodes []Node) string {
	if id != "this" {
		return id
	}
	for _, n := range nodes {
		if n.ControlPlane {
			return nodePrefix + n.ID
		}
	}
	return id
}

// compare points a computer that says it is an older one at that one. Nothing
// is taken over on its word: while the older one answers, it is another.
func (v *View) compare(rows []*row) {
	for _, r := range rows {
		if r.node == nil || r.node.LooksLike == "" {
			continue
		}
		c, older := v.Find(r.id), v.Find(nodePrefix+r.node.LooksLike)
		if c == nil || older == nil || older == c || older.State != computersv1.ComputerState_COMPUTER_STATE_NOT_ANSWERING {
			continue
		}
		c.LooksLike = &computersv1.LooksLike{ComputerId: older.Id, Name: older.Name, LastSeenAt: older.LastSeenAt}
	}
}

// Find returns a listed or ended computer by any id it is known by.
func (v View) Find(id string) *computersv1.Computer {
	if listed, ok := v.keys[id]; ok {
		id = listed
	}
	for _, list := range [][]*computersv1.Computer{v.Computers, v.ended} {
		for _, c := range list {
			if c.Id == id {
				return c
			}
		}
	}
	return nil
}

// Viewer says who is asking. Looking is true when a person has the screen
// open, which quickens the readings. Commands lets them see what was typed for a
// task that nobody named.
type Viewer struct {
	Owner             string
	Looking, Commands bool
}

type gathered struct {
	nodes    answer[[]Node]
	readings answer[map[string]NodeReadings]
	rentals  answer[[]Rental]
	found    answer[foundAnswer]
	tasks    answer[TaskList]
	screens  answer[[]Screen]
	watcher  answer[rental.Watching]
	monitors answer[map[string]bool]
	spend    answer[spent]
}

func ask[T any](ctx context.Context, s *Service, wg *sync.WaitGroup, into *answer[T], keep *latest[T], read func(context.Context) (T, error)) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		*into = keep.get(ctx, s.Wait, s.Now, read)
	}()
}

func (s *Service) gather(ctx context.Context, looking bool) gathered {
	var g gathered
	var wg sync.WaitGroup
	if s.Fleet != nil {
		ask(ctx, s, &wg, &g.nodes, &s.nodes, s.Fleet.Nodes)
	}
	if s.Readings != nil {
		ask(ctx, s, &wg, &g.readings, &s.readings, func(ctx context.Context) (map[string]NodeReadings, error) {
			return s.Readings.Readings(ctx, nil, true, looking)
		})
	}
	if s.Rentals != nil {
		ask(ctx, s, &wg, &g.rentals, &s.rentals, s.Rentals.Rentals)
	}
	if s.Found != nil {
		ask(ctx, s, &wg, &g.found, &s.found, func(ctx context.Context) (foundAnswer, error) {
			servers, problems, err := s.Found.Found(ctx)
			return foundAnswer{servers, problems}, err
		})
	}
	if s.Tasks != nil {
		ask(ctx, s, &wg, &g.tasks, &s.tasks, s.Tasks.Tasks)
	}
	if s.Monitored != nil {
		ask(ctx, s, &wg, &g.monitors, &s.monitors, s.Monitored.Monitored)
	}
	if s.Screens != nil {
		ask(ctx, s, &wg, &g.screens, &s.screens, s.Screens.Screens)
	}
	if s.Watcher != nil {
		ask(ctx, s, &wg, &g.watcher, &s.watcher, s.Watcher.Watching)
	}
	if s.Costs != nil {
		ask(ctx, s, &wg, &g.spend, &s.spend, func(ctx context.Context) (spent, error) {
			total, rows, err := s.Costs.SoFar(ctx)
			return spent{total, rows}, err
		})
	}
	wg.Wait()
	return g
}

// row is one computer while its facts are being joined.
type row struct {
	rental *Rental
	found  *FoundServer
	node   *Node
	id     string
}

func (r *row) keys() []string {
	var out []string
	if r.rental != nil {
		out = append(out, rentalPrefix+r.rental.ID)
	}
	if r.found != nil {
		out = append(out, foundKey(r.found))
	}
	if r.node != nil {
		out = append(out, nodePrefix+r.node.ID)
	}
	return out
}

func foundKey(f *FoundServer) string { return foundPrefix + f.Provider + "/" + f.ServerID }

// join puts the facts about one computer on one row. A rented computer is
// recognised by Bridge's machine, a found server by its address.
func join(nodes []Node, rentals []Rental, found []FoundServer) []*row {
	byMachine, byAddress, used := map[string]*Node{}, map[string]*Node{}, map[string]bool{}
	for i := range nodes {
		n := &nodes[i]
		if n.MachineID != "" {
			byMachine[n.MachineID] = n
		}
		for _, a := range n.Addresses {
			byAddress[strings.ToLower(a)] = n
		}
	}
	take := func(n *Node) *Node {
		if n == nil || used[n.ID] {
			return nil
		}
		used[n.ID] = true
		return n
	}
	var out []*row
	rented := map[string]bool{}
	for i := range rentals {
		r := &rentals[i]
		entry := &row{rental: r}
		if over(r.State) {
			// An ended rental's address and machine may serve someone else now.
			out = append(out, entry)
			continue
		}
		if r.ServerID != "" {
			rented[r.Provider+"/"+r.ServerID] = true
		}
		if r.MachineID != "" {
			entry.node = take(byMachine[r.MachineID])
		}
		out = append(out, entry)
	}
	for i := range found {
		f := &found[i]
		if rented[f.Provider+"/"+f.ServerID] {
			continue
		}
		entry := &row{found: f}
		if f.Address != "" {
			entry.node = take(byAddress[strings.ToLower(f.Address)])
		}
		out = append(out, entry)
	}
	for i := range nodes {
		if n := take(&nodes[i]); n != nil {
			out = append(out, &row{node: n})
		}
	}
	return out
}

func over(state computersv1.ComputerState) bool {
	return state == computersv1.ComputerState_COMPUTER_STATE_ENDED || state == computersv1.ComputerState_COMPUTER_STATE_NEVER_STARTED
}

// name gives each row the id it is listed under. A rental is always named for
// itself. Anything else keeps the first id it was listed with.
func (s *Service) name(ctx context.Context, rows []*row) error {
	s.idMu.Lock()
	defer s.idMu.Unlock()
	known, err := s.store.ids(ctx)
	if err != nil {
		return err
	}
	taken, changed := map[string]bool{}, map[string]string{}
	for _, r := range rows {
		keys := r.keys()
		r.id = keys[0]
		if r.rental == nil {
			for _, key := range keys {
				if id := known[key]; id != "" && !strings.HasPrefix(id, rentalPrefix) && !taken[id] {
					r.id = id
					break
				}
			}
		}
		taken[r.id] = true
		for _, key := range keys {
			if known[key] != r.id {
				changed[key] = r.id
			}
		}
	}
	return s.store.saveIDs(ctx, changed)
}

// List joins every source. A source that failed or is slow is a problem, and
// what it said last still stands, marked by that problem.
func (s *Service) List(ctx context.Context, viewer Viewer) (View, error) {
	g := s.gather(ctx, viewer.Looking)
	now := s.Now().UTC()
	view := View{ObservedAt: now, keys: map[string]string{}}
	problem := func(source string, goodAt time.Time, err error) {
		if err != nil {
			view.Problems = append(view.Problems, Problem{Source: source, Reason: plain.Of(err, unread), LastGoodAt: goodAt})
		}
	}
	problem(sourceBridge, g.nodes.goodAt, g.nodes.err)
	if g.nodes.err == nil {
		problem(sourceBridge, g.readings.goodAt, g.readings.err)
	}
	problem(sourceRentals, g.rentals.goodAt, g.rentals.err)
	problem(sourceFound, g.found.goodAt, g.found.err)
	view.Problems = append(view.Problems, g.found.value.problems...)
	problem(sourceTasks, g.tasks.goodAt, g.tasks.err)
	problem(sourceScreens, g.screens.goodAt, g.screens.err)
	problem(sourceCosts, g.spend.goodAt, g.spend.err)

	var rentals []Rental
	for _, r := range g.rentals.value {
		if r.Shared || viewer.Owner == "" || r.Owner == viewer.Owner {
			rentals = append(rentals, r)
		}
	}
	rows := join(g.nodes.value, rentals, g.found.value.servers)
	if err := s.name(ctx, rows); err != nil {
		return View{}, err
	}
	preferences, err := s.store.preferences(ctx)
	if err != nil {
		return View{}, err
	}
	idleSince, err := s.store.idle(ctx)
	if err != nil {
		return View{}, err
	}
	setups, err := s.store.setups(ctx)
	if err != nil {
		return View{}, err
	}
	tasks := map[string][]*computersv1.TaskSlice{}
	for _, t := range g.tasks.value.Tasks {
		tasks[hostID(t.ComputerID, g.nodes.value)] = append(tasks[hostID(t.ComputerID, g.nodes.value)], t.seenBy(viewer))
	}
	screens := map[string]string{}
	for _, screen := range g.screens.value {
		screens[screen.HostNodeID] = screen.DeviceID
	}
	// Fresh readings only. An old one is never shown as now.
	var readings map[string]NodeReadings
	if g.readings.err == nil && g.nodes.err == nil {
		readings = g.readings.value
	}
	for _, r := range rows {
		c := s.computer(ctx, r, readings, g.readings.value)
		for _, key := range r.keys() {
			view.keys[key] = r.id
			c.Tasks = append(c.Tasks, tasks[key]...)
		}
		if _, listed := tasks[r.id]; listed && !slices.Contains(r.keys(), r.id) {
			c.Tasks = append(c.Tasks, tasks[r.id]...)
		}
		c.TasksKnown = s.Tasks != nil && g.tasks.err == nil && !slices.ContainsFunc(append(r.keys(), r.id), func(key string) bool {
			return slices.Contains(g.tasks.value.Unread, key)
		})
		p := preferences[r.id]
		if p.Name != "" {
			c.Name = p.Name
		}
		c.Preferences = &computersv1.Preferences{NeverSuggest: p.NeverSuggest, NeverRunTasks: p.NeverRunTasks, AgentsAllowed: p.AgentsAllowed}
		if p.RemoveAfterTasks && c.Leaving == nil {
			c.State = computersv1.ComputerState_COMPUTER_STATE_LEAVING
			c.Leaving = leavingAfter(c.Tasks)
		}
		if r.node != nil && g.monitors.value[r.node.ID] {
			c.HasSystemMonitor = true
		}
		s.describe(ctx, c, setups[r.id])
		if v, ok := idleSince[r.id]; ok && c.TasksKnown && now.Sub(v.ObservedAt) <= idleGap {
			if days := int32(now.Sub(v.Since) / (24 * time.Hour)); days >= 1 {
				c.IdleDays = &days
			}
		}
		if r.node != nil {
			if device := screens[r.node.ID]; device != "" {
				c.ScreenDeviceId = device
				if s.Links != nil {
					c.ScreenUrl = s.Links.Screen(ctx, r.node.ID)
				}
			}
			if r.node.ControlPlane && g.tasks.err == nil && s.Links != nil {
				c.SystemMonitorUrl = s.Links.SystemMonitor(ctx, r.id)
				c.HasSystemMonitor = c.HasSystemMonitor || c.SystemMonitorUrl != ""
			}
		}
		watch := g.watcher.value
		c.IsWatcher = watch.ComputerID != "" && (watch.ComputerID == r.id || slices.Contains(r.keys(), watch.ComputerID))
		if r.rental != nil {
			c.Rental.Watched = r.rental.Watchable && g.watcher.err == nil && watch.Chosen && watch.Awake
		}
		if r.rental != nil {
			c.Rental.MonthSoFar = g.spend.value.rows[rentalPrefix+r.rental.ID]
			switch {
			case r.rental.State == computersv1.ComputerState_COMPUTER_STATE_ENDED:
				view.Ended++
				view.ended = append(view.ended, c)
				continue
			case r.rental.State == computersv1.ComputerState_COMPUTER_STATE_NEVER_STARTED && now.Sub(r.rental.EndedAt) > neverStartedFor:
				view.ended = append(view.ended, c)
				continue
			}
		}
		view.Computers = append(view.Computers, c)
	}
	view.MonthSoFar = g.spend.value.total
	if s.Links != nil {
		view.JoinURL = s.Links.Join(ctx, "")
	}
	view.compare(rows)
	slices.SortStableFunc(view.Computers, func(a, b *computersv1.Computer) int {
		if a.ThisComputer != b.ThisComputer {
			if a.ThisComputer {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name)+"\x00"+a.Id, strings.ToLower(b.Name)+"\x00"+b.Id)
	})
	return view, nil
}

// computer describes one row from its facts. fresh holds readings that may be
// shown as now; held may be older and only tells sizes.
func (s *Service) computer(ctx context.Context, r *row, fresh, held map[string]NodeReadings) *computersv1.Computer {
	c := &computersv1.Computer{Id: r.id, Hardware: &computersv1.Hardware{}, State: computersv1.ComputerState_COMPUTER_STATE_ON}
	h := c.Hardware
	rented := r.rental != nil
	if f := r.found; f != nil {
		c.Name, c.Tenure = f.Name, computersv1.Tenure_TENURE_FOUND
		h.Arch, h.Cores, h.MemoryBytes, h.DiskBytes, h.GpuName, h.GpuMemoryBytes = f.Arch, f.Cores, f.MemoryBytes, f.DiskBytes, f.GPUName, f.GPUMemoryBytes
		terms := &computersv1.RentalTerms{ProviderId: f.Provider, ProviderName: f.ProviderName, Region: f.Region, ProviderUrl: f.ProviderURL}
		if f.Monthly != nil {
			terms.Price = &computersv1.Price{Monthly: f.Monthly, TaxBasis: f.TaxBasis, ObservedAt: stamp(f.ObservedAt)}
		}
		c.Rental = terms
	}
	if rented {
		t := r.rental
		c.Name, c.State, c.Tenure = t.Name, t.State, computersv1.Tenure_TENURE_UNTIL
		if t.Kept {
			c.Tenure = computersv1.Tenure_TENURE_KEPT
		}
		h.Os, h.Arch, h.Cores, h.MemoryBytes, h.DiskBytes, h.GpuName, h.GpuMemoryBytes = t.OS, t.Arch, t.Cores, t.MemoryBytes, t.DiskBytes, t.GPUName, t.GPUMemoryBytes
		c.Rental = &computersv1.RentalTerms{
			RentalId: t.ID, ProviderId: t.Provider, ProviderName: t.ProviderName, Region: t.Region, Payer: t.Payer, Price: t.Price,
			StartsAt: stamp(t.StartsAt), StartedAt: stamp(t.StartedAt), EndsAt: stamp(t.EndsAt), LatestEndAt: stamp(t.LatestEndAt),
			EndsWhenTasksFinish: t.EndsWhenTasksFinish, SoFar: t.SoFar, AtMost: t.AtMost,
			NextBillAt: stamp(t.NextBillAt), ProviderUrl: t.ProviderURL, DeploymentName: t.Deployment, Files: t.Files,
		}
		c.StillCharging, c.MovedToId = t.StillCharging, t.MovedTo
		if t.Leaving != nil {
			c.Leaving = proto.Clone(t.Leaving).(*computersv1.Leaving)
		}
	}
	if n := r.node; n != nil {
		c.NodeId, c.EnrollmentGeneration, c.GrantLevel = n.ID, n.EnrollmentGeneration, grantLevel(n.Scopes, n.OwnLimit)
		c.OwnLimit = n.OwnLimit
		c.ThisComputer, c.LastSeenAt = n.ControlPlane, stamp(n.LastSeenAt)
		if c.Name == "" {
			c.Name = n.Name
		}
		if r.found == nil && !rented {
			c.Tenure = computersv1.Tenure_TENURE_OWNED
		}
		h.Os = n.OS
		if h.Arch == "" {
			h.Arch = n.Arch
		}
		// The control plane answers by being here.
		if !n.Online && !n.ControlPlane && c.State == computersv1.ComputerState_COMPUTER_STATE_ON {
			c.State = computersv1.ComputerState_COMPUTER_STATE_NOT_ANSWERING
		}
		if now := fresh[n.ID]; now.Current && len(now.History) > 0 && c.State != computersv1.ComputerState_COMPUTER_STATE_NOT_ANSWERING {
			c.Reading = now.History[len(now.History)-1].Moment
		}
		if history := held[n.ID].History; len(history) > 0 {
			measured := history[len(history)-1]
			h.Cores, h.MemoryBytes, h.DiskBytes = or(measured.Cores, h.Cores), or(measured.Memory, h.MemoryBytes), or(measured.Disk, h.DiskBytes)
			h.GpuName, h.GpuMemoryBytes = or(measured.GPUName, h.GpuName), or(measured.GPU, h.GpuMemoryBytes)
		}
	}
	if c.Name == "" {
		c.Name = c.Id
	}
	h.Picture = picture(h, r)
	return c
}

func or[T comparable](measured, listed T) T {
	var zero T
	if measured == zero {
		return listed
	}
	return measured
}

func stamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// grantLevel sums up what we may do on a node: what Bridge allows, and no more
// than the computer's own limit.
func grantLevel(scopes []string, ownLimit string) string {
	level := scopesLevel(scopes)
	switch {
	case level == "none" || ownLimit == "":
		return level
	case ownLimit == "operate" && level == "full":
		return "operate"
	case ownLimit == "operate":
		return level
	}
	return "read"
}

func scopesLevel(scopes []string) string {
	level := "none"
	for _, scope := range scopes {
		switch {
		case scope == "*" || strings.HasSuffix(scope, ":destructive"):
			return "full"
		case strings.HasSuffix(scope, ":write") || strings.HasSuffix(scope, ":*"):
			level = "operate"
		case level == "none":
			level = "read"
		}
	}
	return level
}

// picture picks the drawing that suits the hardware.
func picture(h *computersv1.Hardware, r *row) string {
	name := ""
	if r.node != nil {
		name = strings.ToLower(r.node.Name)
	}
	remote := r.rental != nil || r.found != nil
	switch {
	case remote && strings.Contains(h.GpuName, "×"):
		return "quad"
	case h.GpuName != "" && remote:
		return "gpu"
	case remote && h.Cores >= 32:
		return "rack"
	case remote:
		return "blade"
	case strings.Contains(name, "book") || strings.Contains(name, "laptop"):
		return "laptop"
	case h.Os == "darwin" || strings.Contains(name, "mini"):
		return "mini"
	}
	return "tower"
}

// running are the tasks a computer must see through before it can leave.
func running(tasks []*computersv1.TaskSlice) []*computersv1.TaskSlice {
	var out []*computersv1.TaskSlice
	for _, t := range tasks {
		if t.State == "running" || t.State == "always_on" {
			out = append(out, t)
		}
	}
	return out
}

// leavingAfter says what a computer marked for removal still waits for. The
// time is left out unless every one of those tasks has one.
func leavingAfter(tasks []*computersv1.TaskSlice) *computersv1.Leaving {
	out := &computersv1.Leaving{How: "remove"}
	known := true
	for _, t := range running(tasks) {
		out.WaitsFor = append(out.WaitsFor, t.Title)
		switch {
		case t.EndsAt == nil:
			known = false
		case out.AboutAt == nil || t.EndsAt.AsTime().After(out.AboutAt.AsTime()):
			out.AboutAt = t.EndsAt
		}
	}
	if !known {
		out.AboutAt = nil
	}
	return out
}

// unfinished names the tasks that still need their computer.
func unfinished(tasks []*computersv1.TaskSlice) []string {
	var out []string
	for _, t := range tasks {
		switch t.State {
		case "done", "failed", "stopped":
		default:
			out = append(out, t.Title)
		}
	}
	return out
}
