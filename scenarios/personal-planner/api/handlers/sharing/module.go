// Package sharing mounts separate owner administration and viewer RPCs.
package sharing

import (
	"context"
	"errors"
	"log"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing"
	c "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing/sharing_v1connect"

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

type viewerHandler struct {
	store  *workspaceaccess.Store
	clock  schedule.Clock
	logger *log.Logger
}

func ViewerModule(store *workspaceaccess.Store, clock schedule.Clock, logger *log.Logger) module.Module {
	path, handler := c.NewSharedViewerServiceHandler(viewerHandler{store: store, clock: clock, logger: logger},
		connect.WithReadMaxBytes(4*1024))
	return module.Module{Name: "shared-viewer", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
	}}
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

func (h viewerHandler) ViewGrantedRecords(ctx context.Context, req *connect.Request[v.ViewGrantedRecordsRequest]) (*connect.Response[v.ViewGrantedRecordsResponse], error) {
	// The opaque URL data locates a grant. The passive verifier's principal
	// and this private workspace pin determine who can use it.
	recipient, err := workspaceaccess.RequestKey(ctx, req.Header())
	if err != nil {
		return nil, admissionError(err)
	}
	if !sharing.IsCode(req.Msg.OwnerCode) || !validGrantID(req.Msg.GrantId) {
		return nil, connect.NewError(connect.CodeNotFound, sharing.ErrUnavailable)
	}
	var projection *v.ViewerProjection
	err = h.store.WithExistingWorkspace(ctx, req.Msg.OwnerCode, func(db *database.RoutedDB) error {
		var viewErr error
		projection, viewErr = sharing.NewRepository(db, h.clock).View(ctx, recipient, req.Msg.GrantId)
		return viewErr
	})
	if err != nil {
		// A missing workspace, wrong recipient, absent grant, revoked grant,
		// stale grant and storage failures reveal the same viewer response.
		if !errors.Is(err, sharing.ErrUnavailable) && !errors.Is(err, workspaceaccess.ErrWorkspaceMissing) {
			h.logger.Printf("planner sharing: could not read recipient projection (%T)", err)
		}
		return nil, connect.NewError(connect.CodeNotFound, sharing.ErrUnavailable)
	}
	res := connect.NewResponse(&v.ViewGrantedRecordsResponse{Projection: projection})
	res.Header().Set("Referrer-Policy", "no-referrer")
	return res, nil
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
