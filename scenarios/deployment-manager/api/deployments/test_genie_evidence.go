package deployments

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	validationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation/validation_v1connect"
)

const (
	testGenieEvidencePrincipal = "deployment-manager-test-genie-qualification"
	testGenieEvidenceAudience  = "scenario-authenticator:test-genie"
	testGenieEvidenceScope     = "test-genie:qualification"
)

// TestGenieEvidenceClient uses the separately provisioned DM Test Genie identity.
// Construction does not issue credentials; missing credentials fail closed when
// evidence production is attempted.
type TestGenieEvidenceClient struct {
	client *http.Client
	tokens *servicetoken.Tokens
}

func NewTestGenieEvidenceClient() *TestGenieEvidenceClient {
	return &TestGenieEvidenceClient{
		client: &http.Client{Timeout: 45 * time.Minute},
		tokens: servicetoken.New(servicetoken.Config{
			Name:   "deployment-manager Test Genie evidence production",
			Expect: servicetoken.ExpectIdentity(testGenieEvidencePrincipal, testGenieEvidenceAudience, testGenieEvidenceScope),
			Credential: func(context.Context) (string, error) {
				authority, err := credentialauthority.Default()
				if err != nil {
					return "", err
				}
				identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/" + testGenieEvidencePrincipal + "/test-genie")
				if err != nil {
					return "", err
				}
				return authority.Require(identity, "credential")
			},
		}, servicetoken.WithExchanger(servicetoken.AuthenticatorExchanger(&http.Client{Timeout: 5 * time.Second}, func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
		}))),
	}
}

func (c *TestGenieEvidenceClient) owner(ctx context.Context) (validationconnect.ValidationServiceClient, error) {
	if c == nil || c.client == nil || c.tokens == nil {
		return nil, fmt.Errorf("Test Genie qualification client is unavailable")
	}
	baseURL, err := discovery.ResolveScenarioURLDefault(ctx, "test-genie")
	if err != nil {
		return nil, fmt.Errorf("resolve Test Genie: %w", err)
	}
	authorization, err := c.tokens.Authorization(ctx)
	if err != nil {
		return nil, fmt.Errorf("authorize Test Genie qualification: %w", err)
	}
	interceptor := connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set("Authorization", authorization)
			return next(ctx, req)
		}
	})
	return validationconnect.NewValidationServiceClient(c.client, strings.TrimRight(baseURL, "/"), connect.WithInterceptors(interceptor)), nil
}

func (c *TestGenieEvidenceClient) CreateEvidenceProduction(ctx context.Context, req *connect.Request[validationv1.CreateEvidenceProductionRequest]) (*connect.Response[validationv1.CreateEvidenceProductionResponse], error) {
	client, err := c.owner(ctx)
	if err != nil {
		return nil, err
	}
	return client.CreateEvidenceProduction(ctx, req)
}
func (c *TestGenieEvidenceClient) GetValidation(ctx context.Context, req *connect.Request[validationv1.GetValidationRequest]) (*connect.Response[validationv1.GetValidationResponse], error) {
	client, err := c.owner(ctx)
	if err != nil {
		return nil, err
	}
	return client.GetValidation(ctx, req)
}

func (c *TestGenieEvidenceClient) WaitValidation(ctx context.Context, req *connect.Request[validationv1.WaitValidationRequest]) (*connect.Response[validationv1.WaitValidationResponse], error) {
	client, err := c.owner(ctx)
	if err != nil {
		return nil, err
	}
	return client.WaitValidation(ctx, req)
}
