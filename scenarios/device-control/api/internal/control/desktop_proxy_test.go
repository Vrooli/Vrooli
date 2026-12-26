package control

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/testutil"
	"image"
	"image/png"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"connectrpc.com/connect"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/owneridentity"
	"github.com/vrooli/api-core/targetmodel"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
)

// The helper has accepted the grant before the Studio HTTP caller disappears.
type lostDesktopOpen struct {
	desktopv1connect.DesktopOwnerServiceClient
	opened bool
}

func (c *lostDesktopOpen) Open(ctx context.Context, r *connect.Request[desktopv1.OwnerOpenRequest]) (*connect.Response[desktopv1.OwnerOpenResponse], error) {
	if _, err := c.DesktopOwnerServiceClient.Open(ctx, r); err != nil {
		return nil, err
	}
	c.opened = true
	return nil, context.Canceled
}

type proxyNative struct {
	resized            atomic.Bool
	declineSharing     atomic.Bool
	releases           atomic.Int32
	effects            atomic.Int32
	failAfterEffect    atomic.Bool
	failRelease        atomic.Bool
	failAtEffect       atomic.Int32
	blockedObservation atomic.Pointer[proxyObservationGate]
}

type proxyObservationGate struct{ entered chan struct{} }

func (*proxyNative) Validate(context.Context, sessions.DesktopCommand) error { return nil }
func (n *proxyNative) Apply(_ context.Context, command sessions.DesktopCommand) error {
	var action desktopv1.Action
	if err := protojson.Unmarshal(command.Payload, &action); err != nil {
		return err
	}
	if assertion := action.GetAssertText(); assertion != nil {
		if assertion.ExpectedText != "日本語" {
			return errors.New("fixture assertion mismatch")
		}
		return nil
	}
	effect := n.effects.Add(1)
	if n.failAfterEffect.Load() || n.failAtEffect.Load() == effect {
		return errors.New("native acknowledgement lost after mutation")
	}
	return nil
}
func (n *proxyNative) ReleaseHeld(context.Context) error {
	n.releases.Add(1)
	if n.failRelease.Load() {
		return errors.New("release unavailable")
	}
	return nil
}
func (*proxyNative) VerifyWindowProcess(_ context.Context, window uint64, pid uint32) error {
	if window != 42 || pid != uint32(os.Getpid()) {
		return sessions.ErrDesktopAdmission
	}
	return nil
}

func (*proxyNative) CaptureActivation(context.Context) (sessions.DesktopActivationContext, error) {
	return sessions.DesktopActivationContext{SourceBounds: sessions.DesktopBounds{X: 10, Y: 20, Width: 200, Height: 100}, ActiveWindow: 991, ProcessID: 992, DisplayID: "display", GeometryRevision: "geometry", PointerX: -20, PointerY: 30, CapturedAt: time.Now()}, nil
}

func (n *proxyNative) CaptureActivationImage(ctx context.Context) (sessions.DesktopActivationImage, error) {
	metadata, err := n.CaptureActivation(ctx)
	pixels := image.NewRGBA(image.Rect(0, 0, 200, 100))
	pixels.Pix[0] = 123
	pixels.Pix[3] = 255
	return sessions.DesktopActivationImage{Context: metadata, Image: pixels}, err
}

func (n *proxyNative) Observe(context.Context) (sessions.DesktopObservation, error) {
	if n.declineSharing.Load() {
		return sessions.DesktopObservation{}, errors.Join(sessions.ErrDesktopSharingDeclined, errors.New("private session detail"))
	}
	geometry := "geometry"
	if n.resized.Load() {
		geometry = "display-rearranged"
	}
	return sessions.DesktopObservation{Image: image.NewRGBA(image.Rect(0, 0, 4, 4)), DisplayID: "display", GeometryRevision: geometry, CapturedAt: time.Now()}, nil
}

func TestStudioOnlyDesktopRefusesPortalDiscoveryAndAccountProof(t *testing.T) {
	ctx := t.Context()
	owner := &LocalDesktopAdmission{registration: func(context.Context) (desktophelper.Registration, error) {
		t.Fatal("local login identifiers must stay private")
		return desktophelper.Registration{}, nil
	}}
	rpc := desktopOwnerRPC{owner: owner}
	described, err := rpc.Describe(ctx, connect.NewRequest(&desktopv1.OwnerDescribeRequest{}))
	require.Error(t, err)
	require.Nil(t, described)
	_, err = owner.authenticateAccount(ctx, "Bearer offered", true)
	require.Error(t, err)
	require.Empty(t, owner.webSubject)
}

