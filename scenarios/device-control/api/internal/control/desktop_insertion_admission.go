package control

import (
	"context"
	"encoding/hex"
	"net"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/localprincipal"
)

type focusedInsertionAdmission struct {
	owner *LocalDesktopAdmission
	grant sessions.DesktopGrant
}

// acquireFocusedInsertion is reserved for an owner adapter which authenticates
// an application. The trusted check must distinguish the application process
// from other same-user peers. This is intentionally absent from DesktopOwner
// and DesktopAccount RPCs, whose local UID and account scopes are insufficient.
func (a *LocalDesktopAdmission) acquireFocusedInsertion(ctx context.Context, peer *net.UnixConn, authenticateApp func(context.Context, uint32) error) (focusedInsertionAdmission, string, error) {
	if authenticateApp == nil || ctx.Err() != nil || ctx.Value(desktopWebIdentityKey{}) != nil {
		return focusedInsertionAdmission{}, "", sessions.ErrDesktopAdmission
	}
	pid, err := localprincipal.PeerPID(peer)
	if err != nil || pid == 0 || authenticateApp(ctx, pid) != nil {
		return focusedInsertionAdmission{}, "", sessions.ErrDesktopAdmission
	}
	grant, token, err := a.acquire(ctx, peer, 60*time.Second, true, pid)
	if err != nil {
		return focusedInsertionAdmission{}, "", err
	}
	return focusedInsertionAdmission{owner: a, grant: grant}, token, nil
}

// issueApprovedFocusedInsertion signs a separate single-purpose capability.
// Trusted consent must affirm this exact selection and digest. The baseline
// grant remains responsible for Stop and its normal expiry/revocation.
func (a *LocalDesktopAdmission) issueApprovedFocusedInsertion(ctx context.Context, admission focusedInsertionAdmission, destination sessions.DesktopInsertionTarget, digest [32]byte, approve func(context.Context, uuid.UUID, [32]byte) error) (string, error) {
	now := time.Now()
	if admission.owner != a || admission.grant.Insertion == nil || approve == nil ||
		destination.ID == uuid.Nil || !now.Before(destination.ExpiresAt) || ctx.Err() != nil ||
		approve(ctx, destination.ID, digest) != nil {
		return "", sessions.ErrDesktopAdmission
	}
	active, err := a.Active(ctx, admission.grant.ID)
	if err != nil || !active {
		return "", sessions.ErrDesktopAdmission
	}
	grant := admission.grant
	grant.Operations = []string{sessions.DesktopInsertApproved}
	grant.Insertion = &sessions.DesktopInsertionGrant{
		RequesterPID: grant.Insertion.RequesterPID,
		SelectionID:  destination.ID.String(), TranscriptSHA256: hex.EncodeToString(digest[:]),
	}
	// Keep the exact signed lease deadline. The helper independently expires
	// its retained selection earlier, even when the lease remains open.
	now = time.Now()
	if !now.Before(destination.ExpiresAt) {
		return "", sessions.ErrDesktopAdmission
	}
	return sessions.SignDesktopGrant(a.key, grant, now)
}
