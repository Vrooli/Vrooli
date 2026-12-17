package preflight

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliutil"

	"scenario-to-cloud/cli/deployment"
	"scenario-to-cloud/cli/internal/transport"
)

// Client provides API access for preflight operations and resolves the
// deployment a fix targets through the deployments client.
type Client struct {
	api         *cliutil.APIClient
	Deployments *deployment.Client
}

// NewClient creates a new preflight client over the shared transport.
func NewClient(tr transport.Transport) *Client {
	return &Client{api: tr.API, Deployments: deployment.NewClient(tr)}
}

// Run executes preflight checks for a manifest.
// Returns raw bytes for JSON output and parsed response for formatted output.
func (c *Client) Run(manifest map[string]interface{}) ([]byte, Response, error) {
	body, err := c.api.Request("POST", "/api/v1/preflight", nil, manifest)
	if err != nil {
		return nil, Response{}, err
	}
	var resp Response
	if err := json.Unmarshal(body, &resp); err != nil {
		return body, Response{}, err
	}
	return body, resp, nil
}

// FixFirewall fixes firewall rules.
func (c *Client) FixFirewall(req FixFirewallRequest) ([]byte, FixFirewallResponse, error) {
	body, err := c.api.Request("POST", "/api/v1/preflight/fix/firewall", nil, req)
	if err != nil {
		return nil, FixFirewallResponse{}, err
	}
	var resp FixFirewallResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return body, FixFirewallResponse{}, err
	}
	return body, resp, nil
}

// FixProcesses stops conflicting processes.
func (c *Client) FixProcesses(req FixProcessesRequest) ([]byte, FixProcessesResponse, error) {
	body, err := c.api.Request("POST", "/api/v1/preflight/fix/stop-processes", nil, req)
	if err != nil {
		return nil, FixProcessesResponse{}, err
	}
	var resp FixProcessesResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return body, FixProcessesResponse{}, err
	}
	return body, resp, nil
}

// Requirements returns canonical VPS requirements.
func (c *Client) Requirements() ([]byte, RequirementsResponse, error) {
	body, err := c.api.Get("/api/v1/preflight/requirements", nil)
	if err != nil {
		return nil, RequirementsResponse{}, err
	}
	var resp RequirementsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return body, RequirementsResponse{}, err
	}
	return body, resp, nil
}

// Capacity uses the existing operator transport. No alternate credential or
// provider connection is introduced when the desktop proof is unavailable.
func (c *Client) Capacity(offer, instance string) ([]byte, CapacityReview, error) {
	query := url.Values{"offer_id": {offer}, "instance_id": {instance}}
	body, err := c.api.Get("/api/v1/preflight/capacity", query)
	if err != nil {
		return nil, CapacityReview{}, err
	}
	var review CapacityReview
	if err := json.Unmarshal(body, &review); err != nil {
		return nil, CapacityReview{}, err
	}
	if !review.consistent(offer, time.Now().UTC()) {
		return nil, CapacityReview{}, fmt.Errorf("missing matching workload review")
	}
	return body, review, nil
}

// Only a complete, still-current response may exit successfully. The API
// owns the trust and receipt checks. The signed worker checks the same bytes
// again at launch, including its local machine measurements.
func (r CapacityReview) consistent(offer string, now time.Time) bool {
	w := r.Workload
	if offer != "website-verification" || w.GetOfferId() != offer || w.GetScenario() != "device-control" || strings.TrimSpace(r.NextAction) == "" || r.State == "" {
		return false
	}
	if r.State != "eligible_for_deployment_review" {
		return r.TargetSHA256 == "" && r.BindingSHA256 == "" && r.ReviewedAt == "" && len(r.WorkerEnvironment) == 0
	}
	for _, pin := range []string{r.TargetSHA256, r.BindingSHA256} {
		digest, err := hex.DecodeString(pin)
		if err != nil || len(digest) != 32 || strings.ToLower(pin) != pin || pin == strings.Repeat("0", 64) {
			return false
		}
	}
	observed, err := time.Parse(time.RFC3339Nano, r.ReviewedAt)
	if err != nil || !strings.HasSuffix(r.ReviewedAt, "Z") || observed.After(now) || now.Sub(observed) >= 2*time.Minute {
		return false
	}
	if w.BrowserSlots != 1 || w.LeaseSeconds == 0 || w.DrainSeconds == 0 || w.DrainSeconds >= w.LeaseSeconds || len(r.WorkerEnvironment) != 2 ||
		r.WorkerEnvironment["DEVICE_CONTROL_VERIFICATION_SLOTS"] != "1" || r.WorkerEnvironment["DEVICE_CONTROL_VERIFICATION_DRAIN_AT"] != r.AdmitBefore {
		return false
	}
	end, err := time.Parse(time.RFC3339Nano, r.LeaseEndsAt)
	if err != nil || !strings.HasSuffix(r.LeaseEndsAt, "Z") || end.After(observed.Add(time.Duration(w.LeaseSeconds)*time.Second)) {
		return false
	}
	cutoff, err := time.Parse(time.RFC3339Nano, r.AdmitBefore)
	return err == nil && strings.HasSuffix(r.AdmitBefore, "Z") && cutoff.After(now) && end.Sub(cutoff) == time.Duration(w.DrainSeconds)*time.Second
}
