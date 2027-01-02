package computers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	look     = computersv1.Level_LEVEL_LOOK_ONLY
	jobs     = computersv1.Level_LEVEL_RUN_JOBS
	anything = computersv1.Level_LEVEL_ANYTHING
)

var christmas = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

// street is a small set of computers for tests: the Bridge, the app that rents,
// and every house in one.
type street struct {
	mu       sync.Mutex
	now      time.Time
	joined   []Joined
	silent   error
	phones   []Phone
	noPhones error
	houses   map[string]*testHouse
	rented   []Rented
	rentErr  error
	inUse    bool
	endErr   error
	ended    []string
	receipt  Receipt
	forgot   []string
	answered map[string]computersv1.Level
	knocks   []*computersv1.Knock
	carry    func(ctx context.Context, key, from, to string, parcel Parcel) (string, error)
}

func (s *street) Joined(context.Context) ([]Joined, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.joined), s.silent
}
func (*street) Invite(context.Context, string) (*computersv1.CreateInviteResponse, error) {
	return nil, nil
}
func (s *street) Knocks(context.Context) ([]*computersv1.Knock, error) {
	return slices.Clone(s.knocks), nil
}
func (s *street) Answer(_ context.Context, id string, level computersv1.Level) (string, error) {
	s.answered[id] = level
	return "node-" + id, nil
}
func (s *street) SetLevel(_ context.Context, id string, level computersv1.Level) error {
	s.answered[id] = level
	return nil
}
func (s *street) Forget(_ context.Context, id string) error {
	s.forgot = append(s.forgot, id)
	return nil
}
func (*street) Restart(context.Context, string) error                 { return nil }
func (*street) CanDiscover() bool                                     { return true }
func (*street) Nearby(context.Context) ([]*computersv1.Nearby, error) { return nil, nil }
func (*street) Ask(context.Context, string, computersv1.JoinUse) (*computersv1.AskToJoinResponse, error) {
	return nil, nil
}
func (*street) Asked(context.Context, string) (*computersv1.GetAskResponse, error) { return nil, nil }
func (*street) AskForMore(context.Context, string, computersv1.Level) (string, error) {
	return "", nil
}

func (s *street) InUse(context.Context) bool { return s.inUse }
func (s *street) List(context.Context) ([]Rented, error) {
	return slices.Clone(s.rented), s.rentErr
}
func (s *street) End(_ context.Context, id, key string) error {
	if s.endErr != nil {
		return s.endErr
	}
	if !slices.Contains(s.ended, id+" "+key) {
		s.ended = append(s.ended, id+" "+key)
	}
	return nil
}
func (s *street) Receipt(context.Context, string) (Receipt, error) { return s.receipt, nil }
func (s *street) Carry(ctx context.Context, key, from, to string, parcel Parcel) (string, error) {
	return s.carry(ctx, key, from, to, parcel)
}
func (*street) GiveKey(context.Context, string, Key) error     { return nil }
func (*street) TakeKeyBack(context.Context, string, Key) error { return nil }

// testHouse says how one computer looks.
type testHouse struct {
	House
	world *housev1.World
	apps  int32
	err   error
	// hangs answers only when the caller gives up.
	hangs bool
	asked int
	mu    sync.Mutex
}

func (h *testHouse) World(ctx context.Context) (*housev1.World, error) {
	h.mu.Lock()
	h.asked++
	h.mu.Unlock()
	if h.hangs {
		<-ctx.Done()
		return nil, no(Silent, "That computer did not answer in time.")
	}
	return h.world, h.err
}
func (h *testHouse) AppCount(context.Context) (int32, error) { return h.apps, h.err }

func (s *street) service(t *testing.T, dir string) *Service {
	t.Helper()
	return New(Config{
		Bridge: s, Rentals: s, Carrier: s,
		Phones: func(context.Context) ([]Phone, error) { return s.phones, s.noPhones },
		House: func(target string) House {
			if house, ok := s.houses[target]; ok {
				return house
			}
			t.Errorf("nobody lives at %q", target)
			return &testHouse{err: errors.New("no such house")}
		},
		Me:     func() library.Computer { return library.Computer{Name: "desk", System: "linux"} },
		NameOf: func(_ context.Context, _, app string) string { return strings.ToUpper(app[:1]) + app[1:] },
		Dir:    func(context.Context) (string, error) { return dir, nil },
		Now:    func() time.Time { s.mu.Lock(); defer s.mu.Unlock(); return s.now },
		Every:  time.Millisecond,
	})
}

