package authn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

func TestOperationGrantCannotApproveHumanDecisionsOrOtherObjects(t *testing.T) {
	g := &identity.OperationGrant{ID: "grant", Approver: "owner", Operations: []string{"swarm.bookkeeping"}, Targets: []string{"swarm-manager:backlog/execute/obsolete"}, ExpiresAt: time.Now().Add(time.Hour)}
	p := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true, Scopes: []string{"swarm-manager:write"}, Grant: g}
	ctx := identity.WithPrincipal(context.Background(), p)
	if _, err := RequireOperation(ctx, "swarm-manager:write", "swarm.bookkeeping", "swarm-manager:backlog/execute/obsolete"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][2]string{{"swarm.accept", "swarm-manager:backlog/execute/obsolete"}, {"swarm.bookkeeping", "swarm-manager:backlog/execute/other"}, {"swarm.bookkeeping", "git-control-tower:*"}} {
		if _, err := RequireOperation(ctx, "swarm-manager:write", args[0], args[1]); err == nil {
			t.Fatalf("accepted unapproved operation/target: %v", args)
		}
	}
	if _, err := RequireHuman(ctx); err == nil {
		t.Fatal("grant approver became the agent actor")
	}
	g.ExpiresAt = time.Now().Add(-time.Second)
	if _, err := RequireOperation(ctx, "swarm-manager:write", "swarm.bookkeeping", "swarm-manager:backlog/execute/obsolete"); err == nil {
		t.Fatal("expired grant accepted")
	}
}

func TestEvaluateOperationGrantSharesCapabilityAndTypedTargetDecision(t *testing.T) {
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	grant := &identity.OperationGrant{ID: "grant", Approver: "operator", Operations: []string{"treasury.spend"}, Targets: []string{"treasury:budget/research/*"}, ExpiresAt: now.Add(time.Minute)}
	if got := EvaluateOperationGrant([]string{"treasury:write"}, grant, "treasury:write", "treasury.spend", "treasury:budget/research/ci", now); !got.Allowed() {
		t.Fatalf("scoped wildcard grant refused: %+v", got)
	}
	for name, args := range map[string]struct {
		scopes     []string
		grant      *identity.OperationGrant
		op, target string
	}{
		"missing capability": {scopes: []string{"treasury:read"}, grant: grant, op: "treasury.spend", target: "treasury:budget/research/ci"},
		"wrong target":       {scopes: []string{"treasury:write"}, grant: grant, op: "treasury.spend", target: "treasury:budget/private"},
		"wrong operation":    {scopes: []string{"treasury:write"}, grant: grant, op: "treasury.read", target: "treasury:budget/research/ci"},
		"expired grant":      {scopes: []string{"treasury:write"}, grant: &identity.OperationGrant{ID: grant.ID, Approver: grant.Approver, Operations: grant.Operations, Targets: grant.Targets, ExpiresAt: now}, op: "treasury.spend", target: "treasury:budget/research/ci"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := EvaluateOperationGrant(args.scopes, args.grant, "treasury:write", args.op, args.target, now); got.Allowed() {
				t.Fatalf("unauthorized request accepted: %+v", got)
			}
		})
	}
}

func TestTeamPreparationPolicyDoesNotGrantActivationOrOtherObjects(t *testing.T) {
	p, ok := InteractivePolicy("team-preparation")
	if !ok || len(p.Operations) != 1 || p.Operations[0] != "team.prepare" || len(p.Domains) != 1 || p.Domains[0] != "prompt-manager" {
		t.Fatalf("invalid bounded policy: %+v", p)
	}
	grant := &identity.OperationGrant{ID: "g", Approver: "owner", Operations: p.Operations, Targets: []string{"prompt-manager:team/draft"}, ExpiresAt: time.Now().Add(time.Hour)}
	principal := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true, Scopes: p.Scopes, Grant: grant}
	ctx := identity.WithPrincipal(context.Background(), principal)
	if _, err := RequireOperation(ctx, "prompt-manager:write", "team.prepare", "prompt-manager:team/draft"); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"team.activate", "prompt-manager:team/draft"}, {"team.prepare", "prompt-manager:team/other"}, {"team.prepare", "agent-manager:effort/draft"}} {
		if _, err := RequireOperation(ctx, "prompt-manager:write", pair[0], pair[1]); err == nil {
			t.Fatalf("grant escaped preparation: %v", pair)
		}
	}
}

