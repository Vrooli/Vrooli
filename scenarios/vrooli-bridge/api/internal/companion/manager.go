package companion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/platform-go/managedservice"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var (
	ErrTargetUnavailable = errors.New("companion target is unavailable")
	ErrInvalid           = errors.New("invalid companion request")
	ErrNoBinary          = errors.New("no program is waiting for this node")
)

// CommandPusher is the authenticated Bridge-channel handoff to the node
// agent. It carries lifecycle metadata only; the agent owns the user-context
// LaunchAgent and returns the observed result through Deliver.
type CommandPusher interface {
	PushCompanionCommand(context.Context, string, *companionv1.CompanionCommand) error
}

type ArtifactRequest struct {
	NodeID          string
	Name            string
	SourceRef       string
	DestinationPath string
}

type ArtifactDecision struct {
	DistributionID string
	Pending        bool
	Failed         bool
	Reason         string
}

// ArtifactDistributor is deliberately narrow: the artifacts domain remains
// the authority for byte movement and durable distribution receipts.
type ArtifactDistributor interface {
	Distribute(context.Context, ArtifactRequest) (ArtifactDecision, error)
}

// program is one listed program on one node.
type program struct{ node, service string }

// Each program has one current operation. Serialize dispatch and the release
// of a staged artifact on that program only. Receipts can arrive inside a push.
type programState struct {
	dispatch sync.Mutex
	mu       sync.Mutex
	current  *companionv1.CompanionOperation
	pending  *companionv1.CompanionCommand
	updated  time.Time
	// source is the file the current operation installs, if any.
	source string
	// kind is the current operation's request kind. Inspect transitions are
	// transient probes and must not replace the last observed terminal state.
	kind companionv1.CompanionOperationKind
	// lastTerminal is the last terminal desktop observation, preserved while
	// an asynchronous inspect probe is pending.
	lastTerminal *DesktopObservation
}

// DesktopObservation is the stable, owner-safe projection of one desktop
// companion observation. Operation IDs, distribution IDs and timestamps are
// deliberately absent so repeated reads and equivalent receipts stay stable.
type DesktopObservation struct {
	NodeID          string
	Version         string
	State           companionv1.CompanionState
	ReasonCode      string
	Recovery        string
	UserLaunchAgent bool
}

func observationOf(nodeID string, op *companionv1.CompanionOperation) *DesktopObservation {
	if op == nil {
		return nil
	}
	if nodeID == "" {
		nodeID = op.GetNodeId()
	}
	return &DesktopObservation{
		NodeID:          nodeID,
		Version:         op.GetVersion(),
		State:           op.GetState(),
		ReasonCode:      op.GetReasonCode(),
		Recovery:        op.GetRecovery(),
		UserLaunchAgent: op.GetUserLaunchAgent(),
	}
}

func terminalState(state companionv1.CompanionState) bool {
	return state != companionv1.CompanionState_COMPANION_STATE_UNSPECIFIED &&
		state != companionv1.CompanionState_COMPANION_STATE_INSTALLING
}

type Manager struct {
	programs   sync.Map // program to *programState
	allowed    func(string) bool
	capability CapabilityReader
	pusher     CommandPusher
	artifacts  ArtifactDistributor
	now        func() time.Time
}

const installing = companionv1.CompanionState_COMPANION_STATE_INSTALLING

func NewManager(allowed func(string) bool, pushers ...CommandPusher) *Manager {
	m := &Manager{allowed: allowed, now: time.Now}
	if len(pushers) > 0 {
		m.pusher = pushers[0]
	}
	return m
}

func (m *Manager) SetArtifactDistributor(distributor ArtifactDistributor) { m.artifacts = distributor }

// SetCapabilityReader wires the authenticated current target capability check
// used before sending an inspect command to an agent that cannot host the
// desktop companion.
func (m *Manager) SetCapabilityReader(reader CapabilityReader) { m.capability = reader }

