package deployments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

var errCloudReaderIdentity = errors.New("scenario-to-cloud read identity")

const (
	deploymentManagerS2CReadPrincipal = "deployment-manager-scenario-to-cloud-reader"
	deploymentManagerS2CAudience      = "scenario-authenticator:default"
)

// deploymentManagerScenarioToCloudTokens is deliberately read-only. S2C
// effectful release and deployment methods remain human-authorized; a service
// token cannot satisfy those owner checks.
func deploymentManagerScenarioToCloudTokens() *servicetoken.Tokens {
	return servicetoken.New(servicetoken.Config{
		Name:   "deployment-manager scenario-to-cloud read access",
		Expect: servicetoken.ExpectIdentity(deploymentManagerS2CReadPrincipal, deploymentManagerS2CAudience, "scenario-to-cloud:read"),
		Credential: func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/" + deploymentManagerS2CReadPrincipal + "/scenario-to-cloud")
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

func (c *HTTPCloudHealthClient) scenarioToCloudClientOptions(ctx context.Context) ([]connect.ClientOption, error) {
	if c == nil || c.serviceTokens == nil {
		return nil, nil
	}
	authorization, err := c.serviceTokens.Authorization(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errCloudReaderIdentity, err)
	}
	interceptor := connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			request.Header().Set("Authorization", authorization)
			return next(ctx, request)
		}
	})
	return []connect.ClientOption{connect.WithInterceptors(interceptor)}, nil
}
