// Package manageddns contains the scenario-to-cloud client for the typed DNS
// capability owned by tunnel-manager. Provider credentials stay with the
// tunnel-manager credential authority.
package manageddns

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"

	"connectrpc.com/connect"
	configv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config"
	configconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
)

type Client struct {
	resolve func(context.Context) (string, error)
}

func New(baseURL string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &Client{resolve: func(ctx context.Context) (string, error) {
		if baseURL != "" {
			return baseURL, nil
		}
		return discovery.ResolveScenarioURLDefault(ctx, "tunnel-manager")
	}}
}

// Discover only when an approved manifest opts into managed DNS. Re-resolve
// for each operation so a restarted owner never leaves a stale local port.
func (c *Client) owner(ctx context.Context) (configconnect.ConfigServiceClient, error) {
	base, err := c.resolve(ctx)
	if err != nil || strings.TrimSpace(base) == "" {
		return nil, errors.New("Tunnel Manager is unavailable. Open it to check Cloudflare DNS access, then retry")
	}
	httpClient := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return configconnect.NewConfigServiceClient(httpClient, base), nil
}

func (c *Client) Ensure(ctx context.Context, profile, hostname, recordType, content, owner string, ttl int, proxied, dryRun bool) (string, bool, error) {
	config, err := c.owner(ctx)
	if err != nil {
		return "", false, err
	}
	resp, err := config.EnsureDNSRecord(ctx, connect.NewRequest(&configv1.EnsureDNSRecordRequest{
		ProviderProfile: profile, Hostname: hostname, Type: recordType, Content: content,
		Ttl: int32(ttl), Proxied: proxied, Owner: owner, DryRun: dryRun,
	}))
	if err != nil {
		return "", false, err
	}
	if ack := resp.Msg; ack.ProviderProfile != profile || ack.Hostname != hostname || ack.Type != recordType || ack.Owner != owner || ack.DryRun != dryRun || (!dryRun && strings.TrimSpace(ack.RecordId) == "") {
		return "", false, errors.New("Tunnel Manager did not confirm the requested DNS record")
	}
	return resp.Msg.RecordId, resp.Msg.Created, nil
}

func (c *Client) Update(ctx context.Context, profile, hostname, recordType, content, owner string, ttl, priority int, proxied, dryRun bool) (string, error) {
	config, err := c.owner(ctx)
	if err != nil {
		return "", err
	}
	resp, err := config.UpdateDNSRecord(ctx, connect.NewRequest(&configv1.UpdateDNSRecordRequest{ProviderProfile: profile, Hostname: hostname, Type: recordType, Content: content, Ttl: int32(ttl), Priority: int32(priority), Proxied: proxied, Owner: owner, DryRun: dryRun}))
	if err != nil {
		return "", err
	}
	return resp.Msg.RecordId, nil
}

type SPFResult struct {
	RecordID   string
	Merged     string
	LookupCost int
	Changed    bool
}

func (c *Client) EnsureSPF(ctx context.Context, profile, hostname, mechanism, owner string, ttl int, dryRun bool) (SPFResult, error) {
	config, err := c.owner(ctx)
	if err != nil {
		return SPFResult{}, err
	}
	resp, err := config.EnsureSPFRecord(ctx, connect.NewRequest(&configv1.EnsureSPFRecordRequest{ProviderProfile: profile, Hostname: hostname, Mechanism: mechanism, Ttl: int32(ttl), Owner: owner, DryRun: dryRun}))
	if err != nil {
		return SPFResult{}, err
	}
	return SPFResult{RecordID: resp.Msg.RecordId, Merged: resp.Msg.MergedValue, LookupCost: int(resp.Msg.LookupCost), Changed: resp.Msg.Changed}, nil
}
