package exposure_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tunnel-manager/internal/exposure"
	internalroutes "tunnel-manager/internal/routes"

	"github.com/vrooli/api-core/scheduletest"

	"github.com/stretchr/testify/require"
)

// fakeManifest is an in-memory routes manifest satisfying exposure.Manifest.
type fakeManifest struct {
	routes    map[string]internalroutes.Route
	nextID    int
	createErr error
}

func newFakeManifest(seed ...internalroutes.Route) *fakeManifest {
	m := &fakeManifest{routes: map[string]internalroutes.Route{}}
	for _, r := range seed {
		m.routes[r.ID] = r
	}
	return m
}

func (m *fakeManifest) List(_ context.Context, tier internalroutes.Tier) ([]internalroutes.Route, error) {
	var out []internalroutes.Route
	for _, r := range m.routes {
		if tier == "" || r.Tier == tier {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *fakeManifest) Create(_ context.Context, in internalroutes.CreateInput) (internalroutes.Route, error) {
	if m.createErr != nil {
		return internalroutes.Route{}, m.createErr
	}
	m.nextID++
	id := fmt.Sprintf("gen-route-%d", m.nextID)
	tier := in.Tier
	if tier == "" {
		tier = internalroutes.TierLeased
	}
	r := internalroutes.Route{
		ID: id, Subdomain: in.Subdomain, Scenario: in.Scenario,
		Domain: internalroutes.DefaultDomain, LocalPort: in.LocalPort,
		Tier: tier, Enabled: in.Enabled == nil || *in.Enabled, HealthPath: internalroutes.DefaultHealthPath,
	}
	m.routes[id] = r
	return r, nil
}

func (m *fakeManifest) Update(_ context.Context, id string, in internalroutes.UpdateInput) (internalroutes.Route, error) {
	r, ok := m.routes[id]
	if !ok {
		return internalroutes.Route{}, internalroutes.ErrRouteNotFound{ID: id}
	}
	if in.LeaseID != nil {
		r.LeaseID = *in.LeaseID
	}
	if in.Tier != "" {
		r.Tier = in.Tier
	}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	if in.LocalPort != 0 {
		r.LocalPort = in.LocalPort
	}
	m.routes[id] = r
	return r, nil
}

func (m *fakeManifest) Delete(_ context.Context, id string) (bool, error) {
	if _, ok := m.routes[id]; !ok {
		return false, nil
	}
	delete(m.routes, id)
	return true, nil
}

// fakeRepo is an in-memory leases repository.
type fakeRepo struct {
	leases map[string]exposure.Lease
	nextID int
}

func newFakeRepo() *fakeRepo { return &fakeRepo{leases: map[string]exposure.Lease{}} }

func (f *fakeRepo) Create(_ context.Context, l exposure.Lease) (exposure.Lease, error) {
	f.nextID++
	if l.ID == "" {
		l.ID = fmt.Sprintf("gen-lease-%d", f.nextID)
	}
	if l.Status == "" {
		l.Status = exposure.LeaseActive
	}
	f.leases[l.ID] = l
	return l, nil
}

func (f *fakeRepo) Get(_ context.Context, id string) (exposure.Lease, error) {
	l, ok := f.leases[id]
	if !ok {
		return exposure.Lease{}, exposure.ErrLeaseNotFound{ID: id}
	}
	return l, nil
}

func (f *fakeRepo) ActiveForScenario(_ context.Context, scenario string) (exposure.Lease, error) {
	for _, l := range f.leases {
		if l.Scenario == scenario && l.Status == exposure.LeaseActive {
			return l, nil
		}
	}
	return exposure.Lease{}, exposure.ErrLeaseNotFound{ID: scenario}
}

func (f *fakeRepo) Save(_ context.Context, l exposure.Lease, expected exposure.Lease) (exposure.Lease, error) {
	current, ok := f.leases[l.ID]
	if !ok {
		return exposure.Lease{}, exposure.ErrLeaseNotFound{ID: l.ID}
	}
	if current != expected {
		return exposure.Lease{}, exposure.ErrLeaseWriteConflict{ID: l.ID, ExpectedStatus: expected.Status, CurrentStatus: current.Status}
	}
	if err := current.TransitionStatus(l.Status); err != nil {
		return exposure.Lease{}, err
	}
	f.leases[l.ID] = l
	return l, nil
}

func (f *fakeRepo) List(_ context.Context, status exposure.LeaseStatus) ([]exposure.Lease, error) {
	var out []exposure.Lease
	for _, l := range f.leases {
		if status == "" || l.Status == status {
			out = append(out, l)
		}
	}
	return out, nil
}

// seam fakes
type fakeIngress struct {
	missing bool
	calls   int
	err     error
	refused map[string]string
}

func (f *fakeIngress) ApplyGrant(_ context.Context, host, _ string, on bool) error {
	f.calls++
	if reason, found := f.refused[host]; found && on {
		return exposure.ErrNotPublished{Host: host, Reason: reason}
	}
	return f.err
}

type fakeRunner struct {
	started []string
	err     error
}

func (f *fakeRunner) EnsureRunning(_ context.Context, s string) error {
	f.started = append(f.started, s)
	return f.err
}

type fakePorts struct {
	port int
	err  error
}

func (f *fakePorts) UIPort(context.Context, string) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	return f.port, nil
}

func newSvc(t *testing.T, m *fakeManifest, repo *fakeRepo, ing *fakeIngress, run *fakeRunner, ports *fakePorts) (exposure.Service, *scheduletest.FakeClock) {
	t.Helper()
	clk := scheduletest.New(time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC))
	svc := exposure.NewService(repo, m, ing, run, ports, clk)
	return svc, clk
}

