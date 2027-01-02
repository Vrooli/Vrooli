//go:build rehearsal && linux

package rehearsal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/pretend"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	costsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// hands is a way a person works the app. Every story of the rental engine runs
// once with each.
type hands interface {
	review(*rentalv1.Change) (*rentalv1.Review, error)
	apply(digest, key string) (*rentalv1.Operation, error)
	ended() ([]*rentalv1.Receipt, error)
}

type byAPI struct{ *town }

func (h byAPI) review(c *rentalv1.Change) (*rentalv1.Review, error) {
	seen, err := h.rentals.ReviewChange(h.Context(), connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: c}))
	if err != nil {
		return nil, err
	}
	return seen.Msg.GetReview(), nil
}

func (h byAPI) apply(digest, key string) (*rentalv1.Operation, error) {
	done, err := h.rentals.ApplyChange(h.Context(), connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: digest, IdempotencyKey: key}))
	if err != nil {
		return nil, err
	}
	return done.Msg.GetOperation(), nil
}

func (h byAPI) ended() ([]*rentalv1.Receipt, error) {
	seen, err := h.rentals.ListEnded(h.Context(), connect.NewRequest(&rentalv1.ListEndedRequest{}))
	if err != nil {
		return nil, err
	}
	return seen.Msg.GetReceipts(), nil
}

type byCLI struct{ *town }

// neverShown are words that mean a value was missing or a program's insides
// came through.
var neverShown = regexp.MustCompile(`undefined|NaN|\bnull\b|<nil>|Infinity|\[object|%!|panic:|[$€]-|UNSPECIFIED`)

func (h byCLI) read(into proto.Message, args ...string) error {
	h.Helper()
	// What a person reads comes first, and then the same as data.
	text, err := h.cli(args...)
	said := text
	if err != nil {
		said = err.Error()
	}
	if odd := neverShown.FindString(said); odd != "" {
		h.Errorf("compute-manager %s shows %q:\n%s", strings.Join(args, " "), odd, said)
	}
	if err != nil {
		return err
	}
	data, err := h.cli(append(args, "--json")...)
	if err != nil {
		return err
	}
	return protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal([]byte(data), into)
}

func (h byCLI) review(c *rentalv1.Change) (*rentalv1.Review, error) {
	var args []string
	switch a := c.GetAction().(type) {
	case *rentalv1.Change_Rent:
		args = []string{"rent", a.Rent.GetOfferId(), "--name", a.Rent.GetName()}
		if a.Rent.GetKeep() {
			args = append(args, "--keep")
		} else {
			args = append(args, "--for", a.Rent.GetDuration().AsDuration().String())
		}
	case *rentalv1.Change_ChangeEnd:
		args = []string{"change-end", c.GetComputerId(), "--until", a.ChangeEnd.GetEndsAt().AsTime().Format(time.RFC3339Nano)}
	case *rentalv1.Change_Keep:
		args = []string{"keep", c.GetComputerId()}
	case *rentalv1.Change_EndNow:
		args = []string{"end", c.GetComputerId()}
	case *rentalv1.Change_Park:
		args = []string{"park", c.GetComputerId()}
	case *rentalv1.Change_BringBack:
		args = []string{"bring-back", c.GetComputerId(), "--for", a.BringBack.GetDuration().AsDuration().String()}
	default:
		return nil, fmt.Errorf("the rehearsal has no command for %T", a)
	}
	seen := &rentalv1.ReviewChangeResponse{}
	err := h.read(seen, append([]string{"rental"}, args...)...)
	return seen.GetReview(), err
}

func (h byCLI) apply(digest, key string) (*rentalv1.Operation, error) {
	done := &rentalv1.ApplyChangeResponse{}
	err := h.read(done, "rental", "apply", digest, "--key", key)
	return done.GetOperation(), err
}

func (h byCLI) ended() ([]*rentalv1.Receipt, error) {
	seen := &rentalv1.ListEndedResponse{}
	err := h.read(seen, "rental", "ended")
	return seen.GetReceipts(), err
}

