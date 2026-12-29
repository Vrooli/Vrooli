package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/config"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

// The resident worker stays supervised and loaded during a companion update.
type residentOwner struct {
	controller *Controller
	manifest   ResourceManifest
	supervisor *ManagedServiceSupervisor
	dir        string
}

func residentFor(name string) (residentOwner, error) {
	if !activityedge.RequiresResidentAdmission(name) {
		return residentOwner{}, fmt.Errorf("no managed resident for %q", name)
	}
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return residentOwner{}, err
	}
	home, err := config.HomeDir()
	if err != nil {
		return residentOwner{}, err
	}
	c := NewController(root, home)
	m, err := c.ResourceManifest(name)
	if err != nil {
		return residentOwner{}, err
	}
	if m.Name != name || !hasManagedResident(m) || m.Driver != accelBridgeManagedService {
		return residentOwner{}, fmt.Errorf("%s requires a private managed worker", name)
	}
	s, _, err := managedServiceSupervisorFor(name)
	if err != nil {
		return residentOwner{}, err
	}
	dir, err := resolveCompanionDir(name)
	return residentOwner{controller: c, manifest: m, supervisor: s, dir: dir}, err
}

// ResolveResidentPlacement proves the supervisor and worker assignment from
// the resource CLI. The edge verifies its own identity and the live Unix peer.
func ResolveResidentPlacement(ctx context.Context, name string) (activityedge.ResidentPlacement, error) {
	r, err := residentFor(name)
	if err != nil {
		return activityedge.ResidentPlacement{}, err
	}
	p, err := r.observed(ctx)
	if err != nil {
		return activityedge.ResidentPlacement{}, err
	}
	if p.Edge.PID != os.Getpid() {
		return activityedge.ResidentPlacement{}, fmt.Errorf("the managed %s edge changed", name)
	}
	return p, nil
}

func (r residentOwner) observed(ctx context.Context) (activityedge.ResidentPlacement, error) {
	var zero activityedge.ResidentPlacement
	state, live, err := r.supervisor.Status()
	if err != nil {
		return zero, err
	}
	if !live {
		return zero, fmt.Errorf("%s worker is not running", r.manifest.Name)
	}
	p, err := observeManagedResident(ctx, r.manifest, r.supervisor)
	if err != nil {
		return zero, err
	}
	if p.Owner.PID != state.PID {
		return zero, fmt.Errorf("worker changed during observation")
	}
	if err := verifyManagedWhisperServing(ctx, r.manifest, state); err != nil {
		return zero, err
	}
	health, err := r.controller.runResourceHealthChecks(ctx, r.manifest)
	if err != nil {
		return zero, err
	}
	if !health.Serving {
		return zero, fmt.Errorf("%s worker unavailable: %s", r.manifest.Name, health.Message)
	}
	return p, nil
}

func (r residentOwner) budget(ctx context.Context, cpu bool) (capacity.CapacityClaim, error) {
	if cpu {
		return capacity.CapacityClaim{}, nil
	}
	store, err := capacity.NewSQLiteStore(ctx, capacity.Config{ReadOnly: true})
	if err != nil {
		return capacity.CapacityClaim{}, err
	}
	defer store.Close()
	return capacity.ResidentBudget(ctx, store, r.manifest.Name)
}

func (r residentOwner) control() string { return filepath.Join(r.dir, "activity-edge.control.sock") }

// ResidentReconciliation reports observed bytes held before and after the
// owner handoff without exposing launch arguments or environment variables.
type ResidentReconciliation struct {
	Resource      string `json:"resource"`
	Action        string `json:"action"`
	OwnerPID      int    `json:"owner_pid"`
	PreviousPID   int    `json:"previous_pid"`
	EdgePID       int    `json:"edge_pid"`
	BridgePID     int    `json:"bridge_pid"`
	Mode          string `json:"mode,omitempty"`
	Verified      bool   `json:"verified"`
	PendingIdle   bool   `json:"pending_idle"`
	Activity      string `json:"activity,omitempty"`
	PreviousBytes int64  `json:"previous_bytes"`
	HeldBytes     int64  `json:"held_bytes"`
	WorkBytes     int64  `json:"work_bytes"`
}

type residentPair struct {
	edge, bridge                ResourceCompanion
	legacy, refresh, controller bool
}

// Check both tracked generations and their full invocation. Upgrading an
// installed CLI unlinks the old inode, which remains valid until drained.
func (r residentOwner) pair(p activityedge.ResidentPlacement, network *activityEdgeNamespace) (residentPair, error) {
	var pair residentPair
	name := r.manifest.Name
	bin, err := exec.LookPath("resource-" + name)
	if err != nil {
		return pair, err
	}
	self, err := os.Executable()
	if err != nil {
		return pair, err
	}
	if self != bin {
		return pair, fmt.Errorf("expected installed CLI %q", bin)
	}
	return r.verifyPair(p, network, bin)
}

