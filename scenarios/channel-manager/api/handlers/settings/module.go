// Package settings adapts owner-managed account and delivery services for
// Channel Manager. No upstream credentials or raw responses reach the browser.
package settings

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"channel-manager/internal/module"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/endpoints"
)

const prefix = "/api/v1/settings/"

func endpoint(method, route, summary string) module.EndpointDescriptor {
	exception := endpoints.BrowserRESTException("Same-origin browser facade for scenario discovery, Notification Hub and Landing Page Business Suite.")
	if method == "GET" {
		exception.ProtoPayloads.Request = module.RESTPayload{Transport: "none", Conformance: "none"}
	}
	return module.EndpointDescriptor{ID: "settings-" + strings.ToLower(method) + "-" + route, Path: prefix + route, Method: method, Summary: summary, Category: "settings", RESTException: exception}
}

var Endpoints = []module.EndpointDescriptor{
	endpoint("GET", "integration", "Check a supported app and resolve its owner UI"),
	endpoint("GET", "alerts", "Read Channel Manager notification preferences"),
	endpoint("PUT", "alerts", "Change one Channel Manager category for the verified recipient"),
	endpoint("GET", "billing", "Read business accounts and the selected account's credit usage"),
	endpoint("POST", "analysis", "Preview, approve or recover one Device Control diagnosis"),
	endpoint("POST", "signin", "Start or check a Vrooli device sign-in"),
}

type handler struct {
	resolve  func(context.Context, string) (string, error)
	ownerURL func(*http.Request) func(context.Context, string) (string, error)
	client   *http.Client
	billing  *billing
	review   deviceReview
}

func Module() module.Module {
	resolver := discovery.DefaultResolver()
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	h := &handler{resolve: resolver.ResolveScenarioURLDefault, ownerURL: resolver.OwnerUIResolver, client: client, billing: newBilling(client), review: newDeviceReview()}
	return module.Module{Name: "settings", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		for _, route := range Endpoints {
			r.HandleFunc(route.Path, h.serve).Methods(route.Method)
		}
	}}
}
func (h *handler) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	if !apihttp.SameOriginOrNonBrowser(r) {
		fail(w, 403, "Open Settings from Channel Manager.")
		return
	}
	if database.IsTestMode(r.Context()) && r.URL.Path != prefix+"integration" {
		fail(w, 403, "Connected account operations are disabled in test workspaces.")
		return
	}
	timeout := 16 * time.Second
	if r.URL.Path == prefix+"analysis" {
		timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	r = r.WithContext(ctx)
	switch strings.TrimPrefix(r.URL.Path, prefix) {
	case "integration":
		h.integration(w, r)
	case "alerts":
		h.alerts(w, r)
	case "analysis":
		h.analysis(w, r)
	case "billing", "signin":
		h.billing.serve(w, r)
	default:
		fail(w, 404, "Unknown setting.")
	}
}

func send(w http.ResponseWriter, body any) { _ = json.NewEncoder(w).Encode(body) }
func fail(w http.ResponseWriter, status int, message string) {
	w.WriteHeader(status)
	send(w, map[string]string{"error": message})
}
func read(body io.Reader, dst any) bool {
	data, err := io.ReadAll(io.LimitReader(body, (1<<20)+1))
	return err == nil && len(data) <= 1<<20 && json.Unmarshal(data, dst) == nil
}

var scenarios = map[string]string{
	"Content Desk": "content-desk", "Prose Studio": "prose-studio", "Graphics Studio": "graphics-studio", "Video Studio": "video-studio",
	"Agent Manager": "agent-manager", "Device Control": "device-control", "Secrets Manager": "secrets-manager", "Vrooli Mail": "vrooli-mail",
	"Asset Studio": "asset-studio", "Site analytics": "landing-page-business-suite", "Offer Desk": "offer-desk", "Notification Hub": "notification-hub",
}

func (h *handler) integration(w http.ResponseWriter, r *http.Request) {
	slug, ok := scenarios[r.URL.Query().Get("name")]
	if !ok {
		fail(w, 400, "Choose an integration from Settings.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	link, _ := h.ownerURL(r)(ctx, slug)
	send(w, map[string]any{"url": integrationLink(link), "ready": h.integrationReady(ctx, slug)})
}

func integrationLink(link string) string {
	if u, err := url.Parse(link); err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		link = ""
	}
	return link
}

func (h *handler) integrationReady(ctx context.Context, slug string) bool {
	base, err := h.resolve(ctx, slug)
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/health", nil)
	if err != nil {
		return false
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var health struct {
		Status    string
		Readiness *bool
	}
	return resp.StatusCode == 200 && read(resp.Body, &health) && (health.Readiness == nil || *health.Readiness) && (health.Status == "ok" || health.Status == "healthy" || health.Status == "ready")
}
