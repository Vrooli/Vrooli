package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	exposure "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	"github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
)

type linkDestination struct {
	Scenario string `json:"scenario"`
	Local    string `json:"local"`
	External string `json:"external"`
	APIPort  int    `json:"apiPort,omitempty"`
}

func consoleLinkPort(ctx context.Context, key string) int {
	if port, err := strconv.ParseUint(os.Getenv(key), 10, 16); err == nil && port > 0 {
		return int(port)
	}
	port, _ := discovery.ResolveScenarioPort(ctx, "web-console", key)
	return port
}

// Fetch a single snapshot. Terminal text and preview paths never leave the browser.
func handleLinkDestinations(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	ui, api := consoleLinkPort(ctx, discovery.UIPortKey), consoleLinkPort(ctx, "API_PORT")
	var routes []*exposure.Exposure
	if base, err := discovery.ResolveScenarioURLDefault(ctx, "tunnel-manager"); err == nil {
		client := exposure_v1connect.NewExposureServiceClient(http.DefaultClient, base)
		if resp, err := client.ListExposures(ctx, connect.NewRequest(&exposure.ListExposuresRequest{})); err == nil {
			routes = resp.Msg.GetExposures()
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string][]linkDestination{"destinations": linkDestinations(ui, api, routes, time.Now())})
}

func linkDestinations(ui, api int, routes []*exposure.Exposure, now time.Time) []linkDestination {
	out := []linkDestination{{Scenario: "web-console", APIPort: api}}
	if ui > 0 {
		out[0].Local = discovery.BrowserURLForHost("", "web-console", ui)
	}
	for _, route := range routes {
		if !route.GetEnabled() || route.Scenario == "" || route.LocalPort <= 0 || route.LocalPort > 65535 {
			continue
		}
		// ListExposures also includes leased routes without an active lease.
		if route.Tier != "core" {
			lease := route.GetLease()
			if route.Tier != "leased" || lease.GetStatus() != exposure.LeaseStatus_LEASE_STATUS_ACTIVE || lease.Scenario != route.Scenario || !lease.ExpiresAt.AsTime().After(now) {
				continue
			}
		}
		origin, err := discovery.ParseHTTPOrigin(route.PublicUrl)
		if err != nil || origin.Scheme != "https" {
			continue
		}
		host := strings.ToLower(strings.TrimSuffix(origin.Hostname(), "."))
		if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || net.ParseIP(host) != nil {
			continue
		}
		port := int(route.LocalPort)
		if route.Scenario == "web-console" {
			if port == ui {
				out[0].External = origin.String()
			}
			continue
		}
		if port == ui || port == api {
			continue
		}
		out = append(out, linkDestination{Scenario: route.Scenario, Local: discovery.BrowserURLForHost("", route.Scenario, port), External: origin.String()})
	}
	return out
}
