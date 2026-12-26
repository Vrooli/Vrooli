package apihttp

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

// NewFixedWebSocketProxy relays an origin-checked upgrade to a server-owned
// endpoint. The browser's query, identity and credential headers stay at the
// consumer boundary.
func NewFixedWebSocketProxy(resolve func() (string, error), upstreamPath string, sameOrigin func(*http.Request) bool) http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			for key := range request.Out.Header {
				switch key {
				case "Connection", "Upgrade", "Sec-Websocket-Key", "Sec-Websocket-Version":
				default:
					request.Out.Header.Del(key)
				}
			}
			// net/http suppresses its default user agent when given a blank value.
			request.Out.Header.Set("User-Agent", "")
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Del("Set-Cookie")
			return nil
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			http.Error(w, "WebSocket upgrade required", http.StatusBadRequest)
			return
		}
		if sameOrigin == nil || !sameOrigin(r) {
			http.Error(w, "WebSocket origin denied", http.StatusForbidden)
			return
		}
		if resolve == nil {
			http.Error(w, "WebSocket upstream unavailable", http.StatusServiceUnavailable)
			return
		}
		base, err := resolve()
		if err != nil {
			http.Error(w, "WebSocket upstream unavailable", http.StatusServiceUnavailable)
			return
		}
		target, err := url.Parse(base)
		if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" || target.User != nil {
			http.Error(w, "WebSocket upstream unavailable", http.StatusServiceUnavailable)
			return
		}
		out := r.Clone(r.Context())
		out.URL = &url.URL{Scheme: target.Scheme, Host: target.Host, Path: strings.TrimRight(target.Path, "/") + upstreamPath}
		out.Host = target.Host
		proxy.ServeHTTP(w, out)
	})
}
