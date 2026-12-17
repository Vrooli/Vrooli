package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

type probeFunc func(context.Context, string) (*mcpcatalog.PublicSession, error)

// Bulk refresh only uses unchanged, enabled public built-ins. Custom targets,
// credentials and process launches require explicit individual probes.
func refreshPublic(ctx context.Context, path, filter string, local mcpcatalog.Catalog, now func() time.Time, probe probeFunc) error {
	targets, err := publicRefreshTargets(local, filter)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return errors.New("no matching enabled public MCP servers with unchanged built-in definitions")
	}
	return refreshTargets(ctx, targets, func(check context.Context, server mcpcatalog.Server) error {
		session, err := probe(check, server.ID)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if saveErr := mcpcatalog.SavePublicDiscovery(path, server, session, now().UTC()); saveErr != nil {
			return fmt.Errorf("%s: could not save probe receipt", server.ID)
		}
		if err != nil {
			return fmt.Errorf("%s: protocol check failed", server.ID)
		}
		return nil
	})
}

type hostProbe func(context.Context, mcpcatalog.Server) (mcpcatalog.ProbeResult, error)

func refreshHost(ctx context.Context, path, filter string, local mcpcatalog.Catalog, now func() time.Time, probe hostProbe) error {
	builtin, err := mcpcatalog.Load("")
	if err != nil {
		return err
	}
	var targets []mcpcatalog.Server
	for _, s := range builtin.Servers {
		if !s.Enabled || s.Auth.ManagedBy != "mcp_host" || s.Transport != "http" || !strings.HasPrefix(s.URL, "https://") || len(s.Headers)+len(s.Env) != 0 || (filter != "" && s.ID != filter) {
			continue
		}
		if current, ok := local.Lookup(s.ID); ok && reflect.DeepEqual(current, s) {
			targets = append(targets, s)
		}
	}
	if len(targets) == 0 {
		return errors.New("no matching unchanged host-managed HTTP built-ins")
	}
	return refreshTargets(ctx, targets, func(check context.Context, server mcpcatalog.Server) error {
		result, failure := probe(check, server)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := mcpcatalog.SaveProbeOutcome(path, server, result, failure, now()); err != nil {
			return fmt.Errorf("%s: could not save probe receipt", server.ID)
		}
		// An anonymous denial is a completed check. --check evaluates readiness separately.
		if mcpcatalog.ProbeState(failure) == "probe_failed" {
			return fmt.Errorf("%s: anonymous protocol check failed", server.ID)
		}
		return nil
	})
}

func refreshTargets(ctx context.Context, targets []mcpcatalog.Server, run func(context.Context, mcpcatalog.Server) error) error {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 3)
	failures := make([]error, len(targets))
	for i, server := range targets {
		wg.Go(func() { failures[i] = boundedRefresh(ctx, server, slots, run) })
	}
	wg.Wait()
	return errors.Join(failures...)
}

func publicRefreshTargets(local mcpcatalog.Catalog, filter string) ([]mcpcatalog.Server, error) {
	builtin, err := local.PublicBuiltins()
	if err != nil {
		return nil, err
	}
	targets := make([]mcpcatalog.Server, 0, len(builtin))
	for _, server := range builtin {
		if _, eligible := local.PublicToolServer(server.ID); eligible && (filter == "" || server.ID == filter) {
			targets = append(targets, server)
		}
	}
	return targets, nil
}

func boundedRefresh(ctx context.Context, server mcpcatalog.Server, slots chan struct{}, run func(context.Context, mcpcatalog.Server) error) error {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	check, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return run(check, server)
}
