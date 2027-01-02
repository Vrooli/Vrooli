//go:build rehearsal && linux

package rehearsal

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"compute-manager/internal/pretend"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	costsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func keep(offer, name string) *rentalv1.Change {
	return &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: offer, Name: name, Term: &rentalv1.Rent_Keep{Keep: true}}}}
}

func says(r *rentalv1.Review, kind string) *rentalv1.Consequence {
	if at := slices.IndexFunc(r.GetConsequences(), func(c *rentalv1.Consequence) bool { return c.GetKind() == kind }); at >= 0 {
		return r.GetConsequences()[at]
	}
	return nil
}

// refused checks that a review names what stands in the way, and that pressing
// anyway changes nothing.
func (p person) refused(what string, c *rentalv1.Change, gate rentalv1.Gate) {
	p.Helper()
	seen, err := p.review(c)
	if err != nil {
		p.Errorf("%s: %v", what, err)
		return
	}
	if seen.GetGate() != gate || seen.GetGateReason() == "" {
		p.Errorf("%s says %v %q, not %v", what, seen.GetGate(), seen.GetGateReason(), gate)
	}
	if _, err := p.apply(seen.GetDigest(), uuid.NewString()); err == nil {
		p.Errorf("%s: pressing it anyway worked", what)
	}
}

func (t *town) offers(req *rentalv1.ListOffersRequest) []*rentalv1.Offer {
	t.Helper()
	return must[*connect.Response[rentalv1.ListOffersResponse]](t)(t.rentals.ListOffers(t.Context(), connect.NewRequest(req))).Msg.GetOffers()
}

func (t *town) allow(provider string, what accountsv1.Permission) *accountsv1.Account {
	t.Helper()
	return must[*connect.Response[accountsv1.ConnectResponse]](t)(t.accounts.Connect(t.Context(), connect.NewRequest(&accountsv1.ConnectRequest{ProviderId: provider, Permission: what}))).Msg.GetAccount()
}

// planted puts a server with its address at Hetzner, as if someone rented it
// there themselves.
func (t *town) planted(name string, created time.Time) []string {
	t.Helper()
	t.tell(pretend.Control{Provider: hetzner, Plant: &pretend.Machine{Name: name, Size: "cx23", Region: "fsn1", Created: created}})
	machines := t.cloud(hetzner).Machines
	id := machines[slices.IndexFunc(machines, func(m pretend.Machine) bool { return m.Name == name })].ID
	t.tell(pretend.Control{Provider: hetzner, PlantAddress: &pretend.Address{Region: "fsn1", On: id, AutoDelete: true, Created: created}})
	addresses := t.cloud(hetzner).Addresses
	return []string{id, addresses[slices.IndexFunc(addresses, func(a pretend.Address) bool { return a.On == id })].ID}
}

func TestMoneyAddsUp(real *testing.T) { // [REQ:COMPUTEM-P0-003] [REQ:COMPUTEM-P1-005]
	p := ready(real)
	// Half an hour into a started hour, so no other one starts while this runs.
	now := time.Now().UTC().Truncate(time.Second)
	made := now.Add(-50*time.Hour - 30*time.Minute)
	if made.Month() != now.Month() {
		made = now.Add(-30 * time.Minute)
	}
	if made.Month() != now.Month() {
		made = now
	}
	owned := p.planted("blog", made)
	p.tell(pretend.Control{Provider: hetzner, PlantDisk: &pretend.Disk{Name: "old photos", Region: "fsn1", GB: 100, Created: made}})
	var found *computersv1.Computer
	p.until("the server someone made to be listed", 20*time.Second, func() bool {
		for _, c := range p.list() {
			if c.GetTenure() == computersv1.Tenure_TENURE_FOUND {
				found = c
			}
		}
		return found != nil
	})
	id := p.rented(small, "Graphics box", time.Hour)
	p.until("the month to have all three", 20*time.Second, func() bool { return len(p.month().GetRows()) >= 3 })
	month := p.month()
	var rows, days, used int64
	for _, r := range month.GetRows() {
		rows += r.GetSoFar().GetMicros()
	}
	for _, d := range month.GetDays() {
		days += d.GetUsed().GetMicros() + d.GetUnused().GetMicros()
		used += d.GetUnused().GetMicros()
	}
	total := month.GetSoFar().GetMicros()
	if rows != total || days != total {
		p.Errorf("the month is %d, its rows %d and its days %d", total, rows, days)
	}
	if used != month.GetUnused().GetMicros() {
		p.Errorf("unused is %d, and by day %d", month.GetUnused().GetMicros(), used)
	}
	if month.GetLikely().GetMicros() < total {
		p.Errorf("likely %d is less than what is spent, %d", month.GetLikely().GetMicros(), total)
	}
	if !slices.ContainsFunc(month.GetSavings(), func(s *costsv1.Saving) bool { return s.GetKind() == "leftover" }) {
		p.Errorf("a disk nobody uses is not offered as a saving")
	}
	p.do(endNow(id))
	p.receipt(id, 30*time.Second)
	for _, d := range p.cloud(hetzner).Disks {
		owned = append(owned, d.ID)
	}
	p.skip("a smaller computer is suggested with its proof, and the move is planned", "It needs days of readings from a joined computer")
	p.agreeOn(true, owned...)
}