func TestExpose_CreatesRouteRunsAndLeases(t *testing.T) {
	m := newFakeManifest()
	repo := newFakeRepo()
	ing := &fakeIngress{}
	run := &fakeRunner{}
	svc, clk := newSvc(t, m, repo, ing, run, &fakePorts{port: 21233})

	lease, url, localPort, portAssigned, err := svc.Expose(context.Background(), exposure.ExposeInput{Scenario: "web-console", RequestedBy: "tester"})
	require.NoError(t, err)
	require.Equal(t, "https://web-console.example.invalid", url)
	require.Equal(t, 21233, localPort)
	require.False(t, portAssigned, "pre-fixed scenario should not report assignment on expose")
	require.Equal(t, exposure.LeaseActive, lease.Status)
	require.Equal(t, clk.Now().UTC().Add(exposure.DefaultTTL), lease.ExpiresAt)
	require.Equal(t, []string{"web-console"}, run.started, "ensured running")
	require.Equal(t, 1, ing.calls, "ingress reconciled")
	require.Len(t, m.routes, 1, "one leased route created")
}

func TestExpose_IdempotentExtendsExistingLease(t *testing.T) {
	m := newFakeManifest()
	repo := newFakeRepo()
	svc, _ := newSvc(t, m, repo, &fakeIngress{}, &fakeRunner{}, &fakePorts{port: 3000})

	first, _, _, _, err := svc.Expose(context.Background(), exposure.ExposeInput{Scenario: "svc"})
	require.NoError(t, err)
	second, _, _, _, err := svc.Expose(context.Background(), exposure.ExposeInput{Scenario: "svc"})
	require.NoError(t, err)

	require.Equal(t, first.ID, second.ID, "same lease reused")
	require.Equal(t, 1, second.ExtendedCount, "extended, not duplicated")
	all, _ := repo.List(context.Background(), "")
	require.Len(t, all, 1, "no duplicate lease")
	require.Len(t, m.routes, 1, "no duplicate route")
}

