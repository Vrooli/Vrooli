package control

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/localprincipal"
	"github.com/vrooli/api-core/owneridentity"
	"github.com/vrooli/api-core/targetmodel"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type (
	ownerConnectionKey  struct{}
	ownerDesktopSession struct {
		grant sessions.DesktopGrant
		token string
	}
)

type desktopOwnerRPC struct {
	owner    *LocalDesktopAdmission
	helper   desktopv1connect.DesktopHelperServiceClient
	refresh  chan chan error
	input    sync.RWMutex // exclude forwarded effects while the native confirmation is open
	mu       sync.Mutex
	sessions map[string]ownerDesktopSession
}

// desktopOwnerRequestTracker keeps owner admission and session state alive
// until accepted RPC handlers have returned. Closing an HTTP listener does not
// join handlers that are still using the helper or owner lease.
type desktopOwnerRequestTracker struct {
	mu       sync.Mutex
	active   int
	stopping bool
	changed  chan struct{}
}

func newDesktopOwnerRequestTracker() *desktopOwnerRequestTracker {
	return &desktopOwnerRequestTracker{changed: make(chan struct{})}
}

func (t *desktopOwnerRequestTracker) enter() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopping {
		return false
	}
	t.active++
	return true
}

func (t *desktopOwnerRequestTracker) leave() {
	t.mu.Lock()
	t.active--
	close(t.changed)
	t.changed = make(chan struct{})
	t.mu.Unlock()
}

func (t *desktopOwnerRequestTracker) stop() {
	t.mu.Lock()
	t.stopping = true
	close(t.changed)
	t.changed = make(chan struct{})
	t.mu.Unlock()
}

