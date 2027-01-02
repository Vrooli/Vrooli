// Package sharing mounts separate owner administration and viewer RPCs.
package sharing

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/livechange"
	"github.com/vrooli/api-core/schedule"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing"
	c "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing/sharing_v1connect"
	"google.golang.org/protobuf/proto"

	"personal-planner/internal/module"
	"personal-planner/internal/sharing"
	"personal-planner/internal/workspaceaccess"
)

const ViewPath = c.SharedViewerServiceViewGrantedRecordsProcedure

var Endpoints = []module.EndpointDescriptor{
	{ID: "sharing_preview", Path: c.SharingServicePreviewProjectionProcedure, Method: "POST", Summary: "Preview a commitment share's exact viewer projection", Category: "sharing"},
	{ID: "sharing_create", Path: c.SharingServiceCreateGrantProcedure, Method: "POST", Summary: "Grant read-only access to explicit commitment fields", Category: "sharing"},
	{ID: "sharing_list", Path: c.SharingServiceListOwnerGrantsProcedure, Method: "POST", Summary: "List grants issued from your private workspace", Category: "sharing"},
	{ID: "sharing_revoke", Path: c.SharingServiceRevokeGrantProcedure, Method: "POST", Summary: "Revoke a commitment sharing grant immediately", Category: "sharing"},
	{ID: "sharing_view", Path: ViewPath, Method: "POST", Summary: "View only the commitment fields granted to the signed-in recipient", Category: "sharing"},
}

func Schema() string { return sharing.Schema() }

type ownerHandler struct {
	repo   sharing.Repository
	logger *log.Logger
}

func OwnerModule(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger) module.Module {
	path, handler := c.NewSharingServiceHandler(ownerHandler{repo: sharing.NewRepository(db, clock), logger: logger},
		connect.WithReadMaxBytes(192*1024))
	return module.Module{Name: "sharing", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
	}}
}

type grantedProjectionReader interface {
	ViewGranted(ctx context.Context, ownerCode, recipient, grantID string) (*v.ViewerProjection, error)
}

type workspaceGrantedProjectionReader struct {
	store *workspaceaccess.Store
	clock schedule.Clock
}

func (r workspaceGrantedProjectionReader) ViewGranted(ctx context.Context, ownerCode, recipient, grantID string) (*v.ViewerProjection, error) {
	var projection *v.ViewerProjection
	err := r.store.WithExistingWorkspace(ctx, ownerCode, func(db *database.RoutedDB) error {
		var viewErr error
		projection, viewErr = sharing.NewRepository(db, r.clock).View(ctx, recipient, grantID)
		return viewErr
	})
	return projection, err
}

type viewerHandler struct {
	reader grantedProjectionReader
	clock  schedule.Clock
	logger *log.Logger
	wait   livechange.WaitOptions
}

func ViewerModule(store *workspaceaccess.Store, clock schedule.Clock, logger *log.Logger) module.Module {
	path, handler := c.NewSharedViewerServiceHandler(viewerHandler{
		reader: workspaceGrantedProjectionReader{store: store, clock: clock},
		clock:  clock,
		logger: logger,
	}, connect.WithReadMaxBytes(4*1024))
	return module.Module{Name: "shared-viewer", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: viewerHeaders(handler)})
	}}
}

func viewerHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (h ownerHandler) PreviewProjection(ctx context.Context, req *connect.Request[v.PreviewProjectionRequest]) (*connect.Response[v.PreviewProjectionResponse], error) {
	owner, err := workspaceaccess.OwnerKey(ctx)
	if err != nil {
		return nil, admissionError(err)
	}
	principal, _ := identity.PrincipalFromContext(ctx)
	projection, digest, err := h.repo.Preview(ctx, owner, principal.OwnerSubject(), req.Msg.Draft)
	if err != nil {
		return nil, ownerError(err, h.logger)
	}
	return connect.NewResponse(&v.PreviewProjectionResponse{Projection: projection, PreviewDigest: digest}), nil
}