func TestExpose_PortUnresolvedFailsBeforeLease(t *testing.T) {
	m := newFakeManifest()
	repo := newFakeRepo()
	run := &fakeRunner{}
	svc, _ := newSvc(t, m, repo, &fakeIngress{}, run, &fakePorts{err: exposure.ErrPortUnresolved{Scenario: "x", Reason: "ranged"}})

	_, _, _, _, err := svc.Expose(context.Background(), exposure.ExposeInput{Scenario: "x"})
	var portErr exposure.ErrPortUnresolved
	require.ErrorAs(t, err, &portErr)
	require.Empty(t, run.started, "did not start before route resolved")
	all, _ := repo.List(context.Background(), "")
	require.Empty(t, all, "no orphan lease")
}

func TestRevoke_EndsALeaseAndLeavesAPermanentAddress(t *testing.T) {
	leasedRoute := internalroutes.Route{ID: "r1", Subdomain: "leasedsvc", Scenario: "leasedsvc", Domain: internalroutes.DefaultDomain, LocalPort: 1000, Tier: internalroutes.TierLeased, Enabled: true}
	coreRoute := internalroutes.Route{ID: "r2", Subdomain: "coresvc", Scenario: "coresvc", Domain: internalroutes.DefaultDomain, LocalPort: 2000, Tier: internalroutes.TierCore, Enabled: true}
	m := newFakeManifest(leasedRoute, coreRoute)
	repo := newFakeRepo()
	ing := &fakeIngress{}
	svc, clk := newSvc(t, m, repo, ing, &fakeRunner{}, &fakePorts{})

	leased, _ := repo.Create(context.Background(), exposure.Lease{ID: "la", Scenario: "leasedsvc", ExpiresAt: clk.Now().Add(time.Hour), Status: exposure.LeaseActive})
	core, _ := repo.Create(context.Background(), exposure.Lease{ID: "lb", Scenario: "coresvc", ExpiresAt: clk.Now().Add(time.Hour), Status: exposure.LeaseActive})

	retracted, err := svc.RevokeLease(context.Background(), leased.ID)
	require.NoError(t, err)
	require.True(t, retracted, "the lease was all that published it")
	require.Contains(t, m.routes, "r1", "the address is kept for the next time")
	require.False(t, m.routes["r1"].Enabled, "the address is switched off")

	retracted, err = svc.RevokeLease(context.Background(), core.ID)
	require.NoError(t, err)
	require.False(t, retracted, "published for good")
	require.True(t, m.routes["r2"].Enabled, "the permanent address still works")
}

func TestUnexpose_RevokesActiveLeaseByScenario(t *testing.T) {
	leasedRoute := internalroutes.Route{ID: "r1", Subdomain: "leasedsvc", Scenario: "leasedsvc", Domain: internalroutes.DefaultDomain, LocalPort: 1000, Tier: internalroutes.TierLeased, Enabled: true}
	m := newFakeManifest(leasedRoute)
	repo := newFakeRepo()
	ing := &fakeIngress{}
	svc, clk := newSvc(t, m, repo, ing, &fakeRunner{}, &fakePorts{})

	lease, _ := repo.Create(context.Background(), exposure.Lease{ID: "la", Scenario: "leasedsvc", ExpiresAt: clk.Now().Add(time.Hour), Status: exposure.LeaseActive})

	retracted, leaseID, err := svc.Unexpose(context.Background(), "leasedsvc")
	require.NoError(t, err)
	require.True(t, retracted, "the lease was all that published it")
	require.Equal(t, lease.ID, leaseID, "returns the revoked lease id")
	require.Contains(t, m.routes, "r1", "the address is kept for the next time")
	require.False(t, m.routes["r1"].Enabled, "the address is switched off")
}

func TestUnexpose_NoActiveLeaseErrors(t *testing.T) {
	m := newFakeManifest()
	repo := newFakeRepo()
	svc, _ := newSvc(t, m, repo, &fakeIngress{}, &fakeRunner{}, &fakePorts{})

	_, _, err := svc.Unexpose(context.Background(), "never-exposed")
	require.Error(t, err, "no active lease for the scenario surfaces an error")
}

