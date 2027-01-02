package bundleruntime

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"time"

	"github.com/vrooli/api-core/server"
)

// Require both sides of the private transport contract before serving one
// byte. A healthy port without ingress protection is a failed launch.
func checkAppIngress(ctx context.Context, exited <-chan struct{}, tr http.RoundTripper, endpoint, health, proof string) error {
	client := http.Client{Transport: tr, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	status := func(token string) (int, error) {
		target := url.URL{Scheme: "http", Host: endpoint, Path: health}
		r, err := http.NewRequestWithContext(ctx, "GET", target.String(), nil)
		if err != nil {
			return 0, err
		}
		if token != "" {
			r.Header.Set(server.DesktopAppTokenHeader, token)
		}
		resp, err := client.Do(r)
		if err != nil {
			return 0, err
		}
		resp.Body.Close()
		return resp.StatusCode, nil
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		code, err := status("")
		if err == nil {
			if code != http.StatusUnauthorized {
				return errors.New("application does not require private desktop ingress")
			}
			code, err = status(proof)
			if err == nil && code == http.StatusOK {
				return nil
			}
			if err == nil && code != http.StatusServiceUnavailable {
				return errors.New("application refused private desktop readiness check")
			}
		}
		select {
		case <-exited:
			return errors.New("application stopped before it became ready")
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// Use a different proof for each instance. A stale private window cannot
// address the next app, even if the OS recycles its UI listener port.
func appRendererProof(key []byte, app, instance string, port int) *rendererProof {
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "installed-app\n%s\n%s", app, instance)
	return &rendererProof{key: mac.Sum(nil), port: strconv.Itoa(port), used: map[string]time.Time{}}
}

func (s *Supervisor) installedUI(key []byte, app, instance string, port int, root string, transport http.RoundTripper, endpoint, token string) http.Handler {
	authority := appRendererProof(key, app, instance, port)
	target := &url.URL{Scheme: "http", Host: endpoint}
	proxy := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			p.Out.Header.Del(rendererProofHeader)
			p.Out.Header.Del("Cookie")
			p.Out.Header.Set("Origin", target.String())
			p.Out.Header.Set(server.DesktopAppTokenHeader, token)
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Del("Set-Cookie")
			response.Header.Del(server.DesktopAppTokenHeader)
			response.Header.Del(rendererProofHeader)
			response.Header.Set("Cache-Control", "no-store")
			return nil
		},
	}
	content := desktopUIHandler(root, "", proxy, nil)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; object-src 'none'; frame-ancestors 'none'; frame-src 'none'; base-uri 'self'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if !s.personalAppsEnabled() || len(r.Header.Values(server.DesktopAppTokenHeader)) != 0 || !authority.accepts(r, time.Now()) {
			http.Error(w, "This application requires its private desktop window.", http.StatusForbidden)
			return
		}
		content.ServeHTTP(w, r)
	})
}
