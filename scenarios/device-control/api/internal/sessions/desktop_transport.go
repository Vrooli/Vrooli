package sessions

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image/png"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopinput"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/targetmodel"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type DesktopUnixHelper struct {
	controller        *DesktopController
	authority         *SignedDesktopAuthority
	lifecycleReporter func(status HelperLifecycleStatus, activeRequests int, errorCode string) error
}
type desktopConnectionKey struct{}

const desktopHelperShutdownTimeout = 5 * time.Second

type desktopRequestTracker struct {
	mu       sync.Mutex
	active   int
	stopping bool
	changed  chan struct{}
}

func newDesktopRequestTracker() *desktopRequestTracker {
	return &desktopRequestTracker{changed: make(chan struct{})}
}

func (t *desktopRequestTracker) enter() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopping {
		return false
	}
	t.active++
	return true
}

func (t *desktopRequestTracker) leave() {
	t.mu.Lock()
	t.active--
	close(t.changed)
	t.changed = make(chan struct{})
	t.mu.Unlock()
}

func (t *desktopRequestTracker) stop() {
	t.mu.Lock()
	t.stopping = true
	close(t.changed)
	t.changed = make(chan struct{})
	t.mu.Unlock()
}

func (t *desktopRequestTracker) wait(ctx context.Context) error {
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

func (t *desktopRequestTracker) activeCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.active
}

func NewDesktopUnixHelper(c *DesktopController, a *SignedDesktopAuthority) (*DesktopUnixHelper, error) {
	if c == nil || a == nil || c.authority != a {
		return nil, ErrDesktopAdmission
	}
	return &DesktopUnixHelper{controller: c, authority: a}, nil
}

// SetLifecycleReporter connects shutdown milestones to the lifecycle owner's
// durable receipt. Configure it before Serve starts.
func (h *DesktopUnixHelper) SetLifecycleReporter(report func(status HelperLifecycleStatus, activeRequests int, errorCode string) error) {
	h.lifecycleReporter = report
}

