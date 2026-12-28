package desktoplink

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/platform-go/nodestate"
	"vrooli-bridge/internal/onboard/ssh"
	"vrooli-bridge/internal/registry"
)

// AgentUpdates is wired by the controller. Neither the caller nor the peer
// supplies a build path, artifact reference, command, or platform.
type AgentUpdates struct {
	Build func(context.Context, string) ([]byte, error)
	Idle  func(context.Context, string) bool
}

type UpdateReceipt struct {
	BuildSHA256, InstalledSHA256 string
	Changed                      bool
}

func (m *Manager) UpdatePairedAgent(ctx context.Context, e registry.Enrollment, dryRun bool) (UpdateReceipt, error) {
	var receipt UpdateReceipt
	if !e.Valid() || e.Generation < 1 || database.IsTestMode(ctx) {
		return receipt, registry.ErrEnrollmentChanged
	}
	m.mu.Lock()
	l, ok := m.running[e.MachineID]
	if !ok || l.Enrollment != e || l.ctx.Err() != nil || m.handler == nil || m.updates.Build == nil || m.updates.Idle == nil {
		m.mu.Unlock()
		return receipt, errors.New("this exact enrollment needs an enabled, verified Mac desktop link")
	}
	if m.loginBusy(e.NodeID) {
		m.mu.Unlock()
		return receipt, errors.New("close the Mac sign-in session before updating")
	}
	if m.updating[e.MachineID] {
		m.mu.Unlock()
		return receipt, errors.New("this Mac already has an agent update in progress")
	}
	m.updating[e.MachineID] = true
	m.wg.Add(1)
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.updating, e.MachineID)
		m.mu.Unlock()
		m.wg.Done()
	}()

	ctx, cancel := context.WithTimeout(ctx, 7*time.Minute)
	defer cancel()
	stop := context.AfterFunc(l.ctx, cancel)
	defer stop()
	peer, node, err := m.resolveNode(ctx, e, viaDesktop)
	if err != nil || identity(peer) != l.digest {
		return receipt, registry.ErrEnrollmentChanged
	}
	arch := node.BinaryArch
	if arch == "" {
		arch = node.Arch
	}
	if arch != "amd64" && arch != "arm64" {
		return receipt, errors.New("this Mac has no supported agent architecture")
	}
	// The same authorization must still hold after both slow operations.
	// Never sign an installation on an enrollment that changed during upload.
	check := func(idle bool) error {
		if ctx.Err() != nil || l.ctx.Err() != nil {
			return errors.New("paired agent update cancelled or expired")
		}
		now, err := m.resolve(ctx, e, viaDesktop)
		if err != nil || now != peer {
			return registry.ErrEnrollmentChanged
		}
		if !m.online(e.NodeID) {
			return errors.New("the reviewed Mac must be online")
		}
		if idle && !m.updates.Idle(ctx, e.NodeID) {
			return errors.New("wait until the Mac has no active runs or interactive sessions")
		}
		return nil
	}
	if err := check(true); err != nil || dryRun {
		return receipt, err
	}
	build, err := m.updates.Build(ctx, arch)
	if err != nil || len(build) == 0 || len(build) > nodestate.MaxAgentBuildBytes {
		return receipt, errors.New("could not build this Mac's Bridge agent on the controller")
	}
	if err := check(true); err != nil {
		return receipt, err
	}
	receipt, err = m.transfer(ctx, peer, e.NodeID, build, func() error { return check(true) })
	if err != nil {
		return UpdateReceipt{}, err
	}
	if err := check(false); err != nil {
		return UpdateReceipt{}, errors.New("Mac reported success but the reviewed pairing could not be confirmed")
	}
	return receipt, nil
}

func (m *Manager) transfer(ctx context.Context, p ssh.DesktopPeer, node string, build []byte, authorize func() error) (UpdateReceipt, error) {
	var empty UpdateReceipt
	digest := sha256.Sum256(build)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	c, err := m.keys.StagePairedAgent(ctx, p, len(build), digest)
	if err != nil {
		return empty, errors.New("could not open this Mac's verified agent update connection")
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	if err := c.SetDeadline(deadline); err != nil {
		return empty, errors.New("could not bound the agent update connection")
	}
	if n, err := c.Write(build); err != nil || n != len(build) {
		return empty, errors.New("could not transfer the complete Mac agent build")
	}
	var challenge [32]byte
	if _, err := io.ReadFull(c, challenge[:]); err != nil {
		return empty, errors.New("the Mac did not verify and start the staged agent")
	}
	if err := authorize(); err != nil {
		return empty, err
	}
	signature := m.signer.Sign(nodestate.AgentUpdateProof(node, digest, challenge))
	if len(signature) != ed25519.SignatureSize {
		return empty, errors.New("controller signing unavailable")
	}
	if n, err := c.Write(signature); err != nil || n != len(signature) {
		return empty, errors.New("could not authorize the staged agent")
	}
	// A clean EOF lets the staged file's cleanup trap finish. A receipt has
	// exactly one status byte and, on success, one digest. Never surface text
	// written by the remote login as part of an operator-facing error.
	result, err := io.ReadAll(io.LimitReader(c, 1+sha256.Size+1))
	if err != nil || len(result) == 0 {
		return empty, errors.New("connection ended before confirmation. Inspect this enrollment before retrying")
	}
	state := nodestate.AgentUpdateState(result[0])
	if state != nodestate.AgentUpdated && state != nodestate.AgentCurrent {
		return empty, updateError(state)
	}
	if len(result) != 1+sha256.Size || [32]byte(result[1:]) == [32]byte{} {
		return empty, errors.New("invalid installed agent digest")
	}
	return UpdateReceipt{BuildSHA256: hex.EncodeToString(digest[:]), InstalledSHA256: hex.EncodeToString(result[1:]), Changed: state == nodestate.AgentUpdated}, nil
}

func updateError(state nodestate.AgentUpdateState) error {
	switch state {
	case nodestate.AgentInvalidPairing:
		return errors.New("the Mac declined the signed update for this pairing")
	case nodestate.AgentUnmanagedApp:
		return errors.New("expected the paired login's locally signed Vrooli Bridge app")
	case nodestate.AgentUnmanagedService:
		return errors.New("the installed launchd service does not match this login, app and pairing")
	case nodestate.AgentUnexpectedProcess:
		return errors.New("launchd did not report a running process for the expected job, executable and user")
	case nodestate.AgentStateUnavailable:
		return errors.New("the installed agent has no connected status for its running process")
	case nodestate.AgentRestartDenied:
		return errors.New("the paired login cannot restart this system launchd job noninteractively")
	case nodestate.AgentStagingFailed:
		return errors.New("the Mac could not stage and verify the signed app")
	case nodestate.AgentSwapFailed:
		return errors.New("the filesystem declined the atomic app exchange. The original app remains installed")
	case nodestate.AgentUpdateBusy:
		return errors.New("the paired login already has an agent update in progress")
	case nodestate.AgentRolledBack:
		return errors.New("the new agent failed to reconnect. The original app was restored and confirmed online")
	case nodestate.AgentRollbackUnconfirmed:
		return errors.New("the Mac could not confirm recovery. Inspect the original service and retained backup before retrying")
	default:
		return errors.New("unexpected paired agent update receipt")
	}
}
