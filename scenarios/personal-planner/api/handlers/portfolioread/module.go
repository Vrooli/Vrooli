// Package portfolioread accepts a versioned read projection from the independent
// Portfolio producer and stores it only in the selected private Planner workspace.
package portfolioread

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/httpx"
	"personal-planner/internal/module"
	d "personal-planner/internal/portfolioread"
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
	return r.run(ctx, "portfolio-projection", "--line", line)
}

func (r ExecReader) ReadSchedule(ctx context.Context) ([]byte, error) {
	if len(r) == 0 {
		return nil, errors.New("Portfolio reader is not configured")
	}
	return r.run(ctx, "portfolio-schedule-projection")
}

// maxProjectionBytes bounds one Portfolio read.
const maxProjectionBytes = 1 << 20

// run invokes one read verb. A failure keeps a sanitized tail of Portfolio's
// stderr so the saved "unavailable" reason says why the read failed.
func (r ExecReader) run(ctx context.Context, verb ...string) ([]byte, error) {
	args := append(append([]string{}, r[1:]...), verb...)
	cmd := exec.CommandContext(ctx, r[0], args...)
	var stderr bytes.Buffer
	cmd.Stderr = &limitedTail{buf: &stderr, max: 8 << 10}
	stdout, err := cmd.Output()
	if err != nil {
		if tail := StderrTail(stderr.String()); tail != "" {
			return nil, fmt.Errorf("Portfolio %s failed: %w: %s", verb[0], err, tail)
		}
		return nil, fmt.Errorf("Portfolio %s failed: %w", verb[0], err)
	}
	if len(stdout) > maxProjectionBytes {
		return nil, fmt.Errorf("Portfolio %s output exceeds the 1 MiB limit", verb[0])
	}
	return stdout, nil
}

// limitedTail keeps only the last max bytes written to it.
type limitedTail struct {
	buf *bytes.Buffer
	max int
}

func (t *limitedTail) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if over := t.buf.Len() - t.max; over > 0 {
		t.buf.Next(over)
	}
	return len(p), nil
}

var (
	stderrSecret = regexp.MustCompile(`(?i)\b(token|secret|password|passwd|api[_-]?key|authorization|bearer)\b(["']?\s*[:=]\s*|\s+)\S+`)
	stderrHome   = regexp.MustCompile(`/home/[^/\s]+|/Users/[^/\s]+|/root\b`)
	stderrSpace  = regexp.MustCompile(`\s+`)
)

// stderrTailLines and stderrTailRunes bound the diagnostic Planner keeps.
const (
	stderrTailLines = 3
	stderrTailRunes = 400
)

// StderrTail is the last few non-empty stderr lines with control characters
// removed, home directories shortened to "~" and credential-like values
// redacted, bounded to stderrTailRunes.
func StderrTail(stderr string) string {
	var lines []string
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f {
				return ' '
			}
			return r
		}, line)
		if line = strings.TrimSpace(stderrSpace.ReplaceAllString(line, " ")); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > stderrTailLines {
		lines = lines[len(lines)-stderrTailLines:]
	}
	tail := strings.Join(lines, " | ")
	tail = stderrSecret.ReplaceAllString(tail, "$1=[redacted]")
	tail = stderrHome.ReplaceAllString(tail, "~")
	if runes := []rune(tail); len(runes) > stderrTailRunes {
		tail = "…" + string(runes[len(runes)-stderrTailRunes:])
	}
	return tail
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
		view, err := d.ObserveSchedule(req.Context(), db, clock.Now(), data, readErr)
		if err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not persist the Portfolio schedule observation")
			return
		}
		apihttp.WriteJSONResponse(w, http.StatusOK, view)
	}
}

func restException(request, response module.RESTPayload) *module.RESTException {
	return module.NewRESTException(
		module.RESTReasonThirdPartyShape,
		"Versioned read-only Portfolio projection imported into the owner's private Planner workspace.",
		request, response, module.ErrorEnvelopePayload(),
	)
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "portfolio_read_schedule", Method: http.MethodGet, Path: ScheduleRoot, Summary: "Read Planner's saved Portfolio schedule observation and last-good copy", Category: "portfolio-read", RESTException: restException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portfolio_read_schedule_refresh", Method: http.MethodPost, Path: ScheduleRefreshRoot, Summary: "Refresh and save the versioned Portfolio schedule observation", Category: "portfolio-read", RESTException: restException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portfolio_read_current", Method: http.MethodGet, Path: Root, Summary: "Read the latest Portfolio observation and local acceptance state", Category: "portfolio-read", RESTException: restException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portfolio_read_refresh", Method: http.MethodPost, Path: Root, Summary: "Reconcile a complete versioned Portfolio projection into this private workspace", Category: "portfolio-read", RESTException: restException(module.ManualJSONPayload(), module.ManualJSONPayload())},
	{ID: "portfolio_read_refresh_source", Method: http.MethodPost, Path: RefreshRoot + "{line}", Summary: "Read the independent Portfolio CLI and reconcile its versioned projection", Category: "portfolio-read", RESTException: restException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portfolio_read_set_acceptance", Method: http.MethodPost, Path: Root + "/{ref}/acceptance", Summary: "Accept or undo a local planning baseline for a Portfolio item", Category: "portfolio-read", RESTException: restException(module.ManualJSONPayload(), module.ManualJSONPayload())},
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
