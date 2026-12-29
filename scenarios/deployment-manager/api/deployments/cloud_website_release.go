package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases"
)

// The public health build identifies a runtime, not a Git revision. Compare
// committed source only through a signed deployment receipt and its release.
type WebsiteRelease struct {
	Commit       string    `json:"commit,omitempty"`
	BundleSHA256 string    `json:"bundle_sha256"`
	TargetID     string    `json:"target_id"`
	ObservedAt   time.Time `json:"observed_at"`
}

func websiteEnvironment(domain, environment string) string {
	switch environment {
	case "", "production":
		return "production"
	case "staging":
		if strings.HasPrefix(strings.ToLower(domain), "staging.") {
			return "staging"
		}
	}
	return ""
}

func matchesWebsiteDeployment(d CloudDeploymentOption, id, domain, environment string) bool {
	return d.ScenarioID == LPBSScenarioSlug && environment != "" && d.Environment == environment &&
		d.RetiredByOperationID == "" && d.TargetID != "" &&
		id != "" && d.DeploymentID == id && domain != "" && strings.EqualFold(d.Domain, domain)
}

func (h *CloudDeploymentsHandler) WebsiteRelease(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.authorize == nil || h.authorize(r) != nil {
		http.Error(w, "Read access required", 403)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	q := r.URL.Query()
	environment := websiteEnvironment(q.Get("domain"), q.Get("environment"))
	reader, ok := h.inventory.Reader.(interface {
		WebsiteRelease(context.Context, CloudDeploymentOption) (WebsiteRelease, error)
	})
	if ok {
		rows, err := h.inventory.ListScenarioDeployments(ctx, LPBSScenarioSlug)
		if err == nil {
			for _, d := range rows {
				if !matchesWebsiteDeployment(d, q.Get("deployment"), q.Get("domain"), environment) {
					continue
				}
				result, err := reader.WebsiteRelease(ctx, d)
				if err != nil {
					break
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(result)
				return
			}
		}
	}
	http.Error(w, "No signed release history for this website", http.StatusConflict)
}

var websiteDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (c *HTTPCloudHealthClient) verifiedWebsiteReceipt(ctx context.Context, d CloudDeploymentOption, receipt CloudDeploymentReceipt) (WebsiteRelease, error) {
	// Age limits govern fresh operations. A historical signature proves only the
	// activation at observed_at. Never ask the target to perform an observation.
	if err := validateCloudReceipt(receipt, d.DeploymentID, &CloudDeploymentRequest{TargetID: d.TargetID}); err != nil && !errors.Is(err, errExpiredCloudReceipt) {
		return WebsiteRelease{}, err
	}
	digest := strings.TrimPrefix(receipt.BundleSHA256, "sha256:")
	if receipt.ScenarioID != d.ScenarioID || !strings.EqualFold(receipt.DestinationDomain, d.Domain) ||
		receipt.ObservedAt.After(cloudReceiptNow()) || !websiteDigest.MatchString(digest) || receipt.VerifySignature(ctx, c.receiptVerifier) != nil {
		return WebsiteRelease{}, errors.New("unverified website receipt")
	}
	return WebsiteRelease{TargetID: d.TargetID, BundleSHA256: digest, ObservedAt: receipt.ObservedAt}, nil
}

func (c *HTTPCloudHealthClient) WebsiteRelease(ctx context.Context, d CloudDeploymentOption) (WebsiteRelease, error) {
	var result struct {
		Receipt CloudDeploymentReceipt `json:"receipt"`
	}
	if err := c.cloudJSON(ctx, http.MethodGet, "/api/v1/deployments/"+url.PathEscape(d.DeploymentID)+"/receipt", nil, 200, &result); err != nil {
		return WebsiteRelease{}, err
	}
	receipt := result.Receipt
	history, err := c.verifiedWebsiteReceipt(ctx, d, receipt)
	if err != nil {
		return WebsiteRelease{}, err
	}
	// Direct bundle deployments can have a valid signed activation without a
	// release catalog entry. Do not invent a Git commit for these artifacts.
	if receipt.ReleaseDigest == "" {
		return history, nil
	}
	digest := strings.TrimPrefix(receipt.ReleaseDigest, "sha256:")
	if !websiteDigest.MatchString(digest) {
		return WebsiteRelease{}, errors.New("invalid release digest")
	}
	client, err := c.releaseClient(ctx, false)
	if err != nil {
		return history, nil
	}
	response, err := client.GetRelease(ctx, connect.NewRequest(&releasesv1.GetReleaseRequest{ReleaseDigest: digest}))
	if err != nil {
		return history, nil
	}
	return releaseSource(receipt, response.Msg)
}

var gitRevision = regexp.MustCompile(`^[a-f0-9]{40}$`)

func releaseSource(receipt CloudDeploymentReceipt, result *releasesv1.GetReleaseResponse) (WebsiteRelease, error) {
	release := result.GetRelease()
	source := release.GetInputs().GetSource()
	if result.GetSchemaVersion() != "1" || !release.GetComplete() || release.GetInputs().GetScenarioId() != receipt.ScenarioID || !sameCloudDigest(release.GetReleaseDigest(), receipt.ReleaseDigest) || !sameCloudDigest(release.GetManifest().GetBundleSha256(), receipt.BundleSHA256) {
		return WebsiteRelease{}, errors.New("recorded source does not match the website release")
	}
	history := WebsiteRelease{TargetID: receipt.TargetKey, BundleSHA256: strings.TrimPrefix(receipt.BundleSHA256, "sha256:"), ObservedAt: receipt.ObservedAt}
	if !source.GetDirty() && gitRevision.MatchString(source.GetCommit()) {
		history.Commit = source.GetCommit()
	}
	return history, nil
}
