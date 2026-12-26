package deviceworkspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

const (
	isolatedGrant = "isolated-android:"
	emulatorIdle  = 5 * time.Minute
	maxGuests     = 2
)

type emulatorProvider interface {
	AgentTargetService
	ShareDeviceTarget(context.Context, control.DeviceTargetRunBinding, string, string) (control.DeviceTarget, error)
}

func openGuest(ctx context.Context, owner, _ string, _ bool) (*control.IsolatedAndroid, emulatorProvider, error) {
	session, err := control.StartIsolatedAndroid(ctx, owner)
	if err != nil {
		return nil, nil, err
	}
	return session, session.Service, nil
}

// Resolve only an ordinary active invocation. Operation grants, workspace
// receipts and caller-supplied target IDs cannot allocate an emulator.
func (a *agentManagerAuthority) ordinaryRun(ctx context.Context, token string) (control.DeviceTargetRunBinding, error) {
	var zero control.DeviceTargetRunBinding
	if a.resolve == nil || token == "" || cliutil.IsWorkspaceTargetCredential(token) {
		return zero, ErrAgentRunRefused
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	base, err := a.resolve(ctx)
	if err != nil {
		return zero, ErrAgentRunUnavailable
	}
	request, err := agentManagerRequest(ctx, base, provenance.VerifyPath, map[string]any{"token": token, "verify_session_binding": true})
	if err != nil {
		return zero, err
	}
	response, err := a.client.Do(request)
	if err != nil {
		return zero, ErrAgentRunUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return zero, ErrAgentRunRefused
	}
	var result cliutil.VerifyResult
	decoder := json.NewDecoder(io.LimitReader(response.Body, 32<<10))
	if response.StatusCode != http.StatusOK || decoder.Decode(&result) != nil || decoder.Decode(new(any)) != io.EOF {
		return zero, ErrAgentRunUnavailable
	}
	claims := result.Claims
	if !result.Valid || claims == nil || result.RunStatus != "running" || claims.Meta["authorization_id"] != "" {
		return zero, ErrAgentRunRefused
	}
	id, err := uuid.Parse(claims.RunID)
	deadline := time.Unix(claims.ExpiresAt, 0).UTC()
	if err != nil || id == uuid.Nil || !time.Now().Before(deadline) {
		return zero, ErrAgentRunRefused
	}
	owner := claims.Subject
	if owner == "" {
		owner = "agent-run:" + id.String()
	}
	hash := sha256.Sum256([]byte(owner))
	return control.DeviceTargetRunBinding{Owner: hex.EncodeToString(hash[:]), RunID: id, ExpiresAt: deadline}, nil
}

func (a *agentManagerAuthority) OpenIsolated(ctx context.Context, token string) (control.DeviceTarget, error) {
	var empty control.DeviceTarget
	binding, err := a.ordinaryRun(ctx, token)
	if err != nil {
		return empty, err
	}
	pool := &a.emulators
	pool.mu.Lock()
	if pool.closed || pool.open == nil {
		pool.mu.Unlock()
		return empty, ErrAgentRunUnavailable
	}
	if active := pool.guests[binding.RunID]; active != nil {
		current, provider := active.binding, active.provider
		pool.mu.Unlock()
		if current.TargetID == "" {
			return empty, control.ErrAndroidEmulatorBusy
		}
		if !pool.authorized(current, binding, true) {
			return empty, ErrAgentRunRefused
		}
		target, err := provider.GetDeviceTarget(ctx, current.TargetID, current.Owner)
		if err != nil {
			return empty, err
		}
		assigned, epoch, err := provider.DeviceTargetAgentTurn(ctx, current.TargetID)
		if err != nil || assigned != current || target.ControlID != epoch {
			return empty, control.ErrDeviceTargetLease
		}
		return target, nil
	}
	g, err := pool.reserveLocked(binding.RunID, binding.Owner, binding.ExpiresAt, false)
	pool.mu.Unlock()
	if err != nil {
		return empty, err
	}
	binding.ExpiresAt, _ = g.ctx.Deadline()
	var target control.DeviceTarget
	err = pool.start(ctx, g, func(boot context.Context, session *control.IsolatedAndroid, provider emulatorProvider) (control.DeviceTargetRunBinding, error) {
		binding.TargetID = session.Target.ID
		binding.GrantReceipt = isolatedGrant + uuid.NewString()
		if err := a.verifyRun(boot, token, binding); err != nil {
			return binding, err
		}
		target, err = provider.ShareDeviceTarget(boot, binding, "", session.Target.ControlID)
		return binding, err
	})
	return target, err
}

func (a *agentManagerAuthority) verifyRun(ctx context.Context, token string, binding control.DeviceTargetRunBinding) error {
	current, err := a.ordinaryRun(ctx, token)
	if err != nil {
		return err
	}
	if current.RunID != binding.RunID || current.Owner != binding.Owner || current.ExpiresAt.Before(binding.ExpiresAt) {
		return ErrAgentRunRefused
	}
	return nil
}

func (a *agentManagerAuthority) StopIsolated(binding control.DeviceTargetRunBinding) error {
	pool := &a.emulators
	pool.mu.Lock()
	g := pool.targetLocked(binding.TargetID)
	if g == nil || g.binding != binding {
		pool.mu.Unlock()
		return nil
	}
	if g.studio {
		g.binding = control.DeviceTargetRunBinding{}
		g.agentOwner = ""
		pool.mu.Unlock()
		return nil
	}
	g.cancel()
	pool.mu.Unlock()
	<-g.done
	return g.closeErr
}

func (a *agentManagerAuthority) Close() {
	pool := &a.emulators
	pool.mu.Lock()
	pool.closed = true
	var guests []*guest
	for _, g := range pool.guests {
		g.cancel()
		guests = append(guests, g)
	}
	pool.mu.Unlock()
	for _, g := range guests {
		<-g.done
	}
}

func (a *agentManagerAuthority) DeviceTargetGrantActive(ctx context.Context, binding control.DeviceTargetRunBinding) (bool, error) {
	if strings.HasPrefix(binding.GrantReceipt, isolatedGrant) {
		return a.emulators.authorized(binding, control.DeviceTargetRunBinding{}, false), nil
	}
	return a.status.DeviceTargetGrantActive(ctx, binding)
}

func agentEmulator(authority AgentRunAuthority) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token, ok := agentTargetCredential(r.Header)
		if authority == nil || !ok || cliutil.IsWorkspaceTargetCredential(token) {
			writeRefusal(w, 401, "agent_identity_required", "Use an active Agent Manager run to open a fresh emulator.")
			return
		}
		if r.ContentLength != 0 || r.URL.RawQuery != "" || len(r.Header.Values(ControlHeader)) != 0 {
			writeRefusal(w, 400, "unexpected_selector", "A fresh emulator does not accept a target or profile selector.")
			return
		}
		target, err := authority.OpenIsolated(r.Context(), token)
		switch {
		case errors.Is(err, ErrAgentRunRefused):
			writeRefusal(w, 403, "agent_identity_refused", "Use an active ordinary Agent Manager run to open a fresh emulator.")
		case errors.Is(err, ErrAgentRunUnavailable):
			writeRefusal(w, 503, "agent_authority_unavailable", ErrAgentRunUnavailable.Error())
		case err != nil:
			writeError(w, err)
		default:
			writeJSON(w, 200, target)
		}
	}
}

// The target ID selects a candidate only. requireAgent still verifies the
// exact live binding and epoch before reading any frame or applying input.
func (a *agentManagerAuthority) targetService(id string, fallback AgentTargetService) AgentTargetService {
	pool := &a.emulators
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if g := pool.targetLocked(id); g != nil {
		return g.provider
	}
	return fallback
}
