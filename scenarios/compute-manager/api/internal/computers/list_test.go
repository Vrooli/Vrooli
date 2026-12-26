package computers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"compute-manager/internal/rental"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	_ "modernc.org/sqlite"
)

var at = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

// world is every source, each of which a test can fill or break.
type world struct {
	nodes     []Node
	readings  map[string]NodeReadings
	rentals   []Rental
	found     []FoundServer
	tasks     TaskList
	screens   []Screen
	forgotten []string
	fleetErr  error
	taskErr   error
	// hang names sources that never answer.
	hang map[string]bool
}

func (w *world) stuck(ctx context.Context, source string) {
	if w.hang[source] {
		<-ctx.Done()
	}
}

func (w *world) Nodes(ctx context.Context) ([]Node, error) {
	w.stuck(ctx, "bridge")
	return w.nodes, w.fleetErr
}
func (w *world) Readings(context.Context, []string, bool, bool) (map[string]NodeReadings, error) {
	return w.readings, w.fleetErr
}
func (w *world) Rentals(context.Context) ([]Rental, error) { return w.rentals, nil }
func (w *world) Rename(_ context.Context, id, name string) error {
	for i := range w.rentals {
		if w.rentals[i].ID == id {
			w.rentals[i].Name = name
		}
	}
	return nil
}
func (w *world) Found(context.Context) ([]FoundServer, []Problem, error) {
	return w.found, nil, nil
}
func (w *world) Tasks(ctx context.Context) (TaskList, error) {
	w.stuck(ctx, "tasks")
	return w.tasks, w.taskErr
}
func (w *world) Screens(ctx context.Context) ([]Screen, error) {
	w.stuck(ctx, "screens")
	return w.screens, nil
}
func (w *world) Watching(context.Context) (rental.Watching, error) { return rental.Watching{}, nil }
func (w *world) Forget(_ context.Context, id string) error {
	w.forgotten = append(w.forgotten, id)
	return nil
}

func newService(t testing.TB, w *world) *Service {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	now := at
	return New(Config{DB: db, Fleet: w, Readings: w, Rentals: w, Found: w, Tasks: w, Names: w, Screens: w, Watcher: w, Forgetter: w, Now: func() time.Time { return now }, Wait: 100 * time.Millisecond})
}

func list(t *testing.T, s *Service) View {
	t.Helper()
	view, err := s.List(context.Background(), Viewer{})
	require.NoError(t, err)
	return view
}

func ids(v View) []string {
	var out []string
	for _, c := range v.Computers {
		out = append(out, c.Id)
	}
	return out
}

func rented(id, machine string, state computersv1.ComputerState) Rental {
	return Rental{ID: id, Name: id, State: state, MachineID: machine, Provider: "hetzner", ServerID: "s-" + id}
}

func TestARentalThatJoinsBridgeStaysTheSameRow(t *testing.T) {
	w := &world{rentals: []Rental{rented("r1", "m1", computersv1.ComputerState_COMPUTER_STATE_STARTING)}}
	s := newService(t, w)
	assert.Equal(t, []string{"rental:r1"}, ids(list(t, s)))

	w.nodes = []Node{{ID: "n1", Name: "vm", MachineID: "m1", Online: true}}
	w.rentals[0].State = computersv1.ComputerState_COMPUTER_STATE_ON
	s.nodes.drop(func([]Node) []Node { return nil })
	view := list(t, s)
	require.Equal(t, []string{"rental:r1"}, ids(view))
	assert.Equal(t, "n1", view.Computers[0].NodeId)
	assert.Equal(t, computersv1.Tenure_TENURE_UNTIL, view.Computers[0].Tenure)
}