func TestAccounts(real *testing.T) { // [REQ:COMPUTEM-P0-005] [REQ:COMPUTEM-P1-004]
	p := ready(real)
	p.allow(hetzner, accountsv1.Permission_PERMISSION_LOOK)
	p.refused("renting where we may only look", rent(small, "Graphics box", time.Hour), rentalv1.Gate_GATE_LOOK_ONLY)
	p.refused("renting where we aren't connected", rent("digitalocean/nyc3/s-1vcpu-1gb", "Graphics box", time.Hour), rentalv1.Gate_GATE_NOT_CONNECTED)
	p.allow(hetzner, accountsv1.Permission_PERMISSION_RENT)
	id := p.rented(small, "Graphics box", time.Hour)
	leaving := must[*connect.Response[accountsv1.ReviewDisconnectResponse]](p)(p.accounts.ReviewDisconnect(p.Context(), connect.NewRequest(&accountsv1.ReviewDisconnectRequest{ProviderId: hetzner}))).Msg
	if leaving.GetBlockedReason() == "" {
		p.Errorf("it would leave a rental with nothing to end it")
	}
	if _, err := p.accounts.Disconnect(p.Context(), connect.NewRequest(&accountsv1.DisconnectRequest{ProviderId: hetzner})); err == nil {
		p.Errorf("it disconnected with a rental still on")
	}
	if on := must[*rentalv1.Review](p)(p.review(rent(small, "Another", time.Hour))); says(on, "only_while_on") == nil {
		p.Errorf("without a watcher it doesn't say that rentals only end while this computer is on: %v", on.GetConsequences())
	}
	p.do(endNow(id))
	p.receipt(id, 30*time.Second)
	spent := p.month().GetSoFar().GetMicros()
	_, err := p.accounts.Disconnect(p.Context(), connect.NewRequest(&accountsv1.DisconnectRequest{ProviderId: hetzner}))
	check(p, err)
	if now := p.month().GetSoFar().GetMicros(); now != spent {
		p.Errorf("disconnecting changed what was spent from %d to %d", spent, now)
	}
	p.agree()
}