func newStreet(joined ...Joined) *street {
	s := &street{now: christmas, joined: joined, answered: map[string]computersv1.Level{}, houses: map[string]*testHouse{Here: {world: &housev1.World{House: "town", Place: "meadow"}, apps: 6}}}
	for _, one := range joined {
		s.houses[one.ID] = &testHouse{world: &housev1.World{House: "tower", Place: "coast"}, apps: 3}
	}
	return s
}

func awake(id, name string, level computersv1.Level) Joined {
	return Joined{ID: id, Name: name, System: "macos", Online: true, MayAsk: true, Level: level, LastHeard: christmas}
}

func list(t *testing.T, s *Service) (*computersv1.ListComputersResponse, map[string]*computersv1.ComputerCard) {
	t.Helper()
	answer, err := s.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	cards := map[string]*computersv1.ComputerCard{}
	for _, card := range answer.GetComputers() {
		cards[card.GetTarget()] = card
	}
	if len(cards) != len(answer.GetComputers()) || answer.GetComputers()[0].GetTarget() != Here {
		t.Fatalf("computers = %v", answer.GetComputers())
	}
	return answer, cards
}

func TestOneComputerAlone(t *testing.T) {
	answer, cards := list(t, newStreet().service(t, t.TempDir()))
	here := cards[Here]
	if len(cards) != 1 || here.GetName() != "desk" || here.GetPresence() != computersv1.Presence_PRESENCE_HERE || here.GetLevel() != anything || !here.GetHasHouse() || here.GetAppCount() != 6 || here.GetWorld().GetHouse() != "town" {
		t.Fatalf("here = %v", here)
	}
	if !answer.GetCanDiscover() || answer.GetUnavailable()+answer.GetCostsUnknown() != "" {
		t.Fatalf("a person with one computer is told %v", answer)
	}
}

func TestPhonesAreShownAndNothingDependsOnThem(t *testing.T) {
	one := newStreet()
	one.phones = []Phone{{Name: "iPhone", LastUsed: christmas}, {Name: "Android tablet"}}
	answer, cards := list(t, one.service(t, t.TempDir()))
	if phones := answer.GetPhones(); len(phones) != 2 || phones[0].GetName() != "iPhone" || !phones[0].GetLastUsedAt().AsTime().Equal(christmas) || phones[1].LastUsedAt != nil || len(cards) != 1 {
		t.Errorf("phones = %v beside %d computers", phones, len(cards))
	}
	one.phones, one.noPhones = nil, errors.New("not running")
	if answer, _ := list(t, one.service(t, t.TempDir())); len(answer.GetPhones()) != 0 || answer.GetUnavailable() != "" {
		t.Errorf("nobody knows the phones: %v", answer)
	}
}

func TestWithoutTheBridgeThisComputerIsStillThere(t *testing.T) {
	alone := newStreet()
	alone.silent = errors.New("refused")
	answer, cards := list(t, alone.service(t, t.TempDir()))
	if answer.GetCanDiscover() || len(cards) != 1 || !strings.Contains(answer.GetUnavailable(), "Vrooli Bridge does not answer") {
		t.Fatalf("answer = %v", answer)
	}
}

func TestAComputerThatFellAsleepKeepsWhatItLastSaid(t *testing.T) {
	two := newStreet(awake("node-1", "attic", anything))
	service := two.service(t, t.TempDir())
	if _, cards := list(t, service); cards["node-1"].GetAppCount() != 3 || cards["node-1"].GetPresence() != computersv1.Presence_PRESENCE_ONLINE {
		t.Fatalf("awake = %v", cards["node-1"])
	}
	two.joined[0].Online = false
	two.houses["node-1"].asked = 0
	_, cards := list(t, service)
	card := cards["node-1"]
	if card.GetPresence() != computersv1.Presence_PRESENCE_ASLEEP || card.GetAppCount() != 3 || !card.GetHasHouse() || card.GetWorld().GetHouse() != "tower" || !card.GetLastHeardAt().AsTime().Equal(christmas) {
		t.Fatalf("asleep = %v", card)
	}
	if two.houses["node-1"].asked != 0 {
		t.Fatal("a computer that sleeps was asked")
	}
}