func TestDesktopOwnerProxyKeepsGrantInternalAndReleasesLease(t *testing.T) {
	svc, db := testService(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	dir := testutil.SocketDir(t)
	require.NoError(t, os.Chmod(dir, 0o700))
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	config := desktophelper.Config{WaylandBackend: "gnome", StateDirectory: dir, GrantStatusFile: filepath.Join(dir, "grants.json")}
	registration := desktophelper.Registration{Surface: surface, SessionID: "login", HelperID: "helper", Epoch: 1}
	var registrationEpoch atomic.Uint64
	registrationEpoch.Store(1)
	owner, err := NewLocalDesktopAdmission(svc, private, "fake", surface, func(context.Context) (desktophelper.Registration, error) {
		current := registration
		current.Epoch = registrationEpoch.Load()
		return current, nil
	})
	require.NoError(t, err)
	// This fixture represents a configured Portal owner. No external
	// identity lookup or account grant is needed for its descriptor.
	owner.webIdentity = desktopIdentityFixture{}
	// The helper reads the publication file, so Open would fail if owner Open
	// raced the first periodic snapshot instead of awaiting its acknowledgement.
	authority, err := sessions.NewSignedDesktopAuthority(public, func(_ context.Context, id string) (bool, error) {
		data, err := os.ReadFile(config.GrantStatusFile)
		if err != nil {
			return false, err
		}
		var state desktophelper.GrantStatus
		if err = json.Unmarshal(data, &state); err != nil {
			return false, err
		}
		if !time.Now().Before(state.ExpiresAt) {
			return false, nil
		}
		for _, active := range state.Active {
			if active == id {
				return true, nil
			}
		}
		return false, nil
	})
	require.NoError(t, err)
	repo, err := sessions.NewSQLiteDesktopRepository(context.Background(), db, "login")
	require.NoError(t, err)
	native := &proxyNative{}
	controller, err := sessions.NewDesktopController(repo, authority, native, surface, "login", "helper")
	require.NoError(t, err)
	require.NoError(t, controller.ActivateHelper(context.Background(), "", 0))
	helper, err := sessions.NewDesktopUnixHelper(controller, authority)
	require.NoError(t, err)
	helperListener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "helper.sock"), Net: "unix"})
	require.NoError(t, err)
	ownerListener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "owner.sock"), Net: "unix"})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	helperDone, ownerDone := make(chan error, 1), make(chan error, 1)
	go func() { helperDone <- helper.Serve(ctx, helperListener) }()
	go func() { ownerDone <- owner.serveDesktopOwner(ctx, ownerListener, config) }()
	t.Cleanup(func() {
		cancel()
		for _, done := range []chan error{ownerDone, helperDone} {
			select {
			case err := <-done:
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Error("shutdown timed out")
			}
		}
	})
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", ownerListener.Addr().String())
	}}
	t.Cleanup(transport.CloseIdleConnections)
	client := desktopv1connect.NewDesktopOwnerServiceClient(&http.Client{Transport: transport, Timeout: 5 * time.Second}, "http://owner")
	accountClient := desktopv1connect.NewDesktopAccountServiceClient(&http.Client{Transport: transport, Timeout: 5 * time.Second}, "http://owner")
	_, err = accountClient.Open(ctx, connect.NewRequest(&desktopv1.OwnerOpenRequest{Surface: surface.Proto(), TtlSeconds: 60}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "account service cannot inherit local Unix authority")
	described, err := client.Describe(ctx, connect.NewRequest(&desktopv1.OwnerDescribeRequest{}))
	require.NoError(t, err)
	descriptor, err := targetmodel.SurfaceDescriptorFromProto(described.Msg.Surface)
	require.NoError(t, err)
	require.Equal(t, surface, descriptor.Ref)
	require.Equal(t, "login", descriptor.DesktopSessionID)
	for _, fact := range descriptor.Capabilities {
		require.Equal(t, targetmodel.CapabilityUnknown, fact.State)
	}
	require.Empty(t, svc.ListLiveSessions(), "catalog inspection must not acquire desktop authority")
	cancelledRequest := &desktopv1.OwnerOpenRequest{Surface: surface.Proto(), TtlSeconds: 60, Control: true, RequestId: "57c93a1c-2d6c-49f9-a4cf-13fdcc5b3102"}
	releases := native.releases.Load()
	cancelled, err := client.ReconcileOpen(ctx, connect.NewRequest(cancelledRequest))
	require.NoError(t, err)
	require.Equal(t, "not_admitted", cancelled.Msg.State)
	require.Nil(t, cancelled.Msg.Session)
	_, err = client.Open(ctx, connect.NewRequest(cancelledRequest))
	require.Error(t, err, "late arrival must not revive the cancelled request")
	require.Empty(t, svc.ListLiveSessions())
	require.Equal(t, releases, native.releases.Load(), "reconciliation must not call the helper")
	openRequest := &desktopv1.OwnerOpenRequest{Surface: surface.Proto(), TtlSeconds: 60, Control: true, RequestId: "91dc6d09-73b3-4645-8bc0-a51edc36e7cf"}
	opened, err := client.Open(ctx, connect.NewRequest(openRequest))
	require.NoError(t, err)
	require.NotEmpty(t, opened.Msg.Session.SessionId)
	releases = native.releases.Load()
	disposition, err := client.ReconcileOpen(ctx, connect.NewRequest(openRequest))
	require.NoError(t, err)
	require.Equal(t, "forwarding", disposition.Msg.State)
	require.True(t, proto.Equal(opened.Msg.Session, disposition.Msg.Session))
	_, err = client.Open(ctx, connect.NewRequest(openRequest))
	require.Error(t, err)
	require.Equal(t, releases, native.releases.Load(), "duplicate/reconciliation cannot replay helper admission")

	_, err = svc.Acquire("fake", "flow", time.Minute)
	require.Error(t, err)
	observed, err := client.Observe(ctx, connect.NewRequest(&desktopv1.OwnerObserveRequest{Session: opened.Msg.Session}))
	require.NoError(t, err)
	require.NotEmpty(t, observed.Msg.Png)
	captured, err := client.CaptureActivation(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: opened.Msg.Session}))
	require.NoError(t, err)
	require.NotEmpty(t, captured.Msg.ContextId)
	reread, err := client.ReadActivation(ctx, connect.NewRequest(&desktopv1.OwnerReadActivationRequest{Session: opened.Msg.Session, ContextId: captured.Msg.ContextId}))
	require.NoError(t, err)
	require.True(t, proto.Equal(captured.Msg, reread.Msg))
	companion, err := client.CaptureCompanionActivation(ctx, connect.NewRequest(&desktopv1.OwnerCompanionActivationRequest{Session: opened.Msg.Session, CompanionWindow: 42}))
	require.NoError(t, err)
	require.NotEmpty(t, companion.Msg.ContextId)
	_, err = client.CaptureCompanionActivation(ctx, connect.NewRequest(&desktopv1.OwnerCompanionActivationRequest{Session: opened.Msg.Session, CompanionWindow: 43}))
	require.Error(t, err)

	wrongContextSession := proto.Clone(opened.Msg.Session).(*commonv1.SessionRef)
	wrongContextSession.DesktopSessionId = "other-login"
	_, err = client.ReadActivation(ctx, connect.NewRequest(&desktopv1.OwnerReadActivationRequest{Session: wrongContextSession, ContextId: captured.Msg.ContextId}))
	require.Error(t, err)

	_, err = client.DeleteActivation(ctx, connect.NewRequest(&desktopv1.OwnerReadActivationRequest{Session: wrongContextSession, ContextId: companion.Msg.ContextId}))
	require.Error(t, err)
	_, err = client.DeleteActivation(ctx, connect.NewRequest(&desktopv1.OwnerReadActivationRequest{Session: opened.Msg.Session, ContextId: captured.Msg.ContextId}))
	require.NoError(t, err)
	_, err = client.ReadActivation(ctx, connect.NewRequest(&desktopv1.OwnerReadActivationRequest{Session: opened.Msg.Session, ContextId: companion.Msg.ContextId}))
	require.NoError(t, err)
	_, err = client.DeleteActivation(ctx, connect.NewRequest(&desktopv1.OwnerReadActivationRequest{Session: opened.Msg.Session, ContextId: companion.Msg.ContextId}))
	require.NoError(t, err)
	_, err = client.ReadActivation(ctx, connect.NewRequest(&desktopv1.OwnerReadActivationRequest{Session: opened.Msg.Session, ContextId: companion.Msg.ContextId}))
	require.Error(t, err)

	// Explicit pixels travel through signed helper admission; metadata capture
	// cannot be upgraded to a screenshot after the companion has taken focus.
	plain, err := client.CaptureCompanionActivation(ctx, connect.NewRequest(&desktopv1.OwnerCompanionActivationRequest{Session: opened.Msg.Session, CompanionWindow: 42}))
	require.NoError(t, err)
	require.False(t, plain.Msg.HasImage)
	_, err = client.ReadActivationImage(ctx, connect.NewRequest(&desktopv1.OwnerReadActivationRequest{Session: opened.Msg.Session, ContextId: plain.Msg.ContextId}))
	require.Error(t, err)
	withImage, err := client.CaptureCompanionActivation(ctx, connect.NewRequest(&desktopv1.OwnerCompanionActivationRequest{Session: opened.Msg.Session, CompanionWindow: 42, IncludeImage: true}))
	require.NoError(t, err)
	require.True(t, withImage.Msg.HasImage)
	imageRequest := &desktopv1.OwnerReadActivationRequest{Session: opened.Msg.Session, ContextId: withImage.Msg.ContextId}
	imageReply, err := client.ReadActivationImage(ctx, connect.NewRequest(imageRequest))
	require.NoError(t, err)
	require.True(t, proto.Equal(withImage.Msg, imageReply.Msg.Reference))
	decoded, err := png.Decode(bytes.NewReader(imageReply.Msg.Png))
	require.NoError(t, err)
	red, _, _, alpha := decoded.At(0, 0).RGBA()
	require.EqualValues(t, 123*257, red)
	require.EqualValues(t, 65535, alpha)
	_, err = client.ReadActivationImage(ctx, connect.NewRequest(&desktopv1.OwnerReadActivationRequest{Session: wrongContextSession, ContextId: withImage.Msg.ContextId}))
	require.Error(t, err)
	_, err = client.DeleteActivation(ctx, connect.NewRequest(imageRequest))
	require.NoError(t, err)
	_, err = client.ReadActivationImage(ctx, connect.NewRequest(imageRequest))
	require.Error(t, err)
	catalog, err := client.Applications(ctx, connect.NewRequest(&desktopv1.OwnerApplicationsRequest{Session: opened.Msg.Session}))
	require.NoError(t, err)
	require.Len(t, catalog.Msg.Applications, 1)
	selected, err := client.Observe(ctx, connect.NewRequest(&desktopv1.OwnerObserveRequest{Session: opened.Msg.Session, ApplicationId: catalog.Msg.Applications[0].ApplicationId, ApplicationRevision: catalog.Msg.Revision}))
	require.NoError(t, err)
	require.Equal(t, uint32(42), selected.Msg.Semantic.ProcessId)
	resolved, err := client.Resolve(ctx, connect.NewRequest(&desktopv1.OwnerResolveRequest{Session: opened.Msg.Session, Selector: &desktopv1.SemanticSelector{ObservationRevision: "fields", WindowId: "window", Name: "Entry", EditableOnly: true}}))
	require.NoError(t, err)
	require.Equal(t, desktopv1.ResolveResponse_DISPOSITION_UNIQUE, resolved.Msg.Disposition)
	require.Equal(t, []string{"field"}, resolved.Msg.ElementIds)

	request := &desktopv1.OwnerActRequest{Session: opened.Msg.Session, CommandId: "once", GeometryRevision: observed.Msg.GeometryRevision, Action: &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_CLICK, Button: desktopv1.PointerAction_BUTTON_PRIMARY, DisplayId: "display", X: 1, Y: 1}}}}
	receipt, err := client.Act(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, "applied", receipt.Msg.Receipt.Outcome)
	_, err = client.Act(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	require.EqualValues(t, 1, native.effects.Load())
	args, err := structpb.NewStruct(map[string]any{"window": "Editor", "text": "日本語"})
	require.NoError(t, err)
	flowRequest := &desktopv1.OwnerRunFlowRequest{Session: opened.Msg.Session, RunId: "flow-run", ApplicationId: "app", ApplicationRevision: "catalog", Flow: &sharedv1.Flow{Transport: "desktop", Steps: []*sharedv1.Step{{Id: "insert", Kind: "desktop-text", Target: "Entry", Arguments: args}}}}
	flowResult, err := client.RunFlow(ctx, connect.NewRequest(flowRequest))
	require.NoError(t, err)
	require.Equal(t, "passed", flowResult.Msg.Disposition)
	require.EqualValues(t, 1, flowResult.Msg.Confirmed)
	require.EqualValues(t, 2, native.effects.Load())
	repeated, err := client.RunFlow(ctx, connect.NewRequest(flowRequest))
	require.NoError(t, err)
	require.Equal(t, flowResult.Msg.Disposition, repeated.Msg.Disposition)
	require.EqualValues(t, 2, native.effects.Load())
	flowRequest.Flow.Name = "changed intent"
	_, err = client.RunFlow(ctx, connect.NewRequest(flowRequest))
	require.Error(t, err)
	require.EqualValues(t, 2, native.effects.Load())

	// The first mutation can take effect even when its acknowledgement is lost.
	// Neither the next step nor a repeated request may repeat that uncertain work.
	native.failAfterEffect.Store(true)
	unknownRequest := &desktopv1.OwnerRunFlowRequest{Session: opened.Msg.Session, RunId: "unknown-run", ApplicationId: "app", ApplicationRevision: "catalog", Flow: &sharedv1.Flow{Transport: "desktop", Steps: []*sharedv1.Step{
		{Id: "uncertain", Kind: "desktop-text", Target: "Entry", Arguments: args},
		{Id: "must-not-run", Kind: "desktop-text", Target: "Entry", Arguments: args},
	}}}
	unknown, err := client.RunFlow(ctx, connect.NewRequest(unknownRequest))
	require.NoError(t, err)
	require.Equal(t, "incomplete", unknown.Msg.Disposition)
	require.Zero(t, unknown.Msg.Confirmed)
	require.EqualValues(t, 2, unknown.Msg.Steps)
	require.EqualValues(t, 3, native.effects.Load())
	native.failAfterEffect.Store(false)
	repeatedUnknown, err := client.RunFlow(ctx, connect.NewRequest(unknownRequest))
	require.NoError(t, err)
	require.Equal(t, unknown.Msg.Disposition, repeatedUnknown.Msg.Disposition)
	require.Zero(t, repeatedUnknown.Msg.Confirmed)
	require.Equal(t, unknown.Msg.Digest, repeatedUnknown.Msg.Digest)
	require.EqualValues(t, 3, native.effects.Load(), "a recovered helper must not replay an uncertain flow")

	native.failAtEffect.Store(5)
	prefixRequest := &desktopv1.OwnerRunFlowRequest{Session: opened.Msg.Session, RunId: "prefix-run", ApplicationId: "app", ApplicationRevision: "catalog", Flow: &sharedv1.Flow{Transport: "desktop", Steps: []*sharedv1.Step{
		{Id: "confirmed", Kind: "desktop-text", Target: "Entry", Arguments: args},
		{Id: "uncertain", Kind: "desktop-text", Target: "Entry", Arguments: args},
		{Id: "must-not-run", Kind: "desktop-text", Target: "Entry", Arguments: args},
	}}}
	prefix, err := client.RunFlow(ctx, connect.NewRequest(prefixRequest))
	require.NoError(t, err)
	require.Equal(t, "incomplete", prefix.Msg.Disposition)
	require.EqualValues(t, 1, prefix.Msg.Confirmed)
	require.EqualValues(t, 3, prefix.Msg.Steps)
	require.EqualValues(t, 5, native.effects.Load())
	native.failAtEffect.Store(0)
	repeatedPrefix, err := client.RunFlow(ctx, connect.NewRequest(prefixRequest))
	require.NoError(t, err)
	require.Equal(t, prefix.Msg.Disposition, repeatedPrefix.Msg.Disposition)
	require.Equal(t, prefix.Msg.Confirmed, repeatedPrefix.Msg.Confirmed)
	require.Equal(t, prefix.Msg.Digest, repeatedPrefix.Msg.Digest)
	require.EqualValues(t, 5, native.effects.Load(), "duplicate must not replay the confirmed or uncertain step")
	// Terminal provenance survives repository reconstruction and is inaccessible
	// through a different actor or surface, even with the exact run identifier.
	reopenedRuns := internalflows.NewSQLiteDesktopRuns(db)
	scope := internalflows.DesktopRunScope{Actor: owner.principal.String(), DeviceID: "fake", Surface: surface, DesktopSessionID: "login", LeaseID: opened.Msg.Session.SessionId, RunID: "prefix-run"}
	storedRun, err := reopenedRuns.Get(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, "incomplete", storedRun.Disposition)
	require.EqualValues(t, 1, storedRun.Confirmed)
	require.Len(t, storedRun.Flow.Steps, 3)
	require.Equal(t, prefix.Msg.Digest, storedRun.Digest)
	require.NoError(t, reopenedRuns.Put(ctx, storedRun), "identical persistence is idempotent")
	otherScope := scope
	otherScope.Actor = "other-actor"
	_, err = reopenedRuns.Get(ctx, otherScope)
	require.Error(t, err)
	otherScope = scope
	otherScope.Surface.SurfaceID = "other-desktop"
	_, err = reopenedRuns.Get(ctx, otherScope)
	require.Error(t, err)
	storedRun.Disposition = "passed"
	storedRun.Confirmed = 3
	require.Error(t, reopenedRuns.Put(ctx, storedRun), "terminal uncertainty cannot be rewritten as success")
	scope.RunID = "flow-run"
	storedPassed, err := reopenedRuns.Get(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, "passed", storedPassed.Disposition)
	require.EqualValues(t, 1, storedPassed.Confirmed)
	verifiedRequest := &desktopv1.OwnerRunFlowRequest{Session: opened.Msg.Session, RunId: "verified-run", ApplicationId: "app", ApplicationRevision: "catalog", Flow: &sharedv1.Flow{Transport: "desktop", Steps: []*sharedv1.Step{{Id: "verify", Kind: "desktop-text-assert", Target: "Entry", Arguments: args}}}}
	_, err = client.RunFlow(ctx, connect.NewRequest(verifiedRequest))
	require.NoError(t, err)
	promoteRequest := &desktopv1.OwnerPromoteFlowRequest{Session: opened.Msg.Session, SourceSession: opened.Msg.Session, SourceRunId: "verified-run", ContextKey: "editor:v1"}
	promoted, err := client.PromoteFlow(ctx, connect.NewRequest(promoteRequest))
	require.NoError(t, err)
	promotedAgain, err := client.PromoteFlow(ctx, connect.NewRequest(promoteRequest))
	require.NoError(t, err)
	require.Equal(t, promoted.Msg, promotedAgain.Msg)
	getSaved := &desktopv1.OwnerGetSavedFlowRequest{Session: opened.Msg.Session, Id: promoted.Msg.Id, Version: 1, ContextKey: "editor:v1"}
	_, err = accountClient.GetSavedFlow(ctx, connect.NewRequest(getSaved))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	fetched, err := client.GetSavedFlow(ctx, connect.NewRequest(getSaved))
	require.NoError(t, err)
	require.Equal(t, promoted.Msg, fetched.Msg)
	getSaved.ContextKey = "other-context"
	_, err = client.GetSavedFlow(ctx, connect.NewRequest(getSaved))
	require.Error(t, err)
	getSaved.ContextKey = "editor:v1"
	savedRun := &desktopv1.OwnerRunSavedFlowRequest{Session: opened.Msg.Session, Id: promoted.Msg.Id, Version: 1, ContextKey: "editor:v1", RunId: "saved-replay", ApplicationId: "app", ApplicationRevision: "catalog"}
	replayed, err := client.RunSavedFlow(ctx, connect.NewRequest(savedRun))
	require.NoError(t, err)
	require.Equal(t, "passed", replayed.Msg.Disposition)
	replayDuplicate, err := client.RunSavedFlow(ctx, connect.NewRequest(savedRun))
	require.NoError(t, err)
	require.Equal(t, replayed.Msg, replayDuplicate.Msg)
	verifiedRequest.RunId = savedRun.RunId
	_, err = client.RunFlow(ctx, connect.NewRequest(verifiedRequest))
	require.Error(t, err, "inline request cannot reuse the identity of a saved revision run")
	scope.RunID = savedRun.RunId
	savedEvidence, err := reopenedRuns.Get(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, &internalflows.DesktopFlowRevision{ID: promoted.Msg.Id, Version: 1, ContextKey: "editor:v1"}, savedEvidence.SavedRevision)
	require.EqualValues(t, 5, native.effects.Load(), "assertions must not inject native input")

	gate := &proxyObservationGate{entered: make(chan struct{})}
	native.blockedObservation.Store(gate)
	stoppedFlow := make(chan error, 1)
	stopRequest := &desktopv1.OwnerRunFlowRequest{Session: opened.Msg.Session, RunId: "stop-run", ApplicationId: "app", ApplicationRevision: "catalog", Flow: unknownRequest.Flow}
	go func() {
		_, runErr := client.RunFlow(ctx, connect.NewRequest(stopRequest))
		stoppedFlow <- runErr
	}()
	select {
	case <-gate.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("flow did not enter native observation")
	}
	// Native observation has no release other than context cancellation. Stop
	// must interrupt it, not wait for the normal five-second step deadline.
	stopCtx, stopCancel := context.WithTimeout(ctx, time.Second)
	defer stopCancel()
	_, err = client.Stop(stopCtx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: opened.Msg.Session}))
	require.NoError(t, err)
	select {
	case runErr := <-stoppedFlow:
		require.Error(t, runErr, "a revoked run cannot report a successful finish")
	case <-time.After(time.Second):
		t.Fatal("flow did not exit after Stop")
	}
	require.EqualValues(t, 5, native.effects.Load())
	_, err = client.RunFlow(ctx, connect.NewRequest(stopRequest))
	require.Error(t, err, "duplicate under a stopped lease must be refused")
	require.EqualValues(t, 5, native.effects.Load())
	require.Empty(t, svc.ListLiveSessions())
	_, err = client.GetSavedFlow(ctx, connect.NewRequest(getSaved))
	require.Error(t, err, "stopped admission cannot read candidate text")
	_, err = client.Observe(ctx, connect.NewRequest(&desktopv1.OwnerObserveRequest{Session: opened.Msg.Session}))
	require.Error(t, err)

	history, err := client.ReadCleanup(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: opened.Msg.Session}))
	require.NoError(t, err)
	require.True(t, history.Msg.Released)
	require.Equal(t, opened.Msg.Session.SessionId, history.Msg.Session.SessionId)
	discovered, err := client.ListAdmissions(ctx, connect.NewRequest(&desktopv1.OwnerListAdmissionsRequest{PageSize: 1}))
	require.NoError(t, err)
	require.Len(t, discovered.Msg.Admissions, 1)
	require.True(t, proto.Equal(opened.Msg.Session, discovered.Msg.Admissions[0].Session))
	require.Empty(t, discovered.Msg.NextPageToken)
	// Reconstruct owner and proxy without either active in-memory map.
	recovered, err := NewLocalDesktopAdmission(svc, private, "fake", surface, func(context.Context) (desktophelper.Registration, error) { return registration, nil })
	require.NoError(t, err)
	helperTransport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir, "helper.sock"))
	}}
	defer helperTransport.CloseIdleConnections()
	proxy := &desktopOwnerRPC{owner: recovered, helper: desktopv1connect.NewDesktopHelperServiceClient(&http.Client{Transport: helperTransport, Timeout: 5 * time.Second}, "http://helper")}
	discoveredAgain, err := proxy.ListAdmissions(ctx, connect.NewRequest(&desktopv1.OwnerListAdmissionsRequest{}))
	require.NoError(t, err)
	require.True(t, proto.Equal(discovered.Msg, discoveredAgain.Msg))
	afterRestart, err := proxy.ReadCleanup(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: opened.Msg.Session}))
	require.NoError(t, err)
	require.True(t, afterRestart.Msg.Released)
	require.Empty(t, recovered.grants)
	require.Empty(t, proxy.sessions)
	require.Empty(t, svc.ListLiveSessions())
	recovered.webSubject = "different-account"
	wrongActor := context.WithValue(ctx, desktopWebIdentityKey{}, owneridentity.Identity{Subject: "different-account", Scopes: []string{"device-control:read"}, ExpiresAt: time.Now().Add(time.Minute)})
	_, err = proxy.ReadCleanup(wrongActor, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: opened.Msg.Session}))
	require.Error(t, err)
	otherHistory, err := proxy.ListAdmissions(wrongActor, connect.NewRequest(&desktopv1.OwnerListAdmissionsRequest{}))
	require.NoError(t, err)
	require.Empty(t, otherHistory.Msg.Admissions)
	require.EqualValues(t, 5, native.effects.Load())

	ref, err := targetmodel.SessionRefFromProto(opened.Msg.Session)
	require.NoError(t, err)
	stored, err := recovered.admissions.Get(ctx, ref, recovered.principal.String())
	require.NoError(t, err)
	wrongLease := helperLease(stored)
	wrongLease.Epoch++
	proxy.helper = cleanupReplyFixture{reply: &desktopv1.CleanupResponse{Lease: wrongLease, Released: true, ObservedAt: timestamppb.Now()}}
	_, err = proxy.ReadCleanup(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: opened.Msg.Session}))
	require.Error(t, err, "a released receipt for another epoch cannot confirm this lease")
	// A stale registration cannot open another helper epoch. Failed helper Open
	// must roll back the ordinary device exclusion acquired by the owner.
	_, err = client.Open(ctx, connect.NewRequest(&desktopv1.OwnerOpenRequest{Surface: surface.Proto(), TtlSeconds: 60, Control: true}))
	require.Error(t, err)
	require.Empty(t, svc.ListLiveSessions())
	unknownAdmission, err := client.ListAdmissions(ctx, connect.NewRequest(&desktopv1.OwnerListAdmissionsRequest{}))
	require.NoError(t, err)
	require.Len(t, unknownAdmission.Msg.Admissions, 2, "lost or rejected helper admission must remain discoverable for reconciliation")
	for _, admission := range unknownAdmission.Msg.Admissions {
		if admission.Session.SessionId == opened.Msg.Session.SessionId {
			continue
		}
		absent, err := client.ReadCleanup(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: admission.Session}))
		require.NoError(t, err)
		require.True(t, absent.Msg.Released, "revoked never-admitted lease should reconcile without native cleanup")
		require.True(t, proto.Equal(admission.Session, absent.Msg.Session))
	}

	refreshEpoch := func() {
		require.NoError(t, repo.Update(ctx, func(state *sessions.DesktopState) error { registrationEpoch.Store(state.Epoch); return nil }))
	}
	refreshEpoch()
	controlling, err := client.Open(ctx, connect.NewRequest(&desktopv1.OwnerOpenRequest{Surface: surface.Proto(), Control: true, TtlSeconds: 60}))
	require.NoError(t, err)
	releases = native.releases.Load()
	refreshEpoch()
	observer, err := client.Open(ctx, connect.NewRequest(&desktopv1.OwnerOpenRequest{Surface: surface.Proto(), Control: false, TtlSeconds: 60}))
	require.NoError(t, err)
	require.Equal(t, releases, native.releases.Load())
	_, err = client.Observe(ctx, connect.NewRequest(&desktopv1.OwnerObserveRequest{Session: observer.Msg.Session}))
	require.NoError(t, err)
	_, err = client.Stop(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: observer.Msg.Session}))
	require.NoError(t, err)
	require.Equal(t, releases, native.releases.Load(), "observer Stop cannot release controller input")
	observerCleanup, err := client.ReadCleanup(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: observer.Msg.Session}))
	require.NoError(t, err)
	require.True(t, observerCleanup.Msg.Released)
	_, err = client.Observe(ctx, connect.NewRequest(&desktopv1.OwnerObserveRequest{Session: controlling.Msg.Session}))
	require.NoError(t, err)
	_, err = client.Stop(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: controlling.Msg.Session}))
	require.NoError(t, err)
	require.Equal(t, releases+1, native.releases.Load())
	require.Empty(t, svc.ListLiveSessions())
	require.EqualValues(t, 5, native.effects.Load(), "discovery must not invoke native input")

	t.Run("StudioDesktop", func(t *testing.T) {
		require.Nil(t, svc.LocalDesktop(ctx), "a plain HTTP context must not inherit an OS identity")
		viewer := svc.desktopViewer.Load()
		require.NotNil(t, viewer)
		require.Equal(t, "idle", viewer.State(ctx).Driver)
		require.Empty(t, svc.ListLiveSessions(), "listing desktop must not admit observation")
		refreshEpoch()
		lost := &lostDesktopOpen{DesktopOwnerServiceClient: viewer.client}
		disconnected := &DesktopViewer{owner: viewer.owner, client: lost}
		_, err := disconnected.Claim(ctx, "")
		require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
		require.True(t, lost.opened)
		require.Empty(t, svc.ListLiveSessions(), "lost Open response must not strand the operator lease")
		refreshEpoch()
		require.True(t, viewer.State(ctx).DesktopPortal)
		declined, leaveDeclined, err := viewer.Subscribe(ctx, "")
		require.NoError(t, err)
		native.declineSharing.Store(true)
		err = declined.Watch(ctx, func(strategy.Frame) { t.Fatal("no pixels after refusal") })
		require.ErrorIs(t, err, ErrDesktopSharingDeclined)
		require.NotContains(t, err.Error(), "private session detail")
		leaveDeclined()
		require.Empty(t, svc.ListLiveSessions())
		native.declineSharing.Store(false)
		refreshEpoch()
		frame, err := viewer.Frame(ctx)
		observation := frame.Revision
		require.NoError(t, err)
		require.Equal(t, 4, frame.Width)
		require.NotEmpty(t, observation)
		require.Len(t, svc.ListLiveSessions(), 1)
		require.True(t, svc.ListLiveSessions()[0].ObservationOnly)
		s, leaveS, err := viewer.Subscribe(ctx, "")
		require.NoError(t, err)
		require.True(t, s.Current(observation))
		refreshEpoch()
		claim, err := viewer.Claim(ctx, "")
		require.NoError(t, err)
		require.NotEmpty(t, claim.LeaseToken)
		require.False(t, s.Current(observation))
		require.ErrorIs(t, s.Watch(ctx, func(strategy.Frame) { t.Fatal("old stream cannot deliver control frames") }), ErrDeviceTargetLease)
		leaveS()
		require.NotEqual(t, claim.ControlID, claim.LeaseToken)
		require.Len(t, svc.ListLiveSessions(), 1)
		_, err = svc.EndPublicSession(ctx, claim.ControlID, true)
		require.Error(t, err)
		_, err = viewer.Claim(ctx, "")
		require.ErrorIs(t, err, ErrDeviceTargetBusy)
		tap := workspaceTap(0, 1, 4, 4)
		before := native.effects.Load()
		require.ErrorIs(t, viewer.Input(ctx, claim.LeaseToken, observation, "", tap), ErrDeviceTargetFrame)
		frame, err = viewer.Frame(ctx)
		revision := frame.Revision
		require.NoError(t, err)
		require.NotEqual(t, observation, revision)
		require.ErrorIs(t, viewer.Input(ctx, claim.ControlID, revision, "", tap), ErrDeviceTargetLease)
		require.ErrorIs(t, viewer.Input(ctx, claim.LeaseToken, revision, "", workspaceTap(1, 1, 8, 4)), ErrDeviceTargetFrame)
		require.Equal(t, before, native.effects.Load())
		require.NoError(t, viewer.Input(ctx, claim.LeaseToken, revision, "", tap))
		require.NoError(t, viewer.Input(ctx, claim.LeaseToken, revision, "Enter", DeviceTargetInput{}))
		require.Equal(t, before+2, native.effects.Load())
		live, leaveLive, err := viewer.Subscribe(ctx, "")
		require.NoError(t, err)
		delivered := 0
		require.ErrorIs(t, live.Watch(ctx, func(f strategy.Frame) {
			require.Equal(t, revision, f.Revision)
			require.True(t, live.Current(f.Revision))
			require.False(t, f.Timestamp.IsZero())
			delivered++
			native.resized.Store(true)
		}), ErrDeviceTargetFrame)
		require.Equal(t, 1, delivered)
		leaveLive()
		require.False(t, live.Current(revision))
		require.ErrorIs(t, viewer.Input(ctx, claim.LeaseToken, revision, "", tap), ErrDeviceTargetFrame)
		require.Equal(t, before+2, native.effects.Load())
		native.resized.Store(false)
		require.NoError(t, viewer.Release(ctx, claim.LeaseToken))
		require.Empty(t, svc.ListLiveSessions())
		require.ErrorIs(t, viewer.Input(ctx, claim.LeaseToken, revision, "", tap), ErrDeviceTargetLease)
		refreshEpoch()
		one, leaveOne, err := viewer.Subscribe(ctx, "")
		require.NoError(t, err)
		two, leaveTwo, err := viewer.Subscribe(ctx, "")
		require.NoError(t, err)
		require.Same(t, one, two)
		leaveOne()
		require.Len(t, svc.ListLiveSessions(), 1)
		leaveTwo()
		require.Empty(t, svc.ListLiveSessions())
	})

	// Failed native release revokes owner input but cannot be reported as
	// completed cleanup. Exact historical receipts survive owner revocation.
	refreshEpoch()
	uncertain, err := client.Open(ctx, connect.NewRequest(&desktopv1.OwnerOpenRequest{Surface: surface.Proto(), Control: true, TtlSeconds: 60}))
	require.NoError(t, err)
	native.failRelease.Store(true)
	t.Cleanup(func() { native.failRelease.Store(false) })
	_, err = client.Stop(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: uncertain.Msg.Session}))
	require.Error(t, err)
	require.Empty(t, svc.ListLiveSessions())
	_, err = client.Observe(ctx, connect.NewRequest(&desktopv1.OwnerObserveRequest{Session: uncertain.Msg.Session}))
	require.Error(t, err)
	// Cross at least one maintenance tick while release remains failed.
	time.Sleep(600 * time.Millisecond)
	pending, err := client.ReadCleanup(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: uncertain.Msg.Session}))
	require.NoError(t, err)
	require.False(t, pending.Msg.Released)
	native.failRelease.Store(false)
	require.NoError(t, controller.ReapExpired(ctx))
	settled, err := client.ReadCleanup(ctx, connect.NewRequest(&desktopv1.OwnerStopRequest{Session: uncertain.Msg.Session}))
	require.NoError(t, err)
	require.True(t, settled.Msg.Released)
}

