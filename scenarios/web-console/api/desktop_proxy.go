package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/vrooli/api-core/discovery"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	companionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion/companionv1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"web-console/internal/errorcontract"
	"web-console/internal/proxyresponse"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/workspaceipc"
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

const desktopServicePath = "/" + desktopowner.Service + "/"

// Only Web Console's verified human gateway can call the local desktop API.
// The owner validates each session reference and controller epoch separately.
type desktopProxy struct {
	client *http.Client
}

func newDesktopProxy() *desktopProxy {
	return &desktopProxy{client: workspaceipc.NewClient("device-control", 45*time.Second)}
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
	sockets *webSocketQuiescer
}

func newBridgeControlProxy(resolve desktopTargetClientResolver) *bridgeControlProxy {
	return &bridgeControlProxy{resolve: resolve}
}

// The Bridge client supplies its own owner credential. Never let an agent,
// fail-open page or unrelated website borrow that authority.
func desktopPrincipal(r *http.Request, read bool) bool {
	actor, err := authn.RequireIndependentHuman(r.Context())
	if err != nil || !validPaneHuman(actor) || r.URL.RawQuery != "" || r.URL.RawPath != "" || r.URL.ForceQuery {
		return false
	}
	scope := "web-console:write"
	if read {
		scope = "web-console:read"
	}
	if _, err := authn.RequireCapability(r.Context(), scope); err != nil {
		return false
	}
	return true
}

func desktopOperator(r *http.Request, read bool) bool {
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" || !desktopPrincipal(r, read) {
		return false
	}
	if r.Method == http.MethodGet {
		return read
	}
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && kind == "application/json"
}