func TestAFoundServerThatJoinedIsNeverShownTwiceAndKeepsItsID(t *testing.T) { // [REQ:COMPUTEM-P1-001]
	w := &world{found: []FoundServer{{Provider: "hetzner", ServerID: "7", Name: "web", Address: "203.0.113.7"}}}
	s := newService(t, w)
	assert.Equal(t, []string{"found:hetzner/7"}, ids(list(t, s)))

	w.nodes = []Node{{ID: "n7", Name: "web", Addresses: []string{"203.0.113.7"}, Online: true}}
	view := list(t, s)
	require.Equal(t, []string{"found:hetzner/7"}, ids(view))
	assert.Equal(t, "n7", view.Computers[0].NodeId)
	assert.Equal(t, computersv1.Tenure_TENURE_FOUND, view.Computers[0].Tenure)

	// The provider is disconnected. The computer is still the same one.
	w.found = nil
	view = list(t, s)
	require.Equal(t, []string{"found:hetzner/7"}, ids(view))
	assert.Equal(t, computersv1.Tenure_TENURE_OWNED, view.Computers[0].Tenure)
}

func TestAnOwnedComputerKeepsItsIDWhenItsAccountIsConnectedLater(t *testing.T) {
	w := &world{nodes: []Node{{ID: "n7", Name: "web", Addresses: []string{"203.0.113.7"}, Online: true}}}
	s := newService(t, w)
	assert.Equal(t, []string{"node:n7"}, ids(list(t, s)))
	w.found = []FoundServer{{Provider: "hetzner", ServerID: "7", Address: "203.0.113.7"}}
	view := list(t, s)
	require.Equal(t, []string{"node:n7"}, ids(view))
	assert.NotNil(t, view.Find("found:hetzner/7"))
}

func TestAnEndedRentalNeverTakesALiveComputer(t *testing.T) {
	w := &world{
		nodes:   []Node{{ID: "n1", Name: "box", MachineID: "m1", Online: true}},
		rentals: []Rental{rented("old", "m1", computersv1.ComputerState_COMPUTER_STATE_ENDED)},
	}
	view := list(t, newService(t, w))
	assert.Equal(t, []string{"node:n1"}, ids(view))
	assert.Equal(t, 1, view.Ended)
	require.NotNil(t, view.Find("rental:old"))
}

func TestRevokedAndReplacedNodesAreNotListed(t *testing.T) {
	nodes := nodesFrom([]*registryv1.Node{
		{Id: "gone", Status: registryv1.NodeStatus_NODE_STATUS_REVOKED},
		{Id: "earlier"},
		{Id: "now"},
	}, []*machinesv1.Machine{{Id: "m", NodeLineage: []*machinesv1.NodeLineage{{NodeId: "earlier"}, {NodeId: "now", Current: true}}}})
	require.Len(t, nodes, 1)
	assert.Equal(t, "now", nodes[0].ID)
}

func TestAReadingIsShownOnlyWhileItIsCurrentAndNeverAsZero(t *testing.T) { // [REQ:COMPUTEM-P1-001]
	cpu := 12.5
	moment := &computersv1.Reading{CpuPercent: &cpu}
	w := &world{
		nodes:    []Node{{ID: "n1", Name: "box", Online: true}},
		readings: map[string]NodeReadings{"n1": {Current: true, History: []Reading{{Moment: moment, Cores: 8, Memory: 16 << 30}}}},
	}
	s := newService(t, w)
	c := list(t, s).Computers[0]
	require.NotNil(t, c.Reading)
	assert.Nil(t, c.Reading.MemoryUsedBytes)
	assert.EqualValues(t, 8, c.Hardware.Cores)

	w.readings = map[string]NodeReadings{"n1": {History: []Reading{{Moment: moment, Cores: 8}}}}
	c = list(t, s).Computers[0]
	assert.Nil(t, c.Reading)
	assert.EqualValues(t, 8, c.Hardware.Cores)
}