func (n *proxyNative) Applications(_ context.Context, leaseID string) (sessions.DesktopApplications, error) {
	if leaseID == "" {
		return sessions.DesktopApplications{}, sessions.ErrDesktopAdmission
	}
	return sessions.DesktopApplications{Revision: "catalog", ExpiresAt: time.Now().Add(20 * time.Second), Applications: []sessions.DesktopApplication{{ID: "app", Name: "Editor", ProcessID: 42}}}, nil
}

func (n *proxyNative) ObserveApplication(ctx context.Context, id, revision, leaseID string) (sessions.DesktopObservation, error) {
	if id != "app" || revision != "catalog" || leaseID == "" {
		return sessions.DesktopObservation{}, sessions.ErrDesktopAdmission
	}
	if gate := n.blockedObservation.Load(); gate != nil {
		close(gate.entered)
		<-ctx.Done()
		return sessions.DesktopObservation{}, ctx.Err()
	}
	out, err := n.Observe(ctx)
	out.Semantic = &sessions.DesktopSemanticObservation{Revision: "fields", ExpiresAt: time.Now().Add(time.Second), ProcessID: 42, Elements: []sessions.DesktopSemanticElement{{ID: "window", WindowID: "window", Name: "Editor"}, {ID: "field", WindowID: "window", ParentID: "window", Name: "Entry", Editable: true}}}
	return out, err
}

