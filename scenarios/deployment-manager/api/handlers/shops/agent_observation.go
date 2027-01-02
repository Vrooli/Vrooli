package shops

import (
	"context"
	"net/http"
	"time"
)

// AgentObservation carries only facts an offline investigation can use.
// No response body, headers, provider names or credentials cross the boundary.
type AgentObservation struct {
	Domain    string    `json:"domain"`
	CheckedAt time.Time `json:"checked_at"`
	Homepage  int       `json:"homepage"`
	UI        int       `json:"ui"`
	API       int       `json:"api"`
	UIReady   bool      `json:"ui_ready"`
	APIReady  bool      `json:"api_ready"`
}

func ValidAgentSite(domain string) bool { return validWebsiteHost(domain) }

func ObserveForAgent(ctx context.Context, domain string) AgentObservation {
	return agentObservation(ctx, websiteClient(domain), domain)
}

func agentObservation(ctx context.Context, client *http.Client, domain string) AgentObservation {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	homepage := siteRead(ctx, client, "/", nil)
	ui := readHealth(ctx, client, "/health", "landing-page-business-suite-ui")
	api := readHealth(ctx, client, "/api/v1/health", "landing-page-business-suite-api")
	return AgentObservation{Domain: domain, CheckedAt: time.Now().UTC(), Homepage: homepage, UI: ui.HTTP, API: api.HTTP, UIReady: ui.Ready, APIReady: api.Ready}
}