func (h ownerHandler) CreateGrant(ctx context.Context, req *connect.Request[v.CreateGrantRequest]) (*connect.Response[v.CreateGrantResponse], error) {
	owner, err := workspaceaccess.OwnerKey(ctx)
	if err != nil {
		return nil, admissionError(err)
	}
	principal, _ := identity.PrincipalFromContext(ctx)
	grant, err := h.repo.Create(ctx, owner, principal.OwnerSubject(), req.Msg.Draft, req.Msg.PreviewDigest)
	if err != nil {
		return nil, ownerError(err, h.logger)
	}
	return connect.NewResponse(&v.CreateGrantResponse{Grant: grant}), nil
}

func (h ownerHandler) ListOwnerGrants(ctx context.Context, _ *connect.Request[v.ListOwnerGrantsRequest]) (*connect.Response[v.ListOwnerGrantsResponse], error) {
	owner, err := workspaceaccess.OwnerKey(ctx)
	if err != nil {
		return nil, admissionError(err)
	}
	grants, err := h.repo.List(ctx, owner)
	if err != nil {
		return nil, ownerError(err, h.logger)
	}
	return connect.NewResponse(&v.ListOwnerGrantsResponse{Grants: grants}), nil
}

func (h ownerHandler) RevokeGrant(ctx context.Context, req *connect.Request[v.RevokeGrantRequest]) (*connect.Response[v.RevokeGrantResponse], error) {
	owner, err := workspaceaccess.OwnerKey(ctx)
	if err != nil {
		return nil, admissionError(err)
	}
	if !validGrantID(req.Msg.GrantId) {
		return nil, connect.NewError(connect.CodeNotFound, sharing.ErrUnavailable)
	}
	grant, err := h.repo.Revoke(ctx, owner, req.Msg.GrantId)
	if err != nil {
		return nil, ownerError(err, h.logger)
	}
	return connect.NewResponse(&v.RevokeGrantResponse{Grant: grant}), nil
}

// ViewGrantedRecords returns only the explicit recipient projection. When
// after names the current projection cursor it holds for the bounded livechange
// window, re-running the same recipient, workspace, grant, expiry, revocation
// and field projection read on every poll. The cursor hashes only the verified
// scope and deterministic granted projection, never the workspace revision.
func (h viewerHandler) ViewGrantedRecords(ctx context.Context, req *connect.Request[v.ViewGrantedRecordsRequest]) (*connect.Response[v.ViewGrantedRecordsResponse], error) {
	// The opaque URL data locates a grant. The passive verifier's principal
	// and this private workspace pin determine who can use it.
	var headers http.Header
	if req != nil {
		headers = req.Header()
	}
	recipient, err := workspaceaccess.RequestKey(ctx, headers)
	if err != nil {
		return nil, admissionError(err)
	}
	var ownerCode, grantID, after string
	if req != nil && req.Msg != nil {
		ownerCode = req.Msg.GetOwnerCode()
		grantID = req.Msg.GetGrantId()
		after = req.Msg.GetAfter()
	}
	if !sharing.IsCode(ownerCode) || !validGrantID(grantID) {
		return nil, viewerNotFound()
	}
	if err := livechange.ValidateAfter(after); err != nil {
		return nil, err
	}
	principal, _ := identity.PrincipalFromContext(ctx)
	type snapshot struct {
		projection *v.ViewerProjection
		cursor     string
	}
	var current snapshot
	read := func(readCtx context.Context) (string, error) {
		if !principal.ExpiresAt.IsZero() && !h.clock.Now().Before(principal.ExpiresAt) {
			return "", errViewerCredentialExpired
		}
		readRecipient, err := workspaceaccess.RequestKey(readCtx, headers)
		if err != nil {
			return "", err
		}
		if readRecipient != recipient {
			return "", errViewerCredentialExpired
		}
		projection, err := h.reader.ViewGranted(readCtx, ownerCode, recipient, grantID)
		if err != nil {
			return "", err
		}
		cursor, err := projectionCursor(recipient, ownerCode, grantID, projection)
		if err != nil {
			return "", err
		}
		current = snapshot{projection: projection, cursor: cursor}
		return cursor, nil
	}
	result, err := livechange.WaitForChange(ctx, after, read, h.wait)
	if err != nil {
		return nil, h.viewerError(ctx, err)
	}
	if result.TimedOut {
		// Returning the last in-flight projection without a fresh validation
		// could turn a revoke or expiry at the hold boundary into stale data.
		if _, err := read(ctx); err != nil {
			return nil, h.viewerError(ctx, err)
		}
	}
	if current.projection == nil {
		return nil, viewerNotFound()
	}
	res := connect.NewResponse(&v.ViewGrantedRecordsResponse{Projection: current.projection, Cursor: current.cursor})
	res.Header().Set("Cache-Control", "private, no-store")
	res.Header().Set("Referrer-Policy", "no-referrer")
	return res, nil
}