func TestTeamManagementPolicyIsSeparateAndTargetBound(t *testing.T) {
	p, ok := InteractivePolicy("team-management")
	if !ok || len(p.Scopes) != 2 || p.Scopes[0] != "prompt-manager:read" || p.Scopes[1] != "prompt-manager:write" || len(p.Operations) != 1 || p.Operations[0] != "team.manage" || len(p.Domains) != 1 || p.Domains[0] != "prompt-manager" {
		t.Fatalf("invalid bounded policy: %+v", p)
	}
	grant := &identity.OperationGrant{ID: "g", Approver: "owner", Operations: p.Operations, Targets: []string{"prompt-manager:team/scenario-qa"}, ExpiresAt: time.Now().Add(time.Hour)}
	principal := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true, Scopes: p.Scopes, Grant: grant}
	ctx := identity.WithPrincipal(context.Background(), principal)
	if _, err := RequireOperation(ctx, "prompt-manager:write", "team.manage", "prompt-manager:team/scenario-qa"); err != nil {
		t.Fatalf("exact approved team-management operation refused: %v", err)
	}
	for _, pair := range [][2]string{{"team.manage", "prompt-manager:team/other"}, {"team.prepare", "prompt-manager:team/scenario-qa"}, {"team.manage", "agent-manager:run/other"}} {
		if _, err := RequireOperation(ctx, "prompt-manager:write", pair[0], pair[1]); err == nil {
			t.Fatalf("team-management grant escaped exact operation/target: %v", pair)
		}
	}
	if _, err := RequireCapability(ctx, "prompt-manager:read"); err != nil {
		t.Fatalf("team-management policy should preserve ordinary team read capability: %v", err)
	}
}

func TestDeliveryManagementPolicyControlsOnlyTheNamedEffort(t *testing.T) {
	policy, ok := InteractivePolicy("delivery-management")
	if !ok || len(policy.Operations) != 1 || policy.Operations[0] != "effort.delivery" || len(policy.Domains) != 1 || policy.Domains[0] != "agent-manager" {
		t.Fatalf("missing bounded delivery policy: %+v", policy)
	}
	grant := &identity.OperationGrant{ID: "delivery", Approver: "owner", Operations: policy.Operations, Targets: []string{"agent-manager:effort/hub"}, ExpiresAt: time.Now().Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorAgent, Subject: "session", Owner: "owner", Verified: true, Scopes: policy.Scopes, Grant: grant})
	if _, err := RequireOperation(ctx, "agent-manager:write", "effort.delivery", "agent-manager:effort/hub"); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"effort.delivery", "agent-manager:effort/other"}, {"effort.reconcile", "agent-manager:effort/hub"}, {"agent.manage", "agent-manager:run/any"}} {
		if _, err := RequireOperation(ctx, "agent-manager:write", pair[0], pair[1]); err == nil {
			t.Fatalf("delivery grant escaped operation/object: %v", pair)
		}
	}
	if _, err := RequireIndependentHuman(ctx); err == nil {
		t.Fatal("delivery execution consent became human approval authority")
	}
}

func TestPromptAgentCreationPolicyIsExactAndCreationOnly(t *testing.T) {
	p, ok := InteractivePolicy("prompt-agent-creation")
	if !ok || len(p.Operations) != 1 || p.Operations[0] != "agent.create" || len(p.Domains) != 1 || p.Domains[0] != "prompt-manager" {
		t.Fatalf("invalid bounded policy: %+v", p)
	}
	grant := &identity.OperationGrant{
		ID: "agent-create", Policy: "prompt-agent-creation", Approver: "owner", ExpiresAt: time.Now().Add(time.Hour),
		Rules: []identity.OperationRule{{Policy: "prompt-agent-creation", Operations: []string{"agent.create"}, Targets: []string{"prompt-manager:agent/new-worker"}}},
	}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true,
		Scopes: p.Scopes, Grant: grant,
	})
	if _, err := RequireOperation(ctx, "prompt-manager:write", "agent.create", "prompt-manager:agent/new-worker"); err != nil {
		t.Fatalf("exact approved creation target refused: %v", err)
	}
	for _, pair := range [][2]string{
		{"agent.create", "prompt-manager:agent/other"},
		{"team.manage", "prompt-manager:team/team-1"},
		{"agent.update", "prompt-manager:agent/new-worker"},
	} {
		if _, err := RequireOperation(ctx, "prompt-manager:write", pair[0], pair[1]); err == nil {
			t.Fatalf("agent-creation grant escaped its operation/target: %v", pair)
		}
	}
	grant.Policy = "prompt-agent-creation+team-management"
	grant.Rules = append(grant.Rules, identity.OperationRule{Policy: "team-management", Operations: []string{"team.manage"}, Targets: []string{"prompt-manager:team/team-1"}})
	if _, err := RequireOperation(ctx, "prompt-manager:write", "agent.create", "prompt-manager:agent/new-worker"); err != nil {
		t.Fatalf("unrelated second policy invalidated covered agent creation rule: %v", err)
	}
}

