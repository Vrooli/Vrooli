package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/vrooli/internal/controlplane"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
)

// Changes plans a change, makes it, follows it, and remembers it.
type Changes interface {
	PlanChange(ctx context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error)
	PlanReview(ctx context.Context, target, handle string, lifts []*libraryv1.Lift) (*libraryv1.PlanChangeResponse, error)
	ApplyChange(ctx context.Context, request *libraryv1.ApplyChangeRequest) (*libraryv1.ApplyChangeResponse, error)
	GetChange(ctx context.Context, id string) (*libraryv1.GetChangeResponse, error)
	ListChanges(ctx context.Context, request *libraryv1.ListChangesRequest) (*libraryv1.ListChangesResponse, error)
	// PageOf is the page where a person can read this plan and say yes.
	PageOf(planID string) (page string, known bool)
}

type connectHandler struct {
	library *library.Library
	changes Changes
}

// NewConnectHandler adapts the library to the wire.
func NewConnectHandler(service *library.Library, changes Changes) *connectHandler {
	return &connectHandler{library: service, changes: changes}
}

func answer[T any](message *T, err error) (*connect.Response[T], error) {
	if err != nil {
		return nil, wireError(err)
	}
	return connect.NewResponse(message), nil
}

func (h *connectHandler) GetOverview(ctx context.Context, _ *connect.Request[libraryv1.GetOverviewRequest]) (*connect.Response[libraryv1.GetOverviewResponse], error) {
	return answer(h.library.Overview(ctx))
}

func (h *connectHandler) ListApps(ctx context.Context, request *connect.Request[libraryv1.ListAppsRequest]) (*connect.Response[libraryv1.ListAppsResponse], error) {
	return answer(h.library.Apps(ctx, request.Msg))
}

func (h *connectHandler) GetApp(ctx context.Context, request *connect.Request[libraryv1.GetAppRequest]) (*connect.Response[libraryv1.GetAppResponse], error) {
	found, err := h.library.App(ctx, request.Msg.GetAppId())
	if err != nil {
		return nil, wireError(err)
	}
	shower, own, page, err := h.library.LogsOf(ctx, request.Msg.GetAppId())
	if err != nil {
		return nil, wireError(err)
	}
	// An app that this device cannot open shows no logs on it either.
	if address, err := addressFor(ctx, shower, own); err == nil && address != "" {
		found.Detail.LogsUrl = strings.TrimRight(address, "/") + page
	}
	return connect.NewResponse(found), nil
}

func (h *connectHandler) ListParts(ctx context.Context, _ *connect.Request[libraryv1.ListPartsRequest]) (*connect.Response[libraryv1.ListPartsResponse], error) {
	return answer(h.library.Parts(ctx))
}

func (h *connectHandler) AwaitChange(ctx context.Context, request *connect.Request[libraryv1.AwaitChangeRequest]) (*connect.Response[libraryv1.AwaitChangeResponse], error) {
	return answer(h.library.Await(ctx, request.Msg.GetRevision(), time.Duration(request.Msg.GetWaitSeconds())*time.Second))
}

func (h *connectHandler) OpenApp(ctx context.Context, request *connect.Request[libraryv1.OpenAppRequest]) (*connect.Response[libraryv1.OpenAppResponse], error) {
	opened, err := h.library.Open(ctx, request.Msg.GetAppId())
	if err != nil {
		return nil, wireError(err)
	}
	if opened.DesktopWindow {
		return connect.NewResponse(opened), nil
	}
	if opened.Url, err = addressFor(ctx, request.Msg.GetAppId(), opened.GetUrl()); err != nil {
		return nil, err
	}
	return connect.NewResponse(opened), nil
}

func (h *connectHandler) PlanChange(ctx context.Context, request *connect.Request[libraryv1.PlanChangeRequest]) (*connect.Response[libraryv1.PlanChangeResponse], error) {
	if handle := strings.TrimSpace(request.Msg.GetReviewHandle()); handle != "" {
		return answer(h.changes.PlanReview(ctx, request.Msg.GetTarget(), handle, request.Msg.GetLifts()))
	}
	if len(request.Msg.GetLifts()) > 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("lifts belong with a review handle"))
	}
	if len(request.Msg.GetWishes()) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("there is nothing to change"))
	}
	return answer(h.changes.PlanChange(ctx, request.Msg.GetWishes()))
}

func (h *connectHandler) ApplyChange(ctx context.Context, request *connect.Request[libraryv1.ApplyChangeRequest]) (*connect.Response[libraryv1.ApplyChangeResponse], error) {
	return answer(h.changes.ApplyChange(ctx, request.Msg))
}

func (h *connectHandler) GetChange(ctx context.Context, request *connect.Request[libraryv1.GetChangeRequest]) (*connect.Response[libraryv1.GetChangeResponse], error) {
	return answer(h.changes.GetChange(ctx, request.Msg.GetChangeId()))
}

func (h *connectHandler) ListChanges(ctx context.Context, request *connect.Request[libraryv1.ListChangesRequest]) (*connect.Response[libraryv1.ListChangesResponse], error) {
	return answer(h.changes.ListChanges(ctx, request.Msg))
}

// wireError gives an error its code. The words stay: they are written for a person.
func wireError(err error) error {
	if problem := module.CatalogError(err); problem != nil {
		return problem
	}
	var already *connect.Error
	if errors.As(err, &already) {
		return err
	}
	code := connect.CodeInternal
	switch {
	case errors.Is(err, context.Canceled):
		code = connect.CodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		code = connect.CodeDeadlineExceeded
	case errors.Is(err, library.ErrNotFound), errors.Is(err, controlplane.ErrNotFound):
		code = connect.CodeNotFound
	case errors.Is(err, library.ErrPage):
		code = connect.CodeInvalidArgument
	case errors.Is(err, library.ErrNoControl), errors.Is(err, controlplane.ErrPutAway), errors.Is(err, controlplane.ErrLocked), errors.Is(err, controlplane.ErrTurnedOff):
		code = connect.CodeFailedPrecondition
	}
	return connect.NewError(code, err)
}

func etag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}
