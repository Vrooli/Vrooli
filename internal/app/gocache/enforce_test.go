package gocacheapp

import (
	"github.com/vrooli/vrooli/internal/gocache"
	"testing"
	"time"
)

type enforcementFixture struct {
	plans    []gocache.Plan
	receipts []gocache.Receipt
	fresh    []bool
	applied  []ReclaimOptions
}

func (f *enforcementFixture) Plan(cache string, fresh bool) (gocache.Plan, error) {
	if cache != "" {
		panic("alternate store")
	}
	f.fresh = append(f.fresh, fresh)
	p := f.plans[0]
	f.plans = f.plans[1:]
	return p, nil
}
func (f *enforcementFixture) Reclaim(opts ReclaimOptions) (gocache.Receipt, error) {
	f.applied = append(f.applied, opts)
	r := f.receipts[0]
	f.receipts = f.receipts[1:]
	return r, nil
}
func (f *enforcementFixture) run() (Enforcement, error) {
	at := time.Now()
	return enforce(f, func() time.Time { return at }, func(d time.Duration) { at = at.Add(d) })
}
func TestEnforcementRechecksAfterInterruptedAndCompletedPlans(t *testing.T) {
	at := time.Now()
	f := enforcementFixture{
		plans:    []gocache.Plan{{BlockedReason: "live command"}, {StoreID: "a", Token: "first"}, {StoreID: "a", Token: "resume"}, {StoreID: "a", Token: "new growth"}, {StoreID: "a", ScannedAt: &at, BudgetBytes: 100, StoreBytes: 99}},
		receipts: []gocache.Receipt{{StopReason: gocache.StopBlocked, FreedBytes: 7}, {StopReason: gocache.StopComplete, FreedBytes: 30}, {StopReason: gocache.StopComplete, FreedBytes: 5}}}
	out, err := f.run()
	if err != nil || !out.Verified || out.FreedBytes != 42 || out.Attempts != 5 || out.Reason != "" || !f.fresh[3] || !f.fresh[4] || f.fresh[2] {
		t.Fatalf("%+v %+v %v", out, f, err)
	}
	for i, token := range []string{"first", "resume", "new growth"} {
		if op := f.applied[i]; op.Token != token || op.TimeBudget != 3*time.Minute || op.TargetBytes != nil || op.Cache != "" {
			t.Fatal(op)
		}
	}
}
func TestEnforcementNeverTreatsAnIncompleteSweepAsHealthy(t *testing.T) {
	at := time.Now()
	busy := gocache.Plan{BlockedReason: "busy"}
	plan := gocache.Plan{StoreID: "a", Token: "plan"}
	for name, fixture := range map[string]enforcementFixture{
		"blocked":          {plans: []gocache.Plan{busy, busy, busy}},
		"pinned":           {plans: []gocache.Plan{{StoreID: "a", ScannedAt: &at, BudgetBytes: 100, StoreBytes: 101}}},
		"missing scan":     {plans: []gocache.Plan{{StoreID: "a", BudgetBytes: 100}}},
		"failed removals":  {plans: []gocache.Plan{plan}, receipts: []gocache.Receipt{{StopReason: gocache.StopComplete, FailedRemovals: 1}}},
		"identity changed": {plans: []gocache.Plan{plan, {StoreID: "b", Token: "later"}}, receipts: []gocache.Receipt{{StopReason: gocache.StopDeadline}}},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := fixture.run()
			if err == nil || out.Verified {
				t.Fatalf("got %+v %v", out, err)
			}
		})
	}
}
