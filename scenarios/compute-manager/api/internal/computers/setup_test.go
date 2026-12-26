package computers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"compute-manager/internal/ownership"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	devicesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices"
	devicesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
	relayv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/relay"
	relayconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/relay/relayv1connect"
)

// installer stands for Bridge.
type installer struct {
	asked    []string
	progress Progress
}

func (i *installer) Connect(_ context.Context, address string) (string, error) {
	i.asked = append(i.asked, "connect "+address)
	return "op", nil
}
func (i *installer) Connecting(context.Context, string) (Progress, error) { return i.progress, nil }
func (i *installer) Install(_ context.Context, node, _ string) (string, error) {
	i.asked = append(i.asked, "install "+node)
	return "run", nil
}
func (i *installer) Installing(context.Context, string) (Progress, error) { return i.progress, nil }

func (i *installer) Suits(_ context.Context, _, arch string) (bool, string) {
	return arch == "amd64", "There is no System Monitor for " + arch + "."
}
func (i *installer) Send(_ context.Context, node, _ string) (string, error) {
	i.asked = append(i.asked, "send "+node)
	return "sent", nil
}
func (i *installer) Sending(context.Context, string) (Progress, error) { return i.progress, nil }

type links struct{}

func (links) Screen(context.Context, string) string        { return "" }
func (links) SystemMonitor(context.Context, string) string { return "" }
func (links) Join(_ context.Context, address string) string {
	return "https://bridge/setup?host=" + address
}

func TestTheListSaysWhereAServerYouHaveIsConnected(t *testing.T) {
	s := newService(t, &world{})
	view, err := s.List(context.Background(), Viewer{})
	require.NoError(t, err)
	assert.Empty(t, view.JoinURL)

	s.Links = links{}
	view, err = s.List(context.Background(), Viewer{})
	require.NoError(t, err)
	assert.Equal(t, "https://bridge/setup?host=", view.JoinURL)
}

func TestSettingUpAFoundServerAsksForThePasswordInBridgeAndIsAskedOnce(t *testing.T) {
	w := &world{found: []FoundServer{{Provider: "hetzner", ServerID: "7", Address: "203.0.113.7"}}}
	s := newService(t, w)
	bridge := &installer{progress: Progress{State: progressWorking}}
	s.Installer, s.Links = bridge, links{}
	ctx := context.Background()

	c, err := s.SetUp(ctx, Viewer{}, "found:hetzner/7", "tasks")
	require.NoError(t, err)
	assert.Equal(t, "working", c.Setup.State)
	_, err = s.SetUp(ctx, Viewer{}, "found:hetzner/7", "tasks")
	require.NoError(t, err)
	assert.Equal(t, []string{"connect 203.0.113.7"}, bridge.asked)

	// The screen is closed; the setup is followed anyway.
	bridge.progress = Progress{State: progressNeedsPassword}
	require.NoError(t, s.Advance(ctx))
	c = list(t, s).Computers[0]
	assert.Equal(t, "needs_you", c.Setup.State)
	assert.Equal(t, "https://bridge/setup?host=203.0.113.7", c.Setup.OpenUrl)

	// The person finished in Bridge.
	w.nodes = []Node{{ID: "n7", Addresses: []string{"203.0.113.7"}, Online: true, Scopes: []string{"*"}}}
	s.nodes.drop(func([]Node) []Node { return nil })
	require.NoError(t, s.Advance(ctx))
	assert.Len(t, bridge.asked, 1, "joining is all it takes")
	assert.Nil(t, list(t, s).Computers[0].Setup)
}

func TestAFailedInstallSaysWhyAndAFinishedOneIsRemembered(t *testing.T) {
	w := &world{nodes: []Node{{ID: "n1", Name: "box", Online: true, Scopes: []string{"vrooli:write"}}}}
	s := newService(t, w)
	bridge := &installer{progress: Progress{State: progressFailed, Reason: "It did not start."}}
	s.Installer = bridge
	ctx := context.Background()

	_, err := s.SetUp(ctx, Viewer{}, "node:n1", "system_monitor")
	require.NoError(t, err)
	require.NoError(t, s.Advance(ctx))
	c := list(t, s).Computers[0]
	assert.Equal(t, "failed", c.Setup.State)
	assert.Equal(t, "It did not start.", c.Setup.Reason)

	bridge.progress = Progress{State: progressDone}
	_, err = s.SetUp(ctx, Viewer{}, "node:n1", "system_monitor")
	require.NoError(t, err)
	require.NoError(t, s.Advance(ctx))
	c = list(t, s).Computers[0]
	assert.Nil(t, c.Setup)
	assert.True(t, c.HasSystemMonitor)
}

