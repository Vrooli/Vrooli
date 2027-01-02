package control

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

func TestLocalDesktopAgentSessionBatchReleasesClaimAndReopens(t *testing.T) {
	svc, _ := testService(t)
	desktopAgentFixture(t, svc, nil)
	ctx := localOperatorContext(t)

	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: hostdesktop.ID, Goal: "Run desktop actions", Modalities: []string{"state"},
	})
	require.NoError(t, err)

	first, err := svc.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{{Kind: "wait"}}, session.Revision)
	require.NoError(t, err)
	require.Len(t, first.Outcomes, 1)
	require.Equal(t, "passed", first.Outcomes[0].Status, first.Outcomes[0].Message)
	require.Eventually(t, func() bool { return len(svc.ListLiveSessions()) == 0 }, 2*time.Second, 10*time.Millisecond,
		"the local desktop claim must be released after a batch")

	actions := []AgentSessionAction{
		{Kind: "key", Target: "ARROWUP"}, {Kind: "key", Target: "ARROWDOWN"},
		{Kind: "key", Target: "ARROWLEFT"}, {Kind: "key", Target: "ARROWRIGHT"},
	}
	second, err := svc.ActOnAgentSession(ctx, "operator", session.ID, actions, first.Session.Revision)
	require.NoError(t, err)
	require.Len(t, second.Outcomes, len(actions))
	for _, outcome := range second.Outcomes {
		require.Equal(t, "passed", outcome.Status, outcome.Message)
	}
	require.Eventually(t, func() bool { return len(svc.ListLiveSessions()) == 0 }, 2*time.Second, 10*time.Millisecond)

	cancelled, err := svc.ControlAgentSession("operator", session.ID, "cancel")
	require.NoError(t, err)
	require.Equal(t, AgentSessionCancelled, cancelled.State)
}

func TestHeldLeaseTokenMatchesOwnerGrant(t *testing.T) {
	svc, _ := testService(t)
	desktopAgentFixture(t, svc, nil)
	ctx := localOperatorContext(t)
	viewer := svc.desktopViewer.Load()
	require.NotNil(t, viewer)
	claim, err := viewer.Claim(ctx, "")
	require.NoError(t, err)
	require.NotEmpty(t, claim.LeaseToken)
	defer func() { _ = viewer.Release(ctx, claim.LeaseToken) }()

	leases := svc.ListLiveSessions()
	require.Len(t, leases, 1)
	token, err := viewer.owner.HeldLeaseToken(ctx, leases[0].ID)
	require.NoError(t, err)
	require.NotEmpty(t, token)
	require.NoError(t, svc.ValidateObservationLease(ctx, hostdesktop.ID, token))
	_, err = viewer.owner.HeldLeaseToken(ctx, "missing-session")
	require.ErrorIs(t, err, ErrDeviceTargetLease)
}

func TestLocalDesktopSessionScreenshotObservationUsesFlowLease(t *testing.T) {
	svc, _ := testService(t)
	desktopAgentFixture(t, svc, nil)
	ctx := localOperatorContext(t)

	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: hostdesktop.ID, Goal: "Observe the desktop", Modalities: []string{"state", "screenshot"},
	})
	require.NoError(t, err)
	observation, err := svc.ObserveAgentSession(ctx, "operator", session.ID, []string{"screenshot"})
	require.NoError(t, err)
	require.Len(t, observation.Modalities, 1)
	item := observation.Modalities[0]
	require.Equal(t, "available", item.Status, item.Reason)
	require.Equal(t, 640, item.Data["width"])
	require.Equal(t, 480, item.Data["height"])
	require.Eventually(t, func() bool { return len(svc.ListLiveSessions()) == 0 }, 2*time.Second, 10*time.Millisecond)
}