// ---- what a person asks for ----

func rent(offer, name string, d time.Duration) *rentalv1.Change {
	return &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: offer, Name: name, Term: &rentalv1.Rent_Duration{Duration: durationpb.New(d)}}}}
}

func endNow(id string) *rentalv1.Change {
	return &rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}}
}

func until(id string, at time.Time) *rentalv1.Change {
	return &rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_ChangeEnd{ChangeEnd: &rentalv1.ChangeEnd{EndsAt: timestamppb.New(at)}}}
}

// person is the town seen by someone with one way of working it.
type person struct {
	*town
	hands
}

// do reviews a change and presses the button.
func (p person) do(c *rentalv1.Change) *rentalv1.Operation {
	p.Helper()
	seen := must[*rentalv1.Review](p)(p.review(c))
	done, err := p.apply(seen.GetDigest(), uuid.NewString())
	if err != nil {
		p.Fatalf("%v (%v %s)", err, seen.GetGate(), seen.GetGateReason())
	}
	return done
}

// rented rents and waits until the server exists.
func (p person) rented(offer, name string, d time.Duration) string {
	p.Helper()
	provider, _, _ := strings.Cut(offer, "/")
	before := len(p.cloud(provider).Machines)
	want := rent(offer, name, d)
	agreed := must[*rentalv1.Review](p)(p.review(want)).GetAtMost()
	was := p.due().GetDue().GetMicros()
	id := p.do(want).GetComputerId()
	p.until(name+" to exist", 20*time.Second, func() bool { return len(p.cloud(provider).Machines) == before+1 })
	p.until(name+" to be known as started", 20*time.Second, func() bool {
		c := p.computer(id)
		return c.GetRental().GetStartedAt().IsValid()
	})
	if now := p.computer(id).GetRental().GetAtMost(); now.GetMicros() > agreed.GetMicros() {
		p.Errorf("%s: agreed to at most %d micros, and now it says %d", name, agreed.GetMicros(), now.GetMicros())
	}
	if p.computer(id).GetRental().GetEndsWhenTasksFinish() {
		p.Errorf("%s ends at a time, and it says it ends with its tasks", name)
	}
	most := agreed.GetMicros()
	if in := p.due().GetDue().GetCurrency(); in == "USD" && agreed.GetCurrency() == "EUR" {
		most = int64(float64(most) * dollarsPerEuro)
	}
	if now := p.due().GetDue().GetMicros(); now > was+most {
		p.Errorf("%s: agreed to at most %d micros, and the limit counts %d", name, agreed.GetMicros(), now-was)
	}
	return id
}

// over ends a computer, or lets it end when its tasks being over was first.
func (p person) over(id string, within time.Duration) *rentalv1.Receipt {
	p.Helper()
	seen, err := p.review(endNow(id))
	if err == nil {
		_, err = p.apply(seen.GetDigest(), uuid.NewString())
	}
	if ends := p.computer(id).GetState() == computersv1.ComputerState_COMPUTER_STATE_ENDING; err != nil && !ends {
		check(p, err)
	}
	return p.receipt(id, within)
}

func (p person) receipt(id string, within time.Duration) *rentalv1.Receipt {
	p.Helper()
	var found *rentalv1.Receipt
	p.until("the receipt of "+id, within, func() bool {
		all := must[[]*rentalv1.Receipt](p)(p.ended())
		at := slices.IndexFunc(all, func(r *rentalv1.Receipt) bool { return "rental:"+r.GetRentalId() == id })
		if at < 0 {
			return false
		}
		found = all[at]
		return found.GetReallyGone()
	})
	return found
}

// ---- the town's own view ----

func (t *town) list() []*computersv1.Computer {
	t.Helper()
	return must[*connect.Response[computersv1.ListComputersResponse]](t)(t.computers.ListComputers(t.Context(), connect.NewRequest(&computersv1.ListComputersRequest{}))).Msg.GetComputers()
}