func (n *proxyNative) Resolve(_ context.Context, selector sessions.DesktopSelector, lease string) (sessions.DesktopResolution, error) {
	if lease == "" || selector.Revision != "fields" || selector.WindowID != "window" || selector.Name != "Entry" || !selector.EditableOnly {
		return sessions.DesktopResolution{}, sessions.ErrDesktopAdmission
	}
	return sessions.DesktopResolution{Disposition: "unique", Revision: "fields", GeometryRevision: "geometry", ExpiresAt: time.Now().Add(500 * time.Millisecond), ElementIDs: []string{"field"}}, nil
}

type cleanupReplyFixture struct {
	desktopv1connect.DesktopHelperServiceClient
	reply *desktopv1.CleanupResponse
}

func (f cleanupReplyFixture) ReadCleanup(context.Context, *connect.Request[desktopv1.StopRequest]) (*connect.Response[desktopv1.CleanupResponse], error) {
	return connect.NewResponse(f.reply), nil
}

func TestActivationReplyValidation(t *testing.T) {
	now := time.Now()
	valid := &desktopv1.ActivationReference{SourceBounds: &desktopv1.DesktopBounds{X: 10, Y: 20, Width: 200, Height: 100}, ContextId: "daebc72f-7922-46ee-bb97-f3d51db11b94", DisplayId: "display", GeometryRevision: "geometry", CapturedAt: timestamppb.New(now.Add(-time.Second)), ExpiresAt: timestamppb.New(now.Add(20 * time.Second))}
	require.True(t, validActivationReference(valid, now.Add(time.Minute), now))
	for _, change := range []func(*desktopv1.ActivationReference){
		func(v *desktopv1.ActivationReference) { v.SourceBounds = nil },
		func(v *desktopv1.ActivationReference) { v.SourceBounds.Width = 0 },
		func(v *desktopv1.ActivationReference) { v.SourceBounds.Height = 65536 },
		func(v *desktopv1.ActivationReference) { v.SourceBounds.X = 2147483647 },
		func(v *desktopv1.ActivationReference) { v.ContextId = "00000000-0000-0000-0000-000000000000" },
		func(v *desktopv1.ActivationReference) { v.CapturedAt = timestamppb.New(now.Add(time.Second)) },
		func(v *desktopv1.ActivationReference) { v.ExpiresAt = timestamppb.New(now) },
		func(v *desktopv1.ActivationReference) { v.ExpiresAt = timestamppb.New(now.Add(time.Minute)) },
		func(v *desktopv1.ActivationReference) { v.DisplayId = "" },
	} {
		bad := proto.Clone(valid).(*desktopv1.ActivationReference)
		change(bad)
		require.False(t, validActivationReference(bad, now.Add(time.Minute), now))
	}
	require.False(t, validActivationReference(valid, now.Add(time.Second), now))
	require.False(t, validActivationReference(nil, now, now))
}

