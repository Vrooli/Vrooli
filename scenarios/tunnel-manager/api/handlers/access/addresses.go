package access

import (
	"context"
	"fmt"
	"log"
	"strings"

	internalaccess "tunnel-manager/internal/access"
	internalconfig "tunnel-manager/internal/config"
	"tunnel-manager/internal/manifest"
)

// configReader is what the config domain knows about addresses: what is on the
// tunnel, and where /public is open.
type configReader interface {
	GetDrift(ctx context.Context) (internalconfig.DriftReport, error)
	GetAccessStatus(ctx context.Context) (internalconfig.AccessStatus, error)
}

// addressBook joins the manifest with the tunnel. An address counts as
// published when its route is switched on or when the tunnel serves it, so that
// neither a forgotten rule on the tunnel nor a route waiting for its next sync
// is overlooked.
type addressBook struct {
	routes manifest.Reader
	config configReader
	logger *log.Logger
}

func (b addressBook) Addresses(ctx context.Context) ([]internalaccess.Address, error) {
	routes, err := b.routes.List(ctx, manifest.Tier(""))
	if err != nil {
		return nil, err
	}
	var out []internalaccess.Address
	at := map[string]int{}
	for _, r := range routes {
		host := strings.ToLower(strings.TrimPrefix(r.PublicURL(), "https://"))
		at[host] = len(out)
		out = append(out, internalaccess.Address{
			Host:       host,
			Scenario:   r.Scenario,
			Target:     target(r),
			HealthPath: r.HealthPath,

			Enabled:    r.Enabled,
			InManifest: true,
		})
	}

	// A saved switch cannot prove publication or removal. If the provider
	// cannot be read, the caller must show the check as unavailable.
	drift, err := b.config.GetDrift(ctx)
	if err != nil {
		return nil, fmt.Errorf("verify live tunnel addresses: %w", err)
	}
	for _, e := range drift.Entries {
		if !e.Live {
			continue
		}
		host := strings.ToLower(e.Hostname)
		if i, known := at[host]; known {
			out[i].Published, out[i].OnTunnel = true, true
			continue
		}
		at[host] = len(out)
		out = append(out, internalaccess.Address{Host: host, Scenario: e.Scenario, Target: e.ServiceTarget, Published: true, OnTunnel: true})
	}

	status, err := b.config.GetAccessStatus(ctx)
	if err != nil {
		b.logger.Printf("access: it can't be read where /public should be open: %v", err)
	}
	for _, h := range status.Hosts {
		if i, known := at[strings.ToLower(h.Host)]; known {
			out[i].PublicOpen = h.EffectiveBypass
		}
	}
	return out, nil
}

// target is where the tunnel sends a route's requests.
func target(r manifest.Route) string {
	if r.Source == manifest.SourceExternal {
		return r.ServiceTarget
	}
	return fmt.Sprintf("http://localhost:%d", r.LocalPort)
}
