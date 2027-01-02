package config_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"tunnel-manager/internal/config"
	internalroutes "tunnel-manager/internal/routes"
)

// tunnelNow is an ingress whose next read gives what was pushed last.
type tunnelNow struct{ fakeIngress }

func (f *tunnelNow) PushIngress(ctx context.Context, r []config.IngressRule) error {
	f.live = r
	return f.fakeIngress.PushIngress(ctx, r)
}

func (f *tunnelNow) hosts() []string {
	var out []string
	for _, r := range f.live {
		if r.Hostname != "" {
			out = append(out, r.Hostname)
		}
	}
	slices.Sort(out)
	return out
}

// guard refuses what a test says, and notes what was on the tunnel when it was
// asked.
type guard struct {
	closed  map[string]string
	refuse  func(ask int, host string) string
	err     error
	tunnel  *tunnelNow
	seen    [][]string
	asked   []string
	changed int
}

func (g *guard) Closed(context.Context) (map[string]string, error) { return g.closed, g.err }
func (g *guard) Changed()                                          { g.changed++ }
func (g *guard) Refuse(_ context.Context, hosts []string, _ bool) (map[string]string, error) {
	g.seen, g.asked = append(g.seen, g.tunnel.hosts()), append(g.asked, hosts...)
	out := map[string]string{}
	for _, h := range hosts {
		if g.refuse != nil {
			if why := g.refuse(len(g.seen), h); why != "" {
				out[h] = why
			}
		}
	}
	return out, nil
}

const oldHost, newHost = "old.example.invalid", "new.example.invalid"

func guarded(t *testing.T, g *guard) (config.Service, *tunnelNow, *fakeDNS) {
	t.Helper()
	tunnel := &tunnelNow{fakeIngress{live: []config.IngressRule{
		{Hostname: oldHost, Service: "http://localhost:1"},
		{Hostname: "foreign.example.invalid", Service: "http://localhost:9"},
		{Service: "http_status:404"},
	}}}
	dns := &fakeDNS{}
	svc := newSvcWithDNS(&fakeRepo{cfg: config.TunnelConfig{Mode: config.ModeRemote}},
		&fakeRoutes{routes: []internalroutes.Route{route("old", 1, true), route("new", 2, true)}},
		tunnel, newFakeLedger(), dns, newFakeDNSLedger())
	g.tunnel = tunnel
	svc.(config.Guarded).SetAccessGuard(g)
	return svc, tunnel, dns
}

func TestSyncPublishesANewNameOnlyOnceItsSignInIsProven(t *testing.T) {
	g := &guard{}
	svc, tunnel, dns := guarded(t, g)
	res, err := svc.Sync(context.Background(), false, false)
	require.NoError(t, err)
	require.Equal(t, []string{newHost}, res.Added)
	require.Contains(t, dns.ensured, newHost)
	require.Equal(t, []string{newHost, newHost}, g.asked, "before and right after, and only the new name")
	require.NotContains(t, g.seen[0], newHost)
	require.Contains(t, g.seen[1], newHost)
	require.Contains(t, tunnel.hosts(), newHost)
	require.Equal(t, 1, g.changed)
}

func TestSyncLeavesOutAnOpenNameAndTouchesNoOther(t *testing.T) {
	for name, onlyAfter := range map[string]bool{"open before": false, "open only once it is served": true} {
		t.Run(name, func(t *testing.T) {
			svc, tunnel, _ := guarded(t, &guard{refuse: func(ask int, _ string) string {
				if onlyAfter && ask == 1 {
					return ""
				}
				return "Anyone gets in."
			}})
			res, err := svc.Sync(context.Background(), false, false)
			require.NoError(t, err)
			require.Equal(t, map[string]string{newHost: "Anyone gets in."}, res.Refused)
			require.Empty(t, res.Added)
			require.Contains(t, res.Message, "Anyone gets in.")
			require.Equal(t, []string{"foreign.example.invalid", oldHost}, tunnel.hosts())
		})
	}
}

func TestSyncDoesNotBringAClosedAddressBack(t *testing.T) {
	g := &guard{closed: map[string]string{newHost: "It was open."}}
	svc, tunnel, _ := guarded(t, g)
	res, err := svc.Sync(context.Background(), false, true)
	require.NoError(t, err)
	require.True(t, res.NoChanges)
	require.Equal(t, "It was open.", res.Refused[newHost])
	require.Empty(t, g.asked)
	require.Equal(t, []string{"foreign.example.invalid", oldHost}, tunnel.hosts())

	g.err = errors.New("disk")
	_, err = svc.Sync(context.Background(), false, false)
	require.Error(t, err, "without the list of closed addresses one of them could come back")
}

func TestADryRunAsksNobodyAndPublishesNoRecord(t *testing.T) {
	g := &guard{}
	svc, tunnel, dns := guarded(t, g)
	res, err := svc.Sync(context.Background(), true, false)
	require.NoError(t, err)
	require.Equal(t, []string{newHost}, res.Added)
	require.Empty(t, g.asked)
	require.Empty(t, dns.ensured)
	require.Zero(t, tunnel.pushN)
}

func TestPruningOneNamePublishesNoOther(t *testing.T) {
	svc, tunnel, _ := guarded(t, &guard{})
	_, err := svc.PruneIngress(context.Background(), "foreign.example.invalid")
	require.NoError(t, err)
	require.Equal(t, []string{oldHost}, tunnel.hosts())
}

func TestServeSwitchesOneNameAndNothingElse(t *testing.T) {
	svc, tunnel, dns := guarded(t, &guard{})
	serve := svc.(config.Guarded).Serve
	ctx := context.Background()
	require.NoError(t, serve(ctx, newHost, true))
	require.Equal(t, []string{"foreign.example.invalid", newHost, oldHost}, tunnel.hosts())
	require.NoError(t, serve(ctx, oldHost, false))
	require.Equal(t, []string{"foreign.example.invalid", newHost}, tunnel.hosts())
	pushes := tunnel.pushN
	require.NoError(t, serve(ctx, oldHost, false))
	require.Equal(t, pushes, tunnel.pushN, "already so")
	require.Error(t, serve(ctx, "unknown.example.invalid", true))
	require.Empty(t, dns.ensured)
	require.Empty(t, dns.removed)
}

func TestGrantChangesOnlyOneManagedAddress(t *testing.T) {
	ctx := context.Background()
	g := &guard{}
	svc, tunnel, dns := guarded(t, g)
	before := tunnel.hosts()
	require.Error(t, svc.ApplyGrant(ctx, oldHost, "old", false), "live but unowned")
	require.NoError(t, svc.ApplyGrant(ctx, newHost, "new", true))
	require.Equal(t, []string{newHost, newHost}, g.asked)
	require.Equal(t, []string{newHost}, dns.ensured)
	require.Contains(t, tunnel.hosts(), newHost)
	require.NoError(t, svc.ApplyGrant(ctx, newHost, "new", false))
	require.Equal(t, before, tunnel.hosts())
}

func TestDesktopRejectsStaleGrantAndAllowsWithdrawal(t *testing.T) {
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	svc, tunnel, dns := guarded(t, &guard{})
	before := tunnel.hosts()
	require.Error(t, svc.ApplyGrant(t.Context(), newHost, "new", true))
	require.Equal(t, before, tunnel.hosts())
	require.Empty(t, dns.ensured)
	require.NoError(t, svc.ApplyGrant(t.Context(), newHost, "new", false))
}