// An answer that was refused, for example because another computer gave it, is no
// reason to go on showing the picture from before.
func TestWhatAnotherComputerAnsweredIsNotShown(t *testing.T) {
	two := newStreet(awake("node-1", "attic", anything))
	service := two.service(t, t.TempDir())
	list(t, service)
	two.houses["node-1"].err = no(Silent, "No answer.")
	if _, cards := list(t, service); !cards["node-1"].GetHasHouse() {
		t.Fatal("a moment of silence costs the picture")
	}
	two.houses["node-1"].err = no(NotNow, "The answer came from another computer, so it is not shown.")
	if _, cards := list(t, service); cards["node-1"].GetHasHouse() || cards["node-1"].GetWorld() != nil || cards["node-1"].AppCount != nil {
		t.Fatalf("it shows %v", cards["node-1"])
	}
}

func TestThirtyComputers(t *testing.T) {
	var joined []Joined
	for i := range 29 {
		joined = append(joined, awake(fmt.Sprintf("node-%d", i), fmt.Sprintf("Till %d", i+1), jobs))
	}
	joined[3].Name, joined[3].Online = "MacBook", false
	joined[4].Name = "Old PC"
	joined[5].Name = "Office"
	joined[6].Name, joined[6].MayAsk = "Shed", false
	many := newStreet(joined...)
	many.houses["node-4"].err = no(NotPossible, "Too old.")
	many.houses["node-5"].hangs = true
	service := many.service(t, t.TempDir())
	started := time.Now()
	_, cards := list(t, service)
	if took := time.Since(started); took > listPatience+2*time.Second {
		t.Fatalf("one silent computer made the list take %s", took)
	}
	if len(cards) != 30 {
		t.Fatalf("%d cards", len(cards))
	}
	if card := cards["node-4"]; card.GetHasHouse() || card.GetPresence() != computersv1.Presence_PRESENCE_ONLINE {
		t.Errorf("the old version = %v", card)
	}
	if card := cards["node-5"]; card.AppCount != nil || card.GetWorld() != nil {
		t.Errorf("the one that hangs said %v", card)
	}
	if card := cards["node-6"]; card.GetHasHouse() || many.houses["node-6"].asked != 0 {
		t.Errorf("one that may not be asked = %v", card)
	}
	tills := 0
	for _, card := range cards {
		if card.GetGroup() == "Till" {
			tills++
			if card.GetAppCount() != 3 {
				t.Errorf("%s was not heard: a silent computer cost the others their news", card.GetName())
			}
		}
	}
	if tills != 25 {
		t.Errorf("%d tills in the row", tills)
	}
	answer, _ := service.List(t.Context())
	var order []string
	for _, card := range answer.GetComputers()[4:8] {
		order = append(order, card.GetName())
	}
	if want := []string{"Shed", "Till 1", "Till 2", "Till 3"}; !slices.Equal(order, want) {
		t.Errorf("order = %v", order)
	}
}

func TestAnOldVersionForgetsNothingElse(t *testing.T) {
	two := newStreet(awake("node-1", "attic", anything), awake("node-2", "barn", anything))
	service := two.service(t, t.TempDir())
	list(t, service)
	two.houses["node-1"].err = no(NotPossible, "Too old.")
	if _, cards := list(t, service); cards["node-1"].GetHasHouse() || !cards["node-2"].GetHasHouse() {
		t.Fatalf("cards = %v", cards)
	}
}

func rentedOne() Rented {
	return Rented{ID: "rental:7", NodeID: "node-1", RentalID: "7", Name: "Big one", System: "linux", Provider: "Hetzner", PerHour: Money{"USD", 600_000}, SoFar: Money{"USD", 1_800_000}, SwitchesOff: christmas.Add(time.Hour), CostsWhenOff: true, On: true}
}

func TestAComputerThatCostsMoneySaysSo(t *testing.T) {
	paid := newStreet(awake("node-1", "Big one", anything))
	paid.rented = []Rented{rentedOne(), {ID: "rental:8", RentalID: "8", Name: "Never joined", PerHour: Money{"EUR", 6_500}}}
	_, cards := list(t, paid.service(t, t.TempDir()))
	if rental := cards["node-1"].GetRental(); rental.GetCostPerHour() != "$0.60" || rental.GetCostSoFar() != "$1.80" || !rental.GetStillCostsWhenOff() || rental.GetRentalId() != "7" {
		t.Errorf("rental = %v", rental)
	}
	if card := cards["rental:8"]; card.GetRental().GetCostPerHour() != "€0.0065" || card.GetHasHouse() {
		t.Errorf("one that never joined = %v", card)
	}
}

