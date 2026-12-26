package mailbox

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
)

type serviceGrant struct{ allowed bool }

func (g serviceGrant) CanRead(context.Context, identity.Principal, string) (bool, error) {
	return g.allowed, nil
}

type serviceAccounts struct{}

func (serviceAccounts) Get(_ context.Context, id string) (accounts.Account, error) {
	return accounts.Account{ID: id, BindingID: "binding"}, nil
}

type serviceEngine struct{ calls []string }

func (e *serviceEngine) Begin(context.Context, string) (State, error) {
	e.calls = append(e.calls, "full")
	return State{Phase: "full"}, nil
}
func (e *serviceEngine) BeginIncremental(context.Context, string) (State, error) {
	e.calls = append(e.calls, "incremental")
	return State{Phase: "catchup"}, nil
}
func (e *serviceEngine) Step(context.Context, string) (State, error) {
	e.calls = append(e.calls, "step")
	return State{Phase: "full"}, nil
}
func (e *serviceEngine) CatchUpStep(context.Context, string) (State, error) {
	e.calls = append(e.calls, "catchup")
	return State{Phase: "idle"}, nil
}

type serviceState struct{ phase string }

func (s *serviceState) Load(_ context.Context, _, binding string) (State, error) {
	if binding != "binding" {
		return State{}, ErrConflict
	}
	return State{Phase: s.phase}, nil
}
func TestSyncServiceRequiresIndependentHumanAndExplicitGrant(t *testing.T) {
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	engine := &serviceEngine{}
	states := &serviceState{phase: "full"}
	svc := Service{Accounts: serviceAccounts{}, Grants: serviceGrant{allowed: true}, Engine: engine, States: states, Now: func() time.Time { return now }}
	if _, err := svc.Start(context.Background(), "account", "full"); !errors.Is(err, ErrSyncDenied) {
		t.Fatalf("anonymous %v", err)
	}
	agent := p
	agent.Kind = identity.ActorService
	if _, err := svc.Start(identity.WithPrincipal(context.Background(), agent), "account", "full"); !errors.Is(err, ErrSyncDenied) {
		t.Fatalf("service %v", err)
	}
	denied := svc
	denied.Grants = serviceGrant{}
	if _, err := denied.Start(ctx, "account", "full"); !errors.Is(err, ErrSyncDenied) {
		t.Fatalf("no grant %v", err)
	}
	if len(engine.calls) != 0 {
		t.Fatal("denied operation called engine")
	}
	if _, err := svc.Start(ctx, "account", "invalid"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid mode %v", err)
	}
	if _, err := svc.Start(ctx, "account", "full"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Advance(ctx, "account"); err != nil {
		t.Fatal(err)
	}
	states.phase = "catchup"
	if _, err := svc.Advance(ctx, "account"); err != nil {
		t.Fatal(err)
	}
	states.phase = "idle"
	if _, err := svc.Advance(ctx, "account"); !errors.Is(err, ErrConflict) {
		t.Fatalf("idle %v", err)
	}
	if _, err := svc.Start(ctx, "account", "incremental"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(engine.calls, ","); got != "full,step,catchup,incremental" {
		t.Fatalf("calls %s", got)
	}
}

type notStartedState struct{}

func (notStartedState) Load(context.Context, string, string) (State, error) {
	return State{}, ErrSyncNotStarted
}

type changingGrant struct{ calls int }

func (g *changingGrant) CanRead(context.Context, identity.Principal, string) (bool, error) {
	g.calls++
	return g.calls == 1, nil
}
func TestSyncStatusUsesReadAuthorityAndReportsNotStarted(t *testing.T) {
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	svc := Service{Accounts: serviceAccounts{}, Grants: serviceGrant{allowed: true}, States: notStartedState{}, Now: func() time.Time { return now }}
	status, err := svc.Status(ctx, "account")
	if err != nil || status.Phase != "not_started" {
		t.Fatalf("status %+v %v", status, err)
	}
	if _, err = svc.Start(ctx, "account", "full"); !errors.Is(err, ErrSyncDenied) {
		t.Fatalf("read implied write %v", err)
	}
	denied := svc
	denied.Grants = serviceGrant{}
	if _, err = denied.Status(ctx, "account"); !errors.Is(err, ErrSyncDenied) {
		t.Fatalf("missing grant %v", err)
	}
	changed := svc
	changed.Grants = &changingGrant{}
	if _, err = changed.Status(ctx, "account"); !errors.Is(err, ErrSyncDenied) {
		t.Fatalf("revoked during status %v", err)
	}
}
