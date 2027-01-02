// Package verificationpages mounts the public storefront at the same origin as
// a loopback rehearsal. The ordinary UI serves the same files without any
// checkout authority. This adapter never forwards requests or serves a tree.
package verificationpages

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/gorilla/mux"
)

const route = "/services/website-verification/"

func RegisterRoutes(router *mux.Router, serviceDir string) error {
	root, err := filepath.Abs(serviceDir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(root); err != nil {
		return err
	}
	for _, path := range []string{
		"", "agents/", "agents/check.json", "agents/plugin.json", "agents/input.schema.json", "offer.json", "website.css", "page.js", "checkout.js",
		"sample/shop.html", "sample/website-verification.md", "sample/check.json", "sample/after/comparison.json",
		"sample/before/report.json", "sample/after/report.json", "sample/before/report.zip", "sample/after/report.zip",
		"sample/before/evidence/desktop.jpg", "sample/before/evidence/mobile.jpg",
		"sample/after/evidence/desktop.jpg", "sample/after/evidence/mobile.jpg",
	} {
		name := path
		if path == "" || path == "agents/" {
			name += "index.html"
		}
		router.HandleFunc(route+path, func(w http.ResponseWriter, r *http.Request) {
			file, err := os.OpenInRoot(root, name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer file.Close()
			info, err := file.Stat()
			if err != nil || !info.Mode().IsRegular() {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("X-Verification-Rehearsal", "sandbox")
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			http.ServeContent(w, r, name, info.ModTime(), file)
		}).Methods(http.MethodGet, http.MethodHead)
	}
	return nil
}