func TestReconcile_EndsWhatRanOutAndPublishesNothing(t *testing.T) {
	leasedRoute := internalroutes.Route{ID: "r1", Subdomain: "old", Scenario: "old", Domain: internalroutes.DefaultDomain, LocalPort: 1000, Tier: internalroutes.TierLeased, Enabled: true}
	m := newFakeManifest(leasedRoute)
	repo := newFakeRepo()
	ing := &fakeIngress{}
	svc, clk := newSvc(t, m, repo, ing, &fakeRunner{}, &fakePorts{port: 21238})

	_, _ = repo.Create(context.Background(), exposure.Lease{ID: "expired", Scenario: "old", ExpiresAt: clk.Now().Add(-time.Hour), Status: exposure.LeaseActive})

	for i, want := range []int{1, 0} {
		reaped, err := svc.Reconcile(context.Background())
		require.NoError(t, err)
		require.Equal(t, want, reaped)
		require.Equal(t, 1, ing.calls, "pass %d: the ingress is written once, when something changed", i)
	}
	require.Len(t, m.routes, 1, "no address appears on its own")
	require.False(t, m.routes["r1"].Enabled, "the address is switched off, and kept")
}

func TestExpose_ASavedAddressFollowsTheAppsPort(t *testing.T) {
	m := newFakeManifest(internalroutes.Route{ID: "saved", Subdomain: "my-notes", Scenario: "notes", Domain: "example.com", LocalPort: 1000, Tier: internalroutes.TierLeased})
	svc, _ := newSvc(t, m, newFakeRepo(), &fakeIngress{}, &fakeRunner{}, &fakePorts{port: 2000})
	_, url, port, _, err := svc.Expose(context.Background(), exposure.ExposeInput{Scenario: "notes", Duration: exposure.Duration{TTL: time.Hour}})
	require.NoError(t, err)
	require.Equal(t, 2000, port)
	require.Equal(t, "https://my-notes.example.com", url)
	require.Len(t, m.routes, 1)
	require.True(t, m.routes["saved"].Enabled)
}

func TestIsExposed_CoreAlways_LeasedNeedsActive(t *testing.T) {
	coreRoute := internalroutes.Route{ID: "r2", Subdomain: "coresvc", Scenario: "coresvc", Domain: internalroutes.DefaultDomain, LocalPort: 2000, Tier: internalroutes.TierCore, Enabled: true}
	leasedRoute := internalroutes.Route{ID: "r1", Subdomain: "leasedsvc", Scenario: "leasedsvc", Domain: internalroutes.DefaultDomain, LocalPort: 1000, Tier: internalroutes.TierLeased, Enabled: true}
	m := newFakeManifest(coreRoute, leasedRoute)
	repo := newFakeRepo()
	svc, clk := newSvc(t, m, repo, &fakeIngress{}, &fakeRunner{}, &fakePorts{})

	exposed, url, err := svc.IsExposed(context.Background(), "coresvc")
	require.NoError(t, err)
	require.True(t, exposed)
	require.Equal(t, "https://coresvc.example.invalid", url)

	exposed, _, err = svc.IsExposed(context.Background(), "leasedsvc")
	require.NoError(t, err)
	require.False(t, exposed, "leased route without active lease is not exposed")

	_, _ = repo.Create(context.Background(), exposure.Lease{ID: "la", Scenario: "leasedsvc", ExpiresAt: clk.Now().Add(time.Hour), Status: exposure.LeaseActive})
	exposed, _, err = svc.IsExposed(context.Background(), "leasedsvc")
	require.NoError(t, err)
	require.True(t, exposed, "leased route with active lease is exposed")
}

func TestExtendLease_NotFound(t *testing.T) {
	svc, _ := newSvc(t, newFakeManifest(), newFakeRepo(), &fakeIngress{}, &fakeRunner{}, &fakePorts{})
	_, err := svc.ExtendLease(context.Background(), "ghost", exposure.Duration{TTL: time.Hour})
	var nf exposure.ErrLeaseNotFound
	require.ErrorAs(t, err, &nf)
}

