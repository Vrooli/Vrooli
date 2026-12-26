package hostpressure

import (
	"sort"
	"strings"
)

func Stranded(processes []Process, swapToResident float64) []Process {
	if swapToResident <= 0 {
		swapToResident = 2
	}
	result := make([]Process, 0, len(processes))
	for _, p := range processes {
		if p.Swapped == 0 || float64(p.Swapped) < float64(p.Resident)*swapToResident {
			continue
		}
		result = append(result, p)
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Swapped > result[j].Swapped })
	return result
}

// SliceStranding is the stranded memory one deepest cgroup slice holds. It
// exists so a host-pressure reading can say *where* the stranded tail lives:
// inside a containment slice whose ceiling is doing its job, or in a slice no
// ceiling covers.
type SliceStranding struct {
	Slice     string `json:"slice"`
	Processes int    `json:"processes"`
	Resident  uint64 `json:"resident_bytes"`
	Swapped   uint64 `json:"swapped_bytes"`
	// Managed is true when the slice is one of the platform's containment
	// slices (vrooli-*), which carry authored ceilings.
	Managed bool `json:"managed"`
}

// StrandedBySlice groups the stranded processes by deepest slice, largest swap
// first. Processes with no readable scope are grouped under "(unknown)" rather
// than being reported as uncontained.
func StrandedBySlice(processes []Process, swapToResident float64) []SliceStranding {
	stranded := Stranded(processes, swapToResident)
	bySlice := map[string]*SliceStranding{}
	for _, p := range stranded {
		slice := p.Scope
		if slice == "" {
			slice = "(unknown)"
		}
		group, ok := bySlice[slice]
		if !ok {
			group = &SliceStranding{Slice: slice, Managed: slice != "(unknown)" && strings.HasPrefix(slice, "vrooli-")}
			bySlice[slice] = group
		}
		group.Processes++
		group.Resident += p.Resident
		group.Swapped += p.Swapped
	}
	out := make([]SliceStranding, 0, len(bySlice))
	for _, group := range bySlice {
		out = append(out, *group)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Swapped > out[j].Swapped })
	return out
}

// StrandedOutsideContainment returns the stranded processes held outside a
// platform containment slice, largest swap first. A process whose scope could
// not be read is excluded: an unread platform must never be reported as an
// unmanaged one, and triage needs names, not a bigger number.
func StrandedOutsideContainment(processes []Process, swapToResident float64, limit int) []Process {
	out := make([]Process, 0)
	for _, p := range Stranded(processes, swapToResident) {
		if p.Scope == "" || strings.HasPrefix(p.Scope, "vrooli-") {
			continue
		}
		out = append(out, p)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