func TestFirstTime(real *testing.T) { // [REQ:COMPUTEM-P1-004]
	p := person{town: newTown(real)}
	p.hands = byAPI{p.town}
	if m := p.month(); !m.GetNothingConnected() || m.GetSoFar().GetMicros() != 0 {
		p.Errorf("a first month says %v", m)
	}
	p.tell(pretend.Control{Provider: hetzner, Plant: &pretend.Machine{Name: "Shop database", Size: "cx23", Region: "fsn1"}})
	p.allow(hetzner, accountsv1.Permission_PERMISSION_LOOK)
	seen := must[*connect.Response[accountsv1.CheckAccountResponse]](p)(p.accounts.CheckAccount(p.Context(), connect.NewRequest(&accountsv1.CheckAccountRequest{ProviderId: hetzner}))).Msg
	if len(seen.GetFound()) != 1 || seen.GetFound()[0].GetName() != "Shop database" || seen.GetFound()[0].GetMonthly().GetMicros() <= 0 {
		p.Errorf("looking at the account found %v", seen.GetFound())
	}
	p.refused("renting before there is a limit", rent(small, "Graphics box", time.Hour), rentalv1.Gate_GATE_LOOK_ONLY)
	p.allow(hetzner, accountsv1.Permission_PERMISSION_RENT)
	p.refused("renting before there is a limit", rent(small, "Graphics box", time.Hour), rentalv1.Gate_GATE_NO_LIMIT_SET)
	if n := len(p.cloud(hetzner).Writes); n != 0 {
		p.Errorf("looking wrote %d times to the provider", n)
	}
	p.skip("a computer you own joins, is matched once and never twice", "The rehearsal joins Attic with Bridge's pairing code; the page for it comes with the screens")
}

func TestOneAndMany(real *testing.T) { // [REQ:COMPUTEM-P0-003] [REQ:COMPUTEM-P1-001]
	p := ready(real)
	id := p.rented(small, "Test runner", time.Hour)
	name, no := "Night tests", false
	_, err := p.computers.UpdateComputer(p.Context(), connect.NewRequest(&computersv1.UpdateComputerRequest{Id: id, Name: &name, AgentsAllowed: &no}))
	check(p, err)
	if c := p.computer(id); c.GetName() != name || c.GetPreferences().GetAgentsAllowed() {
		p.Errorf("renamed and kept from agents, and it says %q, %v", c.GetName(), c.GetPreferences())
	}
	var owned []string
	for i := range 30 {
		owned = append(owned, p.planted(fmt.Sprintf("laptop %d", i), time.Time{})...)
	}
	p.until("all of them to be listed", 20*time.Second, func() bool { return len(p.list()) >= 31 })
	ids := map[string]int{}
	for _, c := range p.list() {
		if ids[c.GetId()]++; ids[c.GetId()] > 1 {
			p.Errorf("%s is listed twice", c.GetId())
		}
	}
	p.do(endNow(id))
	if r := p.receipt(id, 30*time.Second); r.GetComputerName() != name {
		p.Errorf("the receipt is for %q", r.GetComputerName())
	}
	p.agreeOn(true, owned...)
}

func TestRenting(real *testing.T) {
	eachWay(real, func(p person) {
		offer := func(hours int, id string) *rentalv1.Offer {
			all := p.offers(&rentalv1.ListOffersRequest{Duration: durationpb.New(time.Duration(hours) * time.Hour)})
			if at := slices.IndexFunc(all, func(o *rentalv1.Offer) bool { return o.GetId() == id }); at >= 0 {
				return all[at]
			}
			p.Fatalf("%s is not offered", id)
			return nil
		}
		if one, six := offer(1, small).GetAtMost().GetMicros(), offer(6, small).GetAtMost().GetMicros(); one != 8800 || six != 52800 {
			p.Errorf("1 hour is %d and 6 hours %d", one, six)
		}
		half := must[*rentalv1.Review](p)(p.review(rent(small, "Large", 30*time.Minute)))
		if says(half, "billed_by_full_hour") == nil || half.GetAtMost().GetMicros() != 8800 {
			p.Errorf("half an hour is billed by the full hour, and it says %d, %v", half.GetAtMost().GetMicros(), half.GetConsequences())
		}
		first, second := p.rented(small, "", time.Hour), p.rented(small, "", time.Hour)
		if a, b := p.computer(first).GetName(), p.computer(second).GetName(); a == b {
			p.Errorf("two computers are both called %q", a)
		}
		site := must[*rentalv1.Review](p)(p.review(keep(small, "Shop")))
		if site.GetMonthly().GetMicros() != 5_490_000 || site.GetEndsAt().IsValid() || site.GetAbout().GetMicros() > site.GetMonthly().GetMicros() {
			p.Errorf("kept on, it says %d for this month and %d each month, ending %v", site.GetAbout().GetMicros(), site.GetMonthly().GetMicros(), site.GetEndsAt())
		}
		for _, id := range []string{first, second} {
			p.do(endNow(id))
			p.receipt(id, 30*time.Second)
		}
		p.agree()
	})
}