func TestMiddlewarePreservesVerifiedAgentWithoutHumanProviders(t *testing.T) {
	ctx := provenance.NewContext(context.Background(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "run", Subject: "owner", Scopes: []string{"swarm-manager:write"}})
	request := httptest.NewRequest(http.MethodGet, "/api", nil).WithContext(ctx)
	request.Header.Set("X-Agent-Identity-Token", "verified")
	called := false
	Middleware(Config{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		p, ok := identity.PrincipalFromContext(r.Context())
		if !ok || p.Kind != identity.ActorAgent || p.Subject != "run" || p.OwnerSubject() != "owner" {
			t.Fatalf("agent principal lost: %+v", p)
		}
	})).ServeHTTP(httptest.NewRecorder(), request)
	if !called {
		t.Fatal("handler was not called")
	}
}

func TestOwnerBindingRequiresExactVerifiedProviderSubject(t *testing.T) {
	provider := TokenProvider{ProviderSource: identity.SourceCloudflareAccess, Extract: func(*http.Request) string { return "proof" }, Verifier: operationVerifier{}}
	cfg := Config{Providers: []Provider{provider}, OwnerBindings: []OwnerBinding{{Source: identity.SourceCloudflareAccess, Subject: "cf-sub", CanonicalSubject: "owner", Scopes: []string{"agent-manager:write"}}}}
	p, err := cfg.Authenticate(context.Background(), httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil || p.Subject != "owner" || p.CanonicalSubject != "owner" || len(p.Scopes) != 1 {
		t.Fatalf("binding failed: %+v %v", p, err)
	}
	cfg.OwnerBindings[0].Source = identity.SourceScenarioAuthenticator
	p, err = cfg.Authenticate(context.Background(), httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil || p.Subject != "cf-sub" || p.CanonicalSubject != "" || len(p.Scopes) != 0 {
		t.Fatal("a different provider supplied owner authority")
	}
}

// A configured installation owner must not need a new enumerated scope every
// time a reviewed capability is added. The wildcard belongs only to the exact
// verified human subject; it does not grant an agent permission to act for them.
func TestWildcardOwnerBindingCoversFutureCapabilitiesWithoutElevatingAgents(t *testing.T) {
	provider := TokenProvider{ProviderSource: identity.SourceCloudflareAccess, Extract: func(*http.Request) string { return "proof" }, Verifier: operationVerifier{}}
	cfg := Config{Providers: []Provider{provider}, OwnerBindings: []OwnerBinding{{Source: identity.SourceCloudflareAccess, Subject: "cf-sub", CanonicalSubject: "owner", Scopes: []string{"*"}}}}
	p, err := cfg.Authenticate(context.Background(), httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(context.Background(), p)
	for _, scope := range []string{"research-desk:read", "research-desk:write", "future-scenario:destructive"} {
		if _, err := RequireCapability(ctx, scope); err != nil {
			t.Fatalf("owner lacks %s: %v", scope, err)
		}
	}
	// An exact-subject mismatch remains unprivileged.
	cfg.OwnerBindings[0].Subject = "another-subject"
	p, err = cfg.Authenticate(context.Background(), httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RequireCapability(identity.WithPrincipal(context.Background(), p), "research-desk:write"); err == nil {
		t.Fatal("unbound human inherited owner authority")
	}
	// Even an agent with wildcard capabilities still needs a live operation grant.
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true, Scopes: []string{"*"}}
	if _, err := RequireOperation(identity.WithPrincipal(context.Background(), agent), "research-desk:write", "research.launch", "research-desk:commission/example"); !errors.Is(err, ErrOperation) {
		t.Fatalf("owner capabilities erased agent operation boundary: %v", err)
	}
}

type operationVerifier struct{}

func (operationVerifier) Verify(context.Context, string) (identity.Principal, error) {
	return identity.Principal{Kind: identity.ActorHuman, Subject: "cf-sub", Email: "owner@example.test", Verified: true, Source: identity.SourceCloudflareAccess}, nil
}

func TestInvalidOfferedProofClearsAnEarlierPrincipal(t *testing.T) {
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "previous-owner", Verified: true, Scopes: []string{"swarm-manager:write"}})
	req := httptest.NewRequest(http.MethodPost, "/api", nil).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer offered-without-provider")
	Middleware(Config{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := identity.PrincipalFromContext(r.Context()); ok {
			t.Fatal("earlier principal survived invalid offered proof")
		}
	})).ServeHTTP(httptest.NewRecorder(), req)
}

