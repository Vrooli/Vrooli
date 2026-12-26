package browsertargets

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

func TestWorkspaceGrantBudgetSurvivesProviderRestartAndExcludesMixedUse(t *testing.T) {
	root := t.TempDir()
	newOwner := func() *Service { return New(root, &session.Manager{}, logrus.New()) }
	first := newOwner()
	now := time.Now().UTC()
	ctx := t.Context()
	run, altRun := uuid.New(), uuid.New()
	grant := "opaque-verified-receipt"
	policy := AgentPolicy{RunBinding: RunBinding{
		RunID: run, TargetID: uuid.New(), GrantReceipt: grant,
		InvocationStartedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour),
	}, MaxActions: 2, MaxBytes: 8}
	require.NoError(t, first.chargeAgent(ctx, policy, 1, 6))
	restarted := newOwner()
	require.ErrorIs(t, restarted.ReserveLegacyGrant(ctx, run, grant, time.Hour), sessionpermission.ErrDenied)
	policy.TargetID = uuid.New()
	policy.InvocationStartedAt = now
	require.NoError(t, restarted.chargeAgent(ctx, policy, 1, 2))
	require.ErrorIs(t, first.chargeAgent(ctx, policy, 1, 0), sessionpermission.ErrDenied)
	require.ErrorIs(t, restarted.chargeAgent(ctx, policy, 0, 1), sessionpermission.ErrDenied)
	require.NoError(t, restarted.ReserveLegacyGrant(ctx, altRun, grant, time.Hour))
	policy.RunID = altRun
	require.ErrorIs(t, first.chargeAgent(ctx, policy, 1, 1), sessionpermission.ErrDenied)
}