func TestSoldOutIsLast(real *testing.T) {
	p := ready(real)
	p.tell(pretend.Control{Provider: hetzner, SoldOut: map[string]bool{"cx23@fsn1": true}})
	all := p.offers(&rentalv1.ListOffersRequest{Duration: durationpb.New(time.Hour)})
	if last := all[len(all)-1]; last.GetId() != small || last.GetStock() != rentalv1.Stock_STOCK_SOLD_OUT {
		p.Errorf("the last offer is %s, %v", last.GetId(), last.GetStock())
	}
	p.refused("renting what is sold out", rent(small, "Graphics box", time.Hour), rentalv1.Gate_GATE_SOLD_OUT)
	p.agree()
}

func TestLockedOut(real *testing.T) {
	p := ready(real)
	id := p.rented(small, "Graphics box", time.Hour)
	p.tell(pretend.Control{Provider: hetzner, Keys: map[string]pretend.Key{pretend.FullKey: {}, pretend.LookKey: {}}})
	_, _ = p.accounts.CheckAccount(p.Context(), connect.NewRequest(&accountsv1.CheckAccountRequest{ProviderId: hetzner}))
	p.refused("renting where we're locked out", rent(small, "Another", time.Hour), rentalv1.Gate_GATE_KEY_REFUSED)
	for _, a := range must[*connect.Response[accountsv1.ListAccountsResponse]](p)(p.accounts.ListAccounts(p.Context(), connect.NewRequest(&accountsv1.ListAccountsRequest{}))).Msg.GetAccounts() {
		if a.GetProviderId() == hetzner && (a.GetKeyState() != "refused" || a.GetProblem() == "") {
			p.Errorf("the account says %q, %q", a.GetKeyState(), a.GetProblem())
		}
	}
	key := pretend.Key{Look: true, Create: true, Delete: true, Account: "account-1"}
	p.tell(pretend.Control{Provider: hetzner, Keys: map[string]pretend.Key{pretend.FullKey: key, pretend.LookKey: {Look: true, Account: "account-1"}}})
	_, err := p.accounts.CheckAccount(p.Context(), connect.NewRequest(&accountsv1.CheckAccountRequest{ProviderId: hetzner}))
	check(p, err)
	p.do(endNow(id))
	p.receipt(id, 30*time.Second)
	p.agree()
}

// A rental for later costs nothing until it starts.
func TestARentalForTonight(real *testing.T) {
	p := ready(real)
	c := rent(small, "Tonight", time.Hour)
	c.GetRent().StartAt = timestamppb.New(time.Now().Add(6 * time.Hour))
	held := p.do(c)
	if held.GetState() != rentalv1.OperationState_OPERATION_STATE_HELD {
		p.Errorf("it is %v", held.GetState())
	}
	if due := p.due().GetDue().GetMicros(); due != 8800 {
		p.Errorf("the limit counts %d for it", due)
	}
	_, err := p.rentals.CancelOperation(p.Context(), connect.NewRequest(&rentalv1.CancelOperationRequest{Id: held.GetId()}))
	check(p, err)
	if n := len(p.cloud(hetzner).Writes); n != 0 {
		p.Errorf("the provider was asked %d times", n)
	}
	p.agree()
}

