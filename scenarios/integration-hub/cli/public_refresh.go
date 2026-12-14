package main

import (
	"context"
	"errors"
	"fmt"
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
	var wg sync.WaitGroup
	slots := make(chan struct{}, 3)
	failures := make([]error, len(targets))
	for i, server := range targets {
		wg.Go(func() { failures[i] = refreshPublicTarget(ctx, path, server, slots, now, probe) })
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

func refreshPublicTarget(ctx context.Context, path string, server mcpcatalog.Server, slots chan struct{}, now func() time.Time, probe probeFunc) error {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	check, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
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
}