func (r residentOwner) verifyPair(p activityedge.ResidentPlacement, network *activityEdgeNamespace, bin string) (residentPair, error) {
	var pair residentPair
	name := r.manifest.Name
	if network == nil || p.Resource != name || p.Bridge.PID == p.Edge.PID || p.Owner.PID <= 1 {
		return pair, fmt.Errorf("invalid private placement for %s", name)
	}
	for _, c := range r.manifest.Companions {
		var expected []string
		var b cliutil.ProcessBinding
		switch c.Name {
		case manifestpkg.ActivityEdgeCompanionName:
			if pair.edge.Name != "" {
				return pair, fmt.Errorf("duplicate %s activity edge", name)
			}
			pair.edge, b = c, p.Edge
			expected = companionLaunchArgs(name, c, r.dir, p.Owner.PID)
			if !activityEdgeProcessMatches(b.PID, bin, expected) {
				pair.legacy = true
				expected = append(append([]string{}, c.Args...), "--parent-pid", strconv.Itoa(p.Owner.PID))
			}
		case manifestpkg.UpstreamBridgeCompanionName:
			if pair.bridge.Name != "" {
				return pair, fmt.Errorf("duplicate %s bridge", name)
			}
			pair.bridge, b = c, p.Bridge
			expected = append(companionLaunchArgs(name, c, r.dir, p.Owner.PID),
				"--socket", network.SocketPath, "--upstream", fmt.Sprintf("127.0.0.1:%d", network.UpstreamPort), "--peer-pid", strconv.Itoa(p.Edge.PID))
		default:
			continue
		}
		if !c.Required || c.Command != "resource-"+name || !activityEdgeProcessMatches(b.PID, bin, expected) {
			return pair, fmt.Errorf("cannot verify %s %s executable and arguments", name, c.Name)
		}
		for _, suffix := range []string{".pid", ".state"} {
			if pid, ok := readCompanionPID(filepath.Join(r.dir, c.Name+suffix)); !ok || pid != b.PID {
				return pair, fmt.Errorf("%s %s tracking changed", name, c.Name)
			}
		}
		pair.refresh = pair.refresh || companionExecutableReplaced(b.PID, bin)
	}
	if pair.edge.Name == "" || pair.bridge.Name == "" {
		return pair, fmt.Errorf("missing managed companion declarations for %s", name)
	}
	pair.refresh = pair.refresh || pair.legacy
	return pair, nil
}

// ReconcileResident replaces only the request edge and its single-peer
// bridge. It takes the lifecycle locks in the same order as a worker update.
func ReconcileResident(ctx context.Context, name string, check bool) (ResidentReconciliation, error) {
	out := ResidentReconciliation{Resource: name}
	r, err := residentFor(name)
	if err != nil {
		return out, err
	}
	unlock, err := acquireManagedLifecycleLocks(ctx, r.manifest)
	if err != nil {
		return out, err
	}
	defer unlock()
	if err = ensureManagedUpdateLifecycleAvailable(name, "capacity reconcile"); err != nil {
		return out, err
	}
	p, err := r.observed(ctx)
	if err != nil {
		return out, err
	}
	network, err := readActivityEdgeNamespace(r.manifest)
	if err != nil {
		return out, err
	}
	pair, err := r.pair(p, network)
	if err != nil {
		return out, err
	}
	before, err := r.budget(ctx, p.CPU)
	if err != nil {
		return out, err
	}
	out = ResidentReconciliation{Resource: name, OwnerPID: p.Owner.PID, PreviousPID: p.Edge.PID, EdgePID: p.Edge.PID, BridgePID: p.Bridge.PID,
		Activity: before.ActivityState, PreviousBytes: before.AmountBytes, HeldBytes: before.AmountBytes, WorkBytes: before.PreferredBytes, Action: "current"}
	if pair.refresh {
		out.Action = "would_refresh"
		if _, err := proveWhisperInferenceOwner(ctx, r.controller, r.manifest, r.supervisor); err != nil {
			return out, err
		}
		if _, err := exec.LookPath("nsenter"); err != nil {
			return out, fmt.Errorf("private bridge launcher unavailable: %w", err)
		}
		if !pair.legacy {
			pair.controller, err = activityedge.ControlSocketSupportsResidentAdmission(ctx, r.control(), name, p.Edge)
			if err != nil {
				return out, fmt.Errorf("verify current edge before drain: %w", err)
			}
		}
		if check && pair.legacy {
			return out, nil // The old parent-bound launch has no control socket.
		}
	}
	if pair.refresh && !check {
		if !p.CPU && (before.Protected || before.ActivityState != capacity.ActivityIdle) {
			return out, fmt.Errorf("%s has active or protected work, retry when idle", name)
		}
		p, err = r.refresh(ctx, p, pair, network)
		if err != nil {
			return out, err
		}
		out.Action = "refreshed"
		out.EdgePID, out.BridgePID = p.Edge.PID, p.Bridge.PID
	}
	if !check {
		if err := activityedge.ControlSocketReconcileResident(ctx, r.control(), p.Edge); err != nil {
			return out, err
		}
		if !pair.refresh {
			out.Action = "reconciled"
		}
	}
	if err := out.inspect(ctx, r.control(), p); err != nil {
		return out, err
	}
	if !out.Verified && !check {
		return out, fmt.Errorf("unverified %s resident after reconciliation", name)
	}
	after, err := r.budget(ctx, p.CPU)
	if err != nil {
		return out, err
	}
	if before.ClaimID != after.ClaimID {
		return out, fmt.Errorf("%s reservation changed during reconciliation", name)
	}
	out.Activity, out.HeldBytes = after.ActivityState, after.AmountBytes
	return out, nil
}