func TestParking(real *testing.T) { // [REQ:COMPUTEM-P2-002]
	eachWay(real, func(p person) {
		id := p.rented(small, "Old staging", time.Hour)
		seen := must[*rentalv1.Review](p)(p.review(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_Park{Park: &rentalv1.Park{}}}))
		if seen.GetMonthly().GetMicros() <= 0 {
			p.Errorf("parking keeps an image that costs money each month, and it names no price")
		}
		if seen.GetGate() == rentalv1.Gate_GATE_UNSPECIFIED {
			if _, err := p.apply(seen.GetDigest(), uuid.NewString()); err != nil {
				p.Fatal(err)
			}
			for range 4 {
				p.tell(pretend.Control{Provider: hetzner, Advance: 30})
				time.Sleep(500 * time.Millisecond)
			}
			p.until("it to be parked", 60*time.Second, func() bool {
				return p.computer(id).GetState() == computersv1.ComputerState_COMPUTER_STATE_PARKED
			})
			state := p.cloud(hetzner)
			if len(state.Machines) != 0 || len(state.Images) != 1 {
				p.Errorf("parked with %d servers and %d images", len(state.Machines), len(state.Images))
			}
			p.do(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_BringBack{BringBack: &rentalv1.BringBack{Duration: durationpb.New(time.Hour)}}})
			p.until("it to be back", 60*time.Second, func() bool {
				return len(p.cloud(hetzner).Machines) == 1 && p.computer(id).GetState() != computersv1.ComputerState_COMPUTER_STATE_PARKED
			})
		}
		p.do(endNow(id))
		p.receipt(id, 60*time.Second)
		p.agree()
	})
}

// A rental somebody made for themselves has no System Monitor, so it has no
// tasks either, and parking has nothing to wait for.
func TestParkingWithoutSystemMonitor(real *testing.T) { // [REQ:COMPUTEM-P2-002]
	p := ready(real)
	p.startMonitor()
	p.otherApps()
	p.studio()
	p.install.works.Store(true)
	// It joins, and System Monitor never starts there.
	p.install.fails.Store(-1)
	seen := must[*rentalv1.Review](p)(p.review(keep(small, "Old staging")))
	id := must[*rentalv1.Operation](p)(p.apply(seen.GetDigest(), uuid.NewString())).GetComputerId()
	p.joins(id)
	park := &rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_Park{Park: &rentalv1.Park{}}}
	// In its first seconds after joining it may not answer yet, and then nobody knows.
	var said []*rentalv1.Consequence
	defer func() {
		if p.Failed() {
			p.Logf("the last review of parking it said %v", said)
		}
	}()
	p.until("the review to know that no task can run there", 20*time.Second, func() bool {
		seen := must[*rentalv1.Review](p)(p.review(park))
		said = seen.GetConsequences()
		return says(seen, "no_tasks") != nil
	})
	op := p.do(park)
	p.until("it to be parked", 90*time.Second, func() bool {
		p.tell(pretend.Control{Provider: hetzner, Advance: 5})
		return p.computer(id).GetState() == computersv1.ComputerState_COMPUTER_STATE_PARKED
	})
	if steps := p.operation(op.GetId()).GetSteps(); slices.ContainsFunc(steps, func(s *rentalv1.OperationStep) bool { return s.GetKind() == "rest_tasks" }) {
		p.Errorf("it waited for a queue that isn't there: %v", steps)
	}
	if state := p.cloud(hetzner); len(state.Machines) != 0 || len(state.Images) != 1 {
		p.Errorf("parked with %d servers and %d images", len(state.Machines), len(state.Images))
	}
	p.do(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_BringBack{BringBack: &rentalv1.BringBack{Keep: true}}})
	p.until("it to be back", 90*time.Second, func() bool {
		return len(p.cloud(hetzner).Machines) == 1 && p.computer(id).GetState() != computersv1.ComputerState_COMPUTER_STATE_PARKED
	})
	p.do(endNow(id))
	p.receipt(id, time.Minute)
	p.agree()
}

