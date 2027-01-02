package access

import (
	"net/http"
	"os"
	"strings"

	"github.com/vrooli/api-core/authn"
)

// Workspace protects both the new desk and the older APIs that can read or
// change its source material. Training, settings and compute enforce their
// own capabilities. The health probe and sign-in door stay accessible.
func Workspace(next http.Handler) http.Handler {
	cfg, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err == nil {
		cfg = cfg.WithOwnerSignIn("prose-studio")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if !strings.HasPrefix(path, "/vrooli.prose_studio.v1.") {
			domain, _, _ := strings.Cut(strings.TrimPrefix(path, "/api/v1/"), "/")
			switch domain {
			case "studio", "jobs", "review", "formats", "inspection", "prose":
			default:
				next.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		scope := "prose-studio:read"
		if r.Method != http.MethodGet {
			scope = "prose-studio:write"
		}
		if err != nil || !Permitted(cfg, r, scope) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"permission_denied","message":"Open Prose Studio on this computer or sign in as the installation owner."}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}