func TestAFailedSourceIsSaidAndItsRowsStay(t *testing.T) { // [REQ:COMPUTEM-P1-001]
	w := &world{nodes: []Node{{ID: "n1", Name: "box", Online: true}}, tasks: TaskList{Tasks: []Task{{ComputerID: "node:n1", Slice: &computersv1.TaskSlice{Id: "t", State: "planned"}}}}}
	s := newService(t, w)
	first := list(t, s)
	assert.Empty(t, first.Problems)
	assert.True(t, first.Computers[0].TasksKnown)

	w.fleetErr, w.taskErr = errors.New("is not answering"), errors.New("is not answering")
	view := list(t, s)
	require.Equal(t, []string{"node:n1"}, ids(view))
	assert.False(t, view.Computers[0].TasksKnown)
	assert.Len(t, view.Computers[0].Tasks, 1, "what was last said still stands")
	sources := map[string]bool{}
	for _, p := range view.Problems {
		sources[p.Source] = true
		assert.Equal(t, at, p.LastGoodAt)
	}
	assert.Equal(t, map[string]bool{"bridge": true, "system-monitor": true}, sources)
}

// A source that always takes longer than a request waits is not a fault while
// its answers keep coming.
func TestASlowSourceWithARecentAnswerIsNotAProblem(t *testing.T) {
	w := &world{nodes: []Node{{ID: "n1", Name: "box", Online: true}}, screens: []Screen{{DeviceID: "d", HostNodeID: "n1"}}}
	s := newService(t, w)
	now := at
	s.Now = func() time.Time { return now }
	list(t, s)
	w.hang = map[string]bool{"screens": true}
	view := list(t, s)
	assert.Empty(t, view.Problems)
	assert.Equal(t, "d", view.Computers[0].ScreenDeviceId)

	now = now.Add(time.Minute)
	require.Len(t, list(t, s).Problems, 1)
}

func TestAComputerWhoseQueueDidNotAnswerHasUnknownTasks(t *testing.T) { // [REQ:COMPUTEM-P1-002]
	w := &world{nodes: []Node{{ID: "n1", Name: "a", Online: true}, {ID: "n2", Name: "b", Online: true}}, tasks: TaskList{Unread: []string{"node:n2"}}}
	view := list(t, newService(t, w))
	assert.True(t, view.Computers[0].TasksKnown)
	assert.False(t, view.Computers[1].TasksKnown)
}

func TestPreferencesAreKeptAndAgentsAreOffUntilAllowed(t *testing.T) {
	w := &world{nodes: []Node{{ID: "n1", Name: "box", Online: true}}}
	s := newService(t, w)
	assert.False(t, list(t, s).Computers[0].Preferences.AgentsAllowed)
	name, yes := "Studio PC", true
	updated, err := s.Update(context.Background(), Viewer{}, "node:n1", Change{Name: &name, AgentsAllowed: &yes, NeverSuggest: &yes})
	require.NoError(t, err)
	assert.Equal(t, "Studio PC", updated.Name)
	assert.True(t, updated.Preferences.AgentsAllowed)
	assert.True(t, updated.Preferences.NeverSuggest)
	assert.False(t, updated.Preferences.NeverRunTasks)
}

func TestATypedCommandIsOnlyShownToWhoMaySeeIt(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	const typed = "backup --password swordfish"
	s := newService(t, &world{
		nodes: []Node{{ID: "n1", Name: "box", Online: true}},
		tasks: TaskList{Tasks: []Task{{ComputerID: "node:n1", Slice: &computersv1.TaskSlice{Id: "t1", Title: "A task", State: "running"}, Command: typed}}},
	})
	yes := true
	_, err := s.Update(context.Background(), Viewer{}, "node:n1", Change{RemoveAfterTasks: &yes})
	require.NoError(t, err)
	for _, c := range []struct {
		viewer Viewer
		want   string
	}{{Viewer{Commands: true}, typed}, {Viewer{}, "A task"}} {
		view, err := s.List(context.Background(), c.viewer)
		require.NoError(t, err)
		assert.Equal(t, c.want, view.Computers[0].Tasks[0].Title)
		assert.Equal(t, []string{c.want}, view.Computers[0].Leaving.WaitsFor)
	}
}