// An image half saved must not outlive the rental that asked for it.
func TestEndingWhileItParks(real *testing.T) {
	for name, fault := range map[string]*pretend.Fault{
		"nothing fails": nil,
		"image lost":    {Method: "POST", Path: "create_image", Times: 1, LoseReply: true},
		"image refused": {Method: "POST", Path: "create_image", Times: 1, Status: 503},
		"end lost":      {Method: "DELETE", Times: 1, LoseReply: true},
		"provider down": {Status: 503, Times: 3},
	} {
		real.Run(name, func(one *testing.T) {
			p := ready(one)
			id := p.rented(small, "Old staging", time.Hour)
			park := must[*rentalv1.Review](p)(p.review(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_Park{Park: &rentalv1.Park{}}}))
			p.tell(pretend.Control{Provider: hetzner, Fault: fault})
			// With its provider down the price can't be checked again, so it isn't parked.
			if _, err := p.apply(park.GetDigest(), uuid.NewString()); err != nil && (name != "provider down" || connect.CodeOf(err) != connect.CodeUnavailable) {
				p.Fatal(err)
			}
			// A person looks again when something changed under their hands.
			p.until("the end to be taken", 30*time.Second, func() bool {
				seen, err := p.review(endNow(id))
				if err == nil {
					_, err = p.apply(seen.GetDigest(), uuid.NewString())
				}
				return err == nil
			})
			time.Sleep(time.Second)
			p.tell(pretend.Control{Provider: hetzner, ClearFaults: true, Advance: 300})
			// After a reply that may be lost, an image is looked for during 15
			// minutes. No program here can be given another time, so the app's own
			// record of when it asked is put that far back.
			p.until("nothing to be left at the provider", 100*time.Second, func() bool {
				cloud := p.cloud(hetzner)
				return len(cloud.Machines)+len(cloud.Images) == 0
			})
			ending := func() *rentalv1.Operation {
				ops := must[*connect.Response[rentalv1.ListOperationsResponse]](p)(p.rentals.ListOperations(p.Context(), connect.NewRequest(&rentalv1.ListOperationsRequest{ComputerId: id}))).Msg.GetOperations()
				at := slices.IndexFunc(ops, func(o *rentalv1.Operation) bool { return o.GetChange().GetEndNow() != nil })
				if at < 0 {
					p.Fatalf("the end is not among %v", ops)
				}
				return ops[at]
			}
			if now := ending(); now.GetState() == rentalv1.OperationState_OPERATION_STATE_WORKING {
				p.until("why it still says it is ending", 20*time.Second, func() bool {
					now = ending()
					return now.GetState() != rentalv1.OperationState_OPERATION_STATE_WORKING || now.GetReason() != ""
				})
				db := p.database("compute-manager")
				defer db.Close()
				p.until("the end to be said once the image is no longer looked for", time.Minute, func() bool {
					// Again each time, because a pass that read the rental before may write over it.
					_, err := db.Exec(`UPDATE rentals SET detail_json=json_set(detail_json,'$.saved.asked_at',?) WHERE json_extract(detail_json,'$.saved.asked_at') IS NOT NULL`,
						time.Now().UTC().Add(-time.Hour).Format(time.RFC3339Nano))
					check(p, err)
					return ending().GetState() != rentalv1.OperationState_OPERATION_STATE_WORKING
				})
			}
			p.receipt(id, 30*time.Second)
			p.agree()
		})
	}
}

