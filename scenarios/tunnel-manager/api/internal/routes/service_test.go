package routes_test

import (
	"context"
	"testing"
	"time"

	"tunnel-manager/internal/routes"

	"github.com/stretchr/testify/require"
)

// fakeRepo is a minimal in-memory routes.Repository for service tests
// that don't want the sqlite round-trip. It records the last route
// passed to Create/Update so tests can assert on the defaults the
// service applied.
type fakeRepo struct {
	created   routes.Route
	updated   routes.Route
	getResult routes.Route
	getErr    error
	createErr error
	listTier  routes.Tier
}

func (f *fakeRepo) Create(_ context.Context, r routes.Route) (routes.Route, error) {
	f.created = r
	if f.createErr != nil {
		return routes.Route{}, f.createErr
	}
	r.ID = "generated-id"
	return r, nil
}

func (f *fakeRepo) Get(_ context.Context, id string) (routes.Route, error) {
	if f.getErr != nil {
		return routes.Route{}, f.getErr
	}
	return f.getResult, nil
}

func (f *fakeRepo) GetBySubdomain(_ context.Context, _ string) (routes.Route, error) {
	return routes.Route{}, routes.ErrRouteNotFound{}
}

func (f *fakeRepo) List(_ context.Context, tier routes.Tier) ([]routes.Route, error) {
	f.listTier = tier
	return nil, nil
}

func (f *fakeRepo) Update(_ context.Context, r routes.Route) (routes.Route, error) {
	f.updated = r
	return r, nil
}

func (f *fakeRepo) Delete(_ context.Context, _ string) (bool, error) {
	return true, nil
}

func boolPtr(b bool) *bool { return &b }

func TestCreate_AppliesDefaults(t *testing.T) {
	t.Setenv("VROOLI_TUNNEL_DOMAIN", "example.invalid")
	repo := &fakeRepo{}
	svc := routes.NewService(repo)

	got, err := svc.Create(context.Background(), routes.CreateInput{
		Subdomain: "agent-manager",
		Scenario:  "agent-manager",
		LocalPort: 21100,
	})
	require.NoError(t, err)
	require.Equal(t, "example.invalid", repo.created.Domain)
	require.Equal(t, routes.DefaultHealthPath, repo.created.HealthPath)
	require.Equal(t, routes.TierLeased, repo.created.Tier)
	require.True(t, repo.created.Enabled)
	require.Equal(t, "https://agent-manager.example.invalid", got.PublicURL())
}

func TestCreate_RespectsExplicitFields(t *testing.T) {
	repo := &fakeRepo{}
	svc := routes.NewService(repo)

	_, err := svc.Create(context.Background(), routes.CreateInput{
		Subdomain:  "web-console",
		Scenario:   "web-console",
		Domain:     "example.com",
		LocalPort:  3000,
		Tier:       routes.TierCore,
		HealthPath: "/ready",
		Enabled:    boolPtr(false),
	})
	require.NoError(t, err)
	require.Equal(t, "example.com", repo.created.Domain)
	require.Equal(t, "/ready", repo.created.HealthPath)
	require.Equal(t, routes.TierCore, repo.created.Tier)
	require.False(t, repo.created.Enabled)
}

func TestCreate_ValidationErrors(t *testing.T) {
	t.Setenv("VROOLI_TUNNEL_DOMAIN", "example.invalid")
	svc := routes.NewService(&fakeRepo{})
	cases := []struct {
		name  string
		in    routes.CreateInput
		field string
	}{
		{"empty subdomain", routes.CreateInput{Scenario: "s", LocalPort: 1}, "subdomain"},
		{"bad subdomain", routes.CreateInput{Subdomain: "Not_A_Label", Scenario: "s", LocalPort: 1}, "subdomain"},
		{"empty scenario", routes.CreateInput{Subdomain: "ok", LocalPort: 1}, "scenario"},
		{"port too low", routes.CreateInput{Subdomain: "ok", Scenario: "s", LocalPort: 0}, "local_port"},
		{"port too high", routes.CreateInput{Subdomain: "ok", Scenario: "s", LocalPort: 70000}, "local_port"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Create(context.Background(), tc.in)
			var invalid routes.ErrInvalidRoute
			require.ErrorAs(t, err, &invalid)
			require.Equal(t, tc.field, invalid.Field)
		})
	}
}

func TestUpdate_PartialMerge(t *testing.T) {
	repo := &fakeRepo{getResult: routes.Route{
		ID: "r1", Subdomain: "old", Scenario: "s", Domain: "example.invalid",
		LocalPort: 100, Tier: routes.TierLeased, Enabled: true, HealthPath: "/health",
	}}
	svc := routes.NewService(repo)

	_, err := svc.Update(context.Background(), "r1", routes.UpdateInput{
		LocalPort: 200,
		Enabled:   boolPtr(false),
	})
	require.NoError(t, err)
	require.Equal(t, "old", repo.updated.Subdomain, "untouched field preserved")
	require.Equal(t, 200, repo.updated.LocalPort)
	require.False(t, repo.updated.Enabled)
}

func TestUpdate_NotFoundPropagates(t *testing.T) {
	repo := &fakeRepo{getErr: routes.ErrRouteNotFound{ID: "missing"}}
	svc := routes.NewService(repo)
	_, err := svc.Update(context.Background(), "missing", routes.UpdateInput{LocalPort: 1})
	var nf routes.ErrRouteNotFound
	require.ErrorAs(t, err, &nf)
}

func TestList_PassesTierFilter(t *testing.T) {
	repo := &fakeRepo{}
	svc := routes.NewService(repo)
	_, err := svc.List(context.Background(), routes.TierCore)
	require.NoError(t, err)
	require.Equal(t, routes.TierCore, repo.listTier)
}

