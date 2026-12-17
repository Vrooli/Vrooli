// Package ownership maps verified actors to Compute Manager's persisted tenants.
package ownership

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

const DeploymentManager = "deployment-manager"

// Human authorizes account reads.
func Human(ctx context.Context) (string, error) {
	return human(ctx, "compute-manager:read")
}

// HumanWriter authorizes mutations without granting independent read access.
func HumanWriter(ctx context.Context) (string, error) {
	return human(ctx, "compute-manager:write")
}

func human(ctx context.Context, capability string) (string, error) {
	p, err := authn.RequireHuman(ctx)
	if err != nil || !p.Verified || provenance.FromContext(ctx).IsAgent() || p.Subject == "" || p.Subject != strings.TrimSpace(p.Subject) || p.Subject == DeploymentManager {
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("verified human owner required"))
	}
	switch p.Source {
	case identity.SourcePersonalLocal:
		return p.Subject, nil
	case identity.SourceScenarioAuthenticator:
	// The native verifier establishes the configured audience.
	case identity.SourceConsumerAccessToken, identity.SourceCloudflareAccess:
		if p.CanonicalSubject == "" || p.CanonicalSubject != p.Subject {
			return "", connect.NewError(connect.CodePermissionDenied, errors.New("bound account required"))
		}
	default:
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("unsupported account identity"))
	}
	if _, err := authn.RequireCapability(ctx, capability); err != nil {
		return "", connect.NewError(connect.CodePermissionDenied, err)
	}
	return p.Subject, nil
}
