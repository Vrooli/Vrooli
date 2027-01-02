package portability

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/httpx"
	"personal-planner/internal/module"
	d "personal-planner/internal/portability"
	"personal-planner/internal/workspaceaccess"
)

const (
	ExportPath   = "/api/v1/portability/workspace.json"
	ActualsPath  = "/api/v1/portability/actuals.csv"
	CalendarPath = "/api/v1/portability/calendar.ics"
	PreviewPath  = "/api/v1/portability/restore/preview"
	RestorePath  = "/api/v1/portability/restore"
	DigestHeader = "X-Planner-Backup-Digest"
)

func nativeRESTException(request, response module.RESTPayload) *module.RESTException {
	return module.NewRESTException(
		module.RESTReasonBrowserSurface,
		"Owner-scoped browser downloads and raw JSON backup uploads use native file content types.",
		request, response, module.ErrorEnvelopePayload(),
	)
}

var Endpoints = append(append([]module.EndpointDescriptor{
	{ID: "portability_export", Method: http.MethodGet, Path: ExportPath, Summary: "Download a versioned private workspace backup", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portability_actuals", Method: http.MethodGet, Path: ActualsPath, Summary: "Download effective actuals as CSV", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.FilePayload("text/csv"))},
	{ID: "portability_calendar", Method: http.MethodGet, Path: CalendarPath, Summary: "Download a selected calendar date range as iCalendar", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.FilePayload("text/calendar"))},
	{ID: "portability_preview", Method: http.MethodPost, Path: PreviewPath, Summary: "Validate and preview a native backup without saving changes", Category: "portability", RESTException: nativeRESTException(module.ManualJSONPayload(), module.ManualJSONPayload())},
	{ID: "portability_restore", Method: http.MethodPost, Path: RestorePath, Summary: "Restore the previewed backup into an empty private workspace", Category: "portability", RESTException: nativeRESTException(module.ManualJSONPayload(), module.ManualJSONPayload())},
}, exportJobEndpoints...), importJobEndpoints...)

func Schema() string { return d.Schema() }

func Module(db *database.RoutedDB, clock schedule.Clock, jobs *d.TransferJobs) module.Module {
	s := d.NewStore(db, clock)
	return module.Module{Name: "portability", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		r.HandleFunc(ExportPath, withOwner(func(w http.ResponseWriter, r *http.Request, owner string) {
			data, err := s.Export(r.Context(), owner)
			writeDownload(w, data, err, "application/json", "personal-planner-workspace.json")
		})).Methods(http.MethodGet)
		r.HandleFunc(ActualsPath, withOwner(func(w http.ResponseWriter, r *http.Request, owner string) {
			data, err := s.ActualsCSV(r.Context(), owner)
			writeDownload(w, data, err, "text/csv; charset=utf-8", "personal-planner-actuals.csv")
		})).Methods(http.MethodGet)
		r.HandleFunc(CalendarPath, withOwner(func(w http.ResponseWriter, r *http.Request, owner string) {
			q := r.URL.Query()
			includeSessions, sessionsErr := optionalBool(q.Get("include_sessions"))
			includeTitles, titlesErr := optionalBool(q.Get("include_titles"))
			if sessionsErr != nil || titlesErr != nil {
				writeError(w, d.InvalidSnapshot{Problem: "choose valid calendar export options"})
				return
			}
			data, err := s.CalendarICS(r.Context(), owner, d.CalendarSelection{
				From: q.Get("from"), Through: q.Get("through"), IncludeSessions: includeSessions, IncludeTitles: includeTitles,
			})
			writeDownload(w, data, err, "text/calendar; charset=utf-8", "personal-planner-calendar.ics")
		})).Methods(http.MethodGet)
		mountExportJobs(r, jobs)
		mountImportJobs(r, jobs)
		r.HandleFunc(PreviewPath, withOwner(restore(s, false))).Methods(http.MethodPost)
		r.HandleFunc(RestorePath, withOwner(restore(s, true))).Methods(http.MethodPost)
	}}
}

func optionalBool(value string) (bool, error) {
	if value == "" {
		return false, nil
	}
	return strconv.ParseBool(value)
}

func withOwner(handler func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		// The parent Store already selected the private database. Check
		// admission again before using the domain's local owner subject.
		if _, err := workspaceaccess.OwnerKey(r.Context()); err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, "open your private workspace first")
			return
		}
		principal, _ := identity.PrincipalFromContext(r.Context())
		owner := principal.OwnerSubject()
		if owner == "" {
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, "open your private workspace first")
			return
		}
		handler(w, r, owner)
	}
}

func restore(s *d.Store, apply bool) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, r *http.Request, owner string) {
		content, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || content != "application/json" {
			writeError(w, d.InvalidSnapshot{Problem: "upload a native Planner JSON backup"})
			return
		}
		digest := ""
		if apply {
			offered := r.Header.Values(DigestHeader)
			if len(offered) != 1 || len(offered[0]) != 64 {
				writeError(w, d.ErrPreview)
				return
			}
			digest = offered[0]
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, d.MaxBytes))
		if err != nil {
			var oversized *http.MaxBytesError
			if errors.As(err, &oversized) {
				writeError(w, d.ErrTooLarge)
			} else {
				writeError(w, d.InvalidSnapshot{Problem: "could not read this backup"})
			}
			return
		}
		result, err := s.Restore(r.Context(), owner, raw, digest)
		if err != nil {
			writeError(w, err)
			return
		}
		apihttp.WriteJSONResponse(w, http.StatusOK, result)
	}
}

func writeDownload(w http.ResponseWriter, data []byte, err error, mime, filename string) {
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, err error) {
	var invalid d.InvalidSnapshot
	switch {
	case errors.As(err, &invalid):
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, invalid.Error())
	case errors.Is(err, d.ErrTooLarge):
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "backup_too_large", err.Error())
	case errors.Is(err, d.ErrDestination), errors.Is(err, d.ErrPreview):
		httpx.WriteError(w, http.StatusConflict, "restore_conflict", err.Error())
	default:
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not complete this portability request")
	}
}