func (t *town) computer(id string) *computersv1.Computer {
	t.Helper()
	all := t.list()
	if at := slices.IndexFunc(all, func(c *computersv1.Computer) bool { return c.GetId() == id }); at >= 0 {
		return all[at]
	}
	return nil
}

func (t *town) connect(provider string) {
	t.Helper()
	_, err := t.accounts.Connect(t.Context(), connect.NewRequest(&accountsv1.ConnectRequest{ProviderId: provider, Permission: accountsv1.Permission_PERMISSION_RENT}))
	check(t, err)
}

func (t *town) setLimit(currency string, amount float64) {
	t.Helper()
	_, err := t.accounts.SetLimit(t.Context(), connect.NewRequest(&accountsv1.SetLimitRequest{Monthly: &sharedv1.Money{Currency: currency, Micros: int64(amount * 1e6)}}))
	check(t, err)
}

func (t *town) due() *accountsv1.SpendingLimit {
	t.Helper()
	return must[*connect.Response[accountsv1.GetLimitResponse]](t)(t.accounts.GetLimit(t.Context(), connect.NewRequest(&accountsv1.GetLimitRequest{}))).Msg.GetLimit()
}

func (t *town) month() *costsv1.GetMonthResponse {
	t.Helper()
	return must[*connect.Response[costsv1.GetMonthResponse]](t)(t.costs.GetMonth(t.Context(), connect.NewRequest(&costsv1.GetMonthRequest{}))).Msg
}

func (t *town) operation(id string) *rentalv1.Operation {
	t.Helper()
	return must[*connect.Response[rentalv1.GetOperationResponse]](t)(t.rentals.GetOperation(t.Context(), connect.NewRequest(&rentalv1.GetOperationRequest{Ref: &rentalv1.GetOperationRequest_Id{Id: id}}))).Msg.GetOperation()
}

// cloud is the pretend provider's own record.
func (t *town) cloud(provider string) pretend.State {
	t.Helper()
	answer := must[*http.Response](t)(http.Get(t.control + "/" + provider))
	defer answer.Body.Close()
	var state pretend.State
	check(t, json.NewDecoder(answer.Body).Decode(&state))
	return state
}

// tell changes something at a pretend provider.
func (t *town) tell(order pretend.Control) {
	t.Helper()
	answer := must[*http.Response](t)(http.Post(t.control, "application/json", bytes.NewReader(must[[]byte](t)(json.Marshal(order)))))
	answer.Body.Close()
	if answer.StatusCode != http.StatusNoContent {
		t.Fatalf("the pretend provider answered %s", answer.Status)
	}
}

// agree is the end of every story: nothing a person rented is left, and every
// figure they are shown is what the provider charged.
func (t *town) agree() { t.Helper(); t.agreeOn(false) }

