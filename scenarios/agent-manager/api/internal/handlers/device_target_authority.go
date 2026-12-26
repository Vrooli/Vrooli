package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	deviceTargetAuthorizePath = "/api/v1/device/targets/authorize"
	deviceTargetStatusPath    = "/api/v1/device/targets/status"
	deviceTargetGrantHeader   = "X-Vrooli-Device-Grant-Receipt"
)

var deviceTargetSelector = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

// RegisterDeviceTargetStatus mounts the grant check on the private workspace provider mux.
func (h *Handler) RegisterDeviceTargetStatus(mux *http.ServeMux) {
	mux.HandleFunc("POST "+deviceTargetStatusPath, h.deviceTargetStatus)
}

func (h *Handler) AuthorizeDeviceTarget(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	authority, ok := h.svc.RunService.(orchestration.DeviceTargetAuthorizationService)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "device_target_authority_unavailable"})
		return
	}
	var selection struct {
		orchestration.DeviceTargetSelection
		Native      bool `json:"native,omitempty"`
		RequestTurn bool `json:"request_turn,omitempty"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&selection) != nil || decoder.Decode(new(any)) != io.EOF ||
		!deviceTargetSelector.MatchString(selection.TargetID) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_device_target_selector"})
		return
	}
	principal, _ := identity.PrincipalFromContext(r.Context())
	tokens := r.Header.Values(cliutil.HeaderAgentIdentityToken)
	nativeTokens := r.Header.Values(cliutil.HeaderWorkspaceTargetCredential)
	receipts := r.Header.Values(deviceTargetGrantHeader)
	if selection.Native || len(nativeTokens) != 0 {
		var grant orchestration.NativeTargetAuthorization
		err := orchestration.ErrNativeTargetRefused
		native := h.nativeTargetAuthority()
		switch {
		case selection.RequestTurn:
			// Desktop invitations require the current run, never a workspace target credential.
		case native == nil:
			err = orchestration.ErrNativeTargetUnavailable
		case selection.Native && len(nativeTokens) == 0 && len(tokens) == 0 && len(receipts) == 0 && isBrowserPaneDelegator(principal):
			if _, authErr := authn.RequireCapability(r.Context(), browserPaneDelegatorScope); authErr == nil {
				grant, err = native.AuthorizeNativeTargetShare(r.Context(), orchestration.NativeTargetSelection{
					Kind: "device", TargetID: selection.TargetID, RunID: selection.RunID, OwnerSubject: selection.OwnerSubject,
					WebConsoleSessionID: selection.WebConsoleSessionID, ThreadID: selection.ThreadID,
				})
			}
		case !selection.Native && isNativeTargetVerification(r) && len(receipts) == 1 &&
			selection.RunID == uuid.Nil && selection.OwnerSubject == "" &&
			selection.WebConsoleSessionID == "" && selection.ThreadID == "":
			grant, err = native.VerifyNativeTargetGrant(r.Context(), "device", selection.TargetID, nativeTokens[0], receipts[0])
		}
		if err != nil {
			writeNativeTargetRefusal(w, err)
			return
		}
		writeJSON(w, http.StatusOK, nativeDeviceDecision(grant))
		return
	}
	decision := orchestration.DeviceTargetAuthorization{}
	err := orchestration.ErrDeviceTargetRunRefused
	switch {
	case !selection.RequestTurn && len(tokens) == 0 && len(receipts) == 0 && isBrowserPaneDelegator(principal):
		if _, authErr := authn.RequireCapability(r.Context(), browserPaneDelegatorScope); authErr == nil {
			decision, err = authority.AuthorizeDeviceTargetShare(r.Context(), selection.DeviceTargetSelection)
		}
	case len(tokens) == 1 && principal.Kind == identity.ActorAgent && principal.IsVerified() &&
		selection.DeviceTargetSelection == (orchestration.DeviceTargetSelection{TargetID: selection.TargetID}):
		token := strings.TrimSpace(tokens[0])
		switch {
		case selection.RequestTurn && selection.TargetID == orchestration.LocalDesktopTarget && len(receipts) == 0:
			decision, err = authority.RequestDesktopTurn(r.Context(), token)
		case !selection.RequestTurn && len(receipts) == 1:
			decision, err = authority.VerifyDeviceTargetGrant(r.Context(), selection.TargetID, token, receipts[0])
		}
		if err == nil && decision.RunID.String() != principal.Subject {
			err = orchestration.ErrDeviceTargetRunRefused
		}
	}
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "device_target_run_binding_refused"})
		return
	}
	writeJSON(w, http.StatusOK, decision)
}

func (h *Handler) deviceTargetStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	authority, ok := h.svc.RunService.(orchestration.DeviceTargetAuthorizationService)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "device_target_authority_unavailable"})
		return
	}
	var prior orchestration.DeviceTargetAuthorization
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&prior) != nil || decoder.Decode(new(any)) != io.EOF ||
		!deviceTargetSelector.MatchString(prior.TargetID) || prior.RunID == uuid.Nil || prior.GrantReceipt == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_device_target_grant"})
		return
	}
	if orchestration.IsNativeTargetGrantReceipt(prior.GrantReceipt) {
		native := h.nativeTargetAuthority()
		if native == nil {
			writeNativeTargetRefusal(w, orchestration.ErrNativeTargetUnavailable)
			return
		}
		active, err := native.NativeTargetGrantActive(r.Context(), orchestration.NativeTargetAuthorization{
			Kind: "device", TargetID: prior.TargetID, RunID: prior.RunID, OwnerKey: prior.OwnerKey,
			GrantReceipt: prior.GrantReceipt, ExpiresAt: prior.ExpiresAt,
		})
		if err != nil {
			writeNativeTargetRefusal(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"active": active})
		return
	}
	active, err := authority.DeviceTargetGrantActive(r.Context(), prior)
	switch {
	case errors.Is(err, orchestration.ErrDeviceTargetRunRefused):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "device_target_status_refused"})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "device_target_authority_unavailable"})
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"active": active})
	}
}
