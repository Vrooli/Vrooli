package deployments

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/lpbsidentity"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// LPBSScenarioSlug is the discovery name for the landing-page-business-suite
// destination that owns the download catalog, bucket, and channels.
const LPBSScenarioSlug = "landing-page-business-suite"

// lpbsServiceSecretField names the credential authority field LPBS uses to
// validate a server-to-server bearer token.
const lpbsServiceSecretField = "service-secret"

// lpbsOwner is the credential authority identity that owns the
// shared service secret.
const lpbsOwner credentialauthority.Identity = "vrooli/" + LPBSScenarioSlug

// defaultLPBSScenarioURL resolves the local LPBS API base through scenario
// discovery so deployment-manager can reach the destination without a
// hand-set LPBS_BASE_URL.
func defaultLPBSScenarioURL(ctx context.Context) (string, error) {
	return discovery.ResolveScenarioURLDefault(ctx, LPBSScenarioSlug)
}

// defaultLPBSServiceSecret resolves the shared LPBS service credential from the
// credential authority, the same value LPBS compares against the bearer token.
func defaultLPBSServiceSecret() (string, error) {
	authority, err := credentialauthority.Default()
	if err != nil {
		return "", err
	}
	before := authority.Status(lpbsOwner, lpbsServiceSecretField)
	if string(before.ProviderState) != "available" || !before.Configured || strings.TrimSpace(before.Version) == "" {
		return "", fmt.Errorf("legacy LPBS credential is unavailable or unversioned")
	}
	value, _, err := authority.ReadActiveExpected(lpbsOwner, lpbsServiceSecretField, before.Version)
	if err != nil {
		return "", fmt.Errorf("resolve legacy LPBS credential: %w", err)
	}
	return value, nil
}

const deploymentManagerLPBSPrincipal = "deployment-manager-lpbs-release-manager"

// deploymentManagerLPBSTokens reads the issued credential each time it must
// exchange for a short-lived LPBS release token. The authority value is never
// retained by the HTTP client.
func deploymentManagerLPBSTokens() *servicetoken.Tokens {
	role := lpbsidentity.DeploymentManagerRelease
	return servicetoken.New(servicetoken.Config{
		Name:   "deployment-manager " + role.Label,
		Expect: servicetoken.ExpectIdentity(role.Principal("deployment-manager"), role.Audience, role.Scope),
		Credential: func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/" + deploymentManagerLPBSPrincipal + "/" + lpbsidentity.Resource)
			if err != nil {
				return "", err
			}
			credential, err := authority.Require(identity, "credential")
			if err != nil {
				return "", err
			}
			return credential, nil
		},
		Describe: func(kind, cause error) error {
			if cause != nil {
				return fmt.Errorf("%w: %w", kind, cause)
			}
			return kind
		},
	}, servicetoken.WithExchanger(servicetoken.AuthenticatorExchanger(&http.Client{Timeout: 5 * time.Second}, func(ctx context.Context) (string, error) {
		if configured := strings.TrimSpace(os.Getenv("SCENARIO_AUTHENTICATOR_API_URL")); configured != "" {
			return strings.TrimRight(configured, "/"), nil
		}
		return discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
	})))
}
