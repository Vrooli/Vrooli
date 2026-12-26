// Package ownership says who a caller is and what they may see and change here.
package ownership

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

const DeploymentManager = "deployment-manager"

// Reader authorizes looking. It returns the account whose things may be seen,
// or nothing for someone at home who has not signed in, and for an agent. Those
// see everything.
func Reader(ctx context.Context) (string, error) {
	agent := provenance.FromContext(ctx)
	if agent.IsVerifiedAgent() {
		return "", nil
	}
	if !agent.IsAgent() {
		if owner, err := Human(ctx); err == nil || placeOf(ctx) == elsewhere {
			return owner, err
		}
	}
	if placeOf(ctx) != elsewhere {
		return "", nil
	}
	return "", connect.NewError(connect.CodePermissionDenied, errors.New("sign in to look from outside your home network"))
}

// Looker is Reader for the rental engine.
func Looker(ctx context.Context) (rental.Actor, error) {
	owner, err := Reader(ctx)
	if err != nil {
		return rental.Actor{}, err
	}
	actor := rental.Actor{Owner: owner, Everything: owner == "" || Owns(ctx)}
	actor.Agent = agentOf(ctx)
	actor.Visitor = owner == "" && actor.Agent == nil && placeOf(ctx) == atHomeOnly
	return actor, nil
}

// Changer authorizes changing rentals: the verified owner, or a verified
// agent. The engine asks Treasury what that agent may spend.
func Changer(ctx context.Context, header http.Header) (rental.Actor, error) {
	if agent := agentOf(ctx); agent != nil {
		return rental.Actor{Owner: agent.ID, Everything: true, Agent: agent}, nil
	}
	owner, err := Owner(ctx, header)
	return rental.Actor{Owner: owner, Everything: true, SignIn: authn.SignedInBearer(header)}, err
}

func agentOf(ctx context.Context) *rental.Agent {
	p := provenance.FromContext(ctx)
	if !p.IsVerifiedAgent() {
		return nil
	}
	_, _, _, _, run, _ := p.WriteFields()
	// The same identity Treasury counts, so that what an agent rented stays its
	// own across runs. Without one, only this run owns what it did.
	id := p.AgentProfile
	if id == "" {
		id = run
	}
	if id == "" {
		return nil
	}
	return &rental.Agent{ID: id, Name: provenance.AgentName(id), RunID: run}
}

// Owner authorizes a change: only the person who runs this installation, with
// their own proof. No granted capability counts, because an account can be
// given one without that person.
func Owner(ctx context.Context, header http.Header) (string, error) {
	if err := RequireProviderOperator(ctx, header); err != nil {
		return "", err
	}
	return Human(ctx)
}

// Human authorizes a signed-in person's reads of their own account.
func Human(ctx context.Context) (string, error) {
	p, err := authn.RequireHuman(ctx)
	if err != nil && !provenance.FromContext(ctx).IsAgent() {
		return "", connect.NewError(connect.CodeUnauthenticated, errors.New("sign in to show this is you"))
	}
	if err != nil || !p.Verified || provenance.FromContext(ctx).IsAgent() || p.Subject == "" || p.Subject != strings.TrimSpace(p.Subject) || p.Subject == DeploymentManager {
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("verified human owner required"))
	}
	// The owner's sign-in carries no grants; it needs none.
	if authn.ProvenOwner(p, OwnerCapability) {
		return p.Subject, nil
	}
	switch p.Source {
	case identity.SourceScenarioAuthenticator:
	// The native verifier establishes the configured audience.
	case identity.SourceConsumerAccessToken, identity.SourceCloudflareAccess:
		if p.CanonicalSubject == "" || p.CanonicalSubject != p.Subject {
			return "", connect.NewError(connect.CodePermissionDenied, errors.New("bound account required"))
		}
	default:
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("unsupported account identity"))
	}
	if _, err := authn.RequireCapability(ctx, "compute-manager:read"); err != nil {
		return "", connect.NewError(connect.CodePermissionDenied, err)
	}
	return p.Subject, nil
}
