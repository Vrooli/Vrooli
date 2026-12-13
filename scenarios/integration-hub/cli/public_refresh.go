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
	builtin, err := local.PublicBuiltins()
	if err != nil {
		return err
	}
	var targets []mcpcatalog.Server
	for _, s := range builtin {
		if _, eligible := local.PublicToolServer(s.ID); !eligible || filter != "" && s.ID != filter {
			continue
		}
		targets = append(targets, s)
	}
	if len(targets) == 0 {
		return errors.New("no matching enabled public MCP servers with unchanged built-in definitions")
	}

	var wg sync.WaitGroup
	slots := make(chan struct{}, 3)
	failures := make([]error, len(targets))
	for i, server := range targets {
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				failures[i] = ctx.Err()
				return
			}
			check, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			session, err := probe(check, server.ID)
			if ctx.Err() != nil {
				failures[i] = ctx.Err()
				return
			}
			if saveErr := mcpcatalog.SavePublicDiscovery(path, server, session, now().UTC()); saveErr != nil {
				failures[i] = fmt.Errorf("%s: could not save probe receipt", server.ID)
			} else if err != nil {
				failures[i] = fmt.Errorf("%s: protocol check failed", server.ID)
			}
		})
	}
	wg.Wait()
	return errors.Join(failures...)
}