func TestRemoveForgetsOnlyAnOwnedComputerWithNothingOnIt(t *testing.T) {
	w := &world{
		nodes:   []Node{{ID: "here", Name: "here", ControlPlane: true}, {ID: "n1", Name: "box", Online: true}},
		rentals: []Rental{rented("r1", "", computersv1.ComputerState_COMPUTER_STATE_ON)},
		tasks:   TaskList{Tasks: []Task{{ComputerID: "node:n1", Slice: &computersv1.TaskSlice{Title: "Nightly backup", State: "planned"}}}},
	}
	s := newService(t, w)
	assert.ErrorIs(t, s.Remove(context.Background(), Viewer{}, "rental:r1"), ErrNotOwned)
	assert.ErrorIs(t, s.Remove(context.Background(), Viewer{}, "node:here"), ErrThisOne)
	var busy Busy
	require.ErrorAs(t, s.Remove(context.Background(), Viewer{}, "node:n1"), &busy)
	assert.Equal(t, []string{"Nightly backup"}, busy.Tasks)
	assert.Empty(t, w.forgotten)

	w.tasks, w.taskErr = TaskList{}, errors.New("down")
	require.ErrorAs(t, s.Remove(context.Background(), Viewer{}, "node:n1"), &busy)
	assert.Empty(t, w.forgotten, "unknown tasks are not no tasks")

	w.taskErr = nil
	require.NoError(t, s.Remove(context.Background(), Viewer{}, "node:n1"))
	assert.Equal(t, []string{"n1"}, w.forgotten)
}

func TestIdleDaysNeedAnUnbrokenRecordOfNoUse(t *testing.T) { // [REQ:COMPUTEM-P1-006]
	cpu := 1.0
	w := &world{nodes: []Node{{ID: "n1", Name: "box", Online: true}}, readings: map[string]NodeReadings{"n1": {Current: true, History: []Reading{{Moment: &computersv1.Reading{CpuPercent: &cpu}}}}}}
	s := newService(t, w)
	now := at
	s.Now = func() time.Time { return now }
	assert.Nil(t, list(t, s).Computers[0].IdleDays)
	for ; now.Before(at.Add(49 * time.Hour)); now = now.Add(20 * time.Minute) {
		require.NoError(t, s.Tick(context.Background()))
	}
	require.NotNil(t, list(t, s).Computers[0].IdleDays)
	assert.EqualValues(t, 2, *list(t, s).Computers[0].IdleDays)

	// Nobody was watching for a day, so nothing is known about it.
	now = now.Add(24 * time.Hour)
	assert.Nil(t, list(t, s).Computers[0].IdleDays)
}

func TestOnlyAPersonsOwnRentalsAndSharedOnesAreListed(t *testing.T) {
	mine, theirs, deployed := rented("mine", "", computersv1.ComputerState_COMPUTER_STATE_ON), rented("theirs", "", computersv1.ComputerState_COMPUTER_STATE_ON), rented("deployed", "", computersv1.ComputerState_COMPUTER_STATE_ON)
	mine.Owner, theirs.Owner, deployed.Owner, deployed.Shared = "alice", "bob", "deployment-manager", true
	s := newService(t, &world{rentals: []Rental{mine, theirs, deployed}})
	view, err := s.List(context.Background(), Viewer{Owner: "alice"})
	require.NoError(t, err)
	assert.Equal(t, []string{"rental:deployed", "rental:mine"}, ids(view))
}

type costsSay struct{ fail error }

func (c costsSay) SoFar(context.Context) (*sharedv1.Money, map[string]*sharedv1.Money, error) {
	return &sharedv1.Money{Currency: "USD", Micros: 7}, map[string]*sharedv1.Money{"rental:r1": {Currency: "USD", Micros: 2}}, c.fail
}

