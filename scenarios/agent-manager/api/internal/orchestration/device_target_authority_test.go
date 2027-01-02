package orchestration

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/testutil"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

type deviceAttachmentOwnerVerifier func(context.Context, string) (identity.Principal, error)

func (verify deviceAttachmentOwnerVerifier) Verify(ctx context.Context, token string) (identity.Principal, error) {
	return verify(ctx, token)
}

func TestDeviceTargetGrantForNormalWebConsoleLauncherAttachment(t *testing.T) {
	ctx := t.Context()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	binding, err := cliutil.ObserveProcessBinding(os.Getpid())
	require.NoError(t, err)
	session := "web-console-shell-session"
	thread := "launcher-native-thread"
	actor := "authorized-owner"
	ownerExpires := time.Now().UTC().Add(time.Hour)
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"wc_session_id":"web-console-shell-session"}`))
	delegation := "header." + payload + ".signature"
	ownerVerifier := deviceAttachmentOwnerVerifier(func(_ context.Context, token string) (identity.Principal, error) {
		if token != delegation {
			return identity.Principal{}, errors.New("unexpected synthetic delegation")
		}
		return identity.Principal{Kind: identity.ActorHuman, Subject: actor, Verified: true, ExpiresAt: ownerExpires}, nil
	})
	observedSession := session
	sessionProof := SessionBindingProofReaderFunc(func(_ context.Context, req SessionBindingRequest) (SessionBindingProof, error) {
		return SessionBindingProof{
			ProofVersion: cliutil.AgentSessionBindingProofVersion,
			RunID:        req.RunID.String(), HarnessSessionID: req.HarnessSessionID, LeaseSessionID: req.HarnessSessionID,
			WebConsoleSessionID: observedSession, HarnessKind: req.HarnessKind, OwnerKind: "web-console-session", Binding: binding,
		}, nil
	})
	o := New(nil, nil, repos.Runs, WithEvents(events), WithIdentitySecret([]byte("disposable-web-console-attached-device-key")),
		WithSessionBindingProofReader(sessionProof), WithOwnerIdentity(ownerVerifier))
	attached, err := o.AttachRun(ctx, AttachRunRequest{
		HarnessKind: "codex", HarnessSession: thread,
		WebConsoleSessionID: session, ProcessID: os.Getpid(), HumanOwnerDelegation: delegation,
	})
	require.NoError(t, err)
	require.Equal(t, actor, attached.Run.OwnerSubject)
	require.Equal(t, domain.ExecutionModeAttached, attached.Run.ExecutionMode)
	selection := DeviceTargetSelection{TargetID: "android-fixture", WebConsoleSessionID: session, ThreadID: thread, OwnerSubject: actor}
	decision, err := o.AuthorizeDeviceTargetShare(ctx, selection)
	require.NoError(t, err)
	require.Equal(t, attached.Run.ID, decision.RunID)
	require.True(t, ownerExpires.Equal(decision.ExpiresAt))
	_, err = o.VerifyDeviceTargetGrant(ctx, selection.TargetID, attached.Token, decision.GrantReceipt)
	require.NoError(t, err)
	desktop, err := o.RequestDesktopTurn(ctx, attached.Token)
	require.NoError(t, err)
	active, err := o.DeviceTargetGrantActive(ctx, desktop)
	require.NoError(t, err)
	require.True(t, active)
	observedSession = "replaced-or-foreign-workspace-session"
	active, err = o.DeviceTargetGrantActive(ctx, desktop)
	require.NoError(t, err)
	require.False(t, active)
	_, err = o.RequestDesktopTurn(ctx, attached.Token)
	require.ErrorIs(t, err, ErrDeviceTargetRunRefused)
	_, err = o.AuthorizeDeviceTargetShare(ctx, selection)
	require.ErrorIs(t, err, ErrDeviceTargetRunRefused)
	_, err = o.VerifyDeviceTargetGrant(ctx, selection.TargetID, attached.Token, decision.GrantReceipt)
	require.ErrorIs(t, err, ErrDeviceTargetRunRefused)
}
