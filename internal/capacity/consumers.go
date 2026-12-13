package capacity

import (
	"context"
	"path"
	"sort"
	"strings"
	"time"

	platformgo "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/packages/capacity/callerid"
)

// Consumer is one unit of the host's process tree as the kernel accounts it:
// a scenario service, a resource component, an agent session, or a unit that
// is not Vrooli's. It answers "who is using the machine", with or without a
// claim: admission counts unclaimed use as occupied, and this names it.
//
// A figure that could not be read is Unread, never zero.
type Consumer struct {
	// Scope is the unit's cgroup path. Kind and Name are its Vrooli identity
	// (callerid.Scope): Name is stable across restarts.
	// Instance is what the unit's name carries beyond Name: a session or
	// start identifier that tells two units of one name apart.
	Scope    string `json:"scope"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Instance string `json:"instance,omitempty"`
	// Tasks is how many threads the unit runs.
	Tasks int64 `json:"tasks"`
	// MemoryBytes is memory the kernel cannot drop without swapping.
	// CacheBytes is the rest of the unit's charge: file cache, which gives
	// way under pressure. SwapBytes is what has already been swapped out.
	// Admission's occupied figure for RAM counts MemoryBytes, not CacheBytes.
	MemoryBytes int64 `json:"memory_bytes"`
	CacheBytes  int64 `json:"cache_bytes"`
	SwapBytes   int64 `json:"swap_bytes"`
	// CPUMillis is CPU use over the measured window, in thousandths of a core.
	CPUMillis int64 `json:"cpu_millis"`
	// Claims counts the active claims the unit holds; Claimed is what they
	// reserve, by resource kind (bytes, or thousandths of a core for CPU).
	Claims  int              `json:"claims"`
	Claimed map[string]int64 `json:"claimed,omitempty"`
}

// Unread is a Consumer figure the host did not expose.
const Unread int64 = -1

// ScopeUse is one unit's accounting at one moment. A negative figure was not
// read.
type ScopeUse struct {
	Path         string
	Tasks        int64
	ChargedBytes int64
	CacheBytes   int64
	SwapBytes    int64
	CPUMicros    int64
}

// ScopeSource reads the host's units. Scopes lists every unit that holds
// processes with its accounting; ScopeOf names the unit a process runs in.
type ScopeSource interface {
	Scopes(ctx context.Context) ([]ScopeUse, error)
	ScopeOf(pid int) (string, bool)
}

// Consumers joins two readings of the host's units, taken window apart, with
// the active ledger. The later reading gives each unit's tasks and memory, the
// difference gives its CPU rate, and each claim is placed on the unit its
// holder runs in (a resident claim with no recorded holder, on its resource's
// own scope). Units are returned largest memory first.
func Consumers(before, after []ScopeUse, window time.Duration, ledger []CapacityClaim, scopeOf func(pid int) (string, bool)) []Consumer {
	earlier := make(map[string]ScopeUse, len(before))
	for _, use := range before {
		earlier[use.Path] = use
	}
	out := make([]Consumer, 0, len(after))
	index := make(map[string]int, len(after))
	resourceScope := map[string]int{}
	for _, use := range after {
		kind, name := callerid.Scope(use.Path)
		consumer := Consumer{
			Scope: use.Path, Kind: kind, Name: name, Instance: scopeInstance(use.Path, name),
			Tasks: readOr(use.Tasks), MemoryBytes: Unread, CacheBytes: readOr(use.CacheBytes),
			SwapBytes: readOr(use.SwapBytes), CPUMillis: Unread,
		}
		if use.ChargedBytes >= 0 && use.CacheBytes >= 0 {
			consumer.MemoryBytes = max(use.ChargedBytes-use.CacheBytes, 0)
		}
		if prior, seen := earlier[use.Path]; seen && window > 0 && prior.CPUMicros >= 0 && use.CPUMicros >= prior.CPUMicros {
			consumer.CPUMillis = (use.CPUMicros - prior.CPUMicros) * 1000 / window.Microseconds()
		}
		if owner, ok := resourceScopeOwner(path.Base(use.Path)); ok {
			resourceScope[owner] = len(out)
		}
		index[use.Path] = len(out)
		out = append(out, consumer)
	}
	for _, claim := range ledger {
		at, placed := -1, false
		if claim.Holder.local() && scopeOf != nil {
			if scope, ok := scopeOf(claim.Holder.PID); ok {
				at, placed = index[scope]
			}
		}
		if !placed && claim.OwnerKind == OwnerKindResource {
			at, placed = resourceScope[claim.OwnerID]
		}
		if !placed {
			continue
		}
		out[at].Claims++
		if out[at].Claimed == nil {
			out[at].Claimed = map[string]int64{}
		}
		out[at].Claimed[claim.ResourceKind] += claim.AmountBytes
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].MemoryBytes != out[j].MemoryBytes {
			return out[i].MemoryBytes > out[j].MemoryBytes
		}
		return out[i].Scope < out[j].Scope
	})
	return out
}

// scopeInstance is the part of a unit's file name that follows its stable
// name: "150ddb11…" for "vrooli-agent-claude-code-150ddb11….scope".
func scopeInstance(scope, name string) string {
	unit := path.Base(scope)
	unit = strings.TrimSuffix(unit, path.Ext(unit))
	at := strings.LastIndex(unit, name)
	if at < 0 {
		return ""
	}
	return strings.TrimPrefix(unit[at+len(name):], "-")
}

func readOr(value int64) int64 {
	if value < 0 {
		return Unread
	}
	return value
}

// HostScopes reads the units of this host from the kernel's own accounting
// (cgroup v2 on Linux). Other platforms report platformgo.ErrUnsupported.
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
