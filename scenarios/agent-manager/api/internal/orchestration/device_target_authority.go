// This file verifies owner-bound authority for device target runs.
package orchestration

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/identity"

	"github.com/google/uuid"
)

var ErrDeviceTargetRunRefused = errors.New("device target run binding refused")

// DeviceTargetSelection is the conversation ownership assertion made by the
// independently authenticated Web Console gateway.
type DeviceTargetSelection struct {
	TargetID            string    `json:"target_id"`
	RunID               uuid.UUID `json:"run_id,omitempty"`
	OwnerSubject        string    `json:"owner_subject,omitempty"`
	WebConsoleSessionID string    `json:"web_console_session_id,omitempty"`
	ThreadID            string    `json:"thread_id,omitempty"`
}

// DeviceTargetAuthorization establishes eligibility. Device Control owns the
// independent assignment and exclusive turn for this exact device.
type DeviceTargetAuthorization struct {
	TargetID     string    `json:"target_id"`
	RunID        uuid.UUID `json:"run_id"`
	OwnerKey     string    `json:"owner_key"`
	GrantReceipt string    `json:"grant_receipt"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// LocalDesktopTarget is the one local Studio surface that accepts a
// run-initiated request. Device Control still requires operator approval.
const LocalDesktopTarget = "host-desktop"

type DeviceTargetAuthorizationService interface {
	RequestDesktopTurn(context.Context, string) (DeviceTargetAuthorization, error)
	AuthorizeDeviceTargetShare(context.Context, DeviceTargetSelection) (DeviceTargetAuthorization, error)
	VerifyDeviceTargetGrant(context.Context, string, string, string) (DeviceTargetAuthorization, error)
	DeviceTargetGrantActive(context.Context, DeviceTargetAuthorization) (bool, error)
}

type deviceTargetGrantClaims struct {
	TargetID     string    `json:"target"`
	RunID        uuid.UUID `json:"run"`
	OwnerKey     string    `json:"owner"`
	SessionID    string    `json:"session"`
	ThreadID     string    `json:"thread"`
	Mode         string    `json:"mode"`
	InvocationAt time.Time `json:"invocation"`
	ExpiresAt    time.Time `json:"expires"`
}

const deviceTargetGrantPrefix = "device-target-grant:v1:"

func (o *Orchestrator) AuthorizeDeviceTargetShare(ctx context.Context, selection DeviceTargetSelection) (DeviceTargetAuthorization, error) {
	var zero DeviceTargetAuthorization
	if len(o.identitySecret) < sha256.Size || o.runs == nil || selection.TargetID == "" ||
		selection.OwnerSubject == "" || selection.WebConsoleSessionID == "" || selection.ThreadID == "" {
		return zero, ErrDeviceTargetRunRefused
	}
	var runs []*domain.Run
	if selection.RunID != uuid.Nil {
		run, err := o.runs.Get(ctx, selection.RunID)
		if err != nil || run == nil || run.ID != selection.RunID {
			return zero, ErrDeviceTargetRunRefused
		}
		runs = []*domain.Run{run}
	} else {
		var err error
		runs, err = o.runs.ListByWebConsoleSessionIDs(ctx, []string{selection.WebConsoleSessionID})
		if err != nil {
			return zero, err
		}
	}
	var selected *domain.Run
	for _, run := range runs {
		if run == nil || run.Status != domain.RunStatusRunning || run.OwnerSubject != selection.OwnerSubject ||
			run.WebConsoleSessionID != selection.WebConsoleSessionID || deviceTargetThread(run) != selection.ThreadID {
			continue
		}
		if selected != nil {
			return zero, ErrDeviceTargetRunRefused
		}
		selected = run
	}
	if selected == nil ||
		(selected.ExecutionMode.Normalized() == domain.ExecutionModeAttached && !o.verifiedAttachedSessionBinding(ctx, selected)) {
		return zero, ErrDeviceTargetRunRefused
	}
	return o.deviceTargetDecision(selected, selection.TargetID)
}

func (o *Orchestrator) VerifyDeviceTargetGrant(ctx context.Context, target, token, receipt string) (DeviceTargetAuthorization, error) {
	if receipt == "" {
		return DeviceTargetAuthorization{}, ErrDeviceTargetRunRefused
	}
	decision, err := o.deviceTargetInvocation(ctx, target, token)
	if err != nil || !hmac.Equal([]byte(receipt), []byte(decision.GrantReceipt)) {
		return DeviceTargetAuthorization{}, ErrDeviceTargetRunRefused
	}
	return decision, nil
}

// RequestDesktopTurn proves only the current invocation's eligibility. It
// cannot confer screen access. The device owner binds this receipt to a
// reviewed request and verifies it again on each operation.
func (o *Orchestrator) RequestDesktopTurn(ctx context.Context, token string) (DeviceTargetAuthorization, error) {
	return o.deviceTargetInvocation(ctx, LocalDesktopTarget, token)
}

func (o *Orchestrator) deviceTargetInvocation(ctx context.Context, target, token string) (DeviceTargetAuthorization, error) {
	var zero DeviceTargetAuthorization
	if len(o.identitySecret) < sha256.Size || o.runs == nil || target == "" || token == "" {
		return zero, ErrDeviceTargetRunRefused
	}
	verified, err := o.VerifyIdentityToken(WithSessionBindingVerification(ctx), token)
	if err != nil {
		return zero, err
	}
	if verified == nil || !verified.Valid || verified.Claims == nil || verified.RunStatus != domain.RunStatusRunning ||
		verified.Claims.Meta["authorization_id"] != "" {
		return zero, ErrDeviceTargetRunRefused
	}
	run, err := o.runs.Get(ctx, verified.Claims.RunID)
	if err != nil {
		return zero, err
	}
	if run == nil || run.ID != verified.Claims.RunID || run.IdentityTokenHash != identity.HashToken(token) ||
		run.OwnerSubject != verified.Claims.Subject || run.WebConsoleSessionID != verified.Claims.Meta["verified_web_console_session_id"] {
		return zero, ErrDeviceTargetRunRefused
	}
	return o.deviceTargetDecision(run, target)
}

// DeviceTargetGrantActive answers for an authentic decision previously issued
// to the workspace. Its verified claims remain readable after the run clears
// its invocation or leaves the repository, so a provider can reconcile it.
func (o *Orchestrator) DeviceTargetGrantActive(ctx context.Context, prior DeviceTargetAuthorization) (bool, error) {
	if len(o.identitySecret) < sha256.Size || o.runs == nil {
		return false, errors.New("device target status authority unavailable")
	}
	signed, prefixed := strings.CutPrefix(prior.GrantReceipt, deviceTargetGrantPrefix)
	encoded, signature, split := strings.Cut(signed, ".")
	payload, payloadErr := base64.RawURLEncoding.DecodeString(encoded)
	mac, macErr := base64.RawURLEncoding.DecodeString(signature)
	if !prefixed || !split || payloadErr != nil || macErr != nil ||
		!hmac.Equal(mac, o.deviceTargetMAC(payload)) {
		return false, ErrDeviceTargetRunRefused
	}
	var claims deviceTargetGrantClaims
	if json.Unmarshal(payload, &claims) != nil || claims.TargetID != prior.TargetID || claims.RunID != prior.RunID ||
		claims.OwnerKey != prior.OwnerKey || !claims.ExpiresAt.Equal(prior.ExpiresAt) {
		return false, ErrDeviceTargetRunRefused
	}
	run, err := o.runs.Get(ctx, claims.RunID)
	if err != nil {
		return false, err
	}
	if run == nil || (claims.TargetID == LocalDesktopTarget && run.ExecutionMode.Normalized() == domain.ExecutionModeAttached && !o.verifiedAttachedSessionBinding(ctx, run)) {
		return false, nil
	}
	decision, err := o.deviceTargetDecision(run, claims.TargetID)
	if errors.Is(err, ErrDeviceTargetRunRefused) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return hmac.Equal([]byte(prior.GrantReceipt), []byte(decision.GrantReceipt)), nil
}

func deviceTargetThread(run *domain.Run) string {
	switch run.ExecutionMode.Normalized() {
	case domain.ExecutionModeInteractive:
		return run.SessionID
	case domain.ExecutionModeAttached:
		return run.HarnessSessionID
	default:
		return ""
	}
}

func (o *Orchestrator) deviceTargetDecision(run *domain.Run, target string) (DeviceTargetAuthorization, error) {
	var zero DeviceTargetAuthorization
	thread := deviceTargetThread(run)
	if run.ID == uuid.Nil || run.Status != domain.RunStatusRunning || run.CancelRequestedAt != nil ||
		run.IdentityTokenRevokedAt != nil || run.IdentityTokenHash == "" || run.OwnerSubject == "" ||
		run.WebConsoleSessionID == "" || thread == "" ||
		(run.ApprovalState != "" && run.ApprovalState != domain.ApprovalStateNone) {
		return zero, ErrDeviceTargetRunRefused
	}
	start := run.InteractiveInvocationStartedAt
	if run.ExecutionMode.Normalized() == domain.ExecutionModeAttached {
		start = run.StartedAt
	}
	if start == nil || start.IsZero() {
		return zero, ErrDeviceTargetRunRefused
	}
	deadline := start.Add(identity.DefaultTTL)
	if run.OwnerExpiresAt != nil && run.OwnerExpiresAt.Before(deadline) {
		deadline = *run.OwnerExpiresAt
	}
	if !o.now().Before(deadline) {
		return zero, ErrDeviceTargetRunRefused
	}
	owner := sha256.Sum256([]byte(run.OwnerSubject))
	claims := deviceTargetGrantClaims{
		TargetID: target, RunID: run.ID, OwnerKey: hex.EncodeToString(owner[:]),
		SessionID: run.WebConsoleSessionID, ThreadID: thread, Mode: string(run.ExecutionMode.Normalized()),
		InvocationAt: start.UTC(), ExpiresAt: deadline.UTC(),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return zero, err
	}
	receipt := deviceTargetGrantPrefix + base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(o.deviceTargetMAC(payload))
	return DeviceTargetAuthorization{
		TargetID: target, RunID: run.ID, OwnerKey: claims.OwnerKey,
		GrantReceipt: receipt, ExpiresAt: claims.ExpiresAt,
	}, nil
}

func (o *Orchestrator) deviceTargetMAC(payload []byte) []byte {
	mac := hmac.New(sha256.New, o.identitySecret)
	mac.Write([]byte(deviceTargetGrantPrefix))
	mac.Write(payload)
	return mac.Sum(nil)
}
