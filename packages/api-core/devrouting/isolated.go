package devrouting

import (
	"database/sql"
	"net/http"
	"sync"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

// Workspace contains only the disposable resources of a development lease.
// Database is nil for a file-only or browser-only application. DataDir is
// empty on installation, unique to this generation and removed on clear.
type Workspace struct {
	Database *sql.DB
	DataDir  string
}

// WithIsolatedRoutes is for applications whose primary graph includes
// capabilities that cannot safely run in tests (e.g. paid model inference
// or host process control). Build a separate graph from the leased storage.
// An unmounted operation never falls through to the ordinary application.
// The factory must be side-effect free and start no background processes.
// Applications using the same handlers with routed repositories should use
// RegisterWithFileRootsService and PinnedTestModeMiddleware directly.
func WithIsolatedRoutes(primary http.Handler, db *database.RoutedDB, build func(Workspace) http.Handler) http.Handler {
	if !enabled() {
		return apihttp.TestModeMiddleware(primary)
	}
	// No primary roots or configuration are exposed to the isolated graph.
	roots := filerouting.New(storage.Paths{})
	mux := http.NewServeMux()
	var service *Service
	if db == nil {
		RegisterFileRoots(mux, roots)
	} else {
		service = NewService(db, roots)
		RegisterWithFileRootsService(mux, db, roots, service)
	}
	var mu sync.Mutex
	var current Workspace
	var isolated http.Handler
	handler := func(r *http.Request) (http.Handler, *http.Request) {
		ctx := r.Context()
		lease := database.TestLeaseID(ctx)
		if lease == "" {
			return nil, r
		}
		var active Workspace
		var err error
		if service != nil {
			ctx, err = service.pinRequestContext(ctx)
			if err == nil {
				active.Database, err = db.PoolForContext(ctx)
			}
		} else {
			ctx, err = roots.PinTestRoots(ctx, lease)
		}
		if err != nil {
			return nil, r
		}
		mu.Lock()
		defer mu.Unlock()
		active.DataDir, err = roots.PickRequired(ctx, storage.ClassData)
		if err != nil || active.DataDir == "" {
			return nil, r
		}
		if current != active {
			isolated, current = build(active), active
		}
		return isolated, r.WithContext(ctx)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !database.IsTestMode(r.Context()) {
			primary.ServeHTTP(w, r)
			return
		}
		h, request := handler(r)
		if h == nil {
			http.Error(w, "test routing lease unavailable", http.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, request)
	})
	return apihttp.TestModeMiddleware(mux)
}