// Serve accepts only an existing Unix listener from the lifecycle owner, which
// owns the socket directory, permissions and OS-session bootstrap. No TCP or
// browser-facing handler is exported. Native/helper activation precedes Serve.
func (h *DesktopUnixHelper) Serve(ctx context.Context, listener *net.UnixListener) error {
	if listener == nil {
		return ErrDesktopAdmission
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	path, handler := desktopv1connect.NewDesktopHelperServiceHandler(&desktopRPC{controller: h.controller}, connect.WithReadMaxBytes(128*1024))
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	var connections atomic.Int32
	requests := newDesktopRequestTracker()
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 36 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16 * 1024,
		BaseContext: func(net.Listener) context.Context { return child },
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, desktopConnectionKey{}, c)
		},
		ConnState: func(c net.Conn, state http.ConnState) {
			switch state {
			case http.StateNew:
				if connections.Add(1) > 32 {
					c.Close()
				}
			case http.StateClosed, http.StateHijacked:
				connections.Add(-1)
			}
		},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !requests.enter() {
				http.Error(w, "desktop helper is shutting down", http.StatusServiceUnavailable)
				return
			}
			defer requests.leave()
			conn, ok := r.Context().Value(desktopConnectionKey{}).(*net.UnixConn)
			cleanupRead := r.URL.Path == desktopv1connect.DesktopHelperServiceReadCleanupProcedure
			scheme := "DesktopGrant "
			if cleanupRead {
				scheme = "DesktopCleanup "
			}
			token, hasScheme := strings.CutPrefix(r.Header.Get("Authorization"), scheme)
			if !ok || !hasScheme {
				http.Error(w, "desktop admission refused", http.StatusUnauthorized)
				return
			}
			var requestCtx context.Context
			var err error
			if cleanupRead {
				requestCtx, err = h.authority.AuthenticateCleanupPeer(r.Context(), conn, token)
			} else {
				requestCtx, err = h.authority.AuthenticatePeer(r.Context(), conn, token)
			}
			if err != nil {
				http.Error(w, "desktop admission refused", http.StatusUnauthorized)
				return
			}
			mux.ServeHTTP(w, r.WithContext(requestCtx))
		}),
	}
	serving, maintaining := make(chan error, 1), make(chan error, 1)
	go func() { serving <- server.Serve(listener) }()
	go func() { maintaining <- h.controller.maintainLease(child) }()
	var serveErr, maintainErr error
	gotServe, gotMaintain := false, false
	select {
	case <-ctx.Done():
	case serveErr = <-serving:
		gotServe = true
	case maintainErr = <-maintaining:
		gotMaintain = true
	}
	// Stop admitting controller calls and cancel their base contexts before
	// closing connections. Shutdown waits for accepted handlers and the lease
	// monitor before it releases any held native input.
	requests.stop()
	cancel()
	closeErr := server.Close()
	var lifecycleErr error
	reportLifecycle := func(status HelperLifecycleStatus, errorCode string) {
		if h.lifecycleReporter != nil {
			lifecycleErr = errors.Join(lifecycleErr, h.lifecycleReporter(status, requests.activeCount(), errorCode))
		}
	}
	reportLifecycle(HelperLifecycleStopping, "")
	if !gotServe {
		serveErr = <-serving
	}
	if !gotMaintain {
		maintainErr = <-maintaining
	}
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	waitCtx, cancelWait := context.WithTimeout(context.Background(), desktopHelperShutdownTimeout)
	requestErr := requests.wait(waitCtx)
	cancelWait()
	if requestErr != nil {
		// Keep the helper process and its native/database resources alive while
		// accepted handlers are still running. The caller closes those resources
		// after Serve returns, so returning on timeout would tear them down under
		// an in-flight RPC. Preserve the timeout as an error after the handlers
		// eventually finish and cleanup can run safely.
		requestErr = errors.Join(errors.New("desktop helper shutdown exceeded its RPC drain timeout; waiting for accepted handlers"), requestErr)
		reportLifecycle(HelperLifecycleStopping, "rpc_drain_timeout")
		_ = requests.wait(context.Background())
	}
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), desktopHelperShutdownTimeout)
	shutdownErr := h.controller.Shutdown(shutdownCtx)
	cancelShutdown()
	if shutdownErr != nil {
		reportLifecycle(HelperLifecycleUncertain, "cleanup_failed")
	} else {
		reportLifecycle(HelperLifecycleControllerCleanupCompleted, "")
	}
	if errors.Is(closeErr, http.ErrServerClosed) {
		closeErr = nil
	}
	return errors.Join(serveErr, maintainErr, closeErr, requestErr, shutdownErr, lifecycleErr)
}

type desktopRPC struct{ controller *DesktopController }

func leaseFromWire(w *desktopv1.Lease) (DesktopLease, error) {
	if w == nil || w.ExpiresAt == nil || w.ExpiresAt.CheckValid() != nil {
		return DesktopLease{}, ErrDesktopAdmission
	}
	ref, err := targetmodel.SessionRefFromProto(w.Ref)
	if err != nil {
		return DesktopLease{}, ErrDesktopAdmission
	}
	return DesktopLease{Ref: ref, Actor: w.Actor, HelperID: w.HelperId, Epoch: w.Epoch, ExpiresAt: w.ExpiresAt.AsTime(), Control: w.Control}, nil
}

func leaseToWire(l DesktopLease) *desktopv1.Lease {
	return &desktopv1.Lease{Ref: l.Ref.Proto(), Actor: l.Actor, HelperId: l.HelperID, Epoch: l.Epoch, ExpiresAt: timestamppb.New(l.ExpiresAt), Control: l.Control}
}

