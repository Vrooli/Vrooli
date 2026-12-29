package tasks_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	machinesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines/machines_v1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"

	"google.golang.org/protobuf/proto"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

// Bridge does not always bring the other computer's words. A person still has
// to learn where to look.
func TestANoFromAnotherComputerSaysWhatToDo(t *testing.T) {
	const own = "a person at that computer limited it: this needs the level \"operate\""
	for name, c := range map[string]struct{ said, want string }{
		"its own words": {own, own},
		"no words":      {"", "may have limited it"},
	} {
		bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Vrooli-Retryable", "false")
			if c.said != "" {
				w.Header().Set("X-Vrooli-Target-Detail", c.said)
			}
			w.WriteHeader(http.StatusForbidden)
		}))
		reach := &tasks.Reach{Bridge: nodereach.New(nodereach.Config{BridgeURL: bridge.URL, Token: "test"})}
		err := reach.Call(t.Context(), "mac", capacityconnect.CapacityServiceQueueKindJobProcedure, &capacityv1.QueueKindJobRequest{}, &capacityv1.QueueKindJobResponse{})
		bridge.Close()
		var refused *tasks.Refusal
		if !errors.As(err, &refused) || !strings.Contains(refused.Detail, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// registry lists a world's computers over the network, as Bridge does.
type registry struct {
	registryconnect.UnimplementedNodeRegistryServiceHandler
	machinesconnect.UnimplementedMachineServiceHandler
	*world
	reads atomic.Int32
	down  atomic.Bool
}

func (b *registry) ListNodes(context.Context, *connect.Request[registryv1.ListNodesRequest]) (*connect.Response[registryv1.ListNodesResponse], error) {
	b.reads.Add(1)
	if b.down.Load() {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("restarting"))
	}
	out := &registryv1.ListNodesResponse{}
	for id, c := range b.computers {
		kind := registryv1.NodeKind_NODE_KIND_UNSPECIFIED
		if c.node.Local {
			kind = registryv1.NodeKind_NODE_KIND_CONTROL_PLANE
		}
		out.Nodes = append(out.Nodes, &registryv1.Node{Id: id, Name: id, Kind: kind, Dispatchable: true, HeartbeatFresh: true, Scopes: full})
	}
	return connect.NewResponse(out), nil
}

func (b *registry) ListMachines(context.Context, *connect.Request[machinesv1.ListMachinesRequest]) (*connect.Response[machinesv1.ListMachinesResponse], error) {
	return connect.NewResponse(&machinesv1.ListMachinesResponse{}), nil
}

// throughBridge finds computers in Bridge's list and calls them directly.
type throughBridge struct {
	*tasks.Reach
	w *world
}

func (f throughBridge) Call(ctx context.Context, nodeID, procedure string, in, out proto.Message) error {
	return f.w.Call(ctx, nodeID, procedure, in, out)
}

func bridged(t *testing.T) (*world, *registry, *tasks.Reach) {
	w := newWorld(t)
	b, mux := &registry{world: w}, http.NewServeMux()
	mux.Handle(registryconnect.NewNodeRegistryServiceHandler(b))
	mux.Handle(machinesconnect.NewMachineServiceHandler(b))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	reach := &tasks.Reach{Bridge: nodereach.New(nodereach.Config{BridgeURL: server.URL, Token: "test"})}
	w.service = tasks.New(tasks.Options{DB: w.db, Fleet: throughBridge{reach, w}, Compute: w.compute, Kinds: capacityapp.Service{}, Now: func() time.Time { return w.now }})
	if nodes, err := reach.Nodes(t.Context()); err != nil || len(nodes) != 1 {
		t.Fatalf("Bridge lists %v, %v", nodes, err)
	}
	return w, b, reach
}

// The list of computers is remembered for a moment. A computer that joined
// since is not in it, and is not gone.
func TestAComputerThatJustJoinedIsNotCalledGone(t *testing.T) {
	t.Run("when a task is planned on it", func(t *testing.T) {
		w, _, _ := bridged(t)
		w.add("web", false)
		w.compute.computers = []*computersv1.Computer{{Id: "rental:1", Name: "Web server", NodeId: "web", HasSystemMonitor: true}}
		for _, id := range []string{"node:web", "rental:1"} {
			if task, err := w.service.Plan(t.Context(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: id, Spec: command(now()), ComputerId: id}); err != nil || task.State != planned {
				t.Errorf("%s: %v, %v", id, task, err)
			}
		}
	})
	t.Run("when a task waits for it", func(t *testing.T) {
		w, _, reach := bridged(t)
		w.compute.next = &rentalv1.Operation{Id: "op", ComputerId: "rental:1", State: rentalv1.OperationState_OPERATION_STATE_WORKING,
			Change: &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{Name: "Web server", Term: &rentalv1.Rent_ForTasks{ForTasks: &rentalv1.ForTasks{TaskIds: []string{"task-web"}}}}}}}
		if _, err := w.service.Plan(t.Context(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: "web", Spec: command(now()), RentalDigest: "reviewed"}); err != nil {
			t.Fatal(err)
		}
		_, _ = reach.Nodes(t.Context())
		w.add("web", false)
		w.compute.computers = []*computersv1.Computer{{Id: "rental:1", Name: "Web server", NodeId: "web", HasSystemMonitor: true}}
		w.follow()
		if got := w.state("task-web", planned); got.ComputerId != "rental:1" {
			t.Fatalf("it left the computer it was rented: %v", got)
		}
	})
}

func TestOnlyAFreshListSaysAComputerIsGone(t *testing.T) {
	w, b, reach := bridged(t)
	find := func(id string, want, fails bool) {
		t.Helper()
		if _, ok, err := reach.Node(t.Context(), id); ok != want || (err != nil) != fails {
			t.Errorf("%s: found %t, %v", id, ok, err)
		}
	}
	before := b.reads.Load()
	find("here", true, false)
	if n := b.reads.Load() - before; n != 0 {
		t.Errorf("a computer that is known was looked up %d times more", n)
	}
	find("web", false, false)
	w.add("web", false)
	find("web", true, false)
	b.down.Store(true)
	find("web", true, false)
	// Without an answer nobody knows, which is not the same as gone.
	find("mac", false, true)
}

// A computer that just stopped answering is not online in a list remembered
// from before. After a call fails, Bridge is asked again.
func TestAFailedCallMakesTheListOld(t *testing.T) {
	_, b, reach := bridged(t)
	if _, _, err := reach.Node(t.Context(), "here"); err != nil {
		t.Fatal(err)
	}
	before := b.reads.Load()
	if err := reach.Call(t.Context(), "web", capacityconnect.CapacityServiceGetCapacityQueueProcedure, &capacityv1.GetCapacityQueueRequest{}, &capacityv1.GetCapacityQueueResponse{}); err == nil {
		t.Fatal("nothing serves calls here, and the call worked")
	}
	if _, _, err := reach.Node(t.Context(), "here"); err != nil || b.reads.Load() != before+1 {
		t.Fatalf("Bridge was asked %d times after a failed call, want once: %v", b.reads.Load()-before, err)
	}
}