// Request asks for one step in the life of a program on a node.
type Request struct {
	Node string
	// Service is a row of managedservice. Empty is the desktop companion.
	Service string
	Kind    companionv1.CompanionOperationKind
	Version string
	Display string
	Reason  string
	// Source is the file to install for a listed program. The node fetches it
	// from Bridge.
	Source string
	// Artifact places the desktop companion through the artifacts domain.
	Artifact *ArtifactRequest
}

const (
	install = companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL
	inspect = companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT
	upgrade = companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_UPGRADE
	revoke  = companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REVOKE
	remove  = companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REMOVE
)

func (r Request) pending() string {
	switch r.Kind {
	case install:
		return "install_pending"
	case upgrade:
		return "upgrade_pending"
	case revoke:
		return "revoke_pending:" + strings.TrimSpace(r.Reason)
	case remove:
		return "remove_pending"
	}
	return "probe_pending"
}

// DeliverArtifactReceipt advances an install/upgrade only after the signed
// node receipt confirms that the executable reached its target path.

func (m *Manager) DeliverArtifactReceipt(ctx context.Context, distributionID, nodeID string, accepted bool, reason string) bool {
	raw, ok := m.programs.Load(program{nodeID, managedservice.Desktop})
	if !ok || distributionID == "" {
		return false
	}
	state := raw.(*programState)
	state.dispatch.Lock()
	defer state.dispatch.Unlock()
	state.mu.Lock()
	cmd := state.pending
	op := state.current
	if cmd == nil || op.GetArtifactDistributionId() != distributionID {
		state.mu.Unlock()
		return false
	}
	state.pending = nil
	if !accepted {
		state.failure(m.now(), "artifact_placement_failed", strings.TrimSpace(reason))
		state.mu.Unlock()
		return true
	}
	if m.now().Sub(state.updated) >= artifactWait {
		state.failure(m.now(), "artifact_placement_expired", "inspect_companion_before_retrying")
		state.mu.Unlock()
		return true
	}
	state.updated = m.now()
	op.ObservedAt = timestamppb.New(state.updated)
	op.ReasonCode = Request{Kind: cmd.Kind}.pending()
	op.Recovery = "await_node_lifecycle_receipt"
	state.mu.Unlock()
	m.push(ctx, state, cmd)
	return true
}

// A receipt may complete a dispatched operation once. Never let late reports
// overwrite a newer decision or finish an operation still awaiting its binary.
func (m *Manager) Deliver(response *companionv1.CompanionResponse) bool {
	row, known := managedservice.Get(response.GetServiceId())
	raw, ok := m.programs.Load(program{response.GetNodeId(), row.ID})
	if !known || !ok || response.GetOperationId() == "" {
		return false
	}
	state := raw.(*programState)
	state.mu.Lock()
	defer state.mu.Unlock()
	op := state.current
	if op.GetOperationId() != response.OperationId || state.pending != nil || op.State != installing {
		return false
	}
	op.Version = response.Version
	op.State = response.State
	op.ReasonCode = response.ReasonCode
	op.Recovery = response.Recovery
	op.UserLaunchAgent = response.UserLaunchAgent
	op.ObservedAt = proto.CloneOf(response.ObservedAt)
	state.updated = m.now()
	if terminalState(op.State) {
		state.lastTerminal = observationOf(response.GetNodeId(), op)
	}
	return true
}

// ReadBinary gives a node one part of the program its pending command named.
// Nothing else on this computer can be read this way.
func (m *Manager) ReadBinary(node, operation string, offset int64) ([]byte, error) {
	for _, row := range managedservice.All() {
		raw, ok := m.programs.Load(program{node, row.ID})
		if !ok || operation == "" {
			continue
		}
		state := raw.(*programState)
		state.mu.Lock()
		current, source := state.current, state.source
		if current.GetOperationId() != operation || current.State != installing || source == "" {
			state.mu.Unlock()
			continue
		}
		// A slow connection is still a working one.
		state.updated = m.now()
		state.mu.Unlock()
		file, err := os.Open(source) // #nosec G304 -- the owner named this file in the request that made the operation.
		if err != nil {
			return nil, err
		}
		defer file.Close()
		part := make([]byte, binaryPart)
		n, err := file.ReadAt(part, offset)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		return part[:n], nil
	}
	return nil, ErrNoBinary
}