// DesktopRPCError carries only fixed, public failure categories across both
// private hops. Native errors can contain session paths and process details.
func DesktopRPCError(err error) error {
	const resultHeader = "X-Device-Control-Desktop-Result"
	var upstream *connect.Error
	declined := errors.As(err, &upstream) && upstream.Code() == connect.CodeFailedPrecondition && upstream.Meta().Get(resultHeader) == "sharing_declined"
	if errors.Is(err, ErrDesktopSharingDeclined) || declined {
		result := connect.NewError(connect.CodeFailedPrecondition, ErrDesktopSharingDeclined)
		result.Meta().Set(resultHeader, "sharing_declined")
		return result
	}
	if errors.As(err, &upstream) {
		switch upstream.Code() {
		case connect.CodeInvalidArgument:
			return connect.NewError(connect.CodeInvalidArgument, ErrDesktopInvalidRequest)
		case connect.CodePermissionDenied:
			return connect.NewError(connect.CodePermissionDenied, ErrDesktopAdmission)
		case connect.CodeFailedPrecondition:
			message := upstream.Message()
			if message == ErrDesktopConfirmationRequired.Error() {
				return connect.NewError(connect.CodeFailedPrecondition, ErrDesktopConfirmationRequired)
			}
			if strings.HasPrefix(message, "desktop app-data write was not verified; backup path ") || message == "app-data SQL write changed an unexpected number of rows" {
				return connect.NewError(connect.CodeFailedPrecondition, errors.New(message))
			}
			if message == ErrDesktopSnapshotTooLarge.Error() {
				return connect.NewError(connect.CodeFailedPrecondition, ErrDesktopSnapshotTooLarge)
			}
		}
	}
	if errors.Is(err, ErrDesktopConfirmationRequired) {
		return connect.NewError(connect.CodeFailedPrecondition, ErrDesktopConfirmationRequired)
	}
	if errors.Is(err, ErrDesktopInvalidRequest) {
		return connect.NewError(connect.CodeInvalidArgument, ErrDesktopInvalidRequest)
	}
	if errors.Is(err, ErrDesktopAdmission) {
		return connect.NewError(connect.CodePermissionDenied, ErrDesktopAdmission)
	}
	if errors.Is(err, ErrDesktopSnapshotTooLarge) {
		return connect.NewError(connect.CodeFailedPrecondition, ErrDesktopSnapshotTooLarge)
	}
	var public *DesktopPublicError
	if errors.As(err, &public) && public.Message != "" && len(public.Message) <= 1024 {
		if errors.Is(public.Cause, ErrDesktopSnapshotTooLarge) || public.Message == ErrDesktopSnapshotTooLarge.Error() {
			return connect.NewError(connect.CodeFailedPrecondition, ErrDesktopSnapshotTooLarge)
		}
		return connect.NewError(connect.CodeFailedPrecondition, errors.New(public.Message))
	}
	return connect.NewError(connect.CodeUnavailable, errors.New("desktop operation incomplete; do not blindly retry input"))
}

func (s *desktopRPC) Open(ctx context.Context, r *connect.Request[desktopv1.OpenRequest]) (*connect.Response[desktopv1.OpenResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	lease, err = s.controller.Open(ctx, lease, r.Msg.ExpectedEpoch, r.Msg.Takeover)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.OpenResponse{Lease: leaseToWire(lease)}), nil
}

func (s *desktopRPC) Stop(ctx context.Context, r *connect.Request[desktopv1.StopRequest]) (*connect.Response[desktopv1.StopResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	if err = s.controller.Stop(ctx, lease); err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.StopResponse{}), nil
}

func validDesktopAction(action *desktopv1.Action) bool {
	if action == nil {
		return false
	}
	switch a := action.Action.(type) {
	case *desktopv1.Action_Pointer:
		p := a.Pointer
		if p != nil && p.Kind >= desktopv1.PointerAction_KIND_RELATIVE_MOVE && p.Kind <= desktopv1.PointerAction_KIND_RELATIVE_UP {
			return desktopinput.RelativePointer(p)
		}
		return p != nil && p.Kind >= desktopv1.PointerAction_KIND_MOVE && p.Kind <= desktopv1.PointerAction_KIND_CLICK && p.DisplayId != "" && len(p.DisplayId) <= 256 && !math.IsNaN(p.X) && !math.IsNaN(p.Y) && !math.IsInf(p.X, 0) && !math.IsInf(p.Y, 0) && p.Button >= desktopv1.PointerAction_BUTTON_UNSPECIFIED && p.Button <= desktopv1.PointerAction_BUTTON_MIDDLE && (p.Kind == desktopv1.PointerAction_KIND_MOVE || p.Button != desktopv1.PointerAction_BUTTON_UNSPECIFIED)
	case *desktopv1.Action_Wheel:
		w := a.Wheel
		if w == nil {
			return false
		}
		h, v := int64(w.HorizontalTicks), int64(w.VerticalTicks)
		if h < 0 {
			h = -h
		}
		if v < 0 {
			v = -v
		}
		return h+v > 0 && h+v <= 20 && w.DisplayId != "" && len(w.DisplayId) <= 256 && !math.IsNaN(w.X) && !math.IsNaN(w.Y) && !math.IsInf(w.X, 0) && !math.IsInf(w.Y, 0)
	case *desktopv1.Action_Key:
		return a.Key != nil && a.Key.Kind >= desktopv1.KeyAction_KIND_DOWN && a.Key.Kind <= desktopv1.KeyAction_KIND_PRESS && a.Key.Key != "" && len(a.Key.Key) <= 128
	case *desktopv1.Action_Text:
		return a.Text != nil && a.Text.Text != "" && len(a.Text.Text) <= 16*1024 && a.Text.ElementId != "" && len(a.Text.ElementId) <= 128 && a.Text.ObservationRevision != "" && len(a.Text.ObservationRevision) <= 128 && a.Text.Position >= 0
	case *desktopv1.Action_AssertText:
		return a.AssertText != nil && len(a.AssertText.ExpectedText) <= 16*1024 && a.AssertText.ElementId != "" && len(a.AssertText.ElementId) <= 128 && a.AssertText.ObservationRevision != "" && len(a.AssertText.ObservationRevision) <= 128
	case *desktopv1.Action_Invoke:
		return a.Invoke != nil && a.Invoke.ElementId != "" && len(a.Invoke.ElementId) <= 128 && a.Invoke.ObservationRevision != "" && len(a.Invoke.ObservationRevision) <= 128 && len(a.Invoke.ActionName) <= 256
	default:
		return false
	}
}