func TestExtendLease_CannotResurrectExpiredOrRevokedLease(t *testing.T) {
	for _, status := range []exposure.LeaseStatus{exposure.LeaseExpired, exposure.LeaseRevoked} {
		t.Run(string(status), func(t *testing.T) {
			repo := newFakeRepo()
			svc, clk := newSvc(t, newFakeManifest(), repo, &fakeIngress{}, &fakeRunner{}, &fakePorts{})
			lease, err := repo.Create(context.Background(), exposure.Lease{ID: "lease-" + string(status), Scenario: "svc", ExpiresAt: clk.Now(), Status: exposure.LeaseActive})
			require.NoError(t, err)
			expected := lease
			require.NoError(t, lease.TransitionStatus(status))
			_, err = repo.Save(context.Background(), lease, expected)
			require.NoError(t, err)

			_, err = svc.ExtendLease(context.Background(), lease.ID, exposure.Duration{TTL: time.Hour})
			var invalid exposure.ErrInvalidLeaseTransition
			require.ErrorAs(t, err, &invalid)
			stored, readErr := repo.Get(context.Background(), lease.ID)
			require.NoError(t, readErr)
			require.Equal(t, status, stored.Status, "rejected extension must not change durable status")
		})
	}
}

func TestExpose_IngressFailurePropagates(t *testing.T) {
	svc, _ := newSvc(t, newFakeManifest(), newFakeRepo(), &fakeIngress{err: errors.New("cf down")}, &fakeRunner{}, &fakePorts{port: 1})
	_, _, _, _, err := svc.Expose(context.Background(), exposure.ExposeInput{Scenario: "x"})
	require.Error(t, err)
}

func TestASavedPhoneAddressNeverBecomesPermanent(t *testing.T) {
	for _, expire := range []bool{false, true} {
		ctx := context.Background()
		m := newFakeManifest(internalroutes.Route{ID: "phone", Scenario: "web-console", Subdomain: "web-console", Domain: "example.com", Tier: internalroutes.TierLeased, LocalPort: 21233})
		svc, clk := newSvc(t, m, newFakeRepo(), &fakeIngress{}, &fakeRunner{}, &fakePorts{port: 21233})
		_, err := svc.Reconcile(ctx)
		require.NoError(t, err)
		require.False(t, m.routes["phone"].Enabled)
		lease, _, _, _, err := svc.Expose(ctx, exposure.ExposeInput{Scenario: "web-console", Duration: exposure.Duration{TTL: time.Hour}})
		require.NoError(t, err)
		require.True(t, m.routes["phone"].Enabled)
		if expire {
			clk.Advance(2 * time.Hour)
		} else {
			_, err = svc.RevokeLease(ctx, lease.ID)
			require.NoError(t, err)
		}
		for range 2 {
			_, err = svc.Reconcile(ctx)
			require.NoError(t, err)
		}
		require.Len(t, m.routes, 1)
		require.Equal(t, internalroutes.TierLeased, m.routes["phone"].Tier)
		require.False(t, m.routes["phone"].Enabled)
	}
}

func TestSavedPhoneAddressStaysDisabledWhenActivationFails(t *testing.T) {
	for _, failure := range []string{"runner", "ingress"} {
		m := newFakeManifest(internalroutes.Route{ID: "phone", Scenario: "web-console", Subdomain: "web-console", Domain: "example.com", Tier: internalroutes.TierLeased, LocalPort: 21233})
		ing, runner := &fakeIngress{}, &fakeRunner{}
		if failure == "runner" {
			runner.err = fmt.Errorf("offline")
		} else {
			ing.err = fmt.Errorf("cannot sync")
		}
		repo := newFakeRepo()
		svc, _ := newSvc(t, m, repo, ing, runner, &fakePorts{port: 21233})
		_, _, _, _, err := svc.Expose(context.Background(), exposure.ExposeInput{Scenario: "web-console", Duration: exposure.Duration{TTL: time.Hour}})
		require.Error(t, err)
		require.False(t, m.routes["phone"].Enabled)
		_, err = repo.ActiveForScenario(context.Background(), "web-console")
		require.Error(t, err)
	}
}

