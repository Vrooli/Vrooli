// Package connectmux mounts generated Connect handlers on Gorilla mux routers.
package connectmux

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"
)

// ServiceMount is one Connect service handler returned by generated code.
type ServiceMount struct {
	Path    string
	Handler http.Handler
}

// RegisterServices mounts Connect handlers onto router.
func RegisterServices(router *mux.Router, mounts ...ServiceMount) {
	if router == nil {
		return
	}
	for _, mount := range mounts {
		path := NormalizeServicePath(mount.Path)
		if path == "" || mount.Handler == nil {
			continue
		}
		router.PathPrefix(path).Handler(mount.Handler)
	}
}

// NormalizeServicePath normalizes a generated service path to a slash-terminated prefix.
func NormalizeServicePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return strings.TrimRight(path, "/") + "/"
}
