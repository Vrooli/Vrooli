package shopping

import (
	"sort"
	"strings"

	"nutrition-planner/internal/decimalx"
)

const (
	DemandAdded     = "added"
	DemandIncreased = "increased"
	DemandDecreased = "decreased"
	DemandRemoved   = "removed"
)

type DemandChange struct {
	Key, Label, Unit, Kind string
	Before, After, Amount  decimalx.Decimal
}

// PlanDemandChanges compares only recipe demand. Stock, receipts, checkmarks,
// manual items, and price observations do not change whether a meal needs an
// ingredient. An unavailable recipe makes the comparison incomplete, so the
// function returns no claims rather than presenting a partial diff as complete.
func PlanDemandChanges(before, after []Line) []DemandChange {
	previous := make(map[string]Line, len(before))
	next := make(map[string]Line, len(after))
	for _, line := range before {
		if strings.HasPrefix(line.Key, "recipe:") {
			return nil
		}
		if !line.Manual {
			previous[line.Key] = line
		}
	}
	for _, line := range after {
		if strings.HasPrefix(line.Key, "recipe:") {
			return nil
		}
		if !line.Manual {
			next[line.Key] = line
		}
	}
	keys := make(map[string]struct{}, len(previous)+len(next))
	for key := range previous {
		keys[key] = struct{}{}
	}
	for key := range next {
		keys[key] = struct{}{}
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)

	changes := make([]DemandChange, 0)
	zero := decimalx.KnownInt(0)
	for _, key := range ordered {
		old, hadOld := previous[key]
		current, hasCurrent := next[key]
		if !hadOld && hasCurrent {
			old = Line{Amount: zero, Unit: current.Unit}
		}
		if !hasCurrent && hadOld {
			current = Line{Amount: zero, Unit: old.Unit}
		}
		if old.Amount.IsUnknown() || current.Amount.IsUnknown() || old.Unit == "" || current.Unit == "" {
			continue
		}
		beforeAmount := convertPickupAmount(old.Amount, old.Unit, current.Unit)
		if beforeAmount.IsUnknown() {
			continue
		}
		cmp, err := decimalx.Compare(current.Amount, beforeAmount)
		if err != nil || cmp == 0 {
			continue
		}
		kind := DemandIncreased
		amount := current.Amount
		if !hasCurrent {
			kind = DemandRemoved
			amount, err = decimalx.Sub(beforeAmount, current.Amount)
		} else if !hadOld {
			kind = DemandAdded
		} else if cmp < 0 {
			kind = DemandDecreased
			amount, err = decimalx.Sub(beforeAmount, current.Amount)
		} else {
			amount, err = decimalx.Sub(current.Amount, beforeAmount)
		}
		if err != nil {
			continue
		}
		label := current.Label
		if !hasCurrent {
			label = old.Label
		}
		changes = append(changes, DemandChange{Key: key, Label: label, Unit: current.Unit, Kind: kind,
			Before: beforeAmount, After: current.Amount, Amount: amount})
	}
	return changes
}
