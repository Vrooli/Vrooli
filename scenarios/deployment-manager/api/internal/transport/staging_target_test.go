package transport

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"deployment-manager/internal/authz"
	"github.com/vrooli/api-core/identity"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

type targetResolverFixture struct{ calls int }

func (r *targetResolverFixture) ResolveStagingTarget(_ context.Context, req *releasesv1.ResolveStagingTargetRequest) (*releasesv1.ResolveStagingTargetResponse, error) {
	r.calls++
	if req.OperationId != "current" {
		return nil, errors.New("sensitive owner failure")
	}
	return &releasesv1.ResolveStagingTargetResponse{OperationId: req.OperationId}, nil
}

func TestManagedStagingResolutionRequiresHumanWriter(t *testing.T) {
	resolver := new(targetResolverFixture)
	service := releasesService{(&Handler{authorize: authz.RequireWrite}).WithStagingTargetResolver(resolver)}
	req := connect.NewRequest(&releasesv1.ResolveStagingTargetRequest{OperationId: "current"})
	p := identity.Principal{Kind: identity.ActorHuman, Verified: true, Source: identity.SourcePersonalLocal, Subject: "operator", Scopes: []string{authz.WriteCapability}}
	ctx := identity.WithPrincipal(t.Context(), p)
	reply, err := service.ResolveStagingTarget(ctx, req)
	if err != nil || reply.Msg.GetOperationId() != "current" || reply.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("missing scoped reply", err)
	}
	for name, change := range map[string]func(*identity.Principal){
		"service":    func(p *identity.Principal) { p.Kind = identity.ActorService },
		"unverified": func(p *identity.Principal) { p.Verified = false },
		"reader":     func(p *identity.Principal) { p.Scopes = []string{authz.ReadCapability} },
	} {
		t.Run(name, func(t *testing.T) {
			caller := p
			change(&caller)
			if _, err := service.ResolveStagingTarget(identity.WithPrincipal(t.Context(), caller), req); err == nil || resolver.calls != 1 {
				t.Fatal("unqualified caller reached the owner")
			}
		})
	}
	req.Msg.OperationId = "other"
	if _, err := service.ResolveStagingTarget(ctx, req); connect.CodeOf(err) != connect.CodeFailedPrecondition || strings.Contains(err.Error(), "sensitive") {
		t.Fatal("missing protected owner refusal", err)
	}
}