func TestALimitSomebodySetHolds(t *testing.T) {
	for name, tc := range map[string]struct {
		node  Node
		level string
	}{
		"set in Bridge":          {Node{Scopes: []string{"vrooli:read"}}, "read"},
		"set there, to look":     {Node{Scopes: []string{"*"}, OwnLimit: "look-only"}, "read"},
		"set there, to run":      {Node{Scopes: []string{"*"}, OwnLimit: "operate"}, "operate"},
		"set in both":            {Node{Scopes: []string{"vrooli:read"}, OwnLimit: "operate"}, "read"},
		"set there, without any": {Node{OwnLimit: "look-only"}, "none"},
		"none":                   {Node{Scopes: []string{"*"}}, "full"},
	} {
		t.Run(name, func(t *testing.T) {
			tc.node.ID, tc.node.Online = "n1", true
			s := newService(t, &world{nodes: []Node{tc.node}})
			bridge := &installer{progress: Progress{State: progressWorking}}
			s.Installer = bridge
			c := list(t, s).Computers[0]
			assert.Equal(t, tc.level, c.GrantLevel)
			assert.Equal(t, tc.node.OwnLimit, c.OwnLimit)
			for _, what := range []string{"tasks", "system_monitor"} {
				_, err := s.SetUp(context.Background(), Viewer{}, "node:n1", what)
				var unready Unready
				assert.Equal(t, !canRunTasks(tc.level), errors.As(err, &unready), "%s: %v", what, err)
			}
			assert.Equal(t, canRunTasks(tc.level), len(bridge.asked) == 1, "%v", bridge.asked)
		})
	}
}

func TestAComputerMarkedForRemovalLeavesOnceNothingRunsThere(t *testing.T) {
	w := &world{
		nodes: []Node{{ID: "n1", Name: "box", Online: true}},
		tasks: TaskList{Tasks: []Task{{ComputerID: "node:n1", Slice: &computersv1.TaskSlice{Title: "Render", State: "running"}}}},
	}
	s := newService(t, w)
	ctx := context.Background()
	yes := true
	c, err := s.Update(ctx, Viewer{}, "node:n1", Change{RemoveAfterTasks: &yes})
	require.NoError(t, err)
	assert.Equal(t, computersv1.ComputerState_COMPUTER_STATE_LEAVING, c.State)
	assert.Equal(t, []string{"Render"}, c.Leaving.WaitsFor)
	require.NoError(t, s.Tick(ctx))
	assert.Empty(t, w.forgotten)

	w.tasks.Tasks[0].Slice.State = "done"
	require.NoError(t, s.Tick(ctx))
	assert.Equal(t, []string{"n1"}, w.forgotten)
}

type noDevices struct {
	devicesconnect.UnimplementedDeviceServiceHandler
}

func (noDevices) ListDevices(context.Context, *connect.Request[devicesv1.ListDevicesRequest]) (*connect.Response[devicesv1.ListDevicesResponse], error) {
	return connect.NewResponse(&devicesv1.ListDevicesResponse{}), nil
}

