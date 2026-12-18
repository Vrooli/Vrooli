package control

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/navigationmemory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	_ "modernc.org/sqlite"
)

// agentSemanticChannelRunner delegates ordinary Android inspection commands to
// the command fixture and provides only the host-side reverse-forward mapping
// plus tap accounting required by the persistent semantic-channel path.
type agentSemanticChannelRunner struct {
	base            *androidADBRouteRunner
	port            string
	taps            int
	forwards        int
	forwardRemovals int
	mu              sync.Mutex
}

func (r *agentSemanticChannelRunner) Run(ctx context.Context, binary string, args ...string) ([]byte, error) {
	command := strings.Join(args, " ")
	if strings.Contains(command, "forward tcp:0 localabstract:device-control-semantic-v1") {
		r.mu.Lock()
		r.forwards++
		r.mu.Unlock()
		return []byte(r.port), nil
	}
	if strings.Contains(command, "forward --remove tcp:") {
		r.mu.Lock()
		r.forwardRemovals++
		r.mu.Unlock()
		return nil, nil
	}
	if strings.Contains(command, "shell input tap ") {
		r.mu.Lock()
		r.taps++
		r.mu.Unlock()
		return nil, nil
	}
	return r.base.Run(ctx, binary, args...)
}

func (r *agentSemanticChannelRunner) tapCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.taps
}

func (r *agentSemanticChannelRunner) forwardCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.forwards
}

func (r *agentSemanticChannelRunner) forwardRemovalCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.forwardRemovals
}

func TestAgentRunUsesConcreteADBEventChannelAndVerifiedGraphWithoutDumpsOrModel(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	deviceConn := make(chan net.Conn, 1)
	accepted := make(chan struct{})
	serverError := make(chan error, 1)
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverError <- acceptErr
			return
		}
		close(accepted)
		deviceConn <- conn
		defer conn.Close()
		writer := bufio.NewWriter(conn)
		writeSnapshot := func(changeID, requestID int64, selected bool) error {
			payload, marshalErr := json.Marshal(agentSemanticChannelWireSnapshot(changeID, requestID, selected))
			if marshalErr != nil {
				return marshalErr
			}
			if _, writeErr := writer.Write(payload); writeErr != nil {
				return writeErr
			}
			if writeErr := writer.WriteByte('\n'); writeErr != nil {
				return writeErr
			}
			return writer.Flush()
		}
		if writeErr := writeSnapshot(1, 0, false); writeErr != nil {
			serverError <- writeErr
			return
		}
		reader := bufio.NewReader(conn)
		for {
			line, readErr := reader.ReadString('\n')
			if readErr != nil {
				return
			}
			fields := strings.Fields(line)
			if len(fields) != 2 || fields[0] != "snapshot" {
				continue
			}
			requestID, parseErr := strconv.ParseInt(fields[1], 10, 64)
			if parseErr != nil || writeSnapshot(2, requestID, true) != nil {
				return
			}
		}
	}()

	runner := &agentSemanticChannelRunner{base: newAndroidADBRouteRunner(), port: port}
	adapter := androidadb.NewWithRunner(runner, "")
	deviceAdapter := adapter.ForDevice("serial-1").(*androidadb.Adapter)
	declaration, err := deviceAdapter.Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.StatusAvailable, declaration.Capabilities[strategy.CapSemanticTree].Status, "semantic stream route declaration: %+v", declaration.Capabilities[strategy.CapSemanticTree])
	caps := make([]strategy.Capability, 0, len(declaration.Capabilities))
	for _, capability := range declaration.Capabilities {
		caps = append(caps, capability)
	}
	db, err := sql.Open("sqlite", "file:agent-semantic-channel-integration?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(adapter), db, evidenceRoots(t))
	require.NoError(t, err)
	const deviceID = "event-channel-emulator-fixture"
	svc.devices.Upsert(devices.Record{ID: deviceID, Name: "Android emulator fixture", Serial: "serial-1", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: caps})

	goal := "Open Gmail"
	selected, unselected := true, false
	from := agentSemanticChannelFixtureSnapshot(unselected)
	to := agentSemanticChannelFixtureSnapshot(selected)
	goalKey, err := internalflows.HashAgentPayload(map[string]string{"goal": strings.ToLower(strings.Join(strings.Fields(goal), " ")), "selected": "Gmail", "foreground_package": "", "screen_state": ""})
	require.NoError(t, err)
	require.NoError(t, svc.RememberVerifiedGoal(context.Background(), deviceID, goalKey, to, "fixture-prior-terminal", time.Now()))
	require.NoError(t, svc.RememberNavigationTransition(context.Background(), deviceID, navigationmemory.Transition{From: navigationmemory.Fingerprint(from), Action: "click", Target: "Gmail", To: navigationmemory.Fingerprint(to), Evidence: "fixture-prior-transition", Confirmed: true}, time.Now()))
	planner, found, err := svc.LoadKnownGoalPlanner(context.Background(), deviceID, goalKey)
	require.NoError(t, err)
	require.True(t, found, "the previously verified goal row must load")
	path, routeFound := planner.Route(from)
	require.True(t, routeFound, "the confirmed reversible transition must route to the verified goal")
	require.Len(t, path, 1)
	initial, err := deviceAdapter.ObserveSemantics(context.Background())
	if err != nil {
		select {
		case <-accepted:
			select {
			case serverErr := <-serverError:
				t.Fatalf("semantic observation failed after TCP accept; server error: %v; adapter error: %v", serverErr, err)
			default:
				t.Fatalf("semantic observation failed after TCP accept without server write error: %v", err)
			}
		default:
			t.Fatalf("semantic observation failed before TCP accept: %v", err)
		}
	}
	require.Len(t, initial.Elements, 200, "the event channel must parse the full Android service node bound")
	require.Equal(t, navigationmemory.Fingerprint(from), navigationmemory.Fingerprint(initial), "the concrete stream fixture must begin on the stored source screen")
	decision := &countingLeaseDecisionRunner{}
	svc.SetSemanticOptionController(internalflows.NewSemanticOptionController(decision))

	agentStarted := time.Now()
	run, err := svc.StartAgentWithPlanningMode(context.Background(), goal, deviceID, "fixture-operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Gmail"}, AgentPlanningDecision)
	require.NoError(t, err)
	routeWallUS := time.Since(agentStarted).Microseconds()
	wirePayload, marshalErr := json.Marshal(agentSemanticChannelWireSnapshot(1, 0, false))
	require.NoError(t, marshalErr)
	require.Equal(t, "completed", run.State, "chapters=%+v metrics=%+v forward=%d commands=%v", run.Result.Chapters, run.StageMetrics, runner.forwardCount(), runner.base.calls)
	t.Logf("host event-channel known-route measurement: payload_nodes=%d payload_bytes=%d route_wall_us=%d event_channel_observe_us=%d navigation_lookup_us=%d", len(initial.Elements), len(wirePayload), routeWallUS, run.StageMetrics.SemanticEventChannelObserveUS, run.StageMetrics.NavigationMemoryUS)
	require.True(t, run.GoalVerified)
	require.True(t, run.StageMetrics.NavigationMemoryHit)
	require.Equal(t, 1, run.StageMetrics.NavigationPathLength)
	require.Equal(t, 2, run.StageMetrics.SemanticObservationCalls, "planning and post-action barrier each read the persistent channel")
	require.Equal(t, 2, run.StageMetrics.SemanticEventChannelCalls)
	require.Greater(t, run.StageMetrics.SemanticEventChannelObserveUS, int64(0), "the observe stage must record time spent on the host event channel")
	require.Greater(t, run.StageMetrics.NavigationMemoryUS, int64(0), "the route stage must record graph lookup separately")
	require.Zero(t, run.StageMetrics.SemanticDumpFallbackCalls)
	require.Equal(t, "accessibility_event_channel", run.StageMetrics.SemanticSource)
	require.Empty(t, run.InferenceCalls, "known route replay must not invoke inference")
	require.Zero(t, decision.calls)
	require.Zero(t, decision.acquires)
	require.Zero(t, decision.releases)
	require.Equal(t, 1, runner.tapCount(), "the confirmed reversible graph edge must execute exactly once")
	require.Zero(t, runner.base.commandCount("uiautomator dump"), "the full AgentRun must not fall back to per-step dumps while the channel is fresh")
	require.Equal(t, 1, runner.forwardCount())
	require.Empty(t, svc.ListLiveSessionsContext(context.Background()))
	require.NoError(t, svc.CloseSemanticChannels(context.Background()))
	require.Equal(t, 1, runner.forwardRemovalCount(), "service lifecycle cleanup must release the base strategy's persistent ADB forward")

	select {
	case conn := <-deviceConn:
		_ = conn.Close()
	case <-time.After(time.Second):
		t.Fatal("AgentRun never connected to the persistent semantic service")
	}
	select {
	case <-serverDone:
	case <-time.After(time.Second):
		t.Fatal("semantic channel fixture did not shut down")
	}
}

