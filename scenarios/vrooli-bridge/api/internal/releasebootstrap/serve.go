// Package releasebootstrap serves a control plane's own release media and the
// machine-side bootstrap scripts over the public Bridge edge.
//
// A joining machine downloads these bytes before it has any credential, so the
// route sits outside owner authentication, exactly like a published release
// host. Trust still comes from the signed manifest the installer verifies; this
// package only decides which local files may be read and never fabricates one.
package releasebootstrap

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// PublicPath is the base a self-hosted controller advertises as its release
// and install-script origin. The canonical join command points at
// "<endpoint>/public/bridge/release/<version>" and
// ".../<version>/install".
const PublicPath = "/public/bridge/release/"

// ResolveDir returns the directory a controller serves its own release from. It
// is set explicitly with VROOLI_MANAGED_RELEASE_FILES (an absolute directory);
// with no such directory configured a controller serves no release and callers
// fall back to the default install base.
func ResolveDir() (string, bool) {
	dir := strings.TrimSpace(os.Getenv("VROOLI_MANAGED_RELEASE_FILES"))
	if !filepath.IsAbs(dir) {
		return "", false
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", false
	}
	return filepath.Clean(dir), true
}

// ReleaseVersion reads the version a staged release declares, so Bridge names
// the served release without a second environment variable.
func ReleaseVersion(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, "release-info.json"))
	if err != nil {
		return ""
	}
	var info struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &info) != nil {
		return ""
	}
	return strings.TrimSpace(info.Version)
}

// ReleaseBase is the public release base a joining machine fetches from for the
// staged release in dir, or "" when there is no usable stage.
func ReleaseBase(endpoint string) string {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return ""
	}
	dir, ok := ResolveDir()
	if !ok {
		return ""
	}
	version := ReleaseVersion(dir)
	if version == "" {
		return ""
	}
	return strings.TrimRight(endpoint, "/") + strings.TrimRight(PublicPath, "/") + "/" + url.PathEscape(version)
}

// Mount registers the release-media handler on mux when dir is a safe absolute
// directory. It reports whether the route was installed.
func Mount(mux *http.ServeMux, dir string) bool {
	clean := strings.TrimSpace(dir)
	if clean == "" || !filepath.IsAbs(clean) {
		return false
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		return false
	}
	mux.Handle(PublicPath, Handler(clean))
	return true
}

// Handler serves the last path segment of a request from a single flat
// directory. The version and "install" segments that make up the canonical
// release/install base are accepted and ignored, so one staged directory backs
// both "<version>/<asset>" and "<version>/install/<script>". Only regular,
// non-linked files are served; nothing else in the directory is reachable.
func Handler(dir string) http.Handler {
	root := filepath.Clean(dir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name, ok := assetName(r.URL.Path)
		if !ok {
			http.NotFound(w, r)
			return
		}
		path := filepath.Join(root, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		if contentType := assetContentType(name); contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		http.ServeFile(w, r, path)
	})
}

// assetName resolves the single safe file name addressed by a public path. The
// leading PublicPath, any version segment, and an optional "install" segment
// are dropped; a name with a separator, an empty/relative segment or a
// backslash is refused so no request can walk the directory.
func assetName(requestPath string) (string, bool) {
	rest := strings.TrimPrefix(requestPath, PublicPath)
	segments := strings.Split(strings.Trim(rest, "/"), "/")
	if len(segments) == 0 {
		return "", false
	}
	name := segments[len(segments)-1]
	if name == "" || name == "." || name == ".." ||
		strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return "", false
	}
	return name, true
}

func assetContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ps1", ".sh", ".txt", ".pub":
		return "text/plain; charset=utf-8"
	case ".json":
		return "application/json"
	default:
		if media := mime.TypeByExtension(filepath.Ext(name)); media != "" {
			return media
		}
		return "application/octet-stream"
	}
}