// What a price said before the press is what the month counts after it, and
// the limit stands before every way to spend.
func TestPaidAndSaid(real *testing.T) { // [REQ:COMPUTEM-P0-008]
	p := ready(real)
	p.startMonitor()
	p.studio()
	adds := func(what string, said int64, do func()) {
		p.Helper()
		was := p.due().GetDue().GetMicros()
		do()
		if now := p.due().GetDue().GetMicros(); said <= 0 || now-was > said || said-(now-was) > 10_000 {
			p.Errorf("%s says it adds %d to the month, and it adds %d", what, said, now-was)
		}
	}

	site := must[*rentalv1.Review](p)(p.review(keep(small, "Shop")))
	var shop string
	adds("a computer that stays on", site.GetAbout().GetMicros(), func() {
		shop = must[*rentalv1.Operation](p)(p.apply(site.GetDigest(), uuid.NewString())).GetComputerId()
		p.until("the shop's server to exist", 20*time.Second, func() bool { return p.computer(shop).GetRental().GetStartedAt().IsValid() })
	})

	daily := hour("Check ten browsers", &tasksv1.When{Start: &tasksv1.When_Now{Now: true}})
	daily.Repeat = &tasksv1.Repeat{Rule: tasksv1.RepeatRule_REPEAT_RULE_DAILY, TimeZone: "America/New_York"}
	var task *tasksv1.Task
	var rounds *rentalv1.Review
	for _, place := range p.places(daily) {
		if place.GetOffer().GetProviderId() == hetzner && place.GetFits() {
			rounds = must[*rentalv1.Review](p)(p.review(place.GetRentalChange()))
			break
		}
	}
	// The first one and the later ones are priced apart. One press agrees to all.
	adds("a rental that repeats", rounds.GetAtMost().GetMicros()+rounds.GetRounds().GetAtMost().GetMicros(), func() {
		task = p.plan(&tasksv1.PlanTaskRequest{Spec: daily, RentalDigest: rounds.GetDigest()})
	})

	// A parked computer comes back only inside the limit.
	old := p.rented(small, "Old staging", time.Hour)
	p.do(&rentalv1.Change{ComputerId: old, Action: &rentalv1.Change_Park{Park: &rentalv1.Park{}}})
	p.until("it to be parked", time.Minute, func() bool {
		p.tell(pretend.Control{Provider: hetzner, Advance: 5})
		return p.computer(old).GetState() == computersv1.ComputerState_COMPUTER_STATE_PARKED
	})
	writes := func() int { return len(p.cloud(hetzner).Writes) }
	p.setLimit("EUR", float64(p.due().GetDue().GetMicros())/1e6+0.001)
	was := writes()
	p.refused("bringing back past the limit", &rentalv1.Change{ComputerId: old, Action: &rentalv1.Change_BringBack{BringBack: &rentalv1.BringBack{Duration: durationpb.New(time.Hour)}}}, rentalv1.Gate_GATE_OVER_LIMIT)
	p.refused("a computer that stays on past the limit", keep(small, "Second shop"), rentalv1.Gate_GATE_OVER_LIMIT)
	for _, place := range p.places(daily) {
		if place.GetOffer().GetProviderId() == hetzner && place.GetRentalChange() != nil {
			p.refused("a rental that repeats past the limit", place.GetRentalChange(), rentalv1.Gate_GATE_OVER_LIMIT)
			break
		}
	}
	if now := writes(); now != was {
		p.Errorf("the provider was asked for %d things past the limit", now-was)
	}
	p.setLimit("EUR", 50)

	p.change(task.GetId(), &tasksv1.UpdateTaskRequest{Action: &tasksv1.UpdateTaskRequest_StopRepeating{StopRepeating: true}})
	for _, c := range p.list() {
		if c.GetRental() != nil {
			p.over(c.GetId(), time.Minute)
		}
	}
	p.allow(hetzner, accountsv1.Permission_PERMISSION_LOOK)
	p.refused("renting with an account that may only look", rent(small, "Another", time.Hour), rentalv1.Gate_GATE_LOOK_ONLY)
	p.agree()
}

// The month says which one goes on charging. The page adds what that is an hour.
func TestTheMonthSaysWhatStillCharges(real *testing.T) { // [REQ:COMPUTEM-P0-007]
	p := ready(real)
	id := p.rented(small, "Graphics box", time.Hour)
	p.tell(pretend.Control{Provider: hetzner, Fault: &pretend.Fault{Method: "DELETE", Status: 503}})
	p.do(endNow(id))
	p.until("it to be still charging", time.Minute, func() bool {
		return p.computer(id).GetState() == computersv1.ComputerState_COMPUTER_STATE_STILL_CHARGING
	})
	if rows := p.month().GetRows(); !slices.ContainsFunc(rows, func(r *costsv1.CostRow) bool {
		return r.GetState() == "still_charging" && r.GetSoFar().GetMicros() > 0
	}) {
		p.Errorf("no row says that it is still charging: %v", rows)
	}
	p.tell(pretend.Control{Provider: hetzner, ClearFaults: true})
	p.do(endNow(id))
	p.receipt(id, time.Minute)
	p.agree()
}
