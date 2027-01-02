package control

import (
	"context"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func desktopObserverContext(t *testing.T) context.Context {
	return identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "fixture", Source: identity.SourceUIFailOpen, Verified: true})
}

// Only move the viewer into its handoff window. The real helper continues to
// verify the signed, unmodified leases, login and active grant file.
func nearObservationEnd(d *DesktopViewer) {
	d.mu.Lock()
	d.expires = time.Now().Add(2 * time.Second)
	d.mu.Unlock()
}

func TestDesktopReplacesOnlySignedLocalObservation(t *testing.T) {
	service, _ := testService(t)
	viewer, _ := desktopAgentFixture(t, service, nil)
	ctx := desktopObserverContext(t)
	stream, leave, err := viewer.Subscribe(ctx, uuid.NewString())
	require.NoError(t, err)
	defer leave()
	other, closeOther, err := viewer.Subscribe(ctx, uuid.NewString())
	require.NoError(t, err)
	defer closeOther()
	require.Same(t, stream, other)
	old := stream.session
	first, err := stream.observe(ctx)
	require.NoError(t, err)
	nearObservationEnd(viewer)
	next, err := stream.observe(ctx)
	require.NoError(t, err)
	require.NotEqual(t, old.SessionId, stream.session.SessionId)
	require.Equal(t, first.Revision, next.Revision)
	require.True(t, other.Current(first.Revision))
	require.Empty(t, viewer.token)
	grants := service.ListLiveSessions()
	require.Len(t, grants, 1)
	require.True(t, grants[0].ObservationOnly)
	require.Equal(t, stream.session.SessionId, grants[0].ID)
	require.LessOrEqual(t, grants[0].ExpiresAt.Sub(grants[0].CreatedAt), 45*time.Second+time.Millisecond)
	_, err = viewer.client.Observe(ctx, connect.NewRequest(&desktopv1.OwnerObserveRequest{Session: old}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// A claim always retires the observer. Its last frame never authorizes input.
	human, err := viewer.Claim(ctx, "")
	require.NoError(t, err)
	require.False(t, stream.Current(first.Revision))
	controlled, leaveControl, err := viewer.Subscribe(ctx, "")
	require.NoError(t, err)
	defer leaveControl()
	require.ErrorIs(t, viewer.Input(ctx, human.LeaseToken, next.Revision, "Enter", DeviceTargetInput{}), ErrDeviceTargetFrame)
	nearObservationEnd(viewer)
	current, err := controlled.observe(ctx)
	require.NoError(t, err)
	require.NotEqual(t, next.Revision, current.Revision)
	require.Equal(t, human.ControlID, controlled.session.SessionId)
	require.NoError(t, viewer.Release(ctx, human.LeaseToken))
	require.Empty(t, service.ListLiveSessions())
}

func TestDesktopNoImplicitAdmissionOnSourceOrAuthorityChange(t *testing.T) {
	service, _ := testService(t)
	viewer, lock := desktopAgentFixture(t, service, nil)
	ctx := desktopObserverContext(t)
	for _, scenario := range []string{"portal", "no operator", "revoked", "helper", "login", "owner", "geometry", "lock"} {
		t.Run(scenario, func(t *testing.T) {
			caller := ctx
			if scenario == "no operator" {
				caller = t.Context()
			}
			stream, leave, err := viewer.Subscribe(caller, "")
			require.NoError(t, err)
			defer leave()
			first, err := stream.observe(caller)
			require.NoError(t, err)
			previous := stream.session.SessionId
			nearObservationEnd(viewer)
			switch scenario {
			case "portal", "no operator":
				viewer.portal = scenario == "portal"
				defer func() { viewer.portal = false }()
				_, err = stream.observe(caller)
				require.NoError(t, err)
				require.Equal(t, previous, stream.session.SessionId)
				return
			case "revoked":
				_, err = service.ReleaseContext(ctx, previous)
				require.NoError(t, err)
			case "helper", "login":
				registration := viewer.owner.registration
				defer func() { viewer.owner.registration = registration }()
				viewer.owner.registration = func(ctx context.Context) (desktophelper.Registration, error) {
					r, err := registration(ctx)
					if scenario == "helper" {
						r.HelperID = "replaced"
					} else {
						r.SessionID = "another"
					}
					return r, err
				}
			case "owner":
				service.desktopViewer.Store(nil)
				defer service.desktopViewer.Store(viewer)
			case "geometry":
				observed := 0
				err = stream.Watch(caller, func(frame strategy.Frame) {
					observed++
					if observed > 1 {
						t.Fatal("a different geometry was published on the original stream")
					}
					viewer.mu.Lock()
					viewer.frame.geometry = "another"
					viewer.mu.Unlock()
				})
				require.ErrorIs(t, err, ErrDeviceTargetFrame)
				require.Equal(t, 1, observed)
				require.False(t, stream.Current(first.Revision))
				return
			case "lock":
				require.NoError(t, os.WriteFile(lock, nil, 0600))
			}
			frame, err := stream.observe(caller)
			require.Error(t, err)
			require.Empty(t, frame.Bytes)
			require.False(t, stream.Current(first.Revision))
			if scenario != "lock" {
				require.Equal(t, previous, stream.session.SessionId)
			}
		})
		require.Empty(t, service.ListLiveSessions())
	}
}
