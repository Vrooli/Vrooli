package control

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/targetmodel"
)

func TestFocusedInsertionOwnerIssuesSeparateSelectionAndCommitAuthority(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("focused insertion is supported by the Linux X11 helper")
	}
	svc, _ := testService(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	owner, err := NewLocalDesktopAdmission(svc, private, "fake", surface, func(context.Context) (desktophelper.Registration, error) {
		return desktophelper.Registration{Surface: surface, HelperID: "helper", SessionID: "os-session", Epoch: 1}, nil
	})
	require.NoError(t, err)
	peer := admissionPeer(t)
	ctx := context.Background()
	_, _, err = owner.acquireFocusedInsertion(ctx, peer, nil)
	require.ErrorIs(t, err, sessions.ErrDesktopAdmission)
	_, _, err = owner.acquireFocusedInsertion(ctx, peer, func(context.Context, uint32) error { return sessions.ErrDesktopAdmission })
	require.ErrorIs(t, err, sessions.ErrDesktopAdmission)
	require.Empty(t, svc.ListLiveSessions())

	admission, selector, err := owner.acquireFocusedInsertion(ctx, peer, func(_ context.Context, pid uint32) error {
		require.Equal(t, uint32(os.Getpid()), pid)
		return nil
	})
	require.NoError(t, err)
	_, err = svc.Acquire("fake", "flow", time.Minute)
	require.Error(t, err)
	authority, err := sessions.NewSignedDesktopAuthority(public, owner.Active)
	require.NoError(t, err)
	selectedCtx, err := authority.AuthenticatePeer(ctx, peer, selector)
	require.NoError(t, err)
	lease := admission.grant.Lease
	for _, allowed := range []string{"open", sessions.DesktopSelectInsertion, "stop"} {
		require.NoError(t, authority.Authorize(selectedCtx, lease, allowed))
	}
	for _, denied := range []string{"observe", "act", "transfer", sessions.DesktopInsertApproved} {
		require.ErrorIs(t, authority.Authorize(selectedCtx, lease, denied), sessions.ErrDesktopAdmission)
	}

	target := sessions.DesktopInsertionTarget{ID: uuid.New(), ExpiresAt: time.Now().Add(10 * time.Second)}
	digest := sha256.Sum256([]byte("Text approved by owner"))
	approve := func(_ context.Context, selection uuid.UUID, contents [32]byte) error {
		if selection != target.ID || contents != digest {
			return sessions.ErrDesktopAdmission
		}
		return nil
	}
	_, err = owner.issueApprovedFocusedEdit(ctx, admission, target, sessions.DesktopInsertApproved, [32]byte{}, approve)
	require.ErrorIs(t, err, sessions.ErrDesktopAdmission)
	_, err = owner.issueApprovedFocusedEdit(ctx, admission, target, sessions.DesktopInsertApproved, digest, nil)
	require.ErrorIs(t, err, sessions.ErrDesktopAdmission)
	commit, err := owner.issueApprovedFocusedEdit(ctx, admission, target, sessions.DesktopInsertApproved, digest, approve)
	require.NoError(t, err)
	commitCtx, err := authority.AuthenticatePeer(ctx, peer, commit)
	require.NoError(t, err)
	require.NoError(t, authority.Authorize(commitCtx, lease, sessions.DesktopInsertApproved))
	for _, denied := range []string{"open", "observe", "act", "transfer", sessions.DesktopSelectInsertion, "stop", sessions.DesktopUndoApproved} {
		require.ErrorIs(t, authority.Authorize(commitCtx, lease, denied), sessions.ErrDesktopAdmission)
	}
	undoToken, err := owner.issueApprovedFocusedEdit(ctx, admission, target, sessions.DesktopUndoApproved, digest, approve)
	require.NoError(t, err)
	undoCtx, err := authority.AuthenticatePeer(ctx, peer, undoToken)
	require.NoError(t, err)
	require.NoError(t, authority.Authorize(undoCtx, lease, sessions.DesktopUndoApproved))
	require.ErrorIs(t, authority.Authorize(undoCtx, lease, sessions.DesktopInsertApproved), sessions.ErrDesktopAdmission)
	_, err = svc.Kill(lease.Ref.SessionID, "operator revoked")
	require.NoError(t, err)
	require.ErrorIs(t, authority.Authorize(commitCtx, lease, sessions.DesktopInsertApproved), sessions.ErrDesktopAdmission)
	_, err = owner.issueApprovedFocusedEdit(ctx, admission, target, sessions.DesktopInsertApproved, digest, approve)
	require.ErrorIs(t, err, sessions.ErrDesktopAdmission)
}