func TestMonthFiguresAreTheOnesCostsReports(t *testing.T) {
	s := newService(t, &world{rentals: []Rental{rented("r1", "", computersv1.ComputerState_COMPUTER_STATE_ON)}})
	s.Costs = costsSay{}
	view := list(t, s)
	assert.EqualValues(t, 7, view.MonthSoFar.GetMicros())
	assert.EqualValues(t, 2, view.Computers[0].Rental.MonthSoFar.GetMicros())

	// Without an answer there is no figure, and the list says why.
	broken := newService(t, &world{})
	broken.Costs = costsSay{fail: errors.New("no rate")}
	view = list(t, broken)
	assert.Nil(t, view.MonthSoFar)
	require.NotEmpty(t, view.Problems)
	assert.Equal(t, "costs", view.Problems[0].Source)
}

func thirty() *world {
	w := &world{readings: map[string]NodeReadings{}}
	cpu := 20.0
	for i := range 30 {
		id := fmt.Sprintf("n%02d", i)
		w.nodes = append(w.nodes, Node{ID: id, Name: id, MachineID: "m" + id, Online: true})
		w.readings[id] = NodeReadings{Current: true, History: []Reading{{Moment: &computersv1.Reading{CpuPercent: &cpu}, Cores: 8}}}
		if i < 10 {
			w.rentals = append(w.rentals, rented(id, "m"+id, computersv1.ComputerState_COMPUTER_STATE_ON))
		}
		w.tasks.Tasks = append(w.tasks.Tasks, Task{ComputerID: "node:" + id, Slice: &computersv1.TaskSlice{Id: id, State: "planned"}})
	}
	return w
}

// Two sources that never answer must not make thirty computers slow.
func TestThirtyComputersWithTwoDeadSourcesAnswerQuickly(t *testing.T) {
	w := thirty()
	w.hang = map[string]bool{"tasks": true, "screens": true}
	s := newService(t, w)
	s.Wait = sourceWait
	list(t, s)
	started := time.Now()
	view := list(t, s)
	assert.Less(t, time.Since(started), 300*time.Millisecond)
	assert.Len(t, view.Computers, 30)
	assert.Len(t, view.Problems, 2)
}

// warm does the one write a first list of new computers needs.
func warm(b *testing.B, s *Service) {
	if _, err := s.List(context.Background(), Viewer{}); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkThirtyComputers(b *testing.B) {
	s := newService(b, thirty())
	warm(b, s)
	for b.Loop() {
		if _, err := s.List(context.Background(), Viewer{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkThirtyComputersTwoDeadSources(b *testing.B) {
	w := thirty()
	w.hang = map[string]bool{"tasks": true, "screens": true}
	s := newService(b, w)
	s.Wait = sourceWait
	warm(b, s)
	for b.Loop() {
		if _, err := s.List(context.Background(), Viewer{}); err != nil {
			b.Fatal(err)
		}
	}
}

func TestAComputerThatSaysItIsASilentOneIsPointedAtIt(t *testing.T) {
	seen := at.Add(-48 * time.Hour)
	w := &world{nodes: []Node{
		{ID: "old", Name: "studio", LastSeenAt: seen},
		{ID: "new", Name: "studio again", Online: true, LooksLike: "old"},
	}}
	s := newService(t, w)
	hint := list(t, s).Find("node:new").LooksLike
	require.NotNil(t, hint)
	assert.Equal(t, "node:old", hint.ComputerId)
	assert.Equal(t, "studio", hint.Name)
	assert.Equal(t, seen, hint.LastSeenAt.AsTime())

	// Both answering means two computers, whatever one of them says.
	w.nodes[0].Online = true
	assert.Nil(t, list(t, newService(t, w)).Find("node:new").LooksLike)
}

func TestARentalsNewNameGoesIntoItsRecord(t *testing.T) {
	w := &world{rentals: []Rental{{ID: "r1", Name: "Graphics box"}}}
	s := newService(t, w)
	id := list(t, s).Computers[0].Id
	name := "Render box"
	got, err := s.Update(context.Background(), Viewer{}, id, Change{Name: &name})
	require.NoError(t, err)
	assert.Equal(t, name, got.Name)
	assert.Equal(t, name, w.rentals[0].Name)
}
