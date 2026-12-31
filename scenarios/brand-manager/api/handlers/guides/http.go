// Package guides serves the editor's snapshot API and read-only guide pages.
package guides

import (
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"net/http"

	"brand-manager/internal/guides"
	"brand-manager/internal/httpx"
)

type handler struct{ shares guides.Shares }

func Register(mux *http.ServeMux, shares guides.Shares) {
	h := handler{shares}
	mux.HandleFunc("POST /api/v1/guides", h.create)
	mux.HandleFunc("GET /api/v1/guides/{id}", h.show)
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Vrooli-Test-Mode") == "1" {
		httpx.WriteError(w, 403, "writes_disabled", "Live links are unavailable in routed tests.")
		return
	}
	var g guides.Snapshot
	if err := httpx.ReadJSON(w, r, 8<<20, &g); err != nil {
		httpx.WriteInputError(w, err, "Send one guide with text and an optional PNG.", "Reduce the guide to 8 MiB or less.")
		return
	}
	id, err := h.shares.Save(g)
	switch {
	case errors.Is(err, guides.ErrMissingText), errors.Is(err, guides.ErrInvalidIcon):
		httpx.WriteError(w, 400, "invalid_guide", err.Error())
	case err != nil:
		httpx.WriteError(w, 500, "guide_storage", "Could not save this guide. Check library storage.")
	default:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
	}
}

func (h handler) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'; sandbox")
	g, err := h.shares.Load(r.PathValue("id"))
	if errors.Is(err, fs.ErrNotExist) {
		http.Error(w, "This guide is missing or expired. Ask for a new link.", 404)
		return
	}
	if err != nil {
		http.Error(w, "This guide is unavailable. Try again or ask for a new link.", 503)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = guideView.Execute(w, g)
}

var guideView = template.Must(template.New("guide").Funcs(template.FuncMap{"logo": func(src string) template.URL { return template.URL(src) }}).Parse(`<!doctype html><html lang="en"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Title}} · Brand guide</title>
<style>body{max-width:44rem;margin:4rem auto;padding:0 1.4rem;color:#181918;font:16px/1.55 system-ui;border-top:5px solid #d32a19}header{display:flex;align-items:center;gap:1.5rem;padding:1.4rem 0;border-bottom:1px solid #ccc}pre{white-space:pre-wrap;overflow-wrap:anywhere;font:inherit}</style>
<header>{{if .Icon}}<img width="88" height="88" alt="" src="{{logo .Icon}}">{{end}}<h1>{{.Title}}</h1></header><pre>{{.Text}}</pre></html>`))