func TestActivationImageReplyValidation(t *testing.T) {
	now := time.Now()
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 1))))
	for _, fault := range []string{"valid", "missing-image", "wrong-dimensions", "bad-png", "expired", "missing-reference"} {
		t.Run(fault, func(t *testing.T) {
			value := &desktopv1.ActivationImage{Reference: &desktopv1.ActivationReference{ContextId: uuid.NewString(), HasImage: true, SourceBounds: &desktopv1.DesktopBounds{Width: 2, Height: 1}, DisplayId: "d", GeometryRevision: "g", CapturedAt: timestamppb.New(now.Add(-time.Second)), ExpiresAt: timestamppb.New(now.Add(time.Second))}, Png: encoded.Bytes()}
			switch fault {
			case "missing-image":
				value.Reference.HasImage = false
			case "wrong-dimensions":
				value.Reference.SourceBounds.Width = 3
			case "bad-png":
				value.Png = []byte("invalid")
			case "expired":
				value.Reference.ExpiresAt = timestamppb.New(now)
			case "missing-reference":
				value.Reference = nil
			}
			require.Equal(t, fault == "valid", validActivationImage(value, now.Add(time.Minute), now))
		})
	}
}

type desktopOwnerShutdownHarness struct {
	service    *Service
	db         interface{ Close() error }
	owner      *LocalDesktopAdmission
	native     *proxyNative
	client     desktopv1connect.DesktopOwnerServiceClient
	account    desktopv1connect.DesktopAccountServiceClient
	session    *commonv1.SessionRef
	cancel     context.CancelFunc
	ownerDone  chan struct{}
	ownerErr   error
	helperDone chan struct{}
	helperErr  error
	transport  *http.Transport
}