func TestThisComputersScreenIsOfferedOnlyWhenItCanBeOpened(t *testing.T) {
	surface := ""
	mux := http.NewServeMux()
	mux.Handle(devicesconnect.NewDeviceServiceHandler(noDevices{}))
	mux.HandleFunc("/api/v1/surfaces/desktop/local", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"node_id":"here","surface_id":"` + surface + `"}`))
	})
	control := httptest.NewServer(mux)
	defer control.Close()
	remote := &Remote{Resolve: func(context.Context, string) (string, error) { return control.URL, nil }}
	screens, err := remote.Screens(context.Background())
	require.NoError(t, err)
	assert.Empty(t, screens)
	surface = "desk"
	screens, err = remote.Screens(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []Screen{{DeviceID: "desk", HostNodeID: "here"}}, screens)
}

// apps is the list a computer gives of its own apps.
type apps struct {
	relayconnect.UnimplementedRelayServiceHandler
	says   *relayv1.RelayCallResponse
	misses error
	asked  *relayv1.RelayCallRequest
}

func (a *apps) Call(_ context.Context, r *connect.Request[relayv1.RelayCallRequest]) (*connect.Response[relayv1.RelayCallResponse], error) {
	a.asked = r.Msg
	return connect.NewResponse(a.says), a.misses
}

func TestAComputerSaysItselfWhetherItHasSystemMonitor(t *testing.T) {
	said := func(list string) *relayv1.RelayCallResponse {
		return &relayv1.RelayCallResponse{Outcome: relayv1.RelayCallOutcome_RELAY_CALL_OUTCOME_COMPLETED, Data: []byte(list)}
	}
	online := Node{ID: "n1", MachineID: "m1", Online: true}
	for name, c := range map[string]struct {
		node         Node
		answer       apps
		seen         monitored
		there, known bool
	}{
		"it runs":                 {online, apps{says: said(`{"scenarios":[{"name":"system-monitor","status":"running"}]}`)}, nil, true, true},
		"a log line comes first":  {online, apps{says: said("starting\n" + `{"scenarios":[{"name":"system-monitor","status":"running"}]}`)}, nil, true, true},
		"it was never started":    {online, apps{says: said(`{"scenarios":[{"name":"system-monitor","status":"available"}]}`)}, nil, false, true},
		"it is not there":         {online, apps{says: said(`{"scenarios":[]}`)}, nil, false, true},
		"Bridge saw it there":     {online, apps{misses: errors.New("down")}, monitored{"n1": true}, true, true},
		"the list is cut off":     {online, apps{says: said(`{"scenarios":[{"name":"system-`)}, nil, false, false},
		"no list comes":           {online, apps{says: said(`{}`)}, nil, false, false},
		"the command failed":      {online, apps{says: &relayv1.RelayCallResponse{Outcome: relayv1.RelayCallOutcome_RELAY_CALL_OUTCOME_FAILED, ExitCode: 1, Data: []byte(`{"scenarios":[]}`)}}, nil, false, false},
		"Bridge is down":          {online, apps{misses: errors.New("down")}, nil, false, false},
		"the computer is away":    {Node{ID: "n1", MachineID: "m1"}, apps{says: said(`{"scenarios":[]}`)}, nil, false, false},
		"Bridge does not know it": {Node{ID: "n1", MachineID: "m2", Online: true}, apps{says: said(`{"scenarios":[]}`)}, nil, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.Handle(relayconnect.NewRelayServiceHandler(&c.answer))
			bridge := httptest.NewServer(mux)
			defer bridge.Close()
			s := newService(t, &world{nodes: []Node{c.node}})
			s.Monitored, s.Apps = c.seen, &Remote{Resolve: func(context.Context, string) (string, error) { return bridge.URL, nil }}
			there, err := s.HasMonitor(context.Background(), "rental:a", "m1")
			assert.Equal(t, c.there, there)
			assert.Equal(t, c.known, err == nil, "%v", err)
			if c.answer.asked != nil {
				assert.Equal(t, "scenario list", c.answer.asked.Command)
			}
		})
	}
}

// Bridge judges the person who asks. Only the owner may be shown to it by the
// proof kept for them, and an agent never borrows that.
func TestBridgeIsShownWhoAsks(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	human := func(source identity.AuthSource) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "alice", CanonicalSubject: "alice", Source: source, Scopes: []string{ownership.OwnerCapability}})
	}
	robot := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorAgent, Verified: true, Subject: "robot"})
	for name, c := range map[string]struct {
		who         context.Context
		shows, want string
	}{
		"nobody, in the background":            {context.Background(), "", "LocalSession here"},
		"the owner through the tunnel":         {human(identity.SourceCloudflareAccess), "", "LocalSession here"},
		"the same, with an old cookie as well": {human(identity.SourceCloudflareAccess), "Bearer old", "LocalSession here"},
		"an agent":                             {robot, "Bearer robot", "Bearer robot"},
	} {
		got := ""
		bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.Header.Get("Authorization")
			http.Error(w, "", http.StatusTeapot)
		}))
		remote := &Remote{Resolve: func(context.Context, string) (string, error) { return bridge.URL, nil }, Owner: func(context.Context) (string, error) { return "LocalSession here", nil }}
		_, _ = remote.Readings(WithProof(c.who, c.shows), nil, true, false)
		bridge.Close()
		assert.Equal(t, c.want, got, name)
	}
}