// --- External routes (Phase 3) --------------------------------------------

func TestCreate_ExternalRouteValidatesTargetNotScenario(t *testing.T) {
	t.Setenv("VROOLI_TUNNEL_DOMAIN", "example.invalid")
	repo := &fakeRepo{}
	svc := routes.NewService(repo)

	got, err := svc.Create(context.Background(), routes.CreateInput{
		Subdomain:     "api",
		Source:        routes.SourceExternal,
		ServiceTarget: "http://127.0.0.1:9000",
		// no scenario, no local_port — external routes don't require them
	})
	require.NoError(t, err)
	require.Equal(t, routes.SourceExternal, got.Source)
	require.Equal(t, "http://127.0.0.1:9000", got.ServiceTarget)
	require.Equal(t, "https://api.example.invalid", got.PublicURL())
	require.Equal(t, routes.SourceExternal, repo.created.Source)
}

func TestCreate_ExternalRouteRejectsBadTarget(t *testing.T) {
	t.Setenv("VROOLI_TUNNEL_DOMAIN", "example.invalid")
	svc := routes.NewService(&fakeRepo{})
	_, err := svc.Create(context.Background(), routes.CreateInput{
		Subdomain:     "api",
		Source:        routes.SourceExternal,
		ServiceTarget: "not-a-url",
	})
	var invalid routes.ErrInvalidRoute
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, "service_target", invalid.Field)
}

func TestCreate_ScenarioRouteStillRequiresScenarioAndPort(t *testing.T) {
	t.Setenv("VROOLI_TUNNEL_DOMAIN", "example.invalid")
	svc := routes.NewService(&fakeRepo{})
	_, err := svc.Create(context.Background(), routes.CreateInput{Subdomain: "api"})
	var invalid routes.ErrInvalidRoute
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, "scenario", invalid.Field)
}

func TestSavedAddressCanWaitForPortAssignment(t *testing.T) {
	t.Setenv("VROOLI_TUNNEL_DOMAIN", "example.invalid")
	repo := new(fakeRepo)
	svc := routes.NewService(repo)
	ctx := context.Background()
	var err error
	repo.getResult, err = svc.Create(ctx, routes.CreateInput{Subdomain: "notes", Scenario: "notes", Enabled: boolPtr(false)})
	require.NoError(t, err)
	_, err = svc.Update(ctx, repo.getResult.ID, routes.UpdateInput{Enabled: boolPtr(true)})
	require.Error(t, err)
	_, err = svc.Update(ctx, repo.getResult.ID, routes.UpdateInput{Enabled: boolPtr(true), LocalPort: 3000})
	require.NoError(t, err)
}

func TestOnlyBrokerCanEnableLocalWebApp(t *testing.T) {
	ctx := context.Background()
	repo := &fakeRepo{getResult: routes.Route{ID: "app", Source: routes.SourceExternal, ServiceTarget: "http://127.0.0.1:3000"}}
	svc := routes.NewService(repo)
	_, err := svc.Update(ctx, "app", routes.UpdateInput{Enabled: boolPtr(true)})
	require.ErrorContains(t, err, "owner")
	id := "grant"
	_, err = svc.Update(ctx, "app", routes.UpdateInput{Enabled: boolPtr(true), LeaseID: &id})
	require.NoError(t, err)
}

func TestLeasedAddressRejectsEditsAndReplacementUntilRelease(t *testing.T) {
	repo := &fakeRepo{getResult: routes.Route{ID: "saved", LeaseID: "owner", LocalPort: 3100, Enabled: true, Source: routes.SourceScenario}}
	svc := routes.NewService(repo)
	other := "different"
	for _, edit := range []routes.UpdateInput{{LocalPort: 4100}, {LeaseID: &other}, {Enabled: boolPtr(false)}} {
		_, err := svc.Update(t.Context(), "saved", edit)
		require.ErrorContains(t, err, "lease_id")
		require.Empty(t, repo.updated.ID)
	}
	clear := ""
	updated, err := svc.Update(t.Context(), "saved", routes.UpdateInput{Enabled: boolPtr(false), LeaseID: &clear})
	require.NoError(t, err)
	require.Empty(t, updated.LeaseID)
	require.False(t, updated.Enabled)
}

func TestLiveExternalAddressRejectsUnverifiedRetarget(t *testing.T) {
	repo := &fakeRepo{getResult: routes.Route{ID: "app", Source: routes.SourceExternal, Enabled: true, ServiceTarget: "http://127.0.0.1:3000"}}
	_, err := routes.NewService(repo).Update(t.Context(), "app", routes.UpdateInput{ServiceTarget: "http://127.0.0.1:4100"})
	require.ErrorContains(t, err, "owner")
	require.Empty(t, repo.updated.ID)
}

func TestUpdateRejectsChangesSinceAddressReview(t *testing.T) {
	reviewed := time.Unix(100, 1)
	repo := &fakeRepo{getResult: routes.Route{ID: "phone", Scenario: "web-console", LocalPort: 21000, UpdatedAt: reviewed.Add(time.Nanosecond)}}
	svc := routes.NewService(repo)
	input := routes.UpdateInput{LocalPort: 22000, ExpectedUpdatedAt: &reviewed}
	_, err := svc.Update(t.Context(), "phone", input)
	require.ErrorContains(t, err, "address changed")
	require.Empty(t, repo.updated.ID)
	repo.getResult.UpdatedAt = reviewed
	_, err = svc.Update(t.Context(), "phone", input)
	require.NoError(t, err)
	require.Equal(t, 22000, repo.updated.LocalPort)
	require.False(t, repo.updated.Enabled)
}