func (t *desktopOwnerRequestTracker) wait(ctx context.Context) error {
	for {
		t.mu.Lock()
		if t.active == 0 {
			t.mu.Unlock()
			return nil
		}
		changed := t.changed
		t.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

// Describe projects registered identity only. Reading registration does not
// capture the screen, acquire a lease, or establish permission to inject input.
func (p *desktopOwnerRPC) Describe(ctx context.Context, _ *connect.Request[desktopv1.OwnerDescribeRequest]) (*connect.Response[desktopv1.OwnerDescribeResponse], error) {
	// Portal is the discovery client of this RPC. A local-only Studio
	// owner must not advertise a login it will never admit to an account.
	if p.owner.webIdentity == nil {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	registration, err := p.owner.registration(ctx)
	if err != nil || registration.Surface != p.owner.surface || registration.SessionID == "" {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	now := time.Now().UTC()
	descriptor := targetmodel.SurfaceDescriptor{Ref: p.owner.surface, Kind: targetmodel.SurfaceDesktop, DisplayLabel: "Desktop session " + registration.SessionID, DesktopSessionID: registration.SessionID, ProtocolVersions: []string{"vrooli.desktop.owner.v1"}}
	for _, capability := range []string{"desktop.observe", "desktop.pointer", "desktop.semantic"} {
		descriptor.Capabilities = append(descriptor.Capabilities, targetmodel.CapabilityFact{Capability: capability, State: targetmodel.CapabilityUnknown, ReasonCode: "owner_admission_required", ObservedAt: now, ExpiresAt: now.Add(5 * time.Second)})
	}
	wire, err := descriptor.Proto()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.OwnerDescribeResponse{Surface: wire}), nil
}

func (p *desktopOwnerRPC) publish(ctx context.Context) error {
	reply := make(chan error, 1)
	select {
	case p.refresh <- reply:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func helperLease(g sessions.DesktopGrant) *desktopv1.Lease {
	l := g.Lease
	return &desktopv1.Lease{Ref: l.Ref.Proto(), Actor: l.Actor, HelperId: l.HelperID, Epoch: l.Epoch, ExpiresAt: timestamppb.New(l.ExpiresAt), Control: l.Control}
}

func helperRequest[T any](msg *T, token string) *connect.Request[T] {
	r := connect.NewRequest(msg)
	r.Header().Set("Authorization", "DesktopGrant "+token)
	return r
}

func (p *desktopOwnerRPC) Open(ctx context.Context, r *connect.Request[desktopv1.OwnerOpenRequest]) (response *connect.Response[desktopv1.OwnerOpenResponse], returnedErr error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	surface, err := targetmodel.SurfaceRefFromProto(r.Msg.Surface)
	if err != nil || surface != p.owner.surface {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	peer, ok := ctx.Value(ownerConnectionKey{}).(*net.UnixConn)
	if !ok {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	forwarded := false
	if r.Msg.RequestId != "" {
		actor, err := p.requestActor(ctx, r.Msg.Control)
		if err != nil {
			return nil, sessions.DesktopRPCError(err)
		}
		_, created, err := p.owner.admissions.ReserveOpen(ctx, r.Msg.RequestId, actor, sessions.DesktopOpenIntent{Surface: surface, Control: r.Msg.Control, TTLSeconds: r.Msg.TtlSeconds}, time.Now().Add(10*time.Second))
		if err != nil {
			return nil, sessions.DesktopRPCError(err)
		}
		if !created {
			return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
		}
		defer func() {
			if !forwarded {
				cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = p.owner.admissions.RejectOpen(cleanup, r.Msg.RequestId, actor)
			}
		}()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, s := range p.sessions {
		active, _ := p.owner.Active(ctx, s.grant.ID)
		if !active {
			delete(p.sessions, id)
		}
	}
	grant, token, err := p.owner.Acquire(ctx, peer, time.Duration(r.Msg.TtlSeconds)*time.Second, r.Msg.Control)
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return p.install(ctx, grant, token, r.Msg.RequestId, &forwarded)
}

// install publishes the signed grant before helper admission. The same
// durable record and rollback cover human and delegated turns.
func (p *desktopOwnerRPC) install(ctx context.Context, grant sessions.DesktopGrant, token, requestID string, forwarded *bool) (response *connect.Response[desktopv1.OwnerOpenResponse], returnedErr error) {
	var err error
	success := false
	defer func() {
		if !success {
			cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, releaseErr := p.owner.service.ReleaseContext(cleanup, grant.Lease.Ref.SessionID)
			publishErr := p.publish(cleanup)
			if releaseErr != nil || publishErr != nil {
				returnedErr = sessions.DesktopRPCError(errors.Join(returnedErr, releaseErr, publishErr))
			}
		}
	}()
	// Persist before any helper Open can take effect, including an unknown reply.
	if requestID == "" {
		if err = p.owner.admissions.Put(ctx, grant); err != nil {
			return nil, sessions.DesktopRPCError(err)
		}
	}
	if err = p.publish(ctx); err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	if requestID != "" {
		*forwarded, err = p.owner.admissions.BindOpen(ctx, requestID, grant.Lease.Actor, grant)
		if err != nil {
			return nil, sessions.DesktopRPCError(err)
		}
		if !*forwarded {
			return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
		}
	}
	_, err = p.helper.Open(ctx, helperRequest(&desktopv1.OpenRequest{Lease: helperLease(grant), ExpectedEpoch: grant.Lease.Epoch - 1, Takeover: slices.Contains(grant.Operations, "transfer")}, token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	p.sessions[grant.Lease.Ref.SessionID] = ownerDesktopSession{grant: grant, token: token}
	success = true
	return connect.NewResponse(&desktopv1.OwnerOpenResponse{Session: grant.Lease.Ref.Proto(), ExpiresAt: timestamppb.New(grant.Lease.ExpiresAt), Control: grant.Lease.Control}), nil
}

// Caller identity is checked for every request by the Unix-only server below.
func (p *desktopOwnerRPC) resolve(ctx context.Context, wire *commonv1.SessionRef) (ownerDesktopSession, error) {
	ref, err := targetmodel.SessionRefFromProto(wire)
	if err != nil {
		return ownerDesktopSession{}, sessions.ErrDesktopAdmission
	}
	s, ok := p.sessions[ref.SessionID]
	if a, _ := ctx.Value(desktopAgentKey{}).(*DesktopAgentTurn); a != nil && (a.stream.viewer.rpc != p || a.ID() != ref.SessionID) {
		return ownerDesktopSession{}, sessions.ErrDesktopAdmission
	}
	if !ok || s.grant.Lease.Ref != ref || !p.owner.sessionActorAllowed(ctx, s.grant.Lease.Actor, false) {
		return ownerDesktopSession{}, sessions.ErrDesktopAdmission
	}
	active, err := p.owner.Active(ctx, s.grant.ID)
	if err != nil || !active {
		return ownerDesktopSession{}, sessions.ErrDesktopAdmission
	}
	return s, nil
}

func (p *desktopOwnerRPC) Observe(ctx context.Context, r *connect.Request[desktopv1.OwnerObserveRequest]) (*connect.Response[desktopv1.ObserveResponse], error) {
	p.mu.Lock()
	s, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	out, err := p.helper.Observe(ctx, helperRequest(&desktopv1.ObserveRequest{Lease: helperLease(s.grant), ProcessId: r.Msg.ProcessId, ApplicationId: r.Msg.ApplicationId, ApplicationRevision: r.Msg.ApplicationRevision}, s.token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(out.Msg), nil
}

func (p *desktopOwnerRPC) Act(ctx context.Context, r *connect.Request[desktopv1.OwnerActRequest]) (*connect.Response[desktopv1.ActResponse], error) {
	// Discard competing input instead of queuing it behind the dialog.
	if !p.input.TryRLock() {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	defer p.input.RUnlock()
	p.mu.Lock()
	s, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	if !s.grant.Lease.Control || !p.owner.sessionActorAllowed(ctx, s.grant.Lease.Actor, true) {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	out, err := p.helper.Act(ctx, helperRequest(&desktopv1.ActRequest{Lease: helperLease(s.grant), CommandId: r.Msg.CommandId, GeometryRevision: r.Msg.GeometryRevision, Action: r.Msg.Action}, s.token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(out.Msg), nil
}

func (p *desktopOwnerRPC) Stop(ctx context.Context, r *connect.Request[desktopv1.OwnerStopRequest]) (*connect.Response[desktopv1.StopResponse], error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, err := p.resolve(ctx, r.Msg.Session)
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	_, stopErr := p.helper.Stop(ctx, helperRequest(&desktopv1.StopRequest{Lease: helperLease(s.grant)}, s.token))
	cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, releaseErr := p.owner.service.ReleaseContext(cleanup, s.grant.Lease.Ref.SessionID)
	// After a confirmed stop the periodic publisher retires the snapshot.
	// Every Open publishes fresh grants before admission. If either release
	// failed, synchronously ask the owner to reconcile the uncertain lease.
	var publishErr error
	if stopErr != nil || releaseErr != nil {
		publishErr = p.publish(cleanup)
	}
	delete(p.sessions, s.grant.Lease.Ref.SessionID)
	if err = errors.Join(stopErr, releaseErr, publishErr); err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.StopResponse{}), nil
}

func (a *LocalDesktopAdmission) serveDesktopOwner(ctx context.Context, listener *net.UnixListener, config desktophelper.Config) error {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(config.StateDirectory, "helper.sock"))
	}}
	defer transport.CloseIdleConnections()
	helperTimeout := 10 * time.Second
	if config.WaylandBackend != "" {
		// Leave room for the desktop's bounded 30-second permission prompt.
		helperTimeout = 37 * time.Second
	}
	rpc := &desktopOwnerRPC{owner: a, helper: desktopv1connect.NewDesktopHelperServiceClient(&http.Client{Transport: transport, Timeout: helperTimeout}, "http://desktop-helper", connect.WithReadMaxBytes(33*1024*1024)), refresh: make(chan chan error), sessions: make(map[string]ownerDesktopSession)}
	path, handler := desktopv1connect.NewDesktopOwnerServiceHandler(rpc, connect.WithReadMaxBytes(128*1024))
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	accountPath, accountHandler := desktopv1connect.NewDesktopAccountServiceHandler(rpc, connect.WithReadMaxBytes(128*1024))
	mux.Handle(accountPath, accountHandler)
	var count atomic.Int32
	requests := newDesktopOwnerRequestTracker()
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16 * 1024,
		BaseContext: func(net.Listener) context.Context { return child },
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, ownerConnectionKey{}, c)
		},
		ConnState: func(c net.Conn, state http.ConnState) {
			switch state {
			case http.StateNew:
				if count.Add(1) > 32 {
					c.Close()
				}
			case http.StateClosed, http.StateHijacked:
				count.Add(-1)
			}
		},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !requests.enter() {
				http.Error(w, "desktop owner is shutting down", http.StatusServiceUnavailable)
				return
			}
			defer requests.leave()
			peer, ok := r.Context().Value(ownerConnectionKey{}).(*net.UnixConn)
			if !ok {
				http.Error(w, "desktop admission refused", http.StatusUnauthorized)
				return
			}
			principal, err := localprincipal.Peer(peer)
			if err != nil || principal != a.principal {
				http.Error(w, "desktop admission refused", http.StatusUnauthorized)
				return
			}
			if strings.HasPrefix(r.URL.Path, accountPath) && r.Header.Get("Authorization") == "" {
				http.Error(w, "operator authentication required", http.StatusUnauthorized)
				return
			}
			canPair := r.Method == http.MethodPost && (r.URL.Path == desktopv1connect.DesktopAccountServiceListAdmissionsProcedure || r.URL.Path == desktopv1connect.DesktopAccountServiceOpenProcedure)
			requestCtx, err := a.authenticateAccount(r.Context(), r.Header.Get("Authorization"), canPair)
			if err != nil {
				http.Error(w, "desktop admission refused", http.StatusUnauthorized)
				return
			}
			mux.ServeHTTP(w, r.WithContext(requestCtx))
		}),
	}
	viewer, transport := newDesktopViewer(a, listener, helperTimeout+2*time.Second)
	viewer.portal = config.WaylandBackend != ""
	viewer.rpc, viewer.lifetime = rpc, child
	defer transport.CloseIdleConnections()
	a.service.desktopViewer.Store(viewer)
	defer a.service.desktopViewer.CompareAndSwap(viewer, nil)
	serving, publishing := make(chan error, 1), make(chan error, 1)
	go func() { serving <- server.Serve(listener) }()
	go func() {
		publishing <- desktophelper.MaintainGrantStatusWithRefresh(child, config.GrantStatusFile, a.GrantStatus, rpc.refresh)
	}()
	var serveErr, publishErr error
	gotServe, gotPublish := false, false
	select {
	case <-ctx.Done():
	case serveErr = <-serving:
		gotServe = true
	case publishErr = <-publishing:
		gotPublish = true
	}
	requests.stop()
	cancel()
	closeErr := server.Close()
	if !gotServe {
		serveErr = <-serving
	}
	if !gotPublish {
		publishErr = <-publishing
	}
	waitCtx, cancelWait := context.WithTimeout(context.Background(), 5*time.Second)
	requestErr := requests.wait(waitCtx)
	cancelWait()
	if requestErr != nil {
		// The LocalDesktopAdmission and its helper client are owned by this
		// serving goroutine. Do not release their leases or return while an
		// accepted RPC still holds those resources.
		requestErr = errors.Join(errors.New("desktop owner shutdown exceeded its RPC drain timeout; waiting for accepted handlers"), requestErr)
		_ = requests.wait(context.Background())
	}
	// Revoke ordinary owner exclusion too, so a worker restart does not strand
	// held device leases until expiry. Status is already empty on publisher exit.
	rpc.mu.Lock()
	var releaseErrs []error
	for _, s := range rpc.sessions {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, releaseErr := a.service.ReleaseContext(cleanup, s.grant.Lease.Ref.SessionID)
		cancel()
		if releaseErr != nil {
			releaseErrs = append(releaseErrs, fmt.Errorf("release desktop owner lease %s: %w", s.grant.Lease.Ref.SessionID, releaseErr))
		}
	}
	rpc.mu.Unlock()
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	if errors.Is(closeErr, http.ErrServerClosed) {
		closeErr = nil
	}
	return errors.Join(serveErr, publishErr, closeErr, requestErr, errors.Join(releaseErrs...))
}

func (p *desktopOwnerRPC) Applications(ctx context.Context, r *connect.Request[desktopv1.OwnerApplicationsRequest]) (*connect.Response[desktopv1.ApplicationsResponse], error) {
	p.mu.Lock()
	s, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	out, err := p.helper.Applications(ctx, helperRequest(&desktopv1.ApplicationsRequest{Lease: helperLease(s.grant)}, s.token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(out.Msg), nil
}

func (p *desktopOwnerRPC) AppData(ctx context.Context, r *connect.Request[desktopv1.OwnerAppDataRequest]) (*connect.Response[desktopv1.AppDataResponse], error) {
	p.mu.Lock()
	session, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	out, err := p.helper.AppData(ctx, helperRequest(&desktopv1.AppDataRequest{
		Lease: helperLease(session.grant), ApplicationId: r.Msg.ApplicationId,
		ApplicationRevision: r.Msg.ApplicationRevision, Path: r.Msg.Path, Limit: r.Msg.Limit,
	}, session.token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(out.Msg), nil
}

func (p *desktopOwnerRPC) AppDataRead(ctx context.Context, r *connect.Request[desktopv1.OwnerAppDataReadRequest]) (*connect.Response[desktopv1.AppDataReadResponse], error) {
	p.mu.Lock()
	session, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	out, err := p.helper.AppDataRead(ctx, helperRequest(&desktopv1.AppDataReadRequest{
		Lease: helperLease(session.grant), ApplicationId: r.Msg.ApplicationId,
		ApplicationRevision: r.Msg.ApplicationRevision, Path: r.Msg.Path, MaxBytes: r.Msg.MaxBytes,
	}, session.token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(out.Msg), nil
}

func (p *desktopOwnerRPC) AppDataQuery(ctx context.Context, r *connect.Request[desktopv1.OwnerAppDataQueryRequest]) (*connect.Response[desktopv1.AppDataQueryResponse], error) {
	p.mu.Lock()
	session, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	out, err := p.helper.AppDataQuery(ctx, helperRequest(&desktopv1.AppDataQueryRequest{
		Lease: helperLease(session.grant), ApplicationId: r.Msg.ApplicationId,
		ApplicationRevision: r.Msg.ApplicationRevision, Path: r.Msg.Path,
		Query: r.Msg.Query, MaxRows: r.Msg.MaxRows, MaxBytes: r.Msg.MaxBytes,
	}, session.token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(out.Msg), nil
}

func (p *desktopOwnerRPC) AppDataWrite(ctx context.Context, r *connect.Request[desktopv1.OwnerAppDataWriteRequest]) (*connect.Response[desktopv1.AppDataWriteResponse], error) {
	if !r.Msg.Confirmed {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopConfirmationRequired)
	}
	p.mu.Lock()
	session, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	if !session.grant.Lease.Control || !p.owner.sessionActorAllowed(ctx, session.grant.Lease.Actor, true) {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	out, err := p.helper.AppDataWrite(ctx, helperRequest(&desktopv1.AppDataWriteRequest{
		Lease: helperLease(session.grant), ApplicationId: r.Msg.ApplicationId,
		ApplicationRevision: r.Msg.ApplicationRevision, Path: r.Msg.Path,
		Statement: r.Msg.Statement, Statements: r.Msg.Statements,
		ExpectedChanges: r.Msg.ExpectedChanges, Confirmed: r.Msg.Confirmed,
		MaxSnapshotBytes: r.Msg.MaxSnapshotBytes,
	}, session.token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(out.Msg), nil
}

// AppDataWriteStream relays the helper's bounded progress events and final
// result for one confirmed, control-lease-owned desktop write. The owner keeps
// the helper grant and session authority private while the account and local
// owner namespaces share the same implementation.
func (p *desktopOwnerRPC) AppDataWriteStream(ctx context.Context, r *connect.Request[desktopv1.OwnerAppDataWriteRequest], stream *connect.ServerStream[desktopv1.AppDataWriteEvent]) error {
	if !r.Msg.Confirmed {
		return sessions.DesktopRPCError(sessions.ErrDesktopConfirmationRequired)
	}
	p.mu.Lock()
	session, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return sessions.DesktopRPCError(err)
	}
	if !session.grant.Lease.Control || !p.owner.sessionActorAllowed(ctx, session.grant.Lease.Actor, true) {
		return sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	source, err := p.helper.AppDataWriteStream(ctx, helperRequest(&desktopv1.AppDataWriteRequest{
		Lease: helperLease(session.grant), ApplicationId: r.Msg.ApplicationId,
		ApplicationRevision: r.Msg.ApplicationRevision, Path: r.Msg.Path,
		Statement: r.Msg.Statement, Statements: r.Msg.Statements,
		ExpectedChanges: r.Msg.ExpectedChanges, Confirmed: r.Msg.Confirmed,
		MaxSnapshotBytes: r.Msg.MaxSnapshotBytes,
	}, session.token))
	if err != nil {
		return sessions.DesktopRPCError(err)
	}
	defer source.Close()
	for source.Receive() {
		if err := stream.Send(source.Msg()); err != nil {
			return err
		}
	}
	if err := source.Err(); err != nil {
		return sessions.DesktopRPCError(err)
	}
	return nil
}

func (p *desktopOwnerRPC) AppDataExport(ctx context.Context, r *connect.Request[desktopv1.OwnerAppDataExportRequest]) (*connect.Response[desktopv1.AppDataExportResponse], error) {
	p.mu.Lock()
	session, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	out, err := p.helper.AppDataExport(ctx, helperRequest(&desktopv1.AppDataExportRequest{
		Lease: helperLease(session.grant), ApplicationId: r.Msg.ApplicationId,
		ApplicationRevision: r.Msg.ApplicationRevision, Path: r.Msg.Path,
		Offset: r.Msg.Offset, MaxBytes: r.Msg.MaxBytes,
	}, session.token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(out.Msg), nil
}

func (p *desktopOwnerRPC) Resolve(ctx context.Context, r *connect.Request[desktopv1.OwnerResolveRequest]) (*connect.Response[desktopv1.ResolveResponse], error) {
	p.mu.Lock()
	session, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	out, err := p.helper.Resolve(ctx, helperRequest(&desktopv1.ResolveRequest{Lease: helperLease(session.grant), Selector: r.Msg.Selector}, session.token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(out.Msg), nil
}

// Historical access authenticates the actor again but never restores an active
// owner lease or helper input grant. Missing evidence remains an error.
func (p *desktopOwnerRPC) ListAdmissions(ctx context.Context, r *connect.Request[desktopv1.OwnerListAdmissionsRequest]) (*connect.Response[desktopv1.OwnerListAdmissionsResponse], error) {
	actor := p.owner.principal.String()
	if identity, ok := ctx.Value(desktopWebIdentityKey{}).(owneridentity.Identity); ok {
		actor = identity.Subject
	}
	if !p.owner.sessionActorAllowed(ctx, actor, false) {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	page, err := p.owner.admissions.List(ctx, p.owner.surface, actor, r.Msg.PageToken, int(r.Msg.PageSize))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	out := &desktopv1.OwnerListAdmissionsResponse{NextPageToken: page.NextPageToken}
	for _, grant := range page.Grants {
		out.Admissions = append(out.Admissions, &desktopv1.OwnerAdmission{Session: grant.Lease.Ref.Proto(), ExpiresAt: timestamppb.New(grant.Lease.ExpiresAt), Control: grant.Lease.Control})
	}
	return connect.NewResponse(out), nil
}

func (p *desktopOwnerRPC) ReadCleanup(ctx context.Context, r *connect.Request[desktopv1.OwnerStopRequest]) (*connect.Response[desktopv1.OwnerCleanupResponse], error) {
	ref, err := targetmodel.SessionRefFromProto(r.Msg.Session)
	if err != nil || ref.Surface != p.owner.surface {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	actor := p.owner.principal.String()
	if identity, ok := ctx.Value(desktopWebIdentityKey{}).(owneridentity.Identity); ok {
		actor = identity.Subject
	}
	if !p.owner.sessionActorAllowed(ctx, actor, false) {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	grant, err := p.owner.admissions.Get(ctx, ref, actor)
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	active, err := p.owner.Active(ctx, grant.ID)
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	grant.Revoked = !active
	token, err := sessions.SignDesktopGrant(p.owner.key, grant, grant.IssuedAt)
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	request := connect.NewRequest(&desktopv1.StopRequest{Lease: helperLease(grant)})
	request.Header().Set("Authorization", "DesktopCleanup "+token)
	reply, err := p.helper.ReadCleanup(ctx, request)
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	if reply == nil || reply.Msg == nil || !proto.Equal(reply.Msg.Lease, helperLease(grant)) || reply.Msg.ObservedAt == nil || reply.Msg.ObservedAt.CheckValid() != nil {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	return connect.NewResponse(&desktopv1.OwnerCleanupResponse{Session: ref.Proto(), Released: reply.Msg.Released, ObservedAt: reply.Msg.ObservedAt}), nil
}

func (p *desktopOwnerRPC) requestActor(ctx context.Context, control bool) (string, error) {
	actor := p.owner.principal.String()
	if identity, ok := ctx.Value(desktopWebIdentityKey{}).(owneridentity.Identity); ok {
		actor = identity.Subject
	}
	if !p.owner.sessionActorAllowed(ctx, actor, control) {
		return "", sessions.ErrDesktopAdmission
	}
	return actor, nil
}

func (p *desktopOwnerRPC) ReconcileOpen(ctx context.Context, r *connect.Request[desktopv1.OwnerOpenRequest]) (*connect.Response[desktopv1.OwnerOpenDisposition], error) {
	surface, err := targetmodel.SurfaceRefFromProto(r.Msg.Surface)
	if err != nil || surface != p.owner.surface {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	actor, err := p.requestActor(ctx, false)
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	attempt, err := p.owner.admissions.ReconcileOpen(ctx, r.Msg.RequestId, actor, sessions.DesktopOpenIntent{Surface: surface, Control: r.Msg.Control, TTLSeconds: r.Msg.TtlSeconds})
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	out := &desktopv1.OwnerOpenDisposition{RequestId: attempt.ID, State: attempt.State}
	if attempt.Grant != nil {
		out.Session = attempt.Grant.Lease.Ref.Proto()
		out.ExpiresAt = timestamppb.New(attempt.Grant.Lease.ExpiresAt)
		out.Control = attempt.Grant.Lease.Control
	}
	return connect.NewResponse(out), nil
}

func (p *desktopOwnerRPC) CaptureActivation(ctx context.Context, r *connect.Request[desktopv1.OwnerStopRequest]) (*connect.Response[desktopv1.ActivationReference], error) {
	return p.activation(ctx, r.Msg.Session, "", false, 0, 0, false)
}

func (p *desktopOwnerRPC) ReadActivation(ctx context.Context, r *connect.Request[desktopv1.OwnerReadActivationRequest]) (*connect.Response[desktopv1.ActivationReference], error) {
	return p.activation(ctx, r.Msg.Session, r.Msg.ContextId, true, 0, 0, false)
}

func (p *desktopOwnerRPC) activation(ctx context.Context, ref *commonv1.SessionRef, id string, read bool, window uint64, pid uint32, includeImage bool) (*connect.Response[desktopv1.ActivationReference], error) {
	if read {
		if _, err := uuid.Parse(id); err != nil || len(id) != 36 {
			return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
		}
	}
	p.mu.Lock()
	session, err := p.resolve(ctx, ref)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	var out *connect.Response[desktopv1.ActivationReference]
	if read {
		out, err = p.helper.ReadActivation(ctx, helperRequest(&desktopv1.ReadActivationRequest{Lease: helperLease(session.grant), ContextId: id}, session.token))
	} else {
		if window != 0 {
			out, err = p.helper.CaptureCompanionActivation(ctx, helperRequest(&desktopv1.CompanionActivationRequest{Lease: helperLease(session.grant), CompanionWindow: window, CompanionPid: pid, IncludeImage: includeImage}, session.token))
		} else {
			out, err = p.helper.CaptureActivation(ctx, helperRequest(&desktopv1.StopRequest{Lease: helperLease(session.grant)}, session.token))
		}
	}
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	// A helper reply cannot outlive current owner admission or silently substitute
	// another context during a read. Return a known-field projection only.
	p.mu.Lock()
	current, err := p.resolve(ctx, ref)
	p.mu.Unlock()
	if err != nil || current.grant.ID != session.grant.ID || ctx.Err() != nil {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	if out == nil || !validActivationReference(out.Msg, session.grant.Lease.ExpiresAt, time.Now()) || (read && out.Msg.ContextId != id) || (!read && out.Msg.HasImage != includeImage) {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	return connect.NewResponse(projectActivationReference(out.Msg)), nil
}

func projectActivationReference(value *desktopv1.ActivationReference) *desktopv1.ActivationReference {
	return &desktopv1.ActivationReference{HasImage: value.HasImage, SourceBounds: &desktopv1.DesktopBounds{X: value.SourceBounds.X, Y: value.SourceBounds.Y, Width: value.SourceBounds.Width, Height: value.SourceBounds.Height}, ContextId: value.ContextId, DisplayId: value.DisplayId, GeometryRevision: value.GeometryRevision, PointerX: value.PointerX, PointerY: value.PointerY, CapturedAt: timestamppb.New(value.CapturedAt.AsTime()), ExpiresAt: timestamppb.New(value.ExpiresAt.AsTime())}
}

func validActivationReference(value *desktopv1.ActivationReference, leaseExpiry, now time.Time) bool {
	if value == nil || value.SourceBounds == nil || !(sessions.DesktopBounds{X: value.SourceBounds.X, Y: value.SourceBounds.Y, Width: value.SourceBounds.Width, Height: value.SourceBounds.Height}).Valid() || value.CapturedAt == nil || value.ExpiresAt == nil || value.CapturedAt.CheckValid() != nil || value.ExpiresAt.CheckValid() != nil {
		return false
	}
	id, err := uuid.Parse(value.ContextId)
	if err != nil || id == uuid.Nil || id.String() != value.ContextId || value.DisplayId == "" || len(value.DisplayId) > 128 || value.GeometryRevision == "" || len(value.GeometryRevision) > 128 {
		return false
	}
	captured, expires := value.CapturedAt.AsTime(), value.ExpiresAt.AsTime()
	return !captured.After(now) && now.Before(expires) && expires.After(captured) && !expires.After(captured.Add(30*time.Second)) && !expires.After(leaseExpiry)
}

// Companion capture is local-only. A forwarding web identity must never be used
// as the identity of the native process owning a window on this desktop.
func (p *desktopOwnerRPC) CaptureCompanionActivation(ctx context.Context, r *connect.Request[desktopv1.OwnerCompanionActivationRequest]) (*connect.Response[desktopv1.ActivationReference], error) {
	if _, forwarded := ctx.Value(desktopWebIdentityKey{}).(owneridentity.Identity); forwarded {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	socket, ok := ctx.Value(ownerConnectionKey{}).(*net.UnixConn)
	if !ok || r.Msg.CompanionWindow == 0 {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	pid, err := localprincipal.PeerPID(socket)
	if err != nil {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	return p.activation(ctx, r.Msg.Session, "", false, r.Msg.CompanionWindow, pid, r.Msg.IncludeImage)
}

func (p *desktopOwnerRPC) DeleteActivation(ctx context.Context, r *connect.Request[desktopv1.OwnerReadActivationRequest]) (*connect.Response[desktopv1.StopResponse], error) {
	id, err := uuid.Parse(r.Msg.ContextId)
	if err != nil || id == uuid.Nil || id.String() != r.Msg.ContextId {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	p.mu.Lock()
	session, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	_, err = p.helper.DeleteActivation(ctx, helperRequest(&desktopv1.ReadActivationRequest{Lease: helperLease(session.grant), ContextId: r.Msg.ContextId}, session.token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.StopResponse{}), nil
}

func (p *desktopOwnerRPC) ReadActivationImage(ctx context.Context, r *connect.Request[desktopv1.OwnerReadActivationRequest]) (*connect.Response[desktopv1.ActivationImage], error) {
	id, err := uuid.Parse(r.Msg.ContextId)
	if err != nil || id == uuid.Nil || id.String() != r.Msg.ContextId {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	p.mu.Lock()
	session, err := p.resolve(ctx, r.Msg.Session)
	p.mu.Unlock()
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	out, err := p.helper.ReadActivationImage(ctx, helperRequest(&desktopv1.ReadActivationRequest{Lease: helperLease(session.grant), ContextId: r.Msg.ContextId}, session.token))
	if err != nil {
		return nil, sessions.DesktopRPCError(err)
	}
	if out == nil || out.Msg == nil || !validActivationImage(out.Msg, session.grant.Lease.ExpiresAt, time.Now()) || out.Msg.Reference.ContextId != r.Msg.ContextId {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	// Reuse owner and helper admission/read validation after pixel transfer.
	current, err := p.activation(ctx, r.Msg.Session, r.Msg.ContextId, true, 0, 0, false)
	if err != nil || !proto.Equal(current.Msg, projectActivationReference(out.Msg.Reference)) {
		return nil, sessions.DesktopRPCError(sessions.ErrDesktopAdmission)
	}
	return connect.NewResponse(&desktopv1.ActivationImage{Reference: current.Msg, Png: out.Msg.Png}), nil
}

func validActivationImage(value *desktopv1.ActivationImage, leaseExpiry, now time.Time) bool {
	if value == nil || !validActivationReference(value.Reference, leaseExpiry, now) || !value.Reference.HasImage || len(value.Png) == 0 || len(value.Png) > 32*1024*1024 {
		return false
	}
	bounds := value.Reference.SourceBounds
	if uint64(bounds.Width)*uint64(bounds.Height) > 16*1024*1024 {
		return false
	}
	config, err := png.DecodeConfig(bytes.NewReader(value.Png))
	return err == nil && config.Width == int(bounds.Width) && config.Height == int(bounds.Height)
}
