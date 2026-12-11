package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"web-console/internal/errorcontract"
	"web-console/internal/proxyresponse"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/platform-go/desktopowner"
	interactiveconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/interactive/interactive_v1connect"
)

func writeDesktopProxyFailure(w http.ResponseWriter, r *http.Request, operation, code string, connectCode connect.Code, cause error) {
	errorcontract.WriteConnectFailure(w, r, errorcontract.ConnectFailure{
		Operation: operation, Code: code, ConnectCode: connectCode, Cause: cause,
	})
}

func desktopDependencyCause(err error, fallback string) error {
	if err != nil {
		return err
	}
	return errors.New(fallback)
}

type desktopURLResolver func(context.Context) (string, error)

// desktopProxy keeps Device Control's Connect surface same-origin for the
// browser. It resolves the scenario on every request, forwards only the
// bounded typed body, and never exposes the upstream URL or node credentials
// to Web Console state.
type desktopProxy struct {
	resolve desktopURLResolver
	client  *http.Client
}

func newDesktopProxy(resolve desktopURLResolver) *desktopProxy {
	return &desktopProxy{resolve: resolve, client: &http.Client{Timeout: 45 * time.Second}}
}

type desktopTargetClientResolver func(context.Context) (*nodereach.Client, error)

// desktopTargetProxy is the browser-facing target route. It keeps Bridge
// credentials server-side and uses the Bridge target proxy to reach the
// selected node's Device Control service. The browser never receives a node
// URL or owner credential.
type desktopTargetProxy struct {
	resolve desktopTargetClientResolver
	client  *http.Client
}

type bridgeControlProxy struct {
	resolve desktopTargetClientResolver
	client  *http.Client
}

func newBridgeControlProxy(resolve desktopTargetClientResolver) *bridgeControlProxy {
	return &bridgeControlProxy{resolve: resolve, client: &http.Client{Timeout: 45 * time.Second}}
}

func (p *bridgeControlProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeDesktopProxyFailure(w, r, "desktop.bridge_control", "invalid_argument", connect.CodeInvalidArgument, errors.New("desktop requests require POST"))
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		writeDesktopProxyFailure(w, r, "desktop.bridge_control", "permission_denied", connect.CodePermissionDenied, errors.New("cross-site desktop request refused"))
		return
	}
	procedure := "/" + strings.TrimPrefix(r.URL.Path, "/api/v1/desktop-bridge/")
	switch procedure {
	case interactiveconnect.InteractiveDesktopServiceOpenChannelProcedure,
		interactiveconnect.InteractiveDesktopServiceSignalProcedure,
		interactiveconnect.InteractiveDesktopServiceCloseChannelProcedure:
	default:
		writeDesktopProxyFailure(w, r, "desktop.bridge_control", "endpoint_not_found", connect.CodeNotFound, errors.New("interactive desktop procedure is not supported"))
		return
	}
	if p == nil || p.resolve == nil {
		writeDesktopProxyFailure(w, r, "desktop.bridge_control", "dependency_unavailable", connect.CodeUnavailable, errors.New("Bridge resolver is unavailable"))
		return
	}
	bridge, err := p.resolve(r.Context())
	if err != nil || bridge == nil {
		writeDesktopProxyFailure(w, r, "desktop.bridge_control", "dependency_unavailable", connect.CodeUnavailable, desktopDependencyCause(err, "Bridge resolver returned no client"))
		return
	}
	bridgeURL, err := bridge.ResolveURL(r.Context())
	if err != nil {
		writeDesktopProxyFailure(w, r, "desktop.bridge_control", "dependency_unavailable", connect.CodeUnavailable, err)
		return
	}
	targetURL := strings.TrimRight(bridgeURL, "/") + procedure
	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, targetURL, io.LimitReader(r.Body, 128*1024))
	if err != nil {
		writeDesktopProxyFailure(w, r, "desktop.bridge_control", "invalid_argument", connect.CodeInvalidArgument, err)
		return
	}
	request.ContentLength = r.ContentLength
	request.Header.Set("Content-Type", r.Header.Get("Content-Type"))
	request.Header.Set("Accept", r.Header.Get("Accept"))
	request.Header.Set("X-Request-ID", r.Header.Get("X-Request-ID"))
	response, err := bridge.ConnectTransport(r.Context(), bridgeURL).Do(request)
	if err != nil {
		writeDesktopProxyFailure(w, r, "desktop.bridge_control", "dependency_unavailable", connect.CodeUnavailable, err)
		return
	}
	defer response.Body.Close()
	for key, values := range response.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	proxyresponse.CopyBody(w, r, response, "desktop.bridge_control", "target_provider_failed", 128<<10)
}

