//go:build linux

package capacity

import (
	"context"
	"strings"

	platformgo "github.com/vrooli/platform-go"
)

// HostScopes reads the units of this host from the kernel's own accounting
// (cgroup v2 on Linux). Other platforms use their own host scope adapter.
type HostScopes struct{}

// Scopes walks the unit tree. A scope is one consumer whatever it holds
// inside; a slice or service is descended into while it has children.
func (HostScopes) Scopes(ctx context.Context) ([]ScopeUse, error) {
	root := platformgo.ScopeRef{Kind: platformgo.ScopeKindCgroup, Path: "/"}
	children, err := platformgo.ScopeChildren(root)
	if err != nil {
		return nil, err
	}
	var out []ScopeUse
	var walk func(refs []platformgo.ScopeRef)
	walk = func(refs []platformgo.ScopeRef) {
		for _, ref := range refs {
			if ctx.Err() != nil {
				return
			}
			if !strings.HasSuffix(ref.Path, ".scope") {
				// A unit that vanished mid-walk has no children and no reading.
				if nested, nestedErr := platformgo.ScopeChildren(ref); nestedErr == nil && len(nested) > 0 {
					walk(nested)
					continue
				}
			}
			occupancy, readErr := platformgo.ScopeOccupancy(ref)
			if readErr != nil || occupancy.Tasks <= 0 {
				continue
			}
			out = append(out, ScopeUse{
				Path: occupancy.Path, Tasks: occupancy.Tasks, ChargedBytes: occupancy.MemoryBytes,
				CacheBytes: occupancy.MemoryCacheBytes, SwapBytes: occupancy.SwapBytes, CPUMicros: occupancy.CPUUsageMicros,
			})
		}
	}
	walk(children)
	return out, ctx.Err()
}

// ScopeOf names the unit pid runs in.
func (HostScopes) ScopeOf(pid int) (string, bool) {
	scope, err := platformgo.ProcessScope(pid)
	return scope, err == nil && scope != ""
}