func TestUnknownCostsAreSaidOnlyWhereSomethingIsRented(t *testing.T) {
	paid := newStreet()
	paid.rentErr = errors.New("silent")
	if answer, _ := list(t, paid.service(t, t.TempDir())); answer.GetCostsUnknown() != "" {
		t.Errorf("a person who rents nothing is told %q", answer.GetCostsUnknown())
	}
	paid.inUse = true
	if answer, _ := list(t, paid.service(t, t.TempDir())); answer.GetCostsUnknown() == "" {
		t.Error("nobody says that costs are not known")
	}
}

func TestTheBillEndsOnlyWhenTheProviderSaysSo(t *testing.T) {
	paid := newStreet(awake("node-1", "Big one", anything))
	paid.rented = []Rented{rentedOne()}
	dir := t.TempDir()
	service := paid.service(t, dir)
	for _, name := range []string{"", " ", "Another one"} {
		if _, err := service.GiveBack(t.Context(), "node-1", name); err == nil || len(paid.ended) != 0 {
			t.Fatalf("given back with the name %q: %v, %v", name, err, paid.ended)
		}
	}
	paid.receipt = Receipt{Cost: Money{"USD", 1_800_000}, Trouble: "The disk is still there."}
	first, err := service.GiveBack(t.Context(), "node-1", "big one")
	if err != nil || first.GetProviderConfirmed() || first.GetGoneAt() != nil || !strings.Contains(first.GetStatus(), "may still run") || !strings.Contains(first.GetStatus(), "disk") {
		t.Fatalf("before the provider says so: %v, %v", first, err)
	}
	// The computer leaves the list, and this program starts again.
	paid.rented, paid.joined = nil, nil
	paid.receipt = Receipt{Gone: true, GoneAt: christmas, Cost: Money{"USD", 1_800_000}, Files: "Copied."}
	last, err := paid.service(t, dir).GiveBack(t.Context(), "node-1", "")
	if err != nil || !last.GetProviderConfirmed() || last.GetStatus() != "It is gone. $1.80 in all. Nothing more will come." || !last.GetGoneAt().AsTime().Equal(christmas) {
		t.Fatalf("after: %v, %v", last, err)
	}
	if len(paid.ended) != 1 {
		t.Fatalf("asked to delete %v", paid.ended)
	}
}

func TestARefusedGiveBackCanBeAskedAgain(t *testing.T) {
	paid := newStreet(awake("node-1", "Big one", anything))
	paid.rented, paid.endErr = []Rented{rentedOne()}, no(NeedsPerson, "Show who you are.")
	service := paid.service(t, t.TempDir())
	for range 2 {
		if _, err := service.GiveBack(t.Context(), "node-1", "Big one"); !IsKind(err, NeedsPerson) {
			t.Fatalf("a refusal became %v", err)
		}
	}
	paid.endErr = nil
	if answer, err := service.GiveBack(t.Context(), "node-1", "Big one"); err != nil || answer.GetProviderConfirmed() {
		t.Fatalf("got %v, %v", answer, err)
	}
}

func TestForgetting(t *testing.T) {
	three := newStreet(awake("node-1", "attic", anything), awake("node-2", "Big one", anything))
	service := three.service(t, t.TempDir())
	if _, err := service.Queue(t.Context(), "node-1", putAway("notes"), "k"); err != nil {
		t.Fatal(err)
	}
	three.rented = []Rented{rentedOne()}
	three.rented[0].NodeID = "node-2"
	for target, name := range map[string]string{"node-1": "atti", "node-2": "Big one", "node-9": "ghost"} {
		if err := service.Forget(t.Context(), target, name); err == nil {
			t.Errorf("%s was forgotten as %q", target, name)
		}
	}
	if err := service.Forget(t.Context(), "node-1", "Attic"); err != nil || !slices.Equal(three.forgot, []string{"node-1"}) {
		t.Fatalf("forgot %v, %v", three.forgot, err)
	}
	if left, _ := service.Waiting(t.Context(), ""); len(left) != 0 {
		t.Errorf("changes wait for a forgotten computer: %v", left)
	}
}

