//go:build linux

package orchestration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"agent-manager/internal/adapters/webconsole"

	"github.com/vrooli/cli-core/cliutil"
	"golang.org/x/sys/unix"
)

const nativeTargetCredentialPath = "/native-target-credential"

// StartNativeTargetBroker serves dedicated target credentials on the owner's
// host-scoped socket. Isolated variants receive a separate address.
func (o *Orchestrator) StartNativeTargetBroker() (func() error, error) {
	socket := cliutil.WorkspaceTargetCredentialSocket()
	if socket == cliutil.AgentCredentialSocket() {
		return nil, errors.New("native target broker requires a dedicated socket")
	}
	return o.startCredentialBrokerAt(socket, true)
}

type nativeTargetCredential struct {
	Token        string `json:"token"`
	GrantReceipt string `json:"grant_receipt"`
}

func (o *Orchestrator) serveNativeTargetCredential(w http.ResponseWriter, r *http.Request, peer authorizationPeer) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	kind, target := query.Get("kind"), query.Get("target")
	if err != nil || len(query) != 2 || len(query["kind"]) != 1 || len(query["target"]) != 1 ||
		!validNativeTargetSelector(kind, target) || len(r.Header.Values(cliutil.HeaderAgentIdentityToken)) != 0 {
		writeNativeTargetBrokerError(w, http.StatusBadRequest, "invalid_native_target_selector")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	credential, err := o.resolveNativeTargetCredential(ctx, peer, kind, target)
	switch {
	case errors.Is(err, errNativeTargetNotEnrolled):
		writeNativeTargetBrokerError(w, http.StatusNotFound, "native_target_not_enrolled")
	case errors.Is(err, ErrNativeTargetRefused):
		writeNativeTargetBrokerError(w, http.StatusForbidden, "native_target_refused")
	case err != nil:
		writeNativeTargetBrokerError(w, http.StatusServiceUnavailable, "native_target_unavailable")
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(credential)
	}
}

func writeNativeTargetBrokerError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code})
}

func (o *Orchestrator) resolveNativeTargetCredential(ctx context.Context, peer authorizationPeer, kind, target string) (nativeTargetCredential, error) {
	var zero nativeTargetCredential
	grants, err := o.nativeTargetCandidates(kind, target)
	if err != nil {
		return zero, err
	}
	// The kernel pins the connecting task's incarnation. Opening a pidfd
	// from its numeric PID would admit a replacement that reused that PID.
	pidfd, err := nativeTargetPeerPIDFD(peer)
	if err != nil {
		return zero, ErrNativeTargetUnavailable
	}
	defer unix.Close(pidfd)
	if !nativeTargetPeerAlive(pidfd) {
		return zero, ErrNativeTargetRefused
	}
	ancestry, err := collectLocalPeerAncestry(ctx, peer.pid, cliutil.ObserveProcessBinding, readLocalProcessStat)
	if err != nil {
		return zero, ErrNativeTargetUnavailable
	}
	proofs := make(map[webconsole.NativeInvocationBinding]nativeInvocation)
	var selected *nativeTargetGrant
	for i := range grants {
		invocation := grants[i].invocation
		if !nativeTargetProcessAncestor(ancestry, invocation.Process) {
			continue
		}
		proof, observed := proofs[invocation.Binding]
		if !observed {
			proof, err = o.readNativeTargetInvocation(ctx, invocation.Binding)
			if err != nil && !errors.Is(err, ErrNativeTargetRefused) {
				return zero, err
			}
			proofs[invocation.Binding] = proof
		}
		if proof != invocation || !o.now().Before(grants[i].decision.ExpiresAt) {
			continue
		}
		if selected != nil {
			return zero, ErrNativeTargetRefused
		}
		selected = &grants[i]
	}
	if selected == nil {
		return zero, ErrNativeTargetRefused
	}
	if _, err := recheckLocalPeerAncestry(ctx, ancestry, cliutil.ObserveProcessBinding, readLocalProcessStat); err != nil ||
		!nativeTargetPeerAlive(pidfd) || !o.now().Before(selected.decision.ExpiresAt) {
		return zero, ErrNativeTargetRefused
	}
	receipt := selected.decision.GrantReceipt
	return nativeTargetCredential{Token: o.nativeTargetToken(receipt), GrantReceipt: receipt}, nil
}

func (o *Orchestrator) nativeTargetCandidates(kind, target string) ([]nativeTargetGrant, error) {
	authority := &o.nativeTargets
	authority.mu.Lock()
	defer authority.mu.Unlock()
	var grants []nativeTargetGrant
	known := false
	now := o.now()
	for key, grant := range authority.grants {
		if key.kind == kind && key.target == target {
			known = true
			if now.Before(grant.decision.ExpiresAt) {
				grants = append(grants, grant)
			}
		}
	}
	if !known {
		return nil, errNativeTargetNotEnrolled
	}
	if len(grants) == 0 {
		return nil, ErrNativeTargetRefused
	}
	return grants, nil
}

func nativeTargetProcessAncestor(ancestry []processAncestryEntry, root cliutil.ProcessBinding) bool {
	for i, entry := range ancestry {
		if entry.binding.UID != root.UID || entry.binding.Cgroup != root.Cgroup {
			return false
		}
		if entry.binding == root {
			return i > 0
		}
	}
	return false
}

func nativeTargetPeerPIDFD(peer authorizationPeer) (int, error) {
	if peer.conn == nil {
		return -1, ErrNativeTargetUnavailable
	}
	raw, err := peer.conn.SyscallConn()
	if err != nil {
		return -1, err
	}
	var pidfd int
	var socketErr error
	if err := raw.Control(func(fd uintptr) {
		pidfd, socketErr = unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_PEERPIDFD)
	}); err != nil {
		return -1, err
	}
	return pidfd, socketErr
}

func nativeTargetPeerAlive(pidfd int) bool {
	ready, err := unix.Poll([]unix.PollFd{{Fd: int32(pidfd), Events: unix.POLLIN}}, 0)
	return err == nil && ready == 0
}