func newDesktopTargetProxy(resolve desktopTargetClientResolver) *desktopTargetProxy {
	return &desktopTargetProxy{resolve: resolve, client: &http.Client{Timeout: 45 * time.Second}}
}

func (p *desktopTargetProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeDesktopProxyFailure(w, r, "desktop.target", "invalid_argument", connect.CodeInvalidArgument, errors.New("desktop requests require POST"))
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		writeDesktopProxyFailure(w, r, "desktop.target", "permission_denied", connect.CodePermissionDenied, errors.New("cross-site desktop request refused"))
		return
	}
	if p == nil || p.resolve == nil {
		writeDesktopProxyFailure(w, r, "desktop.target", "dependency_unavailable", connect.CodeUnavailable, errors.New("Bridge resolver is unavailable"))
		return
	}
	nodeID := mux.Vars(r)["nodeID"]
	procedure := strings.TrimPrefix(r.URL.Path, "/api/v1/desktop/"+url.PathEscape(nodeID)+"/")
	service, method, ok := strings.Cut(procedure, "/")
	if strings.TrimSpace(nodeID) == "" || !ok || !desktopowner.AllowsRPC(desktopowner.Scenario, service, method, procedure, r.Method) {
		writeDesktopProxyFailure(w, r, "desktop.target", "invalid_argument", connect.CodeInvalidArgument, errors.New("desktop target or procedure is invalid"))
		return
	}
	bridge, err := p.resolve(r.Context())
	if err != nil || bridge == nil {
		writeDesktopProxyFailure(w, r, "desktop.target", "dependency_unavailable", connect.CodeUnavailable, desktopDependencyCause(err, "Bridge resolver returned no client"))
		return
	}
	bridgeURL, err := bridge.ResolveURL(r.Context())
	if err != nil {
		writeDesktopProxyFailure(w, r, "desktop.target", "dependency_unavailable", connect.CodeUnavailable, err)
		return
	}
	targetURL := strings.TrimRight(bridgeURL, "/") + "/api/v1/targets/" + url.PathEscape(nodeID) + "/scenarios/" + desktopowner.Scenario + "/" + strings.TrimPrefix(procedure, "/")
	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, targetURL, io.LimitReader(r.Body, 128*1024))
	if err != nil {
		writeDesktopProxyFailure(w, r, "desktop.target", "invalid_argument", connect.CodeInvalidArgument, err)
		return
	}
	request.ContentLength = r.ContentLength
	request.Header.Set("Content-Type", r.Header.Get("Content-Type"))
	request.Header.Set("Accept", r.Header.Get("Accept"))
	request.Header.Set("X-Request-ID", r.Header.Get("X-Request-ID"))
	response, err := bridge.ConnectTransport(r.Context(), bridgeURL).Do(request)
	if err != nil {
		writeDesktopProxyFailure(w, r, "desktop.target", "dependency_unavailable", connect.CodeUnavailable, err)
		return
	}
	defer response.Body.Close()
	for key, values := range response.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(response.StatusCode)
	proxyresponse.CopyBody(w, r, response, "desktop.target", "target_provider_failed", 128<<10)
}

func (p *desktopProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p == nil || p.resolve == nil {
		writeDesktopProxyFailure(w, r, "desktop.device_control", "dependency_unavailable", connect.CodeUnavailable, errors.New("device-control resolver is unavailable"))
		return
	}
	base, err := p.resolve(r.Context())
	if err != nil {
		writeDesktopProxyFailure(w, r, "desktop.device_control", "dependency_unavailable", connect.CodeUnavailable, err)
		return
	}
	baseURL, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || baseURL.Scheme == "" || baseURL.Host == "" {
		writeDesktopProxyFailure(w, r, "desktop.device_control", "dependency_unavailable", connect.CodeUnavailable, errors.New("device-control endpoint is invalid"))
		return
	}
	baseURL.Path = strings.TrimRight(baseURL.Path, "/") + r.URL.Path
	baseURL.RawQuery = r.URL.RawQuery
	request, err := http.NewRequestWithContext(r.Context(), r.Method, baseURL.String(), io.LimitReader(r.Body, 128*1024))
	if err != nil {
		writeDesktopProxyFailure(w, r, "desktop.device_control", "invalid_argument", connect.CodeInvalidArgument, err)
		return
	}
	request.ContentLength = r.ContentLength
	request.Header.Set("Content-Type", r.Header.Get("Content-Type"))
	request.Header.Set("X-Request-ID", r.Header.Get("X-Request-ID"))
	response, err := p.client.Do(request)
	if err != nil {
		writeDesktopProxyFailure(w, r, "desktop.device_control", "dependency_unavailable", connect.CodeUnavailable, err)
		return
	}
	defer response.Body.Close()
	for key, values := range response.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	proxyresponse.CopyBody(w, r, response, "desktop.device_control", "target_provider_failed", 128<<10)
}
