//go:build rehearsal && linux

package rehearsal

import (
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/pretend"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	costsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

var (
	seed  = flag.Uint64("rehearsal.seed", 1, "which random walk")
	walks = flag.Int("rehearsal.walks", 4, "how many walks")
	steps = flag.Int("rehearsal.steps", 40, "presses in each walk")
)

// TestWander presses random buttons and checks after each one that no figure
// is untrue and that nothing passes the limit.
func TestWander(real *testing.T) {
	for walk := range uint64(*walks) {
		at := *seed + walk
		real.Run(fmt.Sprint(at), func(one *testing.T) {
			w := &wander{person: ready(one), chance: rand.New(rand.NewPCG(at, 0)), agreed: map[string]int64{}}
			w.setLimit("EUR", 1)
			w.was = w.look()
			for range *steps {
				w.press()
				if w.Failed() {
					break
				}
			}
			if w.Failed() {
				one.Logf("repeat it with: go test -tags rehearsal -count=1 -run TestWander ./rehearsal -rehearsal.seed=%d -rehearsal.walks=1\nthe last presses: %s", at, strings.Join(w.trail[max(0, len(w.trail)-8):], " > ")+"\n"+fmt.Sprint(w.list(), w.month().GetRows()))
				return
			}
			w.tidy()
		})
	}
}

type wander struct {
	person
	chance *rand.Rand
	trail  []string
	was    view
	// asked counts what was agreed to that makes a server, and agreed is the
	// highest "at most" each computer was shown with.
	asked  int
	agreed map[string]int64
}

// view is what a person is told about money at one moment.
type view struct {
	spent, due, limit int64
	rows              []*costsv1.CostRow
}

func (w *wander) press() {
	var rentals []*computersv1.Computer
	for _, c := range w.list() {
		if c.GetRental() != nil {
			rentals = append(rentals, c)
		}
	}
	hours := time.Duration(1+w.chance.IntN(30)) * time.Hour
	on := func(c *rentalv1.Change) *rentalv1.Change {
		if len(rentals) > 0 {
			c.ComputerId = rentals[w.chance.IntN(len(rentals))].GetId()
		}
		return c
	}
	var c *rentalv1.Change
	switch pick := w.chance.IntN(20); {
	case pick < 5 || len(rentals) == 0:
		offers := []string{small, "hetzner/nbg1/cx33", "hetzner/fsn1/ccx23"}
		c = rent(offers[w.chance.IntN(3)], fmt.Sprintf("Computer %d", len(w.trail)), hours)
	case pick < 6:
		c = keep(small, fmt.Sprintf("Computer %d", len(w.trail)))
	case pick < 9:
		c = on(until("", time.Now().Add(hours)))
	case pick < 10:
		c = on(&rentalv1.Change{Action: &rentalv1.Change_Keep{Keep: &rentalv1.Keep{}}})
	case pick < 13:
		c = on(endNow(""))
	case pick < 14:
		c = on(&rentalv1.Change{Action: &rentalv1.Change_Park{Park: &rentalv1.Park{}}})
	case pick < 15:
		c = on(&rentalv1.Change{Action: &rentalv1.Change_BringBack{BringBack: &rentalv1.BringBack{Duration: durationpb.New(hours)}}})
	case pick < 16:
		w.does("the provider's clock moves two minutes")
		w.tell(pretend.Control{Provider: hetzner, Advance: 120})
	case pick < 17:
		fault := []pretend.Fault{{Method: "POST", Path: "/servers", Times: 1, LoseReply: true}, {Status: 503, Times: 2}, {Method: "DELETE", Times: 1, LoseReply: true}}[w.chance.IntN(3)]
		w.does(fmt.Sprintf("the provider fails: %+v", fault))
		w.tell(pretend.Control{Provider: hetzner, Fault: &fault})
	case pick < 18:
		w.does("Compute Manager is killed and starts again")
		w.manager.kill()
		w.startManager()
	default:
		w.does("wait")
		time.Sleep(time.Duration(w.chance.IntN(2000)) * time.Millisecond)
	}
	if c != nil {
		w.does(protojson.MarshalOptions{}.Format(c))
		seen, err := w.review(c)
		if err == nil {
			key := uuid.NewString()
			// Counted before the press: its answer may be lost.
			switch c.GetAction().(type) {
			case *rentalv1.Change_Rent, *rentalv1.Change_BringBack:
				w.asked++
			}
			var done *rentalv1.Operation
			done, err = w.apply(seen.GetDigest(), key)
			if err == nil {
				id := done.GetComputerId()
				w.agreed[id] = max(w.agreed[id], seen.GetAtMost().GetMicros())
			}
			if err == nil && seen.GetGate() != rentalv1.Gate_GATE_UNSPECIFIED {
				w.Errorf("it said no (%v) and then did it", seen.GetGate())
			}
			if err == nil && w.chance.IntN(4) == 0 {
				_, err = w.apply(seen.GetDigest(), key)
			}
		}
		if code := connect.CodeOf(err); err != nil && (code == connect.CodeUnknown || code == connect.CodeInternal) {
			w.Errorf("it breaks: %v", err)
		}
	}
	now := w.look()
	if now.due > max(w.was.due, now.limit) {
		w.Errorf("passes the limit of %d: %d to %d", now.limit, w.was.due, now.due)
	}
	// Only a provider's own bill may correct it, and none comes within a walk.
	if now.spent < w.was.spent {
		w.Errorf("spent went down from %d to %d after %q%s", w.was.spent, now.spent, w.trail[len(w.trail)-1], shrunk(w.was.rows, now.rows))
	}
	w.was = now
	w.compare(now)
}

// shrunk names what became cheaper.
func shrunk(was, now []*costsv1.CostRow) (said string) {
	for _, old := range was {
		left := int64(0)
		for _, row := range now {
			if row.GetId() == old.GetId() {
				left = row.GetSoFar().GetMicros()
			}
		}
		if left < old.GetSoFar().GetMicros() {
			said += fmt.Sprintf("; %s (%s) from %d to %d", old.GetId(), old.GetName(), old.GetSoFar().GetMicros(), left)
		}
	}
	return said
}

// compare holds what a person is told against the provider's own record.
func (w *wander) compare(told view) {
	w.Helper()
	cloud := w.cloud(hetzner)
	charged, made, gone := 0.0, 0, map[string]bool{}
	for _, c := range cloud.Charges {
		charged += c.Amount
		gone[c.ID] = !c.GoneAt.IsZero()
		if c.Kind == "server" {
			made++
		}
	}
	if made > w.asked {
		w.Errorf("%d servers were made for %d agreed prices", made, w.asked)
	}
	if most := float64(told.limit) / 1e6; charged > most+0.005 {
		w.Errorf("the provider charged %.4f, over the limit of %.4f", charged, most)
	}
	receipts, err := w.ended()
	check(w, err)
	for _, r := range receipts {
		for _, g := range r.GetGone() {
			if was, known := gone[g.GetProviderResourceId()]; r.GetReallyGone() && known && !was {
				w.Errorf("%s is said to be really gone, and its %s %s is there", r.GetComputerName(), g.GetKind(), g.GetProviderResourceId())
			}
		}
	}
	// A create or a delete on its way settles in a moment.
	var servers, on, open int
	for end := time.Now().Add(15 * time.Second); ; pause() {
		on, open = 0, 0
		servers = len(w.cloud(hetzner).Machines)
		for _, c := range w.list() {
			switch {
			case c.GetRental() == nil || c.GetState() == computersv1.ComputerState_COMPUTER_STATE_NEVER_STARTED || c.GetState() == computersv1.ComputerState_COMPUTER_STATE_PARKED:
			case c.GetState() == computersv1.ComputerState_COMPUTER_STATE_ON:
				on, open = on+1, open+1
			default:
				open++
			}
		}
		if on <= servers && servers <= open {
			return
		}
		if time.Now().After(end) {
			w.Errorf("the provider has %d servers, and a person sees %d on and %d open", servers, on, open)
			return
		}
	}
}

func (w *wander) does(what string) { w.trail = append(w.trail, what) }

// look reads everything a person can, and checks that it hangs together.
func (w *wander) look() view {
	w.Helper()
	// Things end while this reads, so what ended is read before what is on.
	receipts, err := w.ended()
	check(w, err)
	month, limit := w.month(), w.due()
	var rows, days int64
	for _, r := range month.GetRows() {
		rows += r.GetSoFar().GetMicros()
	}
	for _, d := range month.GetDays() {
		days += d.GetUsed().GetMicros() + d.GetUnused().GetMicros()
	}
	spent := month.GetSoFar().GetMicros()
	if rows != spent || days != spent {
		w.Errorf("spent is %d, its rows %d and its days %d", spent, rows, days)
	}
	if limit.GetDue().GetMicros() < spent {
		w.Errorf("spent and promised, %d, is less than spent, %d", limit.GetDue().GetMicros(), spent)
	}
	shown := []proto.Message{month, limit}
	listed, all := map[string]bool{}, w.list()
	for _, c := range all {
		if listed[c.GetId()] {
			w.Errorf("%s is listed twice", c.GetId())
		}
		listed[c.GetId()] = true
		shown = append(shown, c)
	}
	for _, r := range receipts {
		shown = append(shown, r)
		if listed["rental:"+r.GetRentalId()] {
			w.Errorf("%s is on and has ended", r.GetComputerName())
		}
	}
	for _, one := range shown {
		if odd := neverShown.FindString(protojson.Format(one)); odd != "" {
			w.Errorf("shows %q: %v", odd, one)
		}
	}
	return view{spent, limit.GetDue().GetMicros(), limit.GetMonthly().GetMicros(), month.GetRows()}
}

// tidy ends everything, as a person would, and compares with the provider.
func (w *wander) tidy() {
	defer func() {
		if w.Failed() {
			for _, c := range w.list() {
				w.Logf("listed: %s %v, %v", c.GetId(), c.GetState(), c.GetStillCharging())
				ops, _ := w.rentals.ListOperations(w.Context(), connect.NewRequest(&rentalv1.ListOperationsRequest{ComputerId: c.GetId()}))
				for _, o := range ops.Msg.GetOperations() {
					w.Logf("  %T %v %q %v", o.GetChange().GetAction(), o.GetState(), o.GetReason(), o.GetSteps())
				}
			}
			w.Logf("presses: %s", strings.Join(w.trail, " > "))
		}
	}()
	w.tell(pretend.Control{Provider: hetzner, ClearFaults: true, Advance: 300})
	waiting := 0
	w.until("everything to end", 100*time.Second, func() bool {
		waiting = 0
		open := slices.DeleteFunc(w.list(), func(c *computersv1.Computer) bool {
			return c.GetRental() == nil || c.GetState() == computersv1.ComputerState_COMPUTER_STATE_NEVER_STARTED
		})
		for _, c := range open {
			if w.lostCreate(c.GetId()) {
				waiting++
			}
			if seen, err := w.review(endNow(c.GetId())); err == nil && seen.GetGate() == rentalv1.Gate_GATE_UNSPECIFIED {
				if _, err := w.apply(seen.GetDigest(), uuid.NewString()); err != nil && !errors.Is(err, w.Context().Err()) {
					w.Logf("ending %s: %v", c.GetName(), err)
				}
			}
		}
		return len(open) == waiting
	})
	if waiting > 0 {
		w.skip("comparing a walk that ended a computer whose create reply was lost", "It is looked for during 15 minutes. That no server is left was checked")
		if left := w.cloud(hetzner).Machines; len(left) > 0 {
			w.Errorf("%d servers are left", len(left))
		}
		return
	}
	w.agree()
	charged, most := 0.0, 0.0
	for _, c := range w.cloud(hetzner).Charges {
		charged += c.Amount
	}
	for _, one := range w.agreed {
		most += float64(one) / 1e6
	}
	if charged > most+0.005 {
		w.Errorf("the provider charged %.4f, and %.4f was the most anyone agreed to", charged, most)
	}
}

// lostCreate is true for a rental that is being ended while nobody knows
// whether the provider made its server.
func (w *wander) lostCreate(id string) bool {
	seen, err := w.rentals.ListOperations(w.Context(), connect.NewRequest(&rentalv1.ListOperationsRequest{ComputerId: id}))
	check(w, err)
	unknown := false
	for _, o := range seen.Msg.GetOperations() {
		if o.GetChange().GetRent() != nil && o.GetState() == rentalv1.OperationState_OPERATION_STATE_CANCELLED && len(o.GetSteps()) > 0 {
			unknown = o.GetSteps()[0].GetState() == "working"
		}
	}
	return unknown && w.computer(id).GetState() == computersv1.ComputerState_COMPUTER_STATE_ENDING
}
