package fetch

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"

	"github.com/vrooli/vrooli/packages/capacity"
)

// DiskGrowthGuard turns streaming progress into a lease extension before the
// next chunk is written. The admitted path peaks include staging/final-copy
// headroom; if that bounded headroom is exhausted, it refuses further writes.
type DiskGrowthGuard struct {
	mu        sync.Mutex
	lease     capacity.DiskJobLease
	paths     []capacity.DiskJobPath
	perFile   map[string]int64
	threshold int64
	observed  int64
	expansion int64
	ceiling   int64
}

func NewDiskGrowthGuard(lease capacity.DiskJobLease, request capacity.DiskJobRequest, expansion int, ceiling int64) (*DiskGrowthGuard, error) {
	if lease == nil || len(request.Paths) == 0 {
		return nil, errors.New("disk growth guard requires a live lease and complete path plan")
	}
	if expansion < 1 {
		expansion = 1
	}
	if ceiling <= 0 {
		ceiling = InstallOwnerCeilingBytes
	}
	var rootPeak int64
	for _, path := range request.Paths {
		if diskJobPathHasRole(path.Role, stagingRole) {
			rootPeak = path.PeakBytes
			break
		}
	}
	if rootPeak <= 0 {
		return nil, errors.New("disk growth guard requires the model/adapter staging path")
	}
	return &DiskGrowthGuard{lease: lease, paths: append([]capacity.DiskJobPath(nil), request.Paths...), perFile: map[string]int64{}, threshold: rootPeak / int64(expansion), expansion: int64(expansion), ceiling: ceiling}, nil
}

func (g *DiskGrowthGuard) Observe(ctx context.Context, path string, done, _ int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if done < 0 {
		return fmt.Errorf("disk progress reported a negative byte count")
	}
	key, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	// Count the high-water mark of each file once across retries.
	delta := max(done-g.perFile[key], 0)
	if g.observed > math.MaxInt64-delta {
		return errors.New("disk progress size overflow")
	}
	g.observed += delta
	g.perFile[key] += delta
	total := g.observed
	if total <= g.threshold {
		return nil
	}
	if total > math.MaxInt64/4/g.expansion {
		return fmt.Errorf("observed model acquisition size overflows its bounded lease")
	}
	// Extend by a quarter (at least 1 GiB) beyond what was actually written:
	// the lease tracks real bytes instead of jumping to a multiple of them.
	newThreshold := total + max(total/4, int64(1<<30))
	if newThreshold > math.MaxInt64/2/g.expansion {
		return fmt.Errorf("observed model acquisition size overflows its bounded lease")
	}
	updated := append([]capacity.DiskJobPath(nil), g.paths...)
	estimate, err := chargePaths(updated, newThreshold, newThreshold, g.expansion)
	if err != nil {
		return err
	}
	if estimate > g.ceiling {
		return fmt.Errorf("observed install growth requires %d bytes, above the %d-byte planning ceiling", estimate, g.ceiling)
	}
	if _, err := g.lease.Extend(ctx, updated); err != nil {
		return fmt.Errorf("shared lease extension denied before further writes: %w", err)
	}
	g.paths = updated
	g.threshold = newThreshold
	return nil
}

func diskJobPathHasRole(roles, wanted string) bool {
	for _, role := range strings.Split(roles, ",") {
		if strings.TrimSpace(role) == wanted {
			return true
		}
	}
	return false
}

func DiskGrowthObserver(guard *DiskGrowthGuard) func(context.Context, string, int64, int64) error {
	if guard == nil {
		return nil
	}
	return guard.Observe
}