func TestAgentAttributionCannotBorrowTheHumanPrincipalForADecision(t *testing.T) {
	ctx := provenance.NewContext(context.Background(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "worker"})
	ctx = identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true})
	if _, err := RequireIndependentHuman(ctx); err == nil {
		t.Fatal("mixed proof made the agent a human decision maker")
	}
}

func TestForwardedOwnerProofCannotExpandAnInteractiveGrant(t *testing.T) {
	grant := &identity.OperationGrant{ID: "grant", Approver: "owner", Operations: []string{"swarm.bookkeeping"}, Targets: []string{"swarm-manager:backlog/execute/allowed"}, ExpiresAt: time.Now().Add(time.Hour)}
	for _, subject := range []string{"owner", "other-owner"} {
		ctx := provenance.NewContext(context.Background(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "worker", Subject: "owner", Scopes: []string{"swarm-manager:write"}, Grant: grant})
		provider := fakeProvider{source: identity.SourceCloudflareAccess, fn: func() (identity.Principal, error) {
			return identity.Principal{Kind: identity.ActorHuman, Subject: subject, Verified: true, Source: identity.SourceCloudflareAccess, Scopes: []string{"swarm-manager:*"}}, nil
		}}
		Middleware(Config{Providers: []Provider{provider}})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if subject != "owner" {
				if _, ok := identity.PrincipalFromContext(r.Context()); ok {
					t.Fatal("conflicting owner survived")
				}
				return
			}
			if _, err := RequireOperation(r.Context(), "swarm-manager:write", "swarm.bookkeeping", "swarm-manager:backlog/execute/allowed"); err != nil {
				t.Fatal(err)
			}
			if _, err := RequireOperation(r.Context(), "swarm-manager:write", "swarm.bookkeeping", "swarm-manager:backlog/execute/other"); err == nil {
				t.Fatal("human credential expanded agent target authority")
			}
			if _, err := RequireHuman(r.Context()); err == nil {
				t.Fatal("forwarded proof changed the agent actor")
			}
		})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil).WithContext(ctx))
	}
}

func TestRunDeletionPolicyDeletesOnlyCoveredRuns(t *testing.T) {
	p, ok := InteractivePolicy("run-deletion")
	if !ok || len(p.Operations) != 1 || p.Operations[0] != "run.delete" || len(p.Domains) != 1 || p.Domains[0] != "agent-manager" {
		t.Fatalf("invalid bounded policy: %+v", p)
	}
	grant := &identity.OperationGrant{ID: "g", Approver: "owner", Operations: p.Operations, Targets: []string{"agent-manager:run/a"}, ExpiresAt: time.Now().Add(time.Hour)}
	principal := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true, Scopes: p.Scopes, Grant: grant}
	ctx := identity.WithPrincipal(context.Background(), principal)
	if _, err := RequireOperation(ctx, "agent-manager:write", "run.delete", "agent-manager:run/a"); err != nil {
		t.Fatalf("approved run deletion refused: %v", err)
	}
	for _, pair := range [][2]string{{"run.delete", "agent-manager:run/b"}, {"agent.manage", "agent-manager:run/a"}, {"run.create", "agent-manager:*"}} {
		if _, err := RequireOperation(ctx, "agent-manager:write", pair[0], pair[1]); err == nil {
			t.Fatalf("run-deletion grant escaped exact operation/target: %v", pair)
		}
	}
}
