package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/principalrole"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	approvals "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/approvals/approvalsv1connect"
	"google.golang.org/protobuf/types/known/structpb"
)

// DMClient calls deployment-manager approval endpoints.
type DMClient struct {
	reader     connect.Interceptor
	resolver   func(context.Context) (string, error)
	httpClient connect.HTTPClient
}

const deploymentSource = "scenario-to-desktop"

var deploymentReader = principalrole.NewRole("scenario-authenticator:deployment-manager", "deployment-manager:read", "deployment-manager", "-deployment-reader", "release decision reader")

// NewDMClient creates a client that discovers deployment-manager via service discovery.
func NewDMClient(ctx context.Context) (*DMClient, error) {
	baseURL, err := discovery.ResolveScenarioURLDefault(ctx, "deployment-manager")
	if err != nil {
		return nil, fmt.Errorf("resolve deployment-manager URL: %w", err)
	}
	tokens := deploymentReader.NewTokens(deploymentSource, credentialauthority.ServiceCredential(deploymentReader.CredentialIdentity(deploymentSource), "credential"))
	return &DMClient{reader: tokens.Interceptor(),
		resolver:   func(_ context.Context) (string, error) { return baseURL, nil },
		httpClient: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

// NewDMClientWithResolver creates a client with custom resolver and HTTP client (for testing).
func NewDMClientWithResolver(resolver func(context.Context) (string, error), httpClient connect.HTTPClient) *DMClient {
	return &DMClient{
		resolver:   resolver,
		httpClient: httpClient,
	}
}

// The approvals service uses a dynamic Value envelope. Verify both the
// response identity and each platform status before trusting its verdict.
type ReleaseGateStatus struct {
	ProfileID     string `json:"profile_id"`
	GitCommitHash string `json:"git_commit_hash"`
	Ready         bool   `json:"ready"`
	Reason        string `json:"reason"`
	Platforms     []struct {
		Platform string `json:"platform"`
		Status   string `json:"status"`
		Required bool   `json:"required"`
	} `json:"platforms"`
}

func (g *ReleaseGateStatus) PlatformStatus(platform string) (string, error) {
	status := ""
	for _, p := range g.Platforms {
		if !p.Required || p.Platform != platform {
			continue
		}
		if status != "" && p.Status != status {
			return "", fmt.Errorf("conflicting decisions for %s", platform)
		}
		switch p.Status {
		case "approved", "pending", "missing":
			status = p.Status
		default:
			return "", fmt.Errorf("approval for %s refused: %q", platform, p.Status)
		}
	}
	if status == "" {
		return "", fmt.Errorf("no required approval for %s in deployment profile", platform)
	}
	return status, nil
}

// CheckReleaseGate only reads decisions. The desktop builder cannot request
// a write grant, change an approval, or approve its own work.
func (c *DMClient) CheckReleaseGate(ctx context.Context, profile, commit string) (*ReleaseGateStatus, error) {
	if strings.TrimSpace(profile) == "" || strings.TrimSpace(commit) == "" {
		return nil, fmt.Errorf("deployment-manager profile and commit are required")
	}
	base, err := c.resolver(ctx)
	if err != nil {
		return nil, err
	}
	opts := []connect.ClientOption{connect.WithProtoJSON()}
	if c.reader != nil {
		opts = append(opts, connect.WithInterceptors(c.reader))
	}
	client := approvals.NewApprovalsServiceClient(c.httpClient, base, opts...)
	value, err := structpb.NewValue(map[string]any{"profile_id": profile, "git_commit_hash": commit})
	if err != nil {
		return nil, err
	}
	response, err := client.CheckReleaseGate(ctx, connect.NewRequest(value))
	if err != nil {
		return nil, err
	}
	if response.Msg.GetStructValue() == nil {
		return nil, fmt.Errorf("invalid approval response")
	}
	raw, err := response.Msg.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var g ReleaseGateStatus
	if err := json.Unmarshal(raw, &g); err != nil {
		return nil, err
	}
	if g.ProfileID != profile || g.GitCommitHash != commit || len(g.Platforms) == 0 {
		return nil, fmt.Errorf("deployment-manager gate missing or mismatched for profile %s, commit %s", profile, commit)
	}
	for _, p := range g.Platforms {
		if g.Ready && p.Required && p.Status != "approved" {
			return nil, fmt.Errorf("inconsistent gate for %s", p.Platform)
		}
	}
	return &g, nil
}
