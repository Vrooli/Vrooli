package deployments

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/shared"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline/pipelineconnect"
)

const (
	desktopCandidateBuilderPrincipal = "deployment-manager-scenario-to-desktop-candidate-builder"
	desktopReleaseStagerPrincipal    = "deployment-manager-scenario-to-desktop-release-stager"
)

// DesktopCandidateArtifactMaterializer calls S2D with a narrowly scoped DM
// service identity. The intent ID is deterministic, so retrying an ambiguous
// Connect response asks S2D to reconcile the same custody import.
type DesktopCandidateArtifactMaterializer struct {
	baseURL string
	client  *http.Client
	tokens  *servicetoken.Tokens
}

func NewDesktopCandidateArtifactMaterializer() (*DesktopCandidateArtifactMaterializer, error) {
	baseURL := strings.TrimSpace(os.Getenv("SCENARIO_TO_DESKTOP_URL"))
	if baseURL != "" {
		validated, err := shared.ValidateServiceURL(baseURL)
		if err != nil {
			return nil, fmt.Errorf("invalid scenario-to-desktop URL: %w", err)
		}
		baseURL = validated
	}
	return &DesktopCandidateArtifactMaterializer{
		baseURL: baseURL,
		client:  &http.Client{Timeout: 90 * time.Minute},
		tokens:  desktopCandidateBuilderTokens(),
	}, nil
}

func desktopCandidateBuilderTokens() *servicetoken.Tokens {
	return desktopOwnerTokens("deployment-manager pre-build desktop candidate materialization", desktopCandidateBuilderPrincipal, "scenario-to-desktop:candidate-artifacts:write")
}

func desktopReleaseStagerTokens() *servicetoken.Tokens {
	return desktopOwnerTokens("deployment-manager approved desktop release staging", desktopReleaseStagerPrincipal, "scenario-to-desktop:release-staging:write")
}

// Builder and stager use the same service token owner, with separate,
// explicit subjects and grants. Neither path can fall back to the other.
func desktopOwnerTokens(name, principal, scope string) *servicetoken.Tokens {
	return servicetoken.New(servicetoken.Config{
		Name:   name,
		Expect: servicetoken.ExpectIdentity(principal, "scenario-authenticator:scenario-to-desktop", scope),
		Credential: func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/" + principal + "/scenario-to-desktop")
			if err != nil {
				return "", err
			}
			return authority.Require(identity, "credential")
		},
	}, servicetoken.WithExchanger(servicetoken.AuthenticatorExchanger(&http.Client{Timeout: 5 * time.Second}, func(ctx context.Context) (string, error) {
		if configured := strings.TrimSpace(os.Getenv("SCENARIO_AUTHENTICATOR_API_URL")); configured != "" {
			return strings.TrimRight(configured, "/"), nil
		}
		return discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
	})))
}

func (c *DesktopCandidateArtifactMaterializer) MaterializeCandidateArtifact(ctx context.Context, request *pipelinev1.MaterializeCandidateArtifactRequest) (*pipelinev1.MaterializeCandidateArtifactResponse, error) {
	if c == nil || c.client == nil || c.tokens == nil {
		return nil, fmt.Errorf("scenario-to-desktop candidate materializer is unavailable")
	}
	if strings.TrimSpace(request.GetCandidateIntentId()) == "" || request.GetIntent() == nil {
		return nil, fmt.Errorf("candidate intent ID and identity are required")
	}
	baseURL := strings.TrimSpace(c.baseURL)
	if baseURL == "" {
		resolved, err := discovery.ResolveScenarioURLDefault(ctx, "scenario-to-desktop")
		if err != nil {
			return nil, fmt.Errorf("resolve scenario-to-desktop URL: %w", err)
		}
		baseURL = resolved
	}
	baseURL, err := shared.ValidateServiceURL(baseURL)
	if err != nil {
		return nil, fmt.Errorf("scenario-to-desktop URL: %w", err)
	}
	authorization, err := c.tokens.Authorization(ctx)
	if err != nil {
		return nil, fmt.Errorf("scenario-to-desktop candidate service identity: %w", err)
	}
	interceptor := connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			request.Header().Set("Authorization", authorization)
			return next(ctx, request)
		}
	})
	client := pipelineconnect.NewPipelineServiceClient(c.client, baseURL, connect.WithInterceptors(interceptor))
	response, err := client.MaterializeCandidateArtifact(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, fmt.Errorf("materialize candidate artifact through scenario-to-desktop: %w", err)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("scenario-to-desktop returned no candidate artifact materialization")
	}
	return response.Msg, nil
}