func TestInterruptedClosureSurvivesRestartAndCannotStopNextGrant(t *testing.T) {
	ctx := context.Background()
	repo, clk := newRepo(t)
	m, ing := newFakeManifest(), &fakeIngress{}
	start := func() exposure.Service {
		return exposure.NewService(repo, m, ing, &fakeRunner{}, &fakePorts{port: 3110}, clk)
	}
	svc := start()
	in := exposure.ExposeInput{Scenario: "notes", Duration: exposure.Duration{UntilStopped: true}}
	l, _, _, _, err := svc.Expose(ctx, in)
	require.NoError(t, err)
	clk.Advance(48 * time.Hour)
	count, err := svc.Reconcile(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	saved, err := repo.Get(ctx, l.ID)
	require.NoError(t, err)
	require.True(t, saved.UntilStopped())
	ing.err = errors.New("provider unavailable")
	_, err = svc.RevokeLease(ctx, l.ID)
	require.Error(t, err)
	svc = start()
	views, err := svc.ListExposures(ctx)
	require.NoError(t, err)
	require.False(t, views[0].Enabled)
	require.Equal(t, exposure.LeaseClosing, views[0].Lease.Status)
	_, _, _, _, err = svc.Expose(ctx, in)
	require.Error(t, err)
	ing.err = nil
	count, err = svc.Reconcile(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	require.Equal(t, 3, ing.calls)
	_, _, _, _, err = svc.Expose(ctx, in)
	require.NoError(t, err)
	removed, err := svc.RevokeLease(ctx, l.ID)
	require.NoError(t, err)
	require.False(t, removed)
	live, _, err := svc.IsExposed(ctx, "notes")
	require.NoError(t, err)
	require.True(t, live)
}

func TestExactDeadlineAndNoRevivalBeforeSchedulerTick(t *testing.T) {
	ctx := context.Background()
	svc, clk := newSvc(t, newFakeManifest(), newFakeRepo(), &fakeIngress{}, &fakeRunner{}, &fakePorts{port: 3110})
	for _, d := range []exposure.Duration{{TTL: -time.Second}, {ExpiresAt: clk.Now()}, {UntilStopped: true, TTL: time.Hour}} {
		_, _, _, _, err := svc.Expose(ctx, exposure.ExposeInput{Scenario: "notes", Duration: d})
		require.Error(t, err)
	}
	l, _, _, _, err := svc.Expose(ctx, exposure.ExposeInput{Scenario: "notes", Duration: exposure.Duration{UntilStopped: true}})
	require.NoError(t, err)
	end := clk.Now().Add(30 * time.Second)
	changed, err := svc.ExtendLease(ctx, l.ID, exposure.Duration{ExpiresAt: end})
	require.NoError(t, err)
	require.Equal(t, end, changed.ExpiresAt)
	clk.Advance(30 * time.Second)
	live, _, err := svc.IsExposed(ctx, "notes")
	require.NoError(t, err)
	require.False(t, live)
	_, err = svc.ExtendLease(ctx, l.ID, exposure.Duration{UntilStopped: true})
	require.Error(t, err)
}

func TestLocalAppNeverFollowsRedirectsOrStartsAScenario(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" || r.Method != "HEAD" {
			t.Errorf("unexpected local probe %s %s", r.Method, r.URL.Path)
		}
		http.Redirect(w, r, "/login", 302)
	}))
	defer server.Close()
	ctx := context.Background()
	port := server.Listener.Addr().(*net.TCPAddr).Port
	status, owner, err := exposure.CheckLocalApp(ctx, port)
	require.NoError(t, err)
	require.Equal(t, 302, status)
	m := newFakeManifest(internalroutes.Route{ID: "local", Scenario: "journal", Subdomain: "journal", Domain: "example.com", Source: internalroutes.SourceExternal, ServiceTarget: server.URL, Tier: internalroutes.TierLeased})
	runner := &fakeRunner{}
	svc, _ := newSvc(t, m, newFakeRepo(), &fakeIngress{}, runner, &fakePorts{})
	_, _, _, _, err = svc.Expose(ctx, exposure.ExposeInput{Scenario: "journal", LocalOwnerID: owner})
	require.NoError(t, err)
	require.Empty(t, runner.started)
	server.Close()
	count, err := svc.Reconcile(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	require.False(t, m.routes["local"].Enabled)
}