func (s *desktopRPC) Act(ctx context.Context, r *connect.Request[desktopv1.ActRequest]) (*connect.Response[desktopv1.ActResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	if !validDesktopAction(r.Msg.Action) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid desktop action"))
	}
	payload, err := protojson.Marshal(r.Msg.Action)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	receipt, err := s.controller.Act(ctx, DesktopCommand{Lease: lease, ID: r.Msg.CommandId, GeometryRevision: r.Msg.GeometryRevision, Payload: payload})
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.ActResponse{Receipt: &desktopv1.Receipt{CommandId: receipt.CommandID, Digest: receipt.Digest, Outcome: receipt.Outcome}}), nil
}

// Limit encoded capture memory independently of the native pixel bound.
type desktopPNGBuffer struct{ bytes.Buffer }

func (b *desktopPNGBuffer) Write(p []byte) (int, error) {
	if len(p) > 32*1024*1024-b.Len() {
		return 0, errors.New("capture exceeds encoded limit")
	}
	return b.Buffer.Write(p)
}

func (s *desktopRPC) Observe(ctx context.Context, r *connect.Request[desktopv1.ObserveRequest]) (*connect.Response[desktopv1.ObserveResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	var snapshot DesktopObservation
	if r.Msg.ApplicationId != "" || r.Msg.ApplicationRevision != "" {
		if r.Msg.ProcessId != 0 {
			return nil, DesktopRPCError(ErrDesktopAdmission)
		}
		snapshot, err = s.controller.ObserveApplication(ctx, lease, r.Msg.ApplicationId, r.Msg.ApplicationRevision)
	} else {
		snapshot, err = s.controller.ObserveProcess(ctx, lease, r.Msg.ProcessId)
	}
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	var encoded desktopPNGBuffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err = encoder.Encode(&encoded, snapshot.Image); err != nil {
		return nil, DesktopRPCError(err)
	}
	if s.controller.authority.Authorize(ctx, lease, "observe") != nil {
		return nil, DesktopRPCError(ErrDesktopAdmission)
	}
	var semantic *desktopv1.SemanticObservation
	if snapshot.Semantic != nil {
		source := snapshot.Semantic
		if !s.controller.now().Before(source.ExpiresAt) {
			return nil, DesktopRPCError(ErrDesktopAdmission)
		}
		semantic = &desktopv1.SemanticObservation{Revision: source.Revision, ExpiresAt: timestamppb.New(source.ExpiresAt), ProcessId: source.ProcessID, RefreshEpoch: source.RefreshEpoch}
		for _, element := range source.Elements {
			semantic.Elements = append(semantic.Elements, &desktopv1.SemanticElement{ElementId: element.ID, Name: element.Name, Editable: element.Editable, ParentId: element.ParentID, WindowId: element.WindowID, Role: element.Role, Label: element.Label, States: append([]string(nil), element.States...), X: element.X, Y: element.Y, Width: element.Width, Height: element.Height, SupportedActions: append([]string(nil), element.SupportedActions...), BoundsKnown: element.BoundsKnown, StateKnown: element.StateKnown, Fingerprint: element.Fingerprint, EndOffset: element.EndOffset})
		}
	}
	return connect.NewResponse(&desktopv1.ObserveResponse{Semantic: semantic, Png: encoded.Bytes(), DisplayId: snapshot.DisplayID, GeometryRevision: snapshot.GeometryRevision, CapturedAt: timestamppb.New(snapshot.CapturedAt), Width: uint32(snapshot.Image.Bounds().Dx()), Height: uint32(snapshot.Image.Bounds().Dy())}), nil
}

func (s *desktopRPC) Applications(ctx context.Context, r *connect.Request[desktopv1.ApplicationsRequest]) (*connect.Response[desktopv1.ApplicationsResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	catalog, err := s.controller.Applications(ctx, lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(desktopApplicationsToWire(catalog)), nil
}

func (s *desktopRPC) AppData(ctx context.Context, r *connect.Request[desktopv1.AppDataRequest]) (*connect.Response[desktopv1.AppDataResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	listing, err := s.controller.AppData(ctx, lease, r.Msg.ApplicationId, r.Msg.ApplicationRevision, r.Msg.Path, int(r.Msg.Limit))
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(desktopAppDataToWire(listing)), nil
}

func (s *desktopRPC) AppDataRead(ctx context.Context, r *connect.Request[desktopv1.AppDataReadRequest]) (*connect.Response[desktopv1.AppDataReadResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	file, err := s.controller.AppDataRead(ctx, lease, r.Msg.ApplicationId, r.Msg.ApplicationRevision, r.Msg.Path, int(r.Msg.MaxBytes))
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(desktopAppDataReadToWire(file)), nil
}

func (s *desktopRPC) AppDataQuery(ctx context.Context, r *connect.Request[desktopv1.AppDataQueryRequest]) (*connect.Response[desktopv1.AppDataQueryResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	result, err := s.controller.AppDataQuery(ctx, lease, r.Msg.ApplicationId, r.Msg.ApplicationRevision, r.Msg.Path, r.Msg.Query, int(r.Msg.MaxRows), int(r.Msg.MaxBytes))
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	out, err := desktopAppDataQueryToWire(result)
	if err != nil {
		return nil, DesktopRPCError(ErrDesktopAdmission)
	}
	return connect.NewResponse(out), nil
}

func desktopAppDataWriteCommand(applicationID, revision, path, statement string, statements []string, expectedChanges *int64, confirmed bool, maxSnapshotBytes int64) DesktopAppDataWriteCommand {
	return DesktopAppDataWriteCommand{
		ApplicationID: applicationID, Revision: revision, RelativePath: path,
		Statement: statement, Statements: statements,
		ExpectedChanges: expectedChanges, Confirmed: confirmed,
		MaxSnapshotBytes: maxSnapshotBytes,
	}
}

func desktopAppDataWriteResponse(result DesktopAppDataWriteResult, receipt DesktopReceipt) *desktopv1.AppDataWriteResponse {
	return &desktopv1.AppDataWriteResponse{
		Path: result.Path, BackupPath: result.BackupPath, RowsAffected: result.RowsAffected,
		BytesWritten: result.BytesWritten, SnapshotBytes: result.SnapshotBytes,
		BackupBytes: result.BackupBytes, SnapshotSha256: result.SnapshotSHA256,
		BackupSha256: result.BackupSHA256, WrittenSha256: result.WrittenSHA256,
		SnapshotChunks: uint32(result.SnapshotChunks), SnapshotLimitBytes: result.SnapshotLimitBytes,
		WriteAuthority: result.WriteAuthority, Verified: result.Verified,
		Receipt: &desktopv1.Receipt{CommandId: receipt.CommandID, Digest: receipt.Digest, Outcome: receipt.Outcome},
	}
}

func desktopAppDataWriteProgressEvent(progress appdata.WriteProgress) *desktopv1.AppDataWriteEvent {
	return &desktopv1.AppDataWriteEvent{Payload: &desktopv1.AppDataWriteEvent_Progress{Progress: &desktopv1.AppDataWriteProgress{
		Stage: progress.Stage, BytesDone: progress.BytesDone, BytesTotal: progress.BytesTotal,
		ChunksDone: uint32(progress.ChunksDone), Detail: progress.Detail,
	}}}
}

func (s *desktopRPC) AppDataWrite(ctx context.Context, r *connect.Request[desktopv1.AppDataWriteRequest]) (*connect.Response[desktopv1.AppDataWriteResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	result, receipt, err := s.controller.AppDataWrite(ctx, lease, desktopAppDataWriteCommand(
		r.Msg.ApplicationId, r.Msg.ApplicationRevision, r.Msg.Path, r.Msg.Statement, r.Msg.Statements,
		r.Msg.ExpectedChanges, r.Msg.Confirmed, r.Msg.MaxSnapshotBytes,
	))
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(desktopAppDataWriteResponse(result, receipt)), nil
}

// AppDataWriteStream runs the same governed write while emitting bounded
// progress events before the final result. Progress is queued without blocking
// the controller's state lock and sent by one dedicated goroutine, so a slow
// client can lose intermediate diagnostic events without stalling human
// takeover; the final result or Connect error remains authoritative.
func (s *desktopRPC) AppDataWriteStream(ctx context.Context, r *connect.Request[desktopv1.AppDataWriteRequest], stream *connect.ServerStream[desktopv1.AppDataWriteEvent]) error {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return DesktopRPCError(err)
	}
	writeCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	progress := make(chan appdata.WriteProgress, 512)
	sendDone := make(chan error, 1)
	go func() {
		for item := range progress {
			if err := stream.Send(desktopAppDataWriteProgressEvent(item)); err != nil {
				cancel()
				sendDone <- err
				return
			}
		}
		sendDone <- nil
	}()
	writeCtx = appdata.WithWriteProgress(writeCtx, func(item appdata.WriteProgress) {
		select {
		case progress <- item:
		default:
		}
	})
	result, receipt, writeErr := s.controller.AppDataWrite(writeCtx, lease, desktopAppDataWriteCommand(
		r.Msg.ApplicationId, r.Msg.ApplicationRevision, r.Msg.Path, r.Msg.Statement, r.Msg.Statements,
		r.Msg.ExpectedChanges, r.Msg.Confirmed, r.Msg.MaxSnapshotBytes,
	))
	close(progress)
	if sendErr := <-sendDone; sendErr != nil {
		return sendErr
	}
	if writeErr != nil {
		return DesktopRPCError(writeErr)
	}
	return stream.Send(&desktopv1.AppDataWriteEvent{Payload: &desktopv1.AppDataWriteEvent_Result{Result: desktopAppDataWriteResponse(result, receipt)}})
}

func (s *desktopRPC) AppDataExport(ctx context.Context, r *connect.Request[desktopv1.AppDataExportRequest]) (*connect.Response[desktopv1.AppDataExportResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	chunk, err := s.controller.AppDataExport(ctx, lease, r.Msg.ApplicationId, r.Msg.ApplicationRevision, r.Msg.Path, r.Msg.Offset, int(r.Msg.MaxBytes))
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.AppDataExportResponse{
		Path: chunk.Path, Offset: chunk.Offset, NextOffset: chunk.NextOffset,
		SizeBytes: chunk.SizeBytes, Data: append([]byte(nil), chunk.Data...),
		Eof: chunk.EOF, Sha256: chunk.SHA256,
	}), nil
}

func desktopAppDataQueryToWire(result DesktopAppDataQuery) (*desktopv1.AppDataQueryResponse, error) {
	out := &desktopv1.AppDataQueryResponse{
		Path: result.Path, Columns: append([]string(nil), result.Columns...),
		Truncated: result.Truncated, QueryAuthority: result.QueryAuthority,
	}
	for _, row := range result.Rows {
		wireRow := &desktopv1.AppDataQueryRow{Values: make([]*structpb.Value, 0, len(row))}
		for _, value := range row {
			wireValue, err := structpb.NewValue(value)
			if err != nil {
				return nil, err
			}
			wireRow.Values = append(wireRow.Values, wireValue)
		}
		out.Rows = append(out.Rows, wireRow)
	}
	return out, nil
}

func desktopAppDataReadToWire(file DesktopAppDataFile) *desktopv1.AppDataReadResponse {
	return &desktopv1.AppDataReadResponse{
		Data: append([]byte(nil), file.Data...), Path: file.Path,
		SizeBytes: file.SizeBytes, Truncated: file.Truncated,
	}
}

func desktopAppDataToWire(listing DesktopAppData) *desktopv1.AppDataResponse {
	out := &desktopv1.AppDataResponse{Truncated: listing.Truncated}
	for _, entry := range listing.Entries {
		out.Entries = append(out.Entries, &desktopv1.AppDataEntry{
			Name: entry.Name, Path: entry.Path, Directory: entry.Directory,
			SizeBytes: entry.SizeBytes, Sqlite: entry.SQLite, ModifiedAt: timestamppb.New(entry.ModifiedAt),
		})
	}
	return out
}

// desktopApplicationsToWire projects the helper catalog onto the wire. Absent
// window facts stay absent so a caller can distinguish unknown from false or
// empty; the focused ordering is preserved.
func desktopApplicationsToWire(catalog DesktopApplications) *desktopv1.ApplicationsResponse {
	out := &desktopv1.ApplicationsResponse{Revision: catalog.Revision, ExpiresAt: timestamppb.New(catalog.ExpiresAt)}
	for _, app := range catalog.Applications {
		item := &desktopv1.Application{ApplicationId: app.ID, Name: app.Name, ProcessId: app.ProcessID, Focused: app.Focused, Minimized: app.Minimized}
		if app.Bounds != nil {
			item.Bounds = &desktopv1.DesktopBounds{X: app.Bounds.X, Y: app.Bounds.Y, Width: app.Bounds.Width, Height: app.Bounds.Height}
		}
		item.DataDirs = append([]string(nil), app.DataDirs...)
		out.Applications = append(out.Applications, item)
	}
	return out
}

func (s *desktopRPC) Resolve(ctx context.Context, r *connect.Request[desktopv1.ResolveRequest]) (*connect.Response[desktopv1.ResolveResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	selector := r.Msg.Selector
	if selector == nil {
		return nil, DesktopRPCError(ErrDesktopAdmission)
	}
	matchMode := SemanticMatchMode(selector.MatchMode)
	if matchMode > SemanticMatchFuzzy {
		return nil, DesktopRPCError(ErrDesktopAdmission)
	}
	result, err := s.controller.Resolve(ctx, lease, DesktopSelector{Revision: selector.ObservationRevision, WindowID: selector.WindowId, Name: selector.Name, EditableOnly: selector.EditableOnly, MatchMode: matchMode, Role: selector.Role, RefreshEpoch: selector.RefreshEpoch, AllowHidden: selector.AllowHidden, AllowDisabled: selector.AllowDisabled, AllowOffscreen: selector.AllowOffscreen})
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	kind := desktopv1.ResolveResponse_DISPOSITION_UNSPECIFIED
	switch result.Disposition {
	case "absent":
		kind = desktopv1.ResolveResponse_DISPOSITION_ABSENT
	case "unique":
		kind = desktopv1.ResolveResponse_DISPOSITION_UNIQUE
	case "ambiguous":
		kind = desktopv1.ResolveResponse_DISPOSITION_AMBIGUOUS
	}
	return connect.NewResponse(&desktopv1.ResolveResponse{Disposition: kind, ObservationRevision: result.Revision, GeometryRevision: result.GeometryRevision, ExpiresAt: timestamppb.New(result.ExpiresAt), ElementIds: result.ElementIDs}), nil
}

func flowRecordToWire(record DesktopFlowClaim) *desktopv1.FlowRecord {
	out := &desktopv1.FlowRecord{RunId: record.RunID, Digest: record.Digest, Steps: record.Steps, Disposition: record.Disposition, Confirmed: record.Confirmed, ClaimedAt: timestamppb.New(record.ClaimedAt)}
	if !record.FinishedAt.IsZero() {
		out.FinishedAt = timestamppb.New(record.FinishedAt)
	}
	return out
}

func (s *desktopRPC) ClaimFlow(ctx context.Context, r *connect.Request[desktopv1.ClaimFlowRequest]) (*connect.Response[desktopv1.ClaimFlowResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	record, fresh, err := s.controller.ClaimFlow(ctx, lease, r.Msg.RunId, r.Msg.Digest, r.Msg.Steps)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.ClaimFlowResponse{Record: flowRecordToWire(record), Fresh: fresh}), nil
}

func (s *desktopRPC) FinishFlow(ctx context.Context, r *connect.Request[desktopv1.FinishFlowRequest]) (*connect.Response[desktopv1.FlowRecord], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	record, err := s.controller.FinishFlow(ctx, lease, r.Msg.RunId, r.Msg.Digest, r.Msg.Disposition)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(flowRecordToWire(record)), nil
}

func (s *desktopRPC) ReadCleanup(ctx context.Context, r *connect.Request[desktopv1.StopRequest]) (*connect.Response[desktopv1.CleanupResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	receipt, err := s.controller.ReadCleanup(ctx, lease)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("cleanup evidence unavailable"))
	}
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.CleanupResponse{Lease: leaseToWire(receipt.Lease), Released: receipt.Released, ObservedAt: timestamppb.New(receipt.ObservedAt)}), nil
}

func activationReferenceWire(ref DesktopActivationReference) *desktopv1.ActivationReference {
	return &desktopv1.ActivationReference{HasImage: ref.HasImage, SourceBounds: &desktopv1.DesktopBounds{X: ref.SourceBounds.X, Y: ref.SourceBounds.Y, Width: ref.SourceBounds.Width, Height: ref.SourceBounds.Height}, ContextId: ref.ID, DisplayId: ref.DisplayID, GeometryRevision: ref.GeometryRevision, PointerX: ref.PointerX, PointerY: ref.PointerY, CapturedAt: timestamppb.New(ref.CapturedAt), ExpiresAt: timestamppb.New(ref.ExpiresAt)}
}

func (s *desktopRPC) CaptureActivation(ctx context.Context, r *connect.Request[desktopv1.StopRequest]) (*connect.Response[desktopv1.ActivationReference], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	ref, err := s.controller.CaptureActivationReference(ctx, lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(activationReferenceWire(ref)), nil
}

func (s *desktopRPC) ReadActivation(ctx context.Context, r *connect.Request[desktopv1.ReadActivationRequest]) (*connect.Response[desktopv1.ActivationReference], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	ref, err := s.controller.ReadActivation(ctx, lease, r.Msg.ContextId)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(activationReferenceWire(ref)), nil
}

func (s *desktopRPC) CaptureCompanionActivation(ctx context.Context, r *connect.Request[desktopv1.CompanionActivationRequest]) (*connect.Response[desktopv1.ActivationReference], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	var ref DesktopActivationReference
	if r.Msg.IncludeImage {
		ref, err = s.controller.CaptureCompanionActivationImage(ctx, lease, r.Msg.CompanionWindow, r.Msg.CompanionPid)
	} else {
		ref, err = s.controller.CaptureCompanionActivation(ctx, lease, r.Msg.CompanionWindow, r.Msg.CompanionPid)
	}
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(activationReferenceWire(ref)), nil
}

func (s *desktopRPC) DeleteActivation(ctx context.Context, r *connect.Request[desktopv1.ReadActivationRequest]) (*connect.Response[desktopv1.StopResponse], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	if err = s.controller.DeleteActivation(ctx, lease, r.Msg.ContextId); err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.StopResponse{}), nil
}

func (s *desktopRPC) ReadActivationImage(ctx context.Context, r *connect.Request[desktopv1.ReadActivationRequest]) (*connect.Response[desktopv1.ActivationImage], error) {
	lease, err := leaseFromWire(r.Msg.Lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	ref, pixels, err := s.controller.ReadActivationImage(ctx, lease, r.Msg.ContextId)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	var encoded desktopPNGBuffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err = encoder.Encode(&encoded, pixels); err != nil {
		return nil, DesktopRPCError(err)
	}
	// Encoding may outlast expiry or concurrent deletion. Confirm the exact frozen
	// reference again before releasing pixels; this does not capture or renew.
	current, err := s.controller.ReadActivation(ctx, lease, r.Msg.ContextId)
	if err != nil || current != ref || ctx.Err() != nil {
		return nil, DesktopRPCError(ErrDesktopAdmission)
	}
	return connect.NewResponse(&desktopv1.ActivationImage{Reference: activationReferenceWire(ref), Png: encoded.Bytes()}), nil
}