func describe(path string) (digest string, size int64, err error) {
	file, err := os.Open(path) // #nosec G304 -- owner-only request.
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", 0, errors.New("not a program")
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(sum.Sum(nil)), info.Size(), nil
}

const (
	binaryPart = 1 << 20

	// Inspection doubles as readback for the UI's short confirmation loop.
	observationTTL = 15 * time.Second
	receiptWait    = 45 * time.Second
	artifactWait   = 5 * time.Minute
	// A listed program is fetched, started and seen running inside its receipt.
	serviceWait = 3 * time.Minute
)

func (s *programState) fresh(now time.Time) bool {
	switch {
	case s.current == nil:
		return false
	case s.pending != nil:
		return now.Sub(s.updated) < artifactWait
	case s.current.State == installing && s.source != "":
		return now.Sub(s.updated) < serviceWait
	case s.current.State == installing:
		return now.Sub(s.updated) < receiptWait
	default:
		return now.Sub(s.updated) < observationTTL
	}
}

// Do starts one step, or for an inspection returns a recent answer.
func (m *Manager) Do(ctx context.Context, r Request) (*companionv1.CompanionOperation, error) {
	node := r.Node
	if strings.TrimSpace(node) == "" || m.allowed == nil || !m.allowed(node) {
		return nil, ErrTargetUnavailable
	}
	row, ok := managedservice.Get(r.Service)
	if !ok {
		return nil, fmt.Errorf("%w: %q is not a listed program", ErrInvalid, r.Service)
	}
	// A managed inventory connection declines every companion frame before its
	// handler. Report setup needed from the current authenticated profile
	// instead of pushing an inspect command that can only wait forever.
	if r.Kind == inspect && m.capabilityFor(node) == CapabilityManagedInventoryOnly {
		return managedInventoryInspect(node, m.now()), nil
	}
	cmd := &companionv1.CompanionCommand{OperationId: "companion-" + uuid.NewString(), NodeId: node, Kind: r.Kind, Version: r.Version, DisplayId: r.Display}
	if row.ID != managedservice.Desktop {
		cmd.ServiceId = row.ID
		if r.Artifact != nil {
			return nil, fmt.Errorf("%w: a listed program is installed only at its own path", ErrInvalid)
		}
		if r.Kind == install || r.Kind == upgrade {
			var err error
			if cmd.BinarySha256, cmd.BinaryBytes, err = describe(r.Source); err != nil {
				return nil, fmt.Errorf("%w: read the program: %w", ErrInvalid, err)
			}
			cmd.Version = cmd.BinarySha256
		} else {
			r.Source = ""
		}
	}
	raw, _ := m.programs.LoadOrStore(program{node, row.ID}, new(programState))
	state := raw.(*programState)
	state.dispatch.Lock()
	defer state.dispatch.Unlock()
	state.mu.Lock()
	now := m.now()
	if r.Kind == inspect && state.fresh(now) {
		defer state.mu.Unlock()
		return proto.CloneOf(state.current), nil
	}
	if cmd.Version == "" {
		cmd.Version = state.current.GetVersion()
	}
	op := &companionv1.CompanionOperation{OperationId: cmd.OperationId, NodeId: node, ServiceId: cmd.ServiceId, Version: cmd.Version, State: installing, ReasonCode: r.pending(), Recovery: "await_node_lifecycle_receipt", ObservedAt: timestamppb.New(now)}
	state.current, state.updated, state.pending, state.source = op, now, nil, r.Source
	state.kind = r.Kind
	if m.pusher == nil {
		defer state.mu.Unlock()
		return state.failure(now, "companion_transport_unavailable", "connect_the_node_agent"), nil
	}
	if artifact := r.Artifact; artifact != nil {
		if m.artifacts == nil {
			defer state.mu.Unlock()
			return state.failure(now, "artifact_transport_unavailable", "configure_companion_artifact_distribution"), nil
		}
		state.pending = cmd
		state.mu.Unlock()
		decision, err := m.artifacts.Distribute(ctx, *artifact)
		state.mu.Lock()
		if err != nil || decision.Failed || decision.Pending && strings.TrimSpace(decision.DistributionID) == "" {
			defer state.mu.Unlock()
			recovery := strings.TrimSpace(decision.Reason)
			if recovery == "" {
				recovery = "verify_companion_artifact_source"
			}
			return state.failure(m.now(), "artifact_distribution_failed", recovery), nil
		}
		if decision.Pending {
			defer state.mu.Unlock()
			op.ReasonCode = "artifact_pending"
			op.Recovery = "await_artifact_placement_receipt"
			op.ArtifactDistributionId = decision.DistributionID
			state.updated = m.now()
			op.ObservedAt = timestamppb.New(state.updated)
			return proto.CloneOf(op), nil
		}
		state.pending = nil
	}
	state.mu.Unlock()
	return m.push(ctx, state, cmd), nil
}