type blockingDesktopIdentity struct {
	entered chan struct{}
	resume  chan struct{}
}

func (f *blockingDesktopIdentity) Validate(context.Context, string) (owneridentity.Identity, error) {
	close(f.entered)
	<-f.resume // Model an identity provider call that does not return on cancellation.
	return owneridentity.Identity{Subject: "shutdown-operator", Scopes: []string{"device-control:read"}, ExpiresAt: time.Now().Add(time.Minute)}, nil
}

func newDesktopOwnerShutdownHarness(t *testing.T) *desktopOwnerShutdownHarness {
	t.Helper()
	svc, db := testService(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	dir := testutil.SocketDir(t)
	require.NoError(t, os.Chmod(dir, 0o700))
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	config := desktophelper.Config{StateDirectory: dir, GrantStatusFile: filepath.Join(dir, "grants.json")}
	registration := desktophelper.Registration{Surface: surface, SessionID: "shutdown-login", HelperID: "shutdown-helper", Epoch: 1}
	owner, err := NewLocalDesktopAdmission(svc, private, "fake", surface, func(context.Context) (desktophelper.Registration, error) { return registration, nil })
	require.NoError(t, err)
	authority, err := sessions.NewSignedDesktopAuthority(public, func(_ context.Context, id string) (bool, error) {
		data, err := os.ReadFile(config.GrantStatusFile)
		if err != nil {
			return false, err
		}
		var status desktophelper.GrantStatus
		if err = json.Unmarshal(data, &status); err != nil {
			return false, err
		}
		if !time.Now().Before(status.ExpiresAt) {
			return false, nil
		}
		for _, active := range status.Active {
			if active == id {
				return true, nil
			}
		}
		return false, nil
	})
	require.NoError(t, err)
	repo, err := sessions.NewSQLiteDesktopRepository(context.Background(), db, registration.SessionID)
	require.NoError(t, err)
	native := &proxyNative{}
	controller, err := sessions.NewDesktopController(repo, authority, native, surface, registration.SessionID, registration.HelperID)
	require.NoError(t, err)
	require.NoError(t, controller.ActivateHelper(context.Background(), "", 0))
	helper, err := sessions.NewDesktopUnixHelper(controller, authority)
	require.NoError(t, err)
	helperListener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "helper.sock"), Net: "unix"})
	require.NoError(t, err)
	ownerListener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "shutdown-owner.sock"), Net: "unix"})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	h := &desktopOwnerShutdownHarness{service: svc, db: db, owner: owner, native: native, cancel: cancel, ownerDone: make(chan struct{}), helperDone: make(chan struct{})}
	go func() {
		h.helperErr = helper.Serve(ctx, helperListener)
		close(h.helperDone)
	}()
	go func() {
		h.ownerErr = owner.serveDesktopOwner(ctx, ownerListener, config)
		close(h.ownerDone)
	}()
	h.transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", ownerListener.Addr().String())
	}}
	h.client = desktopv1connect.NewDesktopOwnerServiceClient(&http.Client{Transport: h.transport, Timeout: 10 * time.Second}, "http://owner")
	h.account = desktopv1connect.NewDesktopAccountServiceClient(&http.Client{Transport: h.transport, Timeout: 10 * time.Second}, "http://owner")
	opened, err := h.client.Open(context.Background(), connect.NewRequest(&desktopv1.OwnerOpenRequest{Surface: surface.Proto(), TtlSeconds: 60, Control: true}))
	require.NoError(t, err)
	h.session = opened.Msg.Session
	t.Cleanup(func() {
		cancel()
		h.transport.CloseIdleConnections()
		for name, done := range map[string]<-chan struct{}{"desktop owner": h.ownerDone, "desktop helper": h.helperDone} {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Errorf("%s did not stop", name)
			}
		}
	})
	return h
}