// Only the node and the owner's decision cross the browser boundary.
// Artifact delivery and arbitrary filesystem paths have no web route.
func desktopCompanionBody(r *http.Request, proc string) error {
	var input struct {
		Node      string `json:"nodeId"`
		Confirmed bool   `json:"confirmed"`
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1025))
	decoder.DisallowUnknownFields()
	if r.ContentLength > 1024 || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || len(input.Node) > 256 || strings.TrimSpace(input.Node) == "" || input.Node != strings.TrimSpace(input.Node) || strings.ContainsAny(input.Node, "/\\?#") {
		return errors.New("a linked Bridge node is required")
	}
	var msg proto.Message
	switch proc {
	case companionconnect.CompanionServiceInspectProcedure:
		msg = &companionv1.InspectRequest{NodeId: input.Node}
	case companionconnect.CompanionServiceInstallProcedure:
		if !input.Confirmed {
			return errors.New("starting desktop sharing requires confirmation")
		}
		msg = &companionv1.InstallRequest{NodeId: input.Node, DisplayId: "main"}
	case companionconnect.CompanionServiceRevokeProcedure:
		if !input.Confirmed {
			return errors.New("stopping desktop sharing requires confirmation")
		}
		msg = &companionv1.RevokeRequest{NodeId: input.Node, Reason: "owner_requested"}
	default:
		return errors.New("unsupported desktop operation")
	}
	data, err := protojson.Marshal(msg)
	if err != nil {
		return err
	}
	r.Body = io.NopCloser(bytes.NewReader(data))
	r.ContentLength = int64(len(data))
	return nil
}
func (p *bridgeControlProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == macLoginPath || r.URL.Path == macLoginPath+"/stream" {
		p.macLogin(w, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/v1/desktop-bridge/parent" {
		if !desktopOperator(r, true) {
			http.Error(w, "workspace unavailable", http.StatusForbidden)
			return
		}
		port, err := discovery.DefaultResolver().ResolveScenarioPort(r.Context(), "device-control", discovery.UIPortKey)
		if err != nil || port <= 0 {
			http.Error(w, "Device Control unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"origin": discovery.BrowserURLForHost(discovery.ExternalHost(r), "device-control", port)})
		return
	}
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
	case companionconnect.CompanionServiceInstallProcedure,
		companionconnect.CompanionServiceInspectProcedure,
		companionconnect.CompanionServiceRevokeProcedure:
	case interactiveconnect.InteractiveDesktopServiceOpenChannelProcedure,
		interactiveconnect.InteractiveDesktopServiceSignalProcedure,
		interactiveconnect.InteractiveDesktopServiceCloseChannelProcedure:
	default:
		writeDesktopProxyFailure(w, r, "desktop.bridge_control", "endpoint_not_found", connect.CodeNotFound, errors.New("interactive desktop procedure is not supported"))
		return
	}
	if !desktopOperator(r, procedure == companionconnect.CompanionServiceInspectProcedure) {
		writeDesktopProxyFailure(w, r, "desktop.bridge_control", "permission_denied", connect.CodePermissionDenied, errors.New("a verified human workspace is required"))
		return
	}
	if strings.HasPrefix(procedure, "/"+companionconnect.CompanionServiceName+"/") {
		if err := desktopCompanionBody(r, procedure); err != nil {
			writeDesktopProxyFailure(w, r, "desktop.bridge_control", "invalid_argument", connect.CodeInvalidArgument, err)
			return
		}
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
	w.Header().Set("Content-Type", response.Header.Get("Content-Type"))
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
	if !desktopOperator(r, method == "GetReadiness" || method == "ReadFrame") {
		writeDesktopProxyFailure(w, r, "desktop.target", "permission_denied", connect.CodePermissionDenied, errors.New("a verified human workspace is required"))
		return
	}
	if nodeID == "." || nodeID == ".." || strings.TrimSpace(nodeID) == "" || !ok || !desktopowner.AllowsRPC(desktopowner.Scenario, service, method, procedure, r.Method) {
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
	w.Header().Set("Content-Type", response.Header.Get("Content-Type"))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(response.StatusCode)
	proxyresponse.CopyBody(w, r, response, "desktop.target", "target_provider_failed", 128<<10)
}

func (p *desktopProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	const operation = "desktop.device_control"
	const maxBody = 128 << 10
	w.Header().Set("Cache-Control", "no-store")
	method, localPath := strings.CutPrefix(r.URL.Path, desktopServicePath)
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if !localPath || r.Method != http.MethodPost || err != nil || mediaType != "application/json" ||
		r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" ||
		(method != "Signal" && !desktopowner.AllowsRPC(desktopowner.Scenario, desktopowner.Service, method, strings.TrimPrefix(r.URL.Path, "/"), r.Method)) {
		writeDesktopProxyFailure(w, r, operation, "invalid_argument", connect.CodeInvalidArgument, errors.New("desktop procedure requires a typed JSON POST"))
		return
	}
	capability := "device-control:write"
	if method == "GetReadiness" || method == "ReadFrame" {
		capability = "device-control:read"
	}
	principal, humanErr := authn.RequireIndependentHuman(r.Context())
	_, scopeErr := authn.RequireCapability(r.Context(), capability)
	if humanErr != nil || scopeErr != nil || principal.Source == identity.SourceUIFailOpen ||
		(!principal.ExpiresAt.IsZero() && !time.Now().Before(principal.ExpiresAt)) ||
		r.Header.Get("Sec-Fetch-Site") == "cross-site" || !webSocketSameOrigin(r) {
		writeDesktopProxyFailure(w, r, operation, "permission_denied", connect.CodePermissionDenied, errors.New("authorized human desktop access is required"))
		return
	}
	payload, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(payload) > maxBody {
		writeDesktopProxyFailure(w, r, operation, "invalid_argument", connect.CodeInvalidArgument, errors.New("invalid desktop request size"))
		return
	}
	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, workspaceipc.BaseURL+r.URL.Path, bytes.NewReader(payload))
	if err != nil {
		writeDesktopProxyFailure(w, r, operation, "invalid_argument", connect.CodeInvalidArgument, err)
		return
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Request-ID", r.Header.Get("X-Request-ID"))
	response, err := p.client.Do(request)
	if err != nil {
		writeDesktopProxyFailure(w, r, operation, "dependency_unavailable", connect.CodeUnavailable, err)
		return
	}
	defer response.Body.Close()
	for _, name := range []string{"Content-Type", desktopowner.ErrorCodeHeader, "Retry-After"} {
		if value := response.Header.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	proxyresponse.CopyBody(w, r, response, operation, "target_provider_failed", maxBody)
}
