package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"
	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	"google.golang.org/protobuf/proto"
)

// Node is a computer Bridge knows.
type Node struct {
	ID, Name string
	// Local is this computer.
	Local  bool
	Online bool
	Scopes []string
	SeenAt time.Time
	// Replaces are the ids this same computer had before it joined again. Its
	// queue survives a new join, so work sent to an old id is still there.
	Replaces []string
}

// may says whether Bridge lets this computer be asked for that much.
func (n Node) may(effect string) bool {
	if n.Local {
		return true
	}
	required := "system-monitor:" + effect
	transport, ok := scopecatalog.TransportScope(required)
	return ok && scopecatalog.MatchCapability(n.Scopes, required) && scopecatalog.MatchCapability(n.Scopes, transport)
}

// What a caller needs at a computer. A typed command can do anything its user
// can, so it needs all of it.
const (
	effectRead  = "read"
	effectKind  = "write"
	effectTyped = "destructive"
)

// Fleet is how other computers, and this one, are reached.
type Fleet interface {
	// Nodes lists the computers that are joined. It may be a moment old, so a
	// computer that is not in it may have just joined. An unread list is an
	// error and never a short list.
	Nodes(ctx context.Context) ([]Node, error)
	// Node finds one computer, also by an id it had before. A computer it does
	// not find is gone.
	Node(ctx context.Context, id string) (Node, bool, error)
	// Call asks one computer's System Monitor. An empty node id is this
	// computer. A *Refusal means it was asked and said no. Any other error
	// means nobody knows whether it was asked.
	Call(ctx context.Context, nodeID, procedure string, in, out proto.Message) error
}

// FindNode looks for a computer under its id, or one it had before.
func FindNode(nodes []Node, id string) (Node, bool) {
	for _, n := range nodes {
		if n.ID == id || slices.Contains(n.Replaces, id) {
			return n, true
		}
	}
	return Node{}, false
}

// Refusal is a computer's own no, in words for a person.
type Refusal struct{ Detail string }

func (r *Refusal) Error() string { return r.Detail }

// Reach reaches this computer in process, and the others through Bridge.
type Reach struct {
	Bridge *nodereach.Client
	// Here serves this computer's own System Monitor procedures.
	Here http.Handler

	mu    sync.Mutex
	nodes []Node
	// at is when nodes was asked for.
	at time.Time
}

const (
	nodesAge     = 5 * time.Second
	maxReplySize = 4 << 20
)

// Nodes joins Bridge's registry with its machines.
func (r *Reach) Nodes(ctx context.Context) ([]Node, error) {
	return r.nodesSince(ctx, time.Now().Add(-nodesAge))
}

// Node implements Fleet. Only a list asked for after the question can say that
// a computer is gone: one that just joined is not in an older one.
func (r *Reach) Node(ctx context.Context, id string) (Node, bool, error) {
	asked := time.Now()
	nodes, err := r.Nodes(ctx)
	if err != nil {
		return Node{}, false, err
	}
	if n, ok := FindNode(nodes, id); ok {
		return n, true, nil
	}
	if nodes, err = r.nodesSince(ctx, asked); err != nil {
		return Node{}, false, err
	}
	n, ok := FindNode(nodes, id)
	return n, ok, nil
}

// nodesSince returns a list that was asked for after a moment.
func (r *Reach) nodesSince(ctx context.Context, moment time.Time) ([]Node, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.nodes != nil && r.at.After(moment) {
		return r.nodes, nil
	}
	if r.Bridge == nil {
		return nil, errors.New("Bridge is not set up")
	}
	at := time.Now()
	var nodes []*registryv1.Node
	var machines []*machinesv1.Machine
	var nodeErr, machineErr error
	var wg sync.WaitGroup
	wg.Go(func() { nodes, nodeErr = r.Bridge.List(ctx, 3*time.Second) })
	wg.Go(func() { machines, machineErr = r.Bridge.ListMachines(ctx, 3*time.Second) })
	wg.Wait()
	if err := errors.Join(nodeErr, machineErr); err != nil {
		return nil, err
	}
	r.nodes, r.at = joinedNodes(nodes, machines), at
	return r.nodes, nil
}

