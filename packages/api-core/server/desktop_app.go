package server

import (
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/api-core/parentlifetime"
)

// The supervisor issues a different proof to each app. It authenticates this
// one hop, never a person or their rights in the scenario.
const (
	DesktopAppTokenFile   = "VROOLI_DESKTOP_APP_TOKEN_FILE"
	DesktopAppTokenHeader = "X-Vrooli-Desktop-App-Token"
)

func desktopProof(cfg Config) (func(http.Handler) http.Handler, error) {
	file := cfg.getenv(DesktopAppTokenFile)
	if file == "" {
		return nil, nil
	}
	if cfg.StartServer != nil || cfg.LocalOwnerSocket != "" || !net.ParseIP(cfg.BindAddress).IsLoopback() {
		return nil, errors.New("private desktop apps require one loopback HTTP listener")
	}
	invalid := errors.New("private desktop app proof is unavailable")
	info, err := os.Lstat(file)
	if !filepath.IsAbs(file) || err != nil || !info.Mode().IsRegular() || info.Size() > 512 || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, invalid
	}
	raw, err := os.ReadFile(file)
	proof := strings.TrimSpace(string(raw))
	if err != nil || len(proof) < 24 || len(proof) > 512 || strings.IndexFunc(proof, func(r rune) bool { return r <= ' ' || r > '~' || r == ',' }) >= 0 {
		return nil, invalid
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			presented := r.Header.Values(DesktopAppTokenHeader)
			r.Header.Del(DesktopAppTokenHeader)
			// Guard logging, CORS, events, readiness and application routes.
			if len(presented) != 1 || subtle.ConstantTimeCompare([]byte(presented[0]), []byte(proof)) != 1 {
				http.Error(w, "desktop app proof required", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}

func desktopLifetime(cfg Config, protected bool, input *os.File) (<-chan struct{}, error) {
	if !protected {
		return nil, nil
	}
	return parentlifetime.Watch(cfg.getenv(parentlifetime.Env), input)
}