func TestAnsweringAKnock(t *testing.T) {
	door := newStreet()
	door.knocks = []*computersv1.Knock{
		{Id: "a", Name: "attic", Words: []string{"red", "boat", "seven"}, ExpiresAt: timestamppb.New(christmas.Add(time.Hour))},
		{Id: "b", Name: "barn", Words: []string{"blue", "tree", "nine"}, ExpiresAt: timestamppb.New(christmas.Add(time.Hour))},
	}
	service := door.service(t, t.TempDir())
	for _, missing := range []computersv1.Level{0, -1, 4} {
		if _, err := service.Answer(t.Context(), "a", true, missing); !IsKind(err, NotNow) || len(door.answered) != 0 {
			t.Errorf("a yes without a known level reached Bridge: %v, %v", door.answered, err)
		}
	}
	if _, err := service.Answer(t.Context(), "a", true, look); err != nil || door.answered["a"] != look {
		t.Errorf("look only gave %v, %v", door.answered, err)
	}
	if target, err := service.Answer(t.Context(), "a", true, jobs); err != nil || target != "node-a" || door.answered["a"] != jobs {
		t.Errorf("got %q, %v, %v", target, err, door.answered)
	}
	// A level that comes with a no counts for nothing.
	if _, err := service.Answer(t.Context(), "b", false, anything); err != nil || door.answered["b"] != 0 {
		t.Errorf("a no gave %v, %v", door.answered, err)
	}
}

func TestStaleOrMismatchedApprovalNeverReachesBridge(t *testing.T) {
	door := newStreet()
	door.knocks = []*computersv1.Knock{
		{Id: "late", Name: "attic", Words: []string{"red", "boat", "seven"}, ExpiresAt: timestamppb.New(christmas)},
		{Id: "long", Name: "attic", Words: []string{"red", "boat", "seven"}, ExpiresAt: timestamppb.New(christmas.Add(waitsFor + time.Second))},
		{Id: "short", Name: "attic", Words: []string{"red", "boat"}, ExpiresAt: timestamppb.New(christmas.Add(time.Hour))},
		{Id: "good", Name: "attic", Words: []string{"red", "boat", "seven"}, ExpiresAt: timestamppb.New(christmas.Add(time.Hour))},
	}
	service := door.service(t, t.TempDir())
	for id, want := range map[string]Kind{"late": NotNow, "long": NotNow, "short": NotNow, "other": NotFound} {
		if _, err := service.Answer(t.Context(), id, true, look); !IsKind(err, want) || len(door.answered) != 0 {
			t.Errorf("%s: err %v, answered %v", id, err, door.answered)
		}
	}
	if target, err := service.Answer(t.Context(), "good", true, look); err != nil || target != "node-good" || door.answered["good"] != look {
		t.Errorf("good: %q, %v, %v", target, err, door.answered)
	}
}

func putAway(app string) []*libraryv1.Wish {
	return []*libraryv1.Wish{{Wish: &libraryv1.Wish_SetMode{SetMode: &libraryv1.SetMode{AppId: app, Mode: libraryv1.Mode_MODE_PUT_AWAY}}}}
}

func TestALimitBelongsToWhoeverSetIt(t *testing.T) {
	there := newStreet(Joined{ID: "attic", Name: "Attic", Level: anything}, Joined{ID: "office", Name: "Office PC", Level: computersv1.Level_LEVEL_LOOK_ONLY, LimitedThere: true})
	s := there.service(t, t.TempDir())
	if err := s.SetLevel(t.Context(), "attic", computersv1.Level_LEVEL_LOOK_ONLY); err != nil || there.answered["attic"] != computersv1.Level_LEVEL_LOOK_ONLY {
		t.Errorf("attic = %v, %v", there.answered["attic"], err)
	}
	if err := s.SetLevel(t.Context(), "office", computersv1.Level_LEVEL_ANYTHING); !IsKind(err, NotNow) || !strings.Contains(err.Error(), "Office PC") || there.answered["office"] != 0 {
		t.Errorf("office = %v, %v", there.answered["office"], err)
	}
	for target, kind := range map[string]Kind{Here: NotNow, "gone": NotFound} {
		if err := s.SetLevel(t.Context(), target, computersv1.Level_LEVEL_LOOK_ONLY); !IsKind(err, kind) {
			t.Errorf("%s = %v", target, err)
		}
	}
}
