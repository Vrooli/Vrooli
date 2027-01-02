package gocacheapp

import (
	"fmt"
	"time"

	"github.com/vrooli/vrooli/internal/gocache"
)

// Enforcement is the scheduler-facing outcome. A completed plan does not
// prove the store met its budget. Concurrent builds can grow it as we sweep.
type Enforcement struct {
	Attempts    int    `json:"attempts"`
	FreedBytes  int64  `json:"freed_bytes"`
	StoreBytes  int64  `json:"store_bytes"`
	BudgetBytes int64  `json:"budget_bytes"`
	Verified    bool   `json:"verified"`
	Reason      string `json:"reason,omitempty"`
}

type budgetOwner interface {
	Plan(string, bool) (gocache.Plan, error)
	Reclaim(ReclaimOptions) (gocache.Receipt, error)
}

// Enforce checks only the current user's effective cache, under the declared
// policy. Each retry reacquires the owner plan and runs the live audit.
func (s Service) Enforce() (Enforcement, error) {
	return enforce(s, s.now, time.Sleep)
}

func enforce(owner budgetOwner, now func() time.Time, pause func(time.Duration)) (Enforcement, error) {
	var out Enforcement
	end := now().Add(15 * time.Minute)
	stalls := 0
	fresh := false
	var storeID string
	for out.Attempts < 16 && stalls < 3 && now().Before(end) {
		if out.Attempts > 0 && !fresh {
			delay := [...]time.Duration{10 * time.Second, 20 * time.Second, time.Minute}[stalls]
			if !now().Add(delay).Before(end) {
				break
			}
			pause(delay)
		}
		out.Attempts++
		p, err := owner.Plan("", fresh)
		if err != nil {
			return out, err
		}
		if p.BlockedReason != "" {
			out.Reason = p.BlockedReason
			stalls++
			fresh = false
			continue
		}
		if p.StoreID == "" || (storeID != "" && p.StoreID != storeID) {
			return out, fmt.Errorf("cache identity missing or changed during enforcement")
		}
		storeID = p.StoreID
		out.StoreBytes, out.BudgetBytes = p.StoreBytes, p.BudgetBytes
		if p.Token == "" {
			if p.ScannedAt == nil || p.BudgetBytes <= 0 {
				return out, fmt.Errorf("cache size or budget unavailable")
			}
			if p.StoreBytes <= p.BudgetBytes {
				out.Verified = true
				out.Reason = ""
				return out, nil
			}
			out.Reason = "over budget with no eligible idle entries"
			break
		}
		remaining := end.Sub(now())
		if remaining <= 0 {
			break
		}
		r, err := owner.Reclaim(ReclaimOptions{Token: p.Token, TimeBudget: min(remaining, 3*time.Minute)})
		out.FreedBytes += r.FreedBytes
		if err != nil {
			return out, err
		}
		if r.FailedRemovals != 0 {
			return out, fmt.Errorf("cache removal failures: %d", r.FailedRemovals)
		}
		out.Reason = r.StopReason
		if r.BlockedReason != "" {
			out.Reason = r.BlockedReason
		}
		switch r.StopReason {
		case gocache.StopComplete, gocache.StopBlocked, gocache.StopBusy, gocache.StopDeadline, gocache.StopLockTimeout:
		default:
			return out, fmt.Errorf("unexpected cache reclaim result %q", r.StopReason)
		}
		if r.FreedBytes > 0 {
			stalls = 0
		} else {
			stalls++
		}
		fresh = r.StopReason == gocache.StopComplete
	}
	if out.Reason == "" || out.Reason == gocache.StopComplete {
		out.Reason = "budget verification incomplete"
	}
	return out, fmt.Errorf("Go cache budget unverified: %s", out.Reason)
}
