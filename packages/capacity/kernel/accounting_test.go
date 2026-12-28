package kernel

import (
	"math"
	"testing"
)

// The totals here are independent of the Lean replay. They exercise the point
// at which subtracting the deficit changes a grant, a queue, or a hold.
func TestReclaimPaysDeficitFirst(t *testing.T) {
	now := at(1000)
	p := VRAM("device")
	h := Host{p: {Total: 24, Reserve: 2, Observed: 17, Sensed: true}}
	ledger := []Lease{
		{ID: "a", Tier: Batch, Deadline: now, Held: Demand{p: 12}, Floor: Demand{p: 7}, Seen: Demand{p: 10}},
		{ID: "b", Tier: Batch, Deadline: now, Held: Demand{p: 10}, Floor: Demand{p: 4}},
	}
	// 7 foreign + 22 held = 29 occupied. Of 11 returned, 7 restore
	// the budget and only 4 remain for new work.
	if held, seen, used := HeldBy(ledger, now, p), Attributed(ledger, now, p), Occupied(17, ledger, now, p); held != 22 || seen != 10 || used != 29 {
		t.Fatalf("held=%d seen=%d used=%d, want 22 10 29", held, seen, used)
	}
	for _, tc := range []struct {
		need int64
		busy bool
		want VerdictKind
	}{
		{4, false, Grant}, {5, false, Deny}, {4, true, Queue}, {5, true, Deny},
	} {
		ledger[1].Active = tc.busy
		r := Request{Tier: Interactive, Rungs: []Demand{{p: tc.need}}}
		got := Decide(Policy{}, h, ledger, now, r)
		if got.Kind != tc.want {
			t.Errorf("need=%d busy=%t got %+v, want %s", tc.need, tc.busy, got, tc.want)
		}
	}
	// Ending b altogether returns 10, enough for 3 more units.
	queued := func(l Lease) bool { return l.ID == "b" }
	if got := WaitsFor(h, ledger, queued, now, Demand{p: 4}); len(got) != 0 {
		t.Errorf("queue cannot make room, yet waiting on %v", got)
	}
	if got := WaitsFor(h, ledger, queued, now, Demand{p: 3}); len(got) != 1 || got[0] != p {
		t.Errorf("queue can make room, got %v", got)
	}
}

func TestUnrepresentableAccountingDoesNotGrant(t *testing.T) {
	now := at(1000)
	p := RAM
	grant := func(amount int64) Lease {
		return Lease{Tier: Batch, Deadline: now, Held: Demand{p: amount}}
	}
	for _, tc := range []struct {
		name   string
		state  PoolState
		ledger []Lease
	}{
		{"held sum", PoolState{Total: 24, Sensed: true}, []Lease{grant(math.MaxInt64), grant(1)}},
		{"occupied sum", PoolState{Total: 24, Observed: 5, Sensed: true}, []Lease{grant(math.MaxInt64)}},
		{"negative grant", PoolState{Total: 24, Sensed: true}, []Lease{grant(-1)}},
		{"negative floor", PoolState{Total: 24, Sensed: true}, []Lease{{Deadline: now, Floor: Demand{p: -1}}}},
		{"negative attribution", PoolState{Total: 24, Sensed: true}, []Lease{{Deadline: now, Seen: Demand{p: -1}}}},
		{"negative total", PoolState{Total: -1, Sensed: true}, nil},
		{"negative reserve", PoolState{Total: 24, Reserve: -1, Sensed: true}, nil},
		{"negative observation", PoolState{Total: 24, Observed: -1, Sensed: true}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := Host{p: tc.state}
			r := Request{Tier: Interactive, Rungs: []Demand{{p: 1}}}
			if got := Decide(Policy{}, h, tc.ledger, now, r); got.Kind != Deny || got.Why != Unsensed {
				t.Errorf("got %+v on malformed accounting", got)
			}
			if free, ok := Free(h, tc.ledger, now, p); ok || free != 0 {
				t.Errorf("got (%d, %v) free on malformed accounting", free, ok)
			}
		})
	}
}

