//go:build darwin

package process

import (
	"context"
	"fmt"

	"github.com/vrooli/vrooli/internal/shell"
)

func readActivities(ctx context.Context) (map[int]Activity, error) {
	output, err := shell.NewCommandContext(ctx, "ps", "-axo", "pid=,ppid=,time=,comm=").Output()
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	return parsePS(string(output)), nil
}
