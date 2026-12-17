package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/keycatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// Read the same scoped metadata as status. No mutation, credential access,
// provider request or browser launch is needed to observe a completed handoff.
type connectionReader func(context.Context, string, string) ([]*commonv1.Connection, error)

var readSetupConnections connectionReader = ownerConnections

func inspectSetup(ctx context.Context, c keycatalog.Connector, assertion string, out io.Writer, read connectionReader) (bool, error) {
	rows, err := read(ctx, c.ID, assertion)
	if err != nil {
		return false, err
	}
	if len(rows) > 1 {
		return false, errors.New("multiple connections, select one with integration-hub status --connections-only --connector " + c.ID)
	}
	if len(rows) == 0 {
		return false, nil
	}
	row := rows[0]
	if row.GetConnectorId() != c.ID || row.GetId() == "" {
		return false, errors.New("unexpected connection in Hub response")
	}
	health := connectionHealthFromProto(row)
	if health.Attention {
		return false, nil
	}
	if _, supported := keycatalog.CheckFor(c.ID); supported {
		at, err := time.Parse(time.RFC3339, health.ProviderCheckedAt)
		age := time.Since(at)
		if health.Verification != "accepted" || err != nil || age < 0 || age > 24*time.Hour {
			return false, nil
		}
		fmt.Fprintln(out, c.Name, "stored key fresh, provider accepted at", at.UTC().Format(time.RFC3339))
	} else {
		fmt.Fprintln(out, c.Name, "stored key fresh. Provider acceptance unchecked.", c.ProviderCheckNote)
	}
	return true, nil
}

func setupReadDenied(err error) bool {
	return connect.CodeOf(err) == connect.CodeUnauthenticated || connect.CodeOf(err) == connect.CodePermissionDenied
}

func waitForSetup(ctx context.Context, c keycatalog.Connector, assertion string, out io.Writer, interval time.Duration, read connectionReader) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return fmt.Errorf("setup not confirmed for %s: %w", c.ID, ctx.Err())
		}
		ready, err := inspectSetup(ctx, c, assertion, out, read)
		switch {
		case setupReadDenied(err):
			return errors.New("connection metadata unavailable. Use a verified owner session or request integration-connections-reading for integration-hub:connections/self")
		case err != nil:
			return fmt.Errorf("cannot check setup for %s. Inspect integration-hub status --connections-only --connector %s", c.ID, c.ID)
		case ready:
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("setup not confirmed for %s: %w", c.ID, ctx.Err())
		case <-ticker.C:
		}
	}
}