func (m *Manager) capabilityFor(node string) Capability {
	if m.capability == nil {
		return CapabilityUnknown
	}
	return m.capability(node)
}

// managedInventoryInspect is a read-only capability denial, not a stored
// operation: a fresh replacement agent with a suitable profile must inspect
// normally without waiting for an observation to expire.
func managedInventoryInspect(node string, now time.Time) *companionv1.CompanionOperation {
	return &companionv1.CompanionOperation{
		OperationId: "companion-" + uuid.NewString(),
		NodeId:      node,
		State:       companionv1.CompanionState_COMPANION_STATE_FAILED,
		ReasonCode:  ReasonManagedInventoryOnly,
		Recovery:    RecoveryEnableDesktopCompanion,
		ObservedAt:  timestamppb.New(now),
	}
}

func (m *Manager) push(ctx context.Context, state *programState, cmd *companionv1.CompanionCommand) *companionv1.CompanionOperation {
	var err error
	if !m.allowed(cmd.NodeId) {
		err = ErrTargetUnavailable
	} else {
		err = m.pusher.PushCompanionCommand(ctx, cmd.NodeId, cmd)
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if err != nil && state.current.State == installing {
		return state.failure(m.now(), "companion_delivery_failed", "restore_the_node_channel")
	}
	return proto.CloneOf(state.current)
}

func (s *programState) failure(now time.Time, reason, recovery string) *companionv1.CompanionOperation {
	s.pending = nil
	s.updated = now
	s.current.State = companionv1.CompanionState_COMPANION_STATE_FAILED
	s.current.ReasonCode = reason
	s.current.Recovery = recovery
	s.current.ObservedAt = timestamppb.New(now)
	s.lastTerminal = observationOf(s.current.GetNodeId(), s.current)
	return proto.CloneOf(s.current)
}

// DesktopObservations returns the read-only desktop companion projection for
// the roster watch cursor. It locks each state just long enough to copy the
// stable fields and never starts probes, changes state, or reads time.
func (m *Manager) DesktopObservations() []DesktopObservation {
	out := make([]DesktopObservation, 0)
	m.programs.Range(func(key, value any) bool {
		row, ok := key.(program)
		if !ok || row.service != managedservice.Desktop {
			return true
		}
		state, ok := value.(*programState)
		if !ok {
			return true
		}
		state.mu.Lock()
		var observation *DesktopObservation
		if state.current != nil {
			if state.current.GetState() == installing && state.kind == inspect {
				if state.lastTerminal != nil {
					copied := *state.lastTerminal
					observation = &copied
				}
			} else {
				observation = observationOf(row.node, state.current)
			}
		}
		state.mu.Unlock()
		if observation != nil {
			out = append(out, *observation)
		}
		return true
	})
	sort.Slice(out, func(i, j int) bool { return out[i].NodeID < out[j].NodeID })
	return out
}