func TestDesktopOwnerShutdownJoinsAcceptedRPCBeforeReleasingLease(t *testing.T) {
	h := newDesktopOwnerShutdownHarness(t)
	identity := &blockingDesktopIdentity{entered: make(chan struct{}), resume: make(chan struct{})}
	h.owner.webSubject = "shutdown-operator"
	h.owner.webIdentity = identity
	requestDone := make(chan error, 1)
	go func() {
		request := connect.NewRequest(&desktopv1.OwnerGetSavedFlowRequest{Session: h.session, Id: "missing", Version: 1, ContextKey: "shutdown"})
		request.Header().Set("Authorization", "Bearer shutdown-token")
		_, err := h.account.GetSavedFlow(context.Background(), request)
		requestDone <- err
	}()
	select {
	case <-identity.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("owner RPC did not enter forwarded identity validation")
	}

	h.cancel()
	select {
	case <-h.ownerDone:
		t.Fatalf("desktop owner returned before the accepted RPC exited: %v", h.ownerErr)
	case <-time.After(100 * time.Millisecond):
	}
	require.Len(t, h.service.ListLiveSessions(), 1, "owner lease remains held while the accepted RPC is active")

	close(identity.resume)
	select {
	case <-requestDone:
	case <-time.After(3 * time.Second):
		t.Fatal("accepted owner RPC did not finish after its native operation resumed")
	}
	select {
	case <-h.ownerDone:
		require.NoError(t, h.ownerErr)
	case <-time.After(5 * time.Second):
		t.Fatal("desktop owner did not finish after accepted RPC exit")
	}
	require.Empty(t, h.service.ListLiveSessions(), "owner lease is released after RPC drain")
}

func TestDesktopOwnerShutdownSurfacesLeaseReleaseFailure(t *testing.T) {
	h := newDesktopOwnerShutdownHarness(t)
	require.Len(t, h.service.ListLiveSessions(), 1)
	require.NoError(t, h.db.Close())
	h.cancel()
	select {
	case <-h.ownerDone:
		require.ErrorContains(t, h.ownerErr, "database is closed", "owner shutdown must report a failed lease release")
	case <-time.After(5 * time.Second):
		t.Fatal("desktop owner did not finish after shutdown")
	}
}
