package studio

import (
	"net/http"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/storage"
)

func (s *Studio) Handler() http.Handler {
	rootMux := http.NewServeMux()
	routing := devrouting.NewService(s.db, s.roots)
	devrouting.RegisterWithFileRootsService(rootMux, s.db, s.roots, routing)
	live := s.routes()
	rootMux.Handle("/", routing.PinnedTestModeMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if !database.IsTestMode(ctx) {
			live.ServeHTTP(w, r)
			return
		}
		dir, err := s.roots.Pick(ctx, storage.ClassData)
		if err != nil || dir == "" || dir == s.dataDir {
			http.Error(w, "test storage unavailable", 503)
			return
		}
		// Bind all file consumers, including capture workers, to this request's pinned root.
		scoped := &Studio{db: s.db, roots: s.roots, dataDir: dir}
		scoped.capture = newCaptureService(scoped)
		scoped.routes().ServeHTTP(w, r)
	})))
	return rootMux
}
