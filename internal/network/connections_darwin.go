//go:build darwin

package network

import (
	"context"
	"fmt"

	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
)

// captureConnections takes the connections from netstat, which sees every
// user's, and their owners from lsof, which sees only this user's.
func captureConnections(ctx context.Context) ([]Connection, error) {
	ctx, cancel := context.WithTimeout(ctx, tuning.ListenerEnrichmentTimeout())
	defer cancel()
	output, err := shell.NewCommandContext(ctx, "netstat", "-an", "-p", "tcp").Output()
	if err != nil {
		return nil, fmt.Errorf("read connections: %w", err)
	}
	connections := parseNetstatEstablished(string(output))
	// lsof exits with an error when it finds nothing or may not look somewhere.
	// What it did print still counts; the rest stays without an owner.
	owned, _ := shell.NewCommandContext(ctx, "lsof", "-nP", "-iTCP", "-sTCP:ESTABLISHED", "-Fpn").Output()
	owners := parseLsofEstablished(string(owned))
	for i := range connections {
		connections[i].PID = owners[[2]string{connections[i].Local.String(), connections[i].Remote.String()}]
	}
	return connections, nil
}
