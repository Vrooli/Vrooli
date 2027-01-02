package catalog

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"brand-manager/internal/appfiles"
	"brand-manager/internal/httpx"

	repo "github.com/vrooli/repo-contract-go"
)

func Register(mux *http.ServeMux) func() {
	c, base, err := repo.LoadDefaultFromEnvOrCWD()
	if err != nil {
		for _, pattern := range []string{"/api/v1/catalog", "/api/v1/catalog/", "/api/v1/checks/latest"} {
			mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
				httpx.WriteError(w, 503, "catalog_unavailable", "Cannot locate the scenario repository.")
			})
		}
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
					httpx.WriteError(w, 404, "app_not_found", "App not found in the catalog.")
					return
				}
			}
			p, e := LoadPolicy()
			if e != nil {
				httpx.WriteError(w, 500, "release_settings_unavailable", "Cannot read release settings.")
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
		httpx.WriteError(w, 500, "catalog_unavailable", "Cannot list scenarios. Check repository access.")
		return
	}
	json.NewEncoder(w).Encode(list)
}

func (server catalogServer) detail(w http.ResponseWriter, r *http.Request, s string, p Policy) {
	a, e := Inspect(s, filepath.Join(server.dir, s), p)
	if e != nil {
		httpx.WriteError(w, 500, "inspection_failed", InspectionMessage(e))
		return
	}
	json.NewEncoder(w).Encode(a)
}

func (server catalogServer) image(w http.ResponseWriter, r *http.Request, s string, p Policy) {
	root, e := os.OpenRoot(filepath.Join(server.dir, s))
	if e != nil {
		httpx.WriteError(w, 500, "image_unavailable", "Cannot read the app folder.")
		return
	}
	defer root.Close()
	pic := catalogImage(root, s, r.PathValue("image"))
	if pic.mime == "" {
		httpx.WriteError(w, 404, "image_not_found", "App image not found.")
		return
	}
	w.Header().Set("Content-Type", pic.mime)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox")
	w.Write(pic.data)
}

func catalogImage(root *os.Root, scenario, kind string) asset {
	p := parsePage(root)
	if kind == "share" {
		if externalImage(p.content("og:image")) {
			return asset{}
		}
		_, pic := p.shareImage(root)
		return pic
	}
	a := App{Scenario: scenario, page: p, Answers: map[string]Answer{}}
	a.inspectIcons(root)
	return map[string]asset{"icon": a.icon, "tab": a.tab, "tab-light": a.tabLight, "tab-dark": a.tabDark}[kind]
}

type fixRequest struct {
	Rules    []string
	Apply    bool
	Revision string
}

func readFix(w http.ResponseWriter, r *http.Request) (*fixRequest, bool) {
	body := &fixRequest{}
	if err := httpx.ReadStrictJSON(w, r, 8192, body); err != nil {
		httpx.WriteInputError(w, err, "Send one JSON object with rules and apply.", "Reduce the repair request to 8 KiB or less.")
		return nil, false
	}
	if err := ValidateRules(body.Rules); err != nil {
		httpx.WriteError(w, 400, "unknown_rule", err.Error())
		return nil, false
	}
	if body.Apply && r.Header.Get("X-Vrooli-Test-Mode") == "1" {
		httpx.WriteError(w, 403, "writes_disabled", "Live writes disabled during routed tests.")
		return nil, false
	}
	return body, true
}

func (server catalogServer) fix(w http.ResponseWriter, r *http.Request, s string, p Policy) {
	body, ok := readFix(w, r)
	if !ok {
		return
	}
	target := filepath.Join(server.dir, s)
	app, e := Inspect(s, target, p)
	if e != nil {
		httpx.WriteError(w, 500, "inspection_failed", InspectionMessage(e))
		return
	}
	candidates, messages, e := app.Fix(target, body.Rules, body.Apply, body.Revision)
	if e != nil {
		writeFixError(w, e)
		return
	}
	result := map[string]any{"candidates": candidates, "messages": messages}
	if body.Apply {
		app, e = Inspect(s, target, p)
		if e != nil {
			httpx.WriteError(w, 500, "verification_failed", "Changes were processed, but checks could not run. Refresh before applying again.")
			return
		}
	} else {
		result["revision"] = Revision(candidates)
	}
	result["app"] = app
	json.NewEncoder(w).Encode(result)
}

func writeFixError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, appfiles.ErrRollback):
		httpx.WriteError(w, 500, "rollback_failed", "Some files could not be restored. Inspect the app before trying again.")
	case errors.Is(err, ErrChanged):
		httpx.WriteError(w, 409, "preview_changed", ErrChanged.Error())
	case errors.Is(err, appfiles.ErrInvalidTarget):
		httpx.WriteError(w, 409, "unsafe_target", "Check that the page and manifest are regular files.")
	default:
		httpx.WriteError(w, 500, "fix_failed", "Unable to update metadata. Check the app files and folder permissions.")
	}
}
