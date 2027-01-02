package work

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/httpx"
	"personal-planner/internal/module"
	d "personal-planner/internal/work"
	"personal-planner/internal/workspaceaccess"
)

const (
	LifecycleListPath     = "/api/v1/work/lifecycle"
	ArchivePath           = "/api/v1/work/{id}/archive"
	ArchiveUndoPath       = "/api/v1/work/{id}/archive/undo"
	DeletionPreviewPath   = "/api/v1/work/{id}/deletion-preview"
	DeletePath            = "/api/v1/work/{id}/permanent"
	ArchiveRevisionHeader = "X-Planner-Archive-Revision"
	DeletionDigestHeader  = "X-Planner-Deletion-Digest"
)

func lifecycleRESTException(request, response module.RESTPayload) *module.RESTException {
	return module.NewRESTException(
		module.RESTReasonBrowserSurface,
		"Private Settings archive and explicit deletion confirmation.",
		request, response, module.ErrorEnvelopePayload(),
	)
}

var lifecycleEndpoints = []module.EndpointDescriptor{
	{ID: "work_lifecycle_list", Method: http.MethodGet, Path: LifecycleListPath, Summary: "Find tasks in the private work archive or active workspace", Category: "work", RESTException: lifecycleRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "work_archive", Method: http.MethodPost, Path: ArchivePath, Summary: "Archive work while retaining history and releasing future slots", Category: "work", RESTException: lifecycleRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "work_archive_undo", Method: http.MethodPost, Path: ArchiveUndoPath, Summary: "Restore an archived task after rechecking its time slots", Category: "work", RESTException: lifecycleRESTException(module.BodylessPayload(), module.BodylessPayload())},
	{ID: "work_permanent_delete_preview", Method: http.MethodGet, Path: DeletionPreviewPath, Summary: "Preview the consequences of permanent deletion", Category: "work", RESTException: lifecycleRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "work_permanent_delete", Method: http.MethodDelete, Path: DeletePath, Summary: "Confirm permanent removal of an archived task and linked data", Category: "work", RESTException: lifecycleRESTException(module.BodylessPayload(), module.BodylessPayload())},
}

func mountLifecycle(r *mux.Router, db *database.RoutedDB, clock schedule.Clock) {
	s := d.NewLifecycle(db, clock, calendar.ArchiveWorkAllocations, func(ctx context.Context, tx *sql.Tx, id string, date time.Time) error {
		err := calendar.RestoreArchivedWorkAllocations(ctx, tx, clock, id, date)
		var conflict calendar.ErrAllocationConflict
		if errors.As(err, &conflict) {
			return d.ErrArchiveCalendar
		}
		return err
	})
	r.HandleFunc(LifecycleListPath, lifecycleOwner(func(w http.ResponseWriter, req *http.Request, _, _ string) {
		q := req.URL.Query()
		scope := q.Get("scope")
		if len(q.Get("search")) > 200 || (scope != "active" && scope != "archived") {
			httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "choose an archive or active task search")
			return
		}
		tasks, err := s.List(req.Context(), scope == "archived", q.Get("search"))
		lifecycleResult(w, tasks, err)
	})).Methods(http.MethodGet)
	r.HandleFunc(ArchivePath, lifecycleOwner(func(w http.ResponseWriter, req *http.Request, owner, id string) {
		task, err := s.Archive(req.Context(), owner, id)
		lifecycleResult(w, task, err)
	})).Methods(http.MethodPost)
	r.HandleFunc(ArchiveUndoPath, lifecycleOwner(func(w http.ResponseWriter, req *http.Request, owner, id string) {
		lifecycleResult(w, nil, s.Undo(req.Context(), owner, id, req.Header.Get(ArchiveRevisionHeader)))
	})).Methods(http.MethodPost)
	r.HandleFunc(DeletionPreviewPath, lifecycleOwner(func(w http.ResponseWriter, req *http.Request, owner, id string) {
		p, err := s.DeletionPreview(req.Context(), owner, id)
		lifecycleResult(w, p, err)
	})).Methods(http.MethodGet)
	r.HandleFunc(DeletePath, lifecycleOwner(func(w http.ResponseWriter, req *http.Request, owner, id string) {
		lifecycleResult(w, nil, s.Delete(req.Context(), owner, id, req.Header.Get(DeletionDigestHeader)))
	})).Methods(http.MethodDelete)
}

func lifecycleOwner(next func(http.ResponseWriter, *http.Request, string, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if _, err := workspaceaccess.OwnerKey(r.Context()); err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, "open your private workspace first")
			return
		}
		p, _ := identity.PrincipalFromContext(r.Context())
		next(w, r, p.OwnerSubject(), mux.Vars(r)["id"])
	}
}

func lifecycleResult(w http.ResponseWriter, value any, err error) {
	var missing d.ErrWorkItemNotFound
	switch {
	case errors.As(err, &missing):
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, "task is unavailable")
	case errors.Is(err, d.ErrArchiveChanged), errors.Is(err, d.ErrArchiveCalendar), errors.Is(err, d.ErrCurrentFocus), errors.Is(err, d.ErrDeletionPreview):
		httpx.WriteError(w, http.StatusConflict, "lifecycle_conflict", err.Error())
	case err != nil:
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not complete the task change")
	case value == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		apihttp.WriteJSONResponse(w, http.StatusOK, value)
	}
}