type monitored map[string]bool

func (m monitored) Monitored(context.Context) (map[string]bool, error) { return m, nil }

func TestAnotherComputerHasSystemMonitorOnlyOnEvidence(t *testing.T) {
	w := &world{nodes: []Node{{ID: "n1", Name: "a", Online: true}, {ID: "n2", Name: "b", Online: true}}}
	s := newService(t, w)
	s.Monitored = monitored{"n1": true}
	view := list(t, s)
	assert.True(t, view.Find("node:n1").HasSystemMonitor)
	assert.False(t, view.Find("node:n2").HasSystemMonitor)
}

func TestARentalsMonitorIsStartedOnceAndTriedAgainLater(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	w := &world{nodes: []Node{{ID: "n1", MachineID: "m1", Online: true, Scopes: []string{"*"}}, {ID: "n2", MachineID: "m2", Online: true, Scopes: []string{"*"}, OwnLimit: "look-only"}}}
	s := newService(t, w)
	bridge := &installer{progress: Progress{State: progressWorking}}
	s.Installer = bridge
	none, err := s.Monitor(context.Background(), "rental:a", "m1", s.Now())
	require.NoError(t, err)
	can, _ := s.TakesTasks(context.Background(), "linux", "amd64")
	assert.Equal(t, rental.ProgramNone, none.State)
	assert.False(t, can)
	assert.Empty(t, bridge.asked, "it has nothing to build System Monitor with, so it is never asked to")

	s.Courier = bridge
	can, _ = s.TakesTasks(context.Background(), "linux", "amd64")
	assert.True(t, can)
	can, why := s.TakesTasks(context.Background(), "linux", "arm64")
	assert.False(t, can)
	assert.NotEmpty(t, why)
	now := s.Now()
	s.Now = func() time.Time { return now }
	ctx, made := context.Background(), now.Add(-time.Minute)
	is := func(id, machine string, since time.Time) string {
		t.Helper()
		got, err := s.Monitor(ctx, id, machine, since)
		require.NoError(t, err)
		return got.State
	}

	assert.Equal(t, rental.ProgramLimited, is("rental:b", "m2", made))
	assert.Empty(t, bridge.asked, "a limit somebody set is not worked around")
	assert.Equal(t, rental.ProgramWorking, is("rental:c", "m3", made), "Bridge does not list it yet")

	assert.Equal(t, rental.ProgramWorking, is("rental:a", "m1", made))
	assert.Equal(t, rental.ProgramWorking, is("rental:a", "m1", made))
	assert.Equal(t, []string{"send n1"}, bridge.asked)

	bridge.progress = Progress{State: progressFailed, Reason: "It did not start."}
	require.NoError(t, s.Advance(ctx))
	assert.Equal(t, rental.ProgramFailed, is("rental:a", "m1", made))
	assert.Len(t, bridge.asked, 1, "not again at once")
	now = now.Add(monitorAgain)
	assert.Equal(t, rental.ProgramWorking, is("rental:a", "m1", made))
	assert.Len(t, bridge.asked, 2)

	bridge.progress = Progress{State: progressDone}
	require.NoError(t, s.Advance(ctx))
	assert.Equal(t, rental.ProgramDone, is("rental:a", "m1", made))
	assert.Equal(t, rental.ProgramWorking, is("rental:a", "m1", now.Add(time.Second)), "a parked computer comes back on a new server")
	assert.Len(t, bridge.asked, 3)
}
