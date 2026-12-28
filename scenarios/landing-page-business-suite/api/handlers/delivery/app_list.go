package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"google.golang.org/protobuf/proto"
	internal "landing-page-business-suite-api/internal/delivery"
)

const (
	// The list is the same for everyone and changes only when one is published.
	appListCache = "public, max-age=300, stale-while-revalidate=86400"
	// A release is named by its fingerprint.
	appReleaseCache = "public, max-age=86400, immutable"
)

// AppListDependencies are what the list of apps needs from the website.
type AppListDependencies struct {
	BundleKey func() string
	Catalog   *internal.CatalogService
	Storage   *internal.Service
	// PublicKey is the public half of the release key.
	PublicKey func() ([]byte, error)
	Now       func() time.Time
}

type appListHandler struct {
	lpbsconnect.UnimplementedAppListServiceHandler
	lpbsconnect.UnimplementedAppListReleaseServiceHandler
	deps AppListDependencies
}

// RegisterAppListRoutes serves the list and its packages to everyone, and the
// release procedures only behind requireRelease.
func RegisterAppListRoutes(router *mux.Router, deps AppListDependencies, requireRelease func(http.HandlerFunc) http.HandlerFunc) {
	h := &appListHandler{deps: deps}
	_, public := lpbsconnect.NewAppListServiceHandler(h)
	router.Handle(lpbsconnect.AppListServiceGetAppListProcedure, public).Methods(http.MethodGet, http.MethodPost)
	router.HandleFunc("/api/v1/apps/{id}/releases/{sha256}", h.entry).Methods("GET")
	router.HandleFunc("/api/v1/apps/{id}/releases/{sha256}/file", h.file).Methods("GET")

	_, release := lpbsconnect.NewAppListReleaseServiceHandler(h)
	for _, path := range []string{lpbsconnect.AppListReleaseServicePrepareAppListProcedure, lpbsconnect.AppListReleaseServicePublishAppListProcedure, lpbsconnect.AppListReleaseServiceWithdrawAppProcedure} {
		router.Handle(path, requireRelease(release.ServeHTTP)).Methods(http.MethodPost)
	}
}

func (h *appListHandler) GetAppList(ctx context.Context, _ *connect.Request[lpbsv1.GetAppListRequest]) (*connect.Response[lpbsv1.GetAppListResponse], error) {
	signed, _, err := h.deps.Catalog.PublishedAppList(ctx, h.deps.BundleKey())
	if err != nil {
		return nil, appListError(err)
	}
	response := connect.NewResponse(&lpbsv1.GetAppListResponse{Signed: signed})
	response.Header().Set("Cache-Control", appListCache)
	return response, nil
}

func (h *appListHandler) PrepareAppList(ctx context.Context, _ *connect.Request[lpbsv1.PrepareAppListRequest]) (*connect.Response[lpbsv1.PrepareAppListResponse], error) {
	prepared, err := h.deps.Catalog.PrepareAppList(ctx, h.deps.BundleKey(), h.deps.Now())
	if err != nil {
		return nil, appListError(err)
	}
	encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(prepared.List)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&lpbsv1.PrepareAppListResponse{List: encoded, Changed: prepared.Changed, LeftOut: prepared.LeftOut, Published: prepared.Published}), nil
}

func (h *appListHandler) PublishAppList(ctx context.Context, request *connect.Request[lpbsv1.PublishAppListRequest]) (*connect.Response[lpbsv1.PublishAppListResponse], error) {
	key, err := h.deps.PublicKey()
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("this site cannot check signatures: %w", err))
	}
	list, err := h.deps.Catalog.PublishAppList(ctx, h.deps.BundleKey(), request.Msg.GetSigned(), key)
	if err != nil {
		return nil, appListError(err)
	}
	return connect.NewResponse(&lpbsv1.PublishAppListResponse{Sequence: list.GetSequence(), Apps: int32(len(list.GetApps()))}), nil
}

func (h *appListHandler) WithdrawApp(ctx context.Context, request *connect.Request[lpbsv1.WithdrawAppRequest]) (*connect.Response[lpbsv1.WithdrawAppResponse], error) {
	message := request.Msg
	if message.GetId() == "" || (message.GetReason() == "" && !message.GetRestore()) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("id and reason are required"))
	}
	if err := h.deps.Catalog.WithdrawApp(ctx, h.deps.BundleKey(), message.GetId(), message.GetReason(), message.GetRestore(), h.deps.Now()); err != nil {
		return nil, appListError(err)
	}
	return connect.NewResponse(&lpbsv1.WithdrawAppResponse{}), nil
}

func appListError(err error) error {
	switch {
	case errors.Is(err, internal.ErrAppListEmpty), errors.Is(err, internal.ErrAppNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, internal.ErrAppListStale):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, offers.ErrSignature):
		return connect.NewError(connect.CodePermissionDenied, err)
	default:
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
}

// release finds the release a path names, or answers the request itself.
func (h *appListHandler) release(w http.ResponseWriter, r *http.Request) *internal.AppRelease {
	path := mux.Vars(r)
	release, err := h.deps.Catalog.GetAppRelease(r.Context(), h.deps.BundleKey(), path["id"], path["sha256"])
	switch {
	case errors.Is(err, internal.ErrAssetNotFound):
		http.NotFound(w, r)
	case errors.Is(err, internal.ErrAppWithdrawn):
		http.Error(w, "This app is no longer offered.", http.StatusGone)
	case err != nil:
		http.Error(w, "The list of apps is not available right now.", http.StatusServiceUnavailable)
	default:
		return release
	}
	return nil
}

func (h *appListHandler) entry(w http.ResponseWriter, r *http.Request) {
	release := h.release(w, r)
	if release == nil {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", appReleaseCache)
	_ = json.NewEncoder(w).Encode(release.Signed)
}

// file sends the reader to the stored package. An app that costs something is
// not handed out here.
func (h *appListHandler) file(w http.ResponseWriter, r *http.Request) {
	release := h.release(w, r)
	if release == nil {
		return
	}
	if release.Price != lpbsv1.AppPrice_APP_PRICE_INCLUDED {
		http.Error(w, "This app comes with a plan or is sold by itself.", http.StatusForbidden)
		return
	}
	artifact, err := h.deps.Storage.GetArtifact(r.Context(), h.deps.BundleKey(), release.ArtifactID)
	if err != nil || artifact == nil || artifact.SHA256 != release.Signed.Entry.SHA256 || artifact.SizeBytes != release.Signed.Entry.Size {
		http.Error(w, "This package is not available right now.", http.StatusServiceUnavailable)
		return
	}
	target, err := h.deps.Storage.PresignGetArtifact(r.Context(), h.deps.BundleKey(), *artifact)
	if err != nil {
		http.Error(w, "This package is not available right now.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusTemporaryRedirect)
}