// Two non-negative int64 amounts always add exactly in uint64. Use that as
// an independent oracle for fits, even when reserve + used or total + back
// would overflow the kernel's signed representation.
func TestGrantMatchesWideBudget(t *testing.T) {
	now := at(1000)
	values := []int64{0, 1, 2, 1 << 62, math.MaxInt64 - 1, math.MaxInt64}
	for _, total := range values {
		for _, reserve := range values {
			for _, used := range values {
				h := Host{RAM: {Total: total, Reserve: reserve, Observed: used, Sensed: true}}
				for _, floor := range values {
					if floor > used {
						continue
					}
					ledger := []Lease{{ID: "a", Deadline: now, Tier: Batch, Held: Demand{RAM: used},
						Seen: Demand{RAM: used}, Floor: Demand{RAM: floor}}}
					room, known := Headroom(h, ledger, now, RAM)
					charge := uint64(reserve) + uint64(used)
					if known != (charge <= uint64(total)+math.MaxInt64) {
						t.Fatalf("total=%d reserve=%d used=%d known=%t", total, reserve, used, known)
					}
					for _, need := range values {
						after := uint64(reserve) + uint64(floor)
						want := after <= uint64(total) && uint64(need) <= uint64(total)-after
						r := Request{Tier: Interactive, Rungs: []Demand{{RAM: need}}}
						got := Decide(Policy{}, h, ledger, now, r)
						if got.Granted() != want || got.Kind == Queue {
							t.Fatalf("total=%d reserve=%d used=%d floor=%d need=%d got %+v, want grant=%t",
								total, reserve, used, floor, need, got, want)
						}
						if want {
							required := charge + uint64(need) - min(charge+uint64(need), uint64(total))
							if uint64(room.RequiredReclaim(need)) != required {
								t.Fatalf("balance=%+v need=%d, want exact reclaim %d", room, need, required)
							}
						}
					}
				}
			}
		}
	}
}

func TestMissingIdleEvidenceKeepsGrant(t *testing.T) {
	if got := IdleTarget(20, 16, Absent, true); got != 16 {
		t.Errorf("missing idle evidence reduced the grant to %d", got)
	}
	if BurstDelta(-1, 16) >= 0 || BurstDelta(16, -1) >= 0 {
		t.Error("invalid amount produced a valid burst demand")
	}
	r := Request{Tier: Service, NoReclaim: true, Rungs: []Demand{{RAM: BurstDelta(16, -1)}}}
	if got := Decide(Policy{}, Host{RAM: {Sensed: true, Total: 24}}, nil, at(1000), r); got.Why != Unsized {
		t.Errorf("invalid burst was not rejected as unsized: %+v", got)
	}
}

func TestHeadroomAndForecastCannotWrap(t *testing.T) {
	if got := WithHeadroom(20, 1<<60); got != 1_383_505_805_528_216_372 {
		t.Errorf("representable amount but overflowing product gave %d", got)
	}
	for _, pct := range []int64{-1, 1, math.MaxInt64} {
		if got := WithHeadroom(pct, math.MaxInt64); got != math.MaxInt64 {
			t.Errorf("unrepresentable amount at pct=%d wrapped to %d", pct, got)
		}
	}
	if got := (Balance{Deficit: math.MaxInt64}).RequiredReclaim(1); got != math.MaxInt64 {
		t.Errorf("unrepresentable reclaim amount wrapped to %d", got)
	}
	malformed := []Lease{{Held: Demand{RAM: 10}, Floor: Demand{RAM: -1}}}
	if got := Returned(malformed, RAM); got != 0 {
		t.Errorf("negative floor promised a return of %d", got)
	}
	h := Host{RAM: {Total: math.MaxInt64, Sensed: true}}
	if Quiet(h, Outlook{Expected: Demand{RAM: math.MaxInt64}}, Job{Demand: Demand{RAM: 1}}) {
		t.Error("forecast plus demand wrapped")
	}
}