type agentSemanticChannelWire struct {
	Kind               string                     `json:"kind"`
	ChangeID           int64                      `json:"change_id"`
	RequestID          int64                      `json:"request_id,omitempty"`
	ObservedAtUptimeMS int64                      `json:"observed_at_uptime_ms"`
	PackageName        string                     `json:"package_name"`
	Truncated          bool                       `json:"truncated"`
	Elements           []strategy.SemanticElement `json:"elements"`
	ServedAtUptimeMS   int64                      `json:"served_at_uptime_ms"`
	FreshnessMS        int64                      `json:"freshness_ms"`
}

var agentSemanticFixtureStarted = time.Now()

func agentSemanticChannelFixtureSnapshot(selected bool) strategy.SemanticSnapshot {
	elements := make([]strategy.SemanticElement, 200)
	for i := range elements {
		selectedValue := false
		element := strategy.SemanticElement{
			ResourceID: fmt.Sprintf("com.example.launcher:id/control_%03d", i),
			Text:       fmt.Sprintf("Launcher item %03d", i),
			Class:      "android.widget.TextView",
			Bounds:     [4]int{i, i + 1, i + 40, i + 30},
			Focusable:  true,
			Enabled:    true,
			Selected:   &selectedValue,
		}
		if i == 0 {
			element.Text = "Gmail"
			element.Class = "android.widget.Button"
			element.Clickable = true
			element.Selected = &selected
		}
		elements[i] = element
	}
	return strategy.SemanticSnapshot{Source: "accessibility_event_channel", ObservedAt: time.Now(), Elements: elements}
}

func agentSemanticChannelWireSnapshot(changeID, requestID int64, selected bool) agentSemanticChannelWire {
	return agentSemanticChannelWire{
		Kind:               "semantic_snapshot",
		ChangeID:           changeID,
		RequestID:          requestID,
		ObservedAtUptimeMS: time.Since(agentSemanticFixtureStarted).Milliseconds(),
		PackageName:        "com.example.launcher",
		Elements:           agentSemanticChannelFixtureSnapshot(selected).Elements,
		ServedAtUptimeMS:   time.Since(agentSemanticFixtureStarted).Milliseconds(),
		FreshnessMS:        0,
	}
}