// A different CLI on disk says nothing about the admission gate currently
// serving clients. Report its proof independently of the proposed refresh.
func (out *ResidentReconciliation) inspect(ctx context.Context, socket string, p activityedge.ResidentPlacement) error {
	status, err := activityedge.ControlSocketResidentStatus(ctx, socket, p.Edge)
	if errors.Is(err, activityedge.ErrResidentStatusUnsupported) && out.Action == "would_refresh" {
		return nil
	}
	if err != nil {
		return err
	}
	out.Mode, out.PendingIdle = status.Mode, status.PendingIdle
	out.Verified = status.Resource == p.Resource && status.Verified && status.Placement != nil && *status.Placement == p
	return nil
}

// A drain blocks new work and waits for final activity accounting. Legacy
// parent-bound edges exit gracefully as part of the drain. Once stopped, use
// a bounded completion context so a disconnected CLI cannot strand the pair.
func (r residentOwner) refresh(ctx context.Context, p activityedge.ResidentPlacement, pair residentPair, network *activityEdgeNamespace) (activityedge.ResidentPlacement, error) {
	name := r.manifest.Name
	if err := drainActivityEdgeForRestart(ctx, r.manifest, p.Owner.PID); err != nil {
		if !pair.legacy {
			return p, errors.Join(err, controlResourceActivityEdge(context.WithoutCancel(ctx), name, "resume"))
		}
		return p, err
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	for _, b := range []cliutil.ProcessBinding{p.Owner, p.Bridge, p.Edge} {
		if pair.legacy && b == p.Edge {
			continue
		}
		if now, err := cliutil.ObserveProcessBinding(b.PID); err != nil || now != b {
			return p, fmt.Errorf("managed %s process %d changed during drain", name, b.PID)
		}
	}
	if !pair.legacy {
		if err := stopCompanion(name, pair.edge); err != nil {
			return p, err
		}
	}
	// startCompanionWithNetwork replaces the bridge if its peer PID changed.
	// Replace it explicitly here, including when only its binary was stale.
	if err := stopCompanion(name, pair.bridge); err != nil {
		return p, fmt.Errorf("retire %s bridge: %w", name, err)
	}
	network.ownerReconciles = !pair.controller
	for _, c := range []ResourceCompanion{pair.edge, pair.bridge} {
		if err := startCompanionWithNetwork(name, c, r.manifest.Orchestration.RecoveryAttempts, p.Owner.PID, network, false); err != nil {
			return p, fmt.Errorf("restore %s %s: %w", name, c.Name, err)
		}
	}
	if err := waitForManagedServiceHealth(finish, r.controller, r.manifest); err != nil {
		return p, err
	}
	if err := publishWhisperInferenceOwner(finish, r.controller, r.manifest, r.supervisor); err != nil {
		return p, err
	}
	next, err := r.observed(finish)
	if err != nil {
		return p, err
	}
	if next.Owner != p.Owner || next.CPU != p.CPU {
		return p, fmt.Errorf("%s worker changed during companion replacement", name)
	}
	// A controller-bound edge must keep its downgrade protocol across an
	// upgrade. An owner-bound edge must never claim this capability.
	if pair.controller {
		if err := activityedge.ControlSocketBindResident(finish, r.control(), next); err != nil {
			return p, fmt.Errorf("restore controller enrollment: %w", err)
		}
	}
	return next, nil
}