var (
	errViewerCredentialExpired = errors.New("shared viewer credential expired")
	errViewerCanceled          = errors.New("shared viewer request canceled")
	errViewerDeadline          = errors.New("shared viewer request deadline exceeded")
)

func (h viewerHandler) viewerError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		if errors.Is(ctxErr, context.DeadlineExceeded) {
			return connect.NewError(connect.CodeDeadlineExceeded, errViewerDeadline)
		}
		return connect.NewError(connect.CodeCanceled, errViewerCanceled)
	}
	switch {
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, errViewerCanceled)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, errViewerDeadline)
	case errors.Is(err, errViewerCredentialExpired):
		return admissionError(workspaceaccess.ErrUnauthenticated)
	case errors.Is(err, workspaceaccess.ErrUnauthenticated), errors.Is(err, workspaceaccess.ErrPermissionDenied), errors.Is(err, workspaceaccess.ErrWorkspaceChanged):
		return admissionError(err)
	}
	// A missing workspace, wrong recipient, absent grant, revoked grant,
	// stale grant and storage failures reveal the same viewer response.
	if !errors.Is(err, sharing.ErrUnavailable) && !errors.Is(err, workspaceaccess.ErrWorkspaceMissing) && h.logger != nil {
		h.logger.Printf("planner sharing: could not read recipient projection (%T)", err)
	}
	return viewerNotFound()
}

func viewerNotFound() error {
	return connect.NewError(connect.CodeNotFound, sharing.ErrUnavailable)
}

func projectionCursor(recipient, ownerCode, grantID string, projection *v.ViewerProjection) (string, error) {
	payload, err := proto.MarshalOptions{Deterministic: true}.Marshal(projection)
	if err != nil {
		return "", err
	}
	const domain = "personal-planner/shared-viewer/projection/v1"
	var scope strings.Builder
	for _, part := range []string{domain, recipient, ownerCode, grantID} {
		scope.WriteString(strconv.Itoa(len(part)))
		scope.WriteByte(':')
		scope.WriteString(part)
	}
	return livechange.ScopedCursor(scope.String(), string(payload)), nil
}

func validGrantID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.Version() == 4 && id.String() == value
}

func admissionError(err error) error {
	if errors.Is(err, workspaceaccess.ErrPermissionDenied) {
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	return connect.NewError(connect.CodeUnauthenticated, err)
}

func ownerError(err error, logger *log.Logger) error {
	var invalid sharing.InvalidDraft
	switch {
	case errors.As(err, &invalid):
		return connect.NewError(connect.CodeInvalidArgument, invalid)
	case errors.Is(err, sharing.ErrPreviewChanged):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, sharing.ErrUnavailable):
		return connect.NewError(connect.CodeNotFound, err)
	default:
		logger.Printf("planner sharing: owner request failed (%T)", err)
		return connect.NewError(connect.CodeInternal, errors.New("Planner could not complete the sharing request"))
	}
}