func TestCannotTakeOverExistingGrant(t *testing.T) {
	m := newFakeManifest()
	svc, _ := newSvc(t, m, newFakeRepo(), &fakeIngress{}, &fakeRunner{}, &fakePorts{port: 3333})
	ctx := context.Background()
	lease, _, _, _, err := svc.Expose(ctx, exposure.ExposeInput{Scenario: "notes", RequestedBy: "console"})
	require.NoError(t, err)
	_, _, _, _, err = svc.Expose(ctx, exposure.ExposeInput{Scenario: "notes", RequestedBy: "other"})
	require.Error(t, err)
	views, err := svc.ListExposures(ctx)
	require.NoError(t, err)
	require.Equal(t, lease, *views[0].Lease)
	require.Equal(t, lease.ID, m.routes["gen-route-1"].LeaseID)
}

func TestSensitiveLocalPortsRefusedBeforeConnecting(t *testing.T) {
	for _, port := range []int{22, 25, 2375, 2376, 3306, 5432, 6379, 9222} {
		_, _, err := exposure.CheckLocalApp(context.Background(), port)
		require.ErrorContains(t, err, "sensitive service")
	}
}

func (f *fakeIngress) IsPublished(context.Context, internalroutes.Route) (bool, error) {
	return !f.missing, f.err
}
func TestMissingIngressCannotYieldAShareableURL(t *testing.T) {
	ctx := context.Background()
	svc, _ := newSvc(t, newFakeManifest(), newFakeRepo(), &fakeIngress{missing: true}, &fakeRunner{}, &fakePorts{port: 3333})
	_, _, _, _, err := svc.Expose(ctx, exposure.ExposeInput{Scenario: "notes"})
	require.NoError(t, err)
	published, url, err := svc.IsExposed(ctx, "notes")
	require.NoError(t, err)
	require.False(t, published)
	require.Empty(t, url)
}

type leaseReadFailure struct {
	*fakeRepo
	err error
}

func (r leaseReadFailure) Get(ctx context.Context, id string) (exposure.Lease, error) {
	if id == "unreadable" {
		return exposure.Lease{}, r.err
	}
	return r.fakeRepo.Get(ctx, id)
}

func TestReconcilePreservesReadFailureAndClosesOtherExpiredLeases(t *testing.T) {
	clk := scheduletest.New(time.Now())
	repo := leaseReadFailure{newFakeRepo(), errors.New("read failed")}
	for _, id := range []string{"unreadable", "other"} {
		repo.leases[id] = exposure.Lease{ID: id, Scenario: id, Status: exposure.LeaseActive, ExpiresAt: clk.Now().Add(-time.Hour)}
	}
	svc := exposure.NewService(repo, newFakeManifest(), &fakeIngress{}, &fakeRunner{}, &fakePorts{}, clk)
	count, err := svc.Reconcile(t.Context())
	require.ErrorIs(t, err, repo.err)
	require.Equal(t, 1, count)
	require.Equal(t, exposure.LeaseActive, repo.leases["unreadable"].Status)
	require.Equal(t, exposure.LeaseExpired, repo.leases["other"].Status)
}