// agreeOn also takes what somebody put at a provider by hand. With billed, the
// month counts that too.
func (t *town) agreeOn(billed bool, owned ...string) {
	t.Helper()
	charged, resource := map[string]float64{}, map[string]float64{}
	for provider := range t.urls {
		for _, c := range t.cloud(provider).Charges {
			if slices.Contains(owned, c.ID) {
				if !c.GoneAt.IsZero() {
					t.Errorf("%s %s %s was not rented here and is gone", provider, c.Kind, c.ID)
				}
				if billed {
					charged[c.Currency] += c.Amount
				}
				continue
			}
			if c.GoneAt.IsZero() && !(c.Kind == "image" && t.offersToDelete(c.ID)) {
				t.Errorf("%s still has %s %s, and charges for it", provider, c.Kind, c.ID)
			}
			charged[c.Currency] += c.Amount
			resource[c.ID] = c.Amount
		}
	}
	for _, c := range t.list() {
		// One that never started stays listed, so a person can try the next best.
		if c.GetRental() != nil && c.GetTenure() != computersv1.Tenure_TENURE_FOUND && c.GetState() != computersv1.ComputerState_COMPUTER_STATE_NEVER_STARTED {
			t.Errorf("still listed: %s, %v", c.GetName(), c.GetState())
		}
	}
	near := func(what string, shown *sharedv1.Money, want float64) {
		t.Helper()
		if off := math.Abs(float64(shown.GetMicros())/1e6 - want); off > 0.005 {
			t.Errorf("%s: shows %.4f %s, the provider charged %.4f", what, float64(shown.GetMicros())/1e6, shown.GetCurrency(), want)
		}
	}
	for _, r := range must[[]*rentalv1.Receipt](t)(byAPI{t}.ended()) {
		want := 0.0
		for _, g := range r.GetGone() {
			want += resource[g.GetProviderResourceId()]
		}
		if !r.GetReallyGone() {
			t.Errorf("%s is not confirmed gone: %v", r.GetComputerName(), r.GetGone())
		}
		near("receipt of "+r.GetComputerName(), r.GetCost(), want)
	}
	month := t.month()
	rows, days := map[string]int64{}, int64(0)
	for _, r := range month.GetRows() {
		rows[r.GetSoFar().GetCurrency()] += r.GetSoFar().GetMicros()
	}
	for _, d := range month.GetDays() {
		days += d.GetUsed().GetMicros() + d.GetUnused().GetMicros()
	}
	near("the days of the month", &sharedv1.Money{Currency: month.GetSoFar().GetCurrency(), Micros: days}, float64(month.GetSoFar().GetMicros())/1e6)
	// The month is shown in the currency of the limit.
	if in := t.due().GetDue().GetCurrency(); in == "USD" && t.bearer != "" {
		charged = map[string]float64{in: charged[in] + charged["EUR"]*dollarsPerEuro}
	}
	for currency, want := range charged {
		near("the rows of the month", &sharedv1.Money{Currency: currency, Micros: rows[currency]}, want)
		if limit := t.due(); limit.GetDue().GetCurrency() == currency {
			// What stays on is promised until the month ends.
			near("the limit's part of the month", limit.GetDue(), float64(month.GetLikely().GetMicros())/1e6)
			if billed {
				continue
			}
			near("spent and promised", limit.GetDue(), want)
		}
	}
}

// offersToDelete is true once the month names a leftover with its price. It is
// all that can be done for an image when the reply that named it was lost.
func (t *town) offersToDelete(id string) bool {
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); pause() {
		if slices.ContainsFunc(t.month().GetSavings(), func(s *costsv1.Saving) bool {
			return s.GetKind() == "leftover" && strings.HasSuffix(s.GetSubjectId(), id) && s.GetMonthly().GetMicros() > 0
		}) {
			return true
		}
	}
	return false
}

// ---- what is left out ----

var leftOut []string

// skip says which step of an approved story does not run here, and why.
func (t *town) skip(step, why string) {
	leftOut = append(leftOut, fmt.Sprintf("%s: %s. %s", strings.SplitN(t.Name(), "/", 2)[0], step, why))
}

func sayWhatWasLeftOut() {
	slices.Sort(leftOut)
	for _, line := range slices.Compact(leftOut) {
		fmt.Println("left out:", line)
	}
}

// eachWay runs a story once through the API and once through the command line.
func eachWay(real *testing.T, story func(person)) {
	real.Helper()
	for _, way := range []struct {
		name string
		by   func(*town) hands
	}{{"API", func(t *town) hands { return byAPI{t} }}, {"CLI", func(t *town) hands { return byCLI{t} }}} {
		real.Run(way.name, func(one *testing.T) {
			p := ready(one)
			p.hands = way.by(p.town)
			story(p)
		})
	}
}

// ready is a person who may rent at Hetzner, up to a limit.
func ready(real *testing.T) person {
	real.Helper()
	t := newTown(real)
	t.connect("hetzner")
	t.setLimit("EUR", 50)
	return person{t, byAPI{t}}
}
