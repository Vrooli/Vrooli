package ideas

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Shares contain only the exported guide. No drafts, history or internal
// paths are reachable from the snapshot URL. Normal tunnel rules still apply.
type guide struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	Icon  string `json:"icon"`
}

var shareID = regexp.MustCompile(`^[A-Z2-7]{26}$`)

const lifetime = 30 * 24 * time.Hour

type guideHandler struct {
	root func() (string, error)
}

func registerGuides(mux *http.ServeMux, root func() (string, error)) {
	h := guideHandler{root: root}
	mux.HandleFunc("POST /api/v1/guides", h.create)
	mux.HandleFunc("GET /api/v1/guides/{id}", h.show)
}

func (h guideHandler) create(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Vrooli-Test-Mode") == "1" {
		http.Error(w, "Live links unavailable in routed tests", 403)
		return
	}
	var g guide
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&g) != nil || strings.TrimSpace(g.Text) == "" {
		http.Error(w, "Include guide text", 400)
		return
	}
	if g.Icon != "" {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(g.Icon, "data:image/png;base64,"))
		if err != nil || http.DetectContentType(raw) != "image/png" {
			http.Error(w, "Expected a PNG", 400)
			return
		}
		g.Icon = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
	}
	dir, err := h.root()
	if err != nil {
		http.Error(w, "Guide storage unavailable", 500)
		return
	}
	dir = filepath.Join(dir, "shares")
	if err = os.MkdirAll(dir, 0700); err != nil {
		http.Error(w, "Guide storage unavailable", 500)
		return
	}
	expireGuides(dir)
	id := rand.Text()
	body, _ := json.Marshal(g)
	if err = os.WriteFile(filepath.Join(dir, id), body, 0600); err != nil {
		http.Error(w, "Failed to save guide", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]string{"id": id})
}

// Expire dormant shares without a background service.
func expireGuides(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if !shareID.MatchString(entry.Name()) {
			continue
		}
		if info, e := entry.Info(); e == nil && time.Since(info.ModTime()) >= lifetime {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

func (h guideHandler) show(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	dir, err := h.root()
	if err != nil || !shareID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(dir, "shares", id)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || time.Since(info.ModTime()) >= lifetime {
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(path)
	var g guide
	if err != nil || json.Unmarshal(data, &g) != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'; sandbox")
	guideView.Execute(w, g)

}

var guideView = template.Must(template.New("guide").Funcs(template.FuncMap{"logo": func(src string) template.URL { return template.URL(src) }}).Parse(`<!doctype html><html lang="en"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Title}} · Brand guide</title>
<style>body{max-width:44rem;margin:4rem auto;padding:0 1.4rem;color:#181918;font:16px/1.55 system-ui;border-top:5px solid #d32a19}header{display:flex;align-items:center;gap:1.5rem;padding:1.4rem 0;border-bottom:1px solid #ccc}pre{white-space:pre-wrap;overflow-wrap:anywhere;font:inherit}</style>
<header>{{if .Icon}}<img width="88" height="88" alt="" src="{{logo .Icon}}">{{end}}<h1>{{.Title}}</h1></header><pre>{{.Text}}</pre></html>`))