func joinedNodes(nodes []*registryv1.Node, machines []*machinesv1.Machine) []Node {
	replaces, replaced := map[string][]string{}, map[string]bool{}
	for _, m := range machines {
		var current string
		var old []string
		for _, link := range m.GetNodeLineage() {
			if link.GetCurrent() {
				current = link.GetNodeId()
			} else {
				old = append(old, link.GetNodeId())
			}
		}
		if current != "" {
			replaces[current] = old
			for _, id := range old {
				replaced[id] = true
			}
		}
	}
	out := []Node{}
	for _, n := range nodes {
		if n.GetId() == "" || n.GetRevokedAt() != nil || replaced[n.GetId()] {
			continue
		}
		name := n.GetName()
		if name == "" {
			name = n.GetId()
		}
		node := Node{
			ID: n.GetId(), Name: name, Local: n.GetKind() == registryv1.NodeKind_NODE_KIND_CONTROL_PLANE,
			Online: n.GetDispatchable() && n.GetHeartbeatFresh(), Scopes: n.GetScopes(), Replaces: replaces[n.GetId()],
		}
		if n.GetLastSeenAt() != nil {
			node.SeenAt = n.GetLastSeenAt().AsTime()
		}
		out = append(out, node)
	}
	return out
}

// Call implements Fleet.
func (r *Reach) Call(ctx context.Context, nodeID, procedure string, in, out proto.Message) error {
	body, err := proto.Marshal(in)
	if err != nil {
		return err
	}
	var raw []byte
	if nodeID == "" {
		raw, err = r.here(ctx, procedure, body)
	} else {
		raw, err = r.there(ctx, nodeID, procedure, body)
	}
	if err != nil {
		var refused *Refusal
		if nodeID != "" && !errors.As(err, &refused) {
			// The list of computers may still call it online.
			r.mu.Lock()
			r.at = time.Time{}
			r.mu.Unlock()
		}
		return err
	}
	return proto.Unmarshal(raw, out)
}

func (r *Reach) there(ctx context.Context, nodeID, procedure string, body []byte) ([]byte, error) {
	if r.Bridge == nil {
		return nil, errors.New("Bridge is not set up")
	}
	timeout := 8 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline))
	}
	raw, err := r.Bridge.CallScenario(ctx, nodereach.ScenarioRequest{NodeID: nodeID, Scenario: "system-monitor", Procedure: procedure, Body: body, Timeout: max(timeout, time.Millisecond), MaxResponse: maxReplySize})
	var failed *nodereach.Error
	if errors.As(err, &failed) && failed.Final {
		detail := failed.Detail
		if detail == "" {
			detail = noReason(procedure)
		}
		return nil, &Refusal{Detail: detail}
	}
	return raw, err
}

// noReason is for a no that Bridge brings without the other computer's words,
// as it does for every missing permission.
func noReason(procedure string) string {
	switch procedure {
	case capacityconnect.CapacityServiceQueueJobProcedure, capacityconnect.CapacityServiceQueueKindJobProcedure, capacityconnect.CapacityServiceControlJobProcedure:
		return "it said no and gave no reason. A person at that computer may have limited it"
	}
	return "it said no and gave no reason"
}

// here calls the same procedures without a network, so this computer needs
// neither Bridge nor a sign-in to itself.
func (r *Reach) here(ctx context.Context, procedure string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://here"+procedure, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/proto")
	reply := &reply{header: http.Header{}, status: http.StatusOK}
	r.Here.ServeHTTP(reply, req)
	if reply.status == http.StatusOK {
		return reply.body.Bytes(), nil
	}
	var refused struct{ Code, Message string }
	if json.Unmarshal(reply.body.Bytes(), &refused) != nil || refused.Message == "" {
		return nil, fmt.Errorf("this computer answered %d", reply.status)
	}
	if slices.Contains([]string{"internal", "unavailable", "unknown", "canceled", "deadline_exceeded"}, refused.Code) {
		return nil, errors.New(refused.Message)
	}
	return nil, &Refusal{Detail: refused.Message}
}

type reply struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *reply) Header() http.Header         { return r.header }
func (r *reply) WriteHeader(status int)      { r.status = status }
func (r *reply) Write(b []byte) (int, error) { return r.body.Write(b) }

var _ io.Writer = (*reply)(nil)

func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
