// Package portfolioread accepts a versioned read projection from the independent
// Portfolio producer and stores it only in the selected private Planner workspace.
package portfolioread

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/endpoints"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/httpx"
	"personal-planner/internal/module"
	d "personal-planner/internal/portfolioread"
	"personal-planner/internal/sourceintake"
	"personal-planner/internal/workspaceaccess"
)

const Root = "/api/v1/portfolio-read/projection"
const ScheduleRoot = "/api/v1/portfolio-read/schedule"
const ScheduleRefreshRoot = ScheduleRoot + "/refresh"
const RefreshRoot = "/api/v1/portfolio-read/refresh/"

var lineID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,31}$`)

// Reader invokes Portfolio's public read-only CLI. Prefix is an argv vector,
// never a shell command; the producer remains independently deployable.
type Reader interface {
	Read(context.Context, string) ([]byte, error)
}
type ScheduleReader interface {
	ReadSchedule(context.Context) ([]byte, error)
}

type ExecReader []string

// ReaderFromEnvironment accepts a JSON argv array, for example
// ["python3","/opt/portfolio/bin/steward.py"]. An unset value disables refresh.
func ReaderFromEnvironment(raw string) (Reader, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var argv []string
	if err := json.Unmarshal([]byte(raw), &argv); err != nil {
		return nil, fmt.Errorf("PERSONAL_PLANNER_PORTFOLIO_READER must be a JSON argv array: %w", err)
	}
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return nil, errors.New("PERSONAL_PLANNER_PORTFOLIO_READER must contain an executable")
	}
	for _, arg := range argv {
		if strings.ContainsRune(arg, 0) {
			return nil, errors.New("PERSONAL_PLANNER_PORTFOLIO_READER contains an invalid argument")
		}
	}
	return ExecReader(argv), nil
}

func (r ExecReader) Read(ctx context.Context, line string) ([]byte, error) {
	if len(r) == 0 || strings.TrimSpace(line) == "" {
		return nil, errors.New("Portfolio reader is not configured")
	}
	args := append(append([]string{}, r[1:]...), "portfolio-projection", "--line", line)
	cmd := exec.CommandContext(ctx, r[0], args...)
	stdout, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("Portfolio read command failed: %w", err)
	}
	if len(stdout) > 1<<20 {
		return nil, errors.New("Portfolio projection exceeds the 1 MiB limit")
	}
	return stdout, nil
}

func (r ExecReader) ReadSchedule(ctx context.Context) ([]byte, error) {
	if len(r) == 0 {
		return nil, errors.New("Portfolio reader is not configured")
	}
	args := append(append([]string{}, r[1:]...), "portfolio-schedule-projection")
	return exec.CommandContext(ctx, r[0], args...).Output()
}

func cachedSchedule(store *d.ScheduleStore, clock schedule.Clock) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		view, err := store.CurrentAt(req.Context(), clock.Now())
		if err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not read the saved Portfolio schedule")
			return
		}
		apihttp.WriteJSONResponse(w, http.StatusOK, view)
	}
}

func refreshSchedule(db database.SQLTxExecutor, reader ScheduleReader, store *d.ScheduleStore, clock schedule.Clock) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if reader == nil {
			view, err := store.MarkUnavailable(req.Context(), clock.Now(), "Portfolio schedule is not configured")
			if err != nil {
				httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not record the Portfolio schedule status")
				return
			}
			apihttp.WriteJSONResponse(w, http.StatusOK, view)
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), 15*time.Second)
		defer cancel()
		data, readErr := reader.ReadSchedule(ctx)
		view, err := sourceintake.ObservePortfolioSchedule(req.Context(), db, clock, data, readErr)
		var follow sourceintake.FollowError
		switch {
		case errors.As(err, &follow):
			// The observation is saved; the next refresh retries the
			// follow-up (deliveries are idempotent per revision).
			log.Printf("portfolio-read: %v", err)
		case err != nil:
			httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not persist the Portfolio schedule observation")
			return
		}
		apihttp.WriteJSONResponse(w, http.StatusOK, view)
	}
}

var restException = &module.RESTException{
	Reason: endpoints.RESTReasonThirdPartyShape,
	Note:   "Versioned read-only Portfolio projection imported into the owner's private Planner workspace.",
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "portfolio_read_schedule", Method: http.MethodGet, Path: ScheduleRoot, Summary: "Read Planner's saved Portfolio schedule observation and last-good copy", Category: "portfolio-read", RESTException: restException},
	{ID: "portfolio_read_schedule_refresh", Method: http.MethodPost, Path: ScheduleRefreshRoot, Summary: "Refresh and save the versioned Portfolio schedule observation", Category: "portfolio-read", RESTException: restException},
	{ID: "portfolio_read_current", Method: http.MethodGet, Path: Root, Summary: "Read the latest Portfolio observation and local acceptance state", Category: "portfolio-read", RESTException: restException},
	{ID: "portfolio_read_refresh", Method: http.MethodPost, Path: Root, Summary: "Reconcile a complete versioned Portfolio projection into this private workspace", Category: "portfolio-read", RESTException: restException},
	{ID: "portfolio_read_refresh_source", Method: http.MethodPost, Path: RefreshRoot + "{line}", Summary: "Read the independent Portfolio CLI and reconcile its versioned projection", Category: "portfolio-read", RESTException: restException},
	{ID: "portfolio_read_set_acceptance", Method: http.MethodPost, Path: Root + "/{ref}/acceptance", Summary: "Accept or undo a local planning baseline for a Portfolio item", Category: "portfolio-read", RESTException: restException},
}

func Schema() string { return d.Schema() }

func Module(db *database.RoutedDB, clock schedule.Clock, readers ...Reader) module.Module {
	store := d.NewStore(db)
	var reader Reader
	if len(readers) > 0 {
		reader = readers[0]
	}
	return module.Module{Name: "portfolio-read", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		scheduleReader, _ := reader.(ScheduleReader)
		scheduleStore := d.NewScheduleStore(db)
		r.HandleFunc(ScheduleRoot, owner(cachedSchedule(scheduleStore, clock))).Methods(http.MethodGet)
		r.HandleFunc(ScheduleRefreshRoot, owner(refreshSchedule(db, scheduleReader, scheduleStore, clock))).Methods(http.MethodPost)
		r.HandleFunc(RefreshRoot+"{line}", owner(func(w http.ResponseWriter, req *http.Request) {
			if reader == nil {
				httpx.WriteError(w, http.StatusServiceUnavailable, "portfolio_unavailable", "Portfolio refresh is not configured on this Planner instance")
				return
			}
			line := strings.TrimSpace(mux.Vars(req)["line"])
			if !lineID.MatchString(line) {
				httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "Portfolio line identifier is invalid")
				return
			}
			ctx, cancel := context.WithTimeout(req.Context(), 15*time.Second)
			defer cancel()
			data, err := reader.Read(ctx, line)
			if err != nil {
				httpx.WriteError(w, http.StatusBadGateway, "portfolio_unavailable", "Portfolio could not provide a current planning projection")
				return
			}
			snapshot, changes, err := store.Reconcile(req.Context(), data, clock.Now())
			if err != nil {
				httpx.WriteError(w, http.StatusBadGateway, "portfolio_projection_invalid", "Portfolio returned a stale, incomplete, or incompatible planning projection")
				return
			}
			apihttp.WriteJSONResponse(w, http.StatusOK, struct {
				Snapshot d.Snapshot `json:"snapshot"`
				Changes  []d.Change `json:"changes"`
				Fresh    bool       `json:"fresh"`
			}{snapshot, changes, clock.Now().Before(snapshot.FreshUntil)})
		})).Methods(http.MethodPost)
		r.HandleFunc(Root+"/{ref}/acceptance", owner(func(w http.ResponseWriter, req *http.Request) {
			var input struct {
				Accepted bool `json:"accepted"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1024)).Decode(&input); err != nil {
				httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "provide an accepted boolean")
				return
			}
			ref := mux.Vars(req)["ref"]
			if err := store.SetAccepted(req.Context(), ref, input.Accepted); err != nil {
				if errors.Is(err, d.ErrCannotAccept) {
					httpx.WriteError(w, http.StatusConflict, "portfolio_item_not_acceptable", "Withdrawn or omitted Portfolio facts cannot become an accepted baseline")
					return
				}
				httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, "Portfolio item is not available in the current observation")
				return
			}
			snapshot, err := store.Current(req.Context())
			if err != nil {
				httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not read the Portfolio projection")
				return
			}
			apihttp.WriteJSONResponse(w, http.StatusOK, struct {
				Snapshot d.Snapshot `json:"snapshot"`
				Changes  []d.Change `json:"changes"`
				Fresh    bool       `json:"fresh"`
			}{snapshot, d.CurrentChanges(snapshot), clock.Now().Before(snapshot.FreshUntil)})
		})).Methods(http.MethodPost)
		r.HandleFunc(Root, owner(func(w http.ResponseWriter, req *http.Request) {
			result, err := store.Current(req.Context())
			if err != nil {
				httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not read the Portfolio projection")
				return
			}
			apihttp.WriteJSONResponse(w, http.StatusOK, struct {
				Snapshot d.Snapshot `json:"snapshot"`
				Changes  []d.Change `json:"changes"`
				Fresh    bool       `json:"fresh"`
			}{result, d.CurrentChanges(result), clock.Now().Before(result.FreshUntil)})
		})).Methods(http.MethodGet)
		r.HandleFunc(Root, owner(func(w http.ResponseWriter, req *http.Request) {
			media, _, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
			if err != nil || media != "application/json" {
				httpx.WriteError(w, http.StatusUnsupportedMediaType, httpx.CodeInvalidRequest, "use the versioned Portfolio JSON projection")
				return
			}
			data, err := io.ReadAll(http.MaxBytesReader(w, req.Body, 1<<20))
			if err != nil {
				httpx.WriteError(w, http.StatusRequestEntityTooLarge, httpx.CodeInvalidRequest, "Portfolio projection exceeds the 1 MiB limit")
				return
			}
			snapshot, changes, err := store.Reconcile(req.Context(), data, clock.Now())
			if err != nil {
				status, code, message := http.StatusBadRequest, httpx.CodeInvalidRequest, "Portfolio projection is invalid, stale, or incomplete"
				if errors.Is(err, d.ErrOutOfOrder) || errors.Is(err, d.ErrRevisionReuse) || errors.Is(err, d.ErrConcurrentUpdate) {
					status, code, message = http.StatusConflict, "portfolio_projection_conflict", "Portfolio projection conflicts with the latest accepted observation; reload and retry"
				}
				httpx.WriteError(w, status, code, message)
				return
			}
			apihttp.WriteJSONResponse(w, http.StatusOK, struct {
				Snapshot d.Snapshot `json:"snapshot"`
				Changes  []d.Change `json:"changes"`
				Fresh    bool       `json:"fresh"`
			}{snapshot, changes, clock.Now().Before(snapshot.FreshUntil)})
		})).Methods(http.MethodPost)
	}}
}

func owner(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if _, err := workspaceaccess.RequestKey(r.Context(), r.Header); err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, "open your private workspace to read Portfolio planning facts")
			return
		}
		fn(w, r)
	}
}
