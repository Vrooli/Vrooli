package config_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"tunnel-manager/internal/config"
)

type interruptedDNS struct {
	fakeDNS
	fault error
}

func (d *interruptedDNS) RemoveRecord(ctx context.Context, host string) (bool, error) {
	if d.fault != nil {
		return false, d.fault
	}
	return d.fakeDNS.RemoveRecord(ctx, host)
}

func TestPruneRetriesProviderCleanupEvenAfterIngressDisappears(t *testing.T) {
	ctx := context.Background()
	const host = "journal.example.invalid"
	provider := &interruptedDNS{fault: errors.New("provider unavailable")}
	repo := &fakeRepo{cfg: config.TunnelConfig{Mode: config.ModeRemote}}
	ingress := &fakeIngress{live: []config.IngressRule{{Hostname: host, Service: "http://localhost:3210"}, {Service: "http_status:404"}}}
	ledger := newFakeLedger(config.LedgerEntry{Hostname: host, Owner: config.OwnerManaged})
	dns := newFakeDNSLedger(host)
	service := newSvcWithDNS(repo, &fakeRoutes{}, ingress, ledger, provider, dns)
	_, err := service.Sync(ctx, false, true)
	require.ErrorIs(t, err, provider.fault)
	require.Contains(t, ledger.entries, host)
	require.Contains(t, dns.entries, host)
	ingress.live = ingress.pushed
	require.NotEmpty(t, ingress.live)
	_, err = service.PruneIngress(ctx, host)
	require.ErrorIs(t, err, provider.fault)
	require.Contains(t, ledger.entries, host)
	provider.fault = nil
	removed, err := service.PruneIngress(ctx, host)
	require.NoError(t, err)
	require.True(t, removed)
	require.Equal(t, []string{host}, provider.removed)
	require.Empty(t, dns.entries)
	require.Empty(t, ledger.entries)
	require.Equal(t, 1, ingress.pushN)
}
