package catalog

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	repo "github.com/vrooli/repo-contract-go"
)

func Register(mux *http.ServeMux) func() {
	c, base, err := repo.LoadDefaultFromEnvOrCWD()
	if err != nil {
		mux.HandleFunc("/api/v1/catalog", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "Cannot locate repository", 503) })
		return func() {}
	}
	dir := filepath.Join(base, c.Layout().ScenarioDir)
	register(mux, dir)
	return startMonitor(mux, dir)
}

func register(mux *http.ServeMux, dir string) {
	server := catalogServer{dir: dir}
	mount := func(pattern string, h func(http.ResponseWriter, *http.Request, string, Policy)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Type", "application/json")
			s := r.PathValue("s")
			if s != "" {
				info, e := os.Lstat(filepath.Join(dir, s))
				if !repo.IsScenarioSlug(s) || e != nil || !info.IsDir() {
					http.NotFound(w, r)
					return
				}
			}
			p, e := LoadPolicy()
			if e != nil {
				http.Error(w, "Cannot read release settings", 500)
				return
			}
			h(w, r, s, p)
		})
	}
	mount("GET /api/v1/catalog", server.list)
	mount("GET /api/v1/catalog/{s}", server.detail)
	mount("GET /api/v1/catalog/{s}/{image}", server.image)
	mount("POST /api/v1/catalog/{s}/fix", server.fix)
}

type catalogServer struct{ dir string }

func (server catalogServer) list(w http.ResponseWriter, r *http.Request, s string, p Policy) {
	list, e := listApps(r.Context(), server.dir, p)
	if e != nil {
		http.Error(w, e.Error(), 500)
		return
	}
	json.NewEncoder(w).Encode(list)
}

func (server catalogServer) detail(w http.ResponseWriter, r *http.Request, s string, p Policy) {
	a, e := Inspect(s, filepath.Join(server.dir, s), p)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	json.NewEncoder(w).Encode(a)
}

func (server catalogServer) image(w http.ResponseWriter, r *http.Request, s string, p Policy) {
	root, e := os.OpenRoot(filepath.Join(server.dir, s))
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	a := App{Scenario: s, page: parsePage(root), Answers: map[string]Answer{}}
	a.inspectIcons(root)
	pic := map[string]asset{"icon": a.icon, "tab": a.tab}[r.PathValue("image")]
	if pic.mime == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", pic.mime)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox")
	w.Write(pic.data)
}

func (server catalogServer) fix(w http.ResponseWriter, r *http.Request, s string, p Policy) {
	var body struct {
		Rules []string
		Apply bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body) != nil {
		http.Error(w, "Expected fix request", 400)
		return
	}
	if body.Apply && r.Header.Get("X-Vrooli-Test-Mode") == "1" {
		http.Error(w, "Live writes disabled during routed tests", 403)
		return
	}
	target := filepath.Join(server.dir, s)
	app, e := Inspect(s, target, p)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	candidates, messages, e := Fix(app, target, body.Rules, body.Apply)
	if e != nil {
		http.Error(w, e.Error(), 409)
		return
	}
	if body.Apply {
		app, e = Inspect(s, target, p)
		if e != nil {
			http.Error(w, e.Error(), 500)
			return
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"app": app, "candidates": candidates, "messages": messages})
}
