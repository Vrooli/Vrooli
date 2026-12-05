package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliutil"
)

type nativeTargetAuthority interface {
	AuthorizeNativeTargetShare(context.Context, orchestration.NativeTargetSelection) (orchestration.NativeTargetAuthorization, error)
	VerifyNativeTargetGrant(context.Context, string, string, string, string) (orchestration.NativeTargetAuthorization, error)
	NativeTargetGrantActive(context.Context, orchestration.NativeTargetAuthorization) (bool, error)
}

const nativeBrowserTargetStatusPath = "/api/v1/browser/targets/native-status"

// These routes verify a receipt and, for execution, its dedicated token in
// the handler. They do not establish a general Agent Manager principal.
func isNativeTargetVerification(r *http.Request) bool {
	if r.Method != http.MethodPost || len(r.Header.Values(cliutil.HeaderAgentIdentityToken)) != 0 ||
		len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("Cookie")) != 0 {
		return false
	}
	tokens := r.Header.Values(cliutil.HeaderWorkspaceTargetCredential)
	switch r.URL.Path {
	case nativeBrowserTargetStatusPath:
		return len(tokens) == 0
	case browserTargetAuthorizePath, deviceTargetAuthorizePath:
		return len(tokens) == 1 && cliutil.IsWorkspaceTargetCredential(tokens[0])
	default:
		return false
	}
}

func (h *Handler) nativeTargetAuthority() nativeTargetAuthority {
	authority, _ := h.svc.RunService.(nativeTargetAuthority)
	return authority
}

func writeNativeTargetRefusal(w http.ResponseWriter, err error) {
	if errors.Is(err, orchestration.ErrNativeTargetRefused) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "native_target_refused"})
		return
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "native_target_authority_unavailable"})
}

func exactBrowserTargetOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" &&
		u.Host == strings.ToLower(u.Host) && u.User == nil && u.Path == "" && u.RawQuery == "" &&
		u.Fragment == "" && !u.ForceQuery && origin == u.Scheme+"://"+u.Host && !strings.Contains(u.Host, "*")
}

func nativeBrowserDecision(grant orchestration.NativeTargetAuthorization, req browserTargetAuthorizationRequest) browserTargetAuthorization {
	return browserTargetAuthorization{
		TargetID: req.TargetID, RunID: grant.RunID, OwnerKey: grant.OwnerKey, GrantReceipt: grant.GrantReceipt,
		ProfileID: "aquila-shared-origin", View: true, Native: true, AllowedOrigins: []string{grant.BrowserOrigin},
		MaxActions: 60, MaxBytes: 16 << 20,
		InvocationStartedAt: grant.InvocationStartedAt, ExpiresAt: grant.ExpiresAt,
	}
}

func nativeDeviceDecision(grant orchestration.NativeTargetAuthorization) orchestration.DeviceTargetAuthorization {
	return orchestration.DeviceTargetAuthorization{
		TargetID: grant.TargetID, RunID: grant.RunID, OwnerKey: grant.OwnerKey,
		GrantReceipt: grant.GrantReceipt, ExpiresAt: grant.ExpiresAt,
	}
}

// NativeBrowserTargetStatus lets the browser owner reconcile a share even
// before agent attach. The opaque receipt authenticates the exact prior
// assignment. This route cannot issue a grant or return invocation data.
func (h *Handler) NativeBrowserTargetStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !isNativeTargetVerification(r) {
		writeNativeTargetRefusal(w, orchestration.ErrNativeTargetRefused)
		return
	}
	var prior struct {
		TargetID     uuid.UUID `json:"target_id"`
		RunID        uuid.UUID `json:"run_id"`
		OwnerKey     string    `json:"owner_key"`
		GrantReceipt string    `json:"grant_receipt"`
		ExpiresAt    time.Time `json:"expires_at"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 24<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&prior) != nil || decoder.Decode(new(any)) != io.EOF || prior.TargetID == uuid.Nil ||
		prior.RunID == uuid.Nil || prior.ExpiresAt.IsZero() || !orchestration.IsNativeTargetGrantReceipt(prior.GrantReceipt) {
		writeNativeTargetRefusal(w, orchestration.ErrNativeTargetRefused)
		return
	}
	authority := h.nativeTargetAuthority()
	if authority == nil {
		writeNativeTargetRefusal(w, orchestration.ErrNativeTargetUnavailable)
		return
	}
	active, err := authority.NativeTargetGrantActive(r.Context(), orchestration.NativeTargetAuthorization{
		Kind: "browser", TargetID: prior.TargetID.String(), RunID: prior.RunID, OwnerKey: prior.OwnerKey,
		GrantReceipt: prior.GrantReceipt, ExpiresAt: prior.ExpiresAt,
	})
	if err != nil {
		writeNativeTargetRefusal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"active": active})
}
