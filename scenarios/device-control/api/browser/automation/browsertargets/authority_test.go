package browsertargets

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func sharedBrowser(t *testing.T) (*Service, AgentPolicy, Target) {
	t.Helper()
	root := t.TempDir()
	svc, browsers := newTestService(t, root)
	svc.agentBudgetPath = filepath.Join(root, "budgets.json")
	svc.history.profile = nil
	ctx := t.Context()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	state := svc.lookup(ownerA, target.ID)
	state.browser = &delayedScreenshotBrowser{simulatedBrowser: (*browsers)[0]}
	policy := AgentPolicy{RunBinding: testRunBinding(target.ID, time.Now().Add(time.Hour)), View: true, AllowedOrigins: []string{"https://example.test"}, MaxActions: 10, MaxBytes: 1024}
	turn, err := svc.Share(ctx, policy.RunBinding, "", target.ControlID)
	require.NoError(t, err)
	return svc, policy, turn
}

func TestRecheckAgentRejectsStaleAndInconclusiveDecisions(t *testing.T) {
	svc, policy, turn := sharedBrowser(t)
	ctx := t.Context()
	var checks int
	var revoked bool
	_, err := svc.AttachAgent(ctx, policy, func(context.Context) (bool, error) {
		checks++
		if checks == 1 {
			return false, errors.New("authority unavailable")
		}
		return revoked, nil
	})
	require.NoError(t, err)
	svc.RecheckAgent(ctx, policy.TargetID, uuid.NewString())
	svc.RecheckAgent(ctx, uuid.New(), turn.ControlID)
	svc.RecheckAgent(ctx, policy.TargetID, "")
	require.Zero(t, checks)
	for i := 0; i < 2; i++ {
		svc.RecheckAgent(ctx, policy.TargetID, turn.ControlID)
		require.NoError(t, simulateAgentInput(ctx, svc, policy.RunBinding, turn.ControlID))
	}
	require.Equal(t, 2, checks)
	revoked = true
	svc.RecheckAgent(ctx, policy.TargetID, turn.ControlID)
	require.ErrorIs(t, simulateAgentInput(ctx, svc, policy.RunBinding, turn.ControlID), ErrLease)
	_, err = svc.Claim(ctx, ownerA, policy.TargetID, "")
	require.NoError(t, err)
}

func TestPendingAuthorityCheckCannotBlockOrReleaseNewControl(t *testing.T) {
	for _, mode := range []string{"human", "reattach"} {
		t.Run(mode, func(t *testing.T) {
			svc, policy, turn := sharedBrowser(t)
			ctx := t.Context()
			checking := make(chan struct{})
			respond := make(chan struct{})
			finished := make(chan struct{})
			var calls atomic.Int32
			_, err := svc.AttachAgent(ctx, policy, func(verify context.Context) (bool, error) {
				if calls.Add(1) == 1 {
					close(checking)
				}
				select {
				case <-respond:
					return true, nil
				case <-verify.Done():
					return false, verify.Err()
				}
			})
			require.NoError(t, err)
			go func() { defer close(finished); svc.RecheckAgent(ctx, policy.TargetID, turn.ControlID) }()
			select {
			case <-checking:
			case <-time.After(time.Second):
				t.Fatal("missing authority check")
			}
			// A burst of rejected commands should share one in-flight check.
			svc.RecheckAgent(ctx, policy.TargetID, turn.ControlID)
			require.Equal(t, int32(1), calls.Load())
			var human Target
			if mode == "human" {
				human, err = svc.TakeControl(ctx, ownerA, policy.TargetID, turn.ControlID)
			} else {
				_, err = svc.AttachAgent(ctx, policy, func(context.Context) (bool, error) { return false, nil })
			}
			require.NoError(t, err)
			select {
			case <-finished:
				t.Fatal("new control was serialized behind the remote authority")
			default:
			}
			close(respond)
			<-finished
			if mode == "human" {
				_, err = svc.Claim(ctx, ownerA, policy.TargetID, human.LeaseID)
			} else {
				err = simulateAgentInput(ctx, svc, policy.RunBinding, turn.ControlID)
			}
			require.NoError(t, err)
		})
	}
}
