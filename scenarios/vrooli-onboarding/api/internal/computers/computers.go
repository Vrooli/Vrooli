// Package computers is the whole set of a person's computers. Vrooli Bridge joins
// them and carries what is said between them, Compute Manager rents them, and
// each computer decides what may be done there. This package puts the three
// together, keeps changes for a computer that sleeps, and moves apps.
package computers

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Here is what this computer is called in every request.
const Here = "local"

const (
	// askTogether is how many computers are asked at once, and listPatience how
	// long a list waits for all of them.
	askTogether   = 8
	listPatience  = 2500 * time.Millisecond
	usualPatience = 30 * time.Minute
	// alike is how many computers with one name and a number make one row.
	alike = 3
)

// Kind says what sort of no a Refusal is.
type Kind int

const (
	// NotNow means that something is in the way. The sentence says what.
	NotNow Kind = iota
	NotFound
	// NotPossible means that this Vrooli has no way to do it yet.
	NotPossible
	// Changed means that what the person agreed to is no longer what would happen.
	Changed
	// Silent means that somebody who must answer does not.
	Silent
	// NeedsPerson means that the person has to show who they are.
	NeedsPerson
)

// Refusal is a no with a sentence for a person.
type Refusal struct {
	Kind Kind
	Say  string
}

func (r *Refusal) Error() string { return r.Say }

// IsKind reports whether err is a refusal of this kind.
func IsKind(err error, kind Kind) bool {
	var refusal *Refusal
	return errors.As(err, &refusal) && refusal.Kind == kind
}

func no(kind Kind, say string) error { return &Refusal{Kind: kind, Say: say} }

// Joined is a computer that Vrooli Bridge knows.
type Joined struct {
	ID, Name, System string
	Online           bool
	LastHeard        time.Time
	Level            computersv1.Level
	// MayAsk says that it lets this computer read what its Vrooli says.
	MayAsk bool
	// CanRestart says that Vrooli Bridge has a way to restart it.
	CanRestart bool
	// Vrooli compares its Vrooli with ours, in words. Empty: it never said.
	Vrooli string
	// LimitedThere says that a person set the limit at that computer itself.
	LimitedThere bool
}

// RosterWatcher is an optional Bridge capability for watching the roster
// change feed. Bridges that do not support it remain valid Bridge values.
type RosterWatcher interface {
	WatchRoster(ctx context.Context, after string) (string, error)
}

var errRosterUnavailable = errors.New("roster changes are not available")

// Bridge joins computers. What it cannot do yet it refuses with NotPossible.
type Bridge interface {
	// Joined leaves out this computer and every one that was forgotten.
	Joined(ctx context.Context) ([]Joined, error)
	Invite(ctx context.Context, target string) (*computersv1.CreateInviteResponse, error)
	Knocks(ctx context.Context) ([]*computersv1.Knock, error)
	// Answer lets a computer in at a level, or turns it away without one.
	Answer(ctx context.Context, id string, level computersv1.Level) (string, error)
	// SetLevel sets a limit from here, or lifts one that was set from here.
	SetLevel(ctx context.Context, id string, level computersv1.Level) error
	Forget(ctx context.Context, id string) error
	Restart(ctx context.Context, id string) error
	// CanDiscover means this bridge can find computers and ask to join them.
	CanDiscover() bool
	Nearby(ctx context.Context) ([]*computersv1.Nearby, error)
	Ask(ctx context.Context, nearby string, use computersv1.JoinUse) (*computersv1.AskToJoinResponse, error)
	Asked(ctx context.Context, id string) (*computersv1.GetAskResponse, error)
	AskForMore(ctx context.Context, id string, level computersv1.Level) (string, error)
}

type Config struct {
	Bridge  Bridge
	Join    Joiner
	Rentals Rentals
	// Phones answers with the phones and tablets that get this person's alerts.
	Phones func(ctx context.Context) ([]Phone, error)
	// House gives the Vrooli of one computer, this one included.
	House func(target string) House
	// Changes are made on a computer, one plan at a time.
	Changes func(target string) Changes
	// Contents is what a computer has, to bring it here.
	Contents func(ctx context.Context, target string) (Contents, error)
	// KeysIn puts in here the keys of a locked file that are not here, and names
	// those that were.
	KeysIn  func(ctx context.Context, file []byte, words string) (kept []string, err error)
	Carrier Carrier
	// Questions are the open ones of another computer. Nil asks for none.
	Questions func(ctx context.Context, target string) ([]library.Question, error)
	// Me is what this computer calls itself.
	Me func() library.Computer
	// NameOf is what an app is called, for a sentence. It may answer the id.
	NameOf func(ctx context.Context, target, app string) string
	Dir    func(context.Context) (string, error)
	Now    func() time.Time
	// Every is how often something under way is looked at, and Patience how long a
	// move waits for a computer that stopped answering, or for a change there that
	// does not go on, before it goes back.
	Every, Patience time.Duration
}

// Phone is a phone or tablet that gets alerts. Nothing runs there.
type Phone struct {
	Name     string
	LastUsed time.Time
}

// Service answers about all computers.
type Service struct {
	Config
	seen    file[map[string]seen]
	waiting file[[]waiting]
	given   file[[]given]
	moves   file[[]move]
	brought file[bring]

	askingMu sync.Mutex
	asking   []library.Asking

	kick chan struct{}
	// busy holds the work that is under way, so that none is begun twice.
	busy sync.Map
}

// New returns a service. Work has to run beside it.
func New(config Config) *Service {
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.Every <= 0 {
		config.Every = 2 * time.Second
	}
	if config.Patience <= 0 {
		config.Patience = usualPatience
	}
	return &Service{
		Config:  config,
		seen:    file[map[string]seen]{dir: config.Dir, name: "seen.json"},
		waiting: file[[]waiting]{dir: config.Dir, name: "waiting.json"},
		given:   file[[]given]{dir: config.Dir, name: "given-back.json"},
		moves:   file[[]move]{dir: config.Dir, name: "moves.json"},
		brought: file[bring]{dir: config.Dir, name: "brought.json"},
		kick:    make(chan struct{}, 1),
	}
}

// seen is what a computer said about its house when it last answered.
type seen struct {
	House string    `json:"house,omitempty"`
	Place string    `json:"place,omitempty"`
	Light int32     `json:"light,omitempty"`
	Apps  *int32    `json:"apps,omitempty"`
	At    time.Time `json:"at"`
}

// OnlyHere answers with this computer alone, and why. Nobody else is asked, and
// nothing is said about the others.
func (s *Service) OnlyHere(ctx context.Context, why string) *computersv1.ListComputersResponse {
	ctx, cancel := context.WithTimeout(ctx, listPatience)
	defer cancel()
	mine, err := s.look(ctx, Here)
	if err != nil {
		mine = &seen{}
	}
	return &computersv1.ListComputersResponse{Computers: []*computersv1.ComputerCard{s.card(*mine)}, Unavailable: why}
}

// card is this computer in the list.
func (s *Service) card(news seen) *computersv1.ComputerCard {
	me := s.Me()
	here := &computersv1.ComputerCard{Target: Here, Name: me.Name, Os: me.System, Presence: computersv1.Presence_PRESENCE_HERE, Level: computersv1.Level_LEVEL_ANYTHING, HasHouse: true}
	show(here, news)
	return here
}

// WatchRoster forwards one roster watch to a Bridge that supports the change
// feed. A Bridge without it is unavailable, with no internal detail exposed.
func (s *Service) WatchRoster(ctx context.Context, after string) (string, error) {
	if s == nil || s.Bridge == nil {
		return "", connect.NewError(connect.CodeUnavailable, errRosterUnavailable)
	}
	watcher, ok := s.Bridge.(RosterWatcher)
	if !ok {
		return "", connect.NewError(connect.CodeUnavailable, errRosterUnavailable)
	}
	return watcher.WatchRoster(ctx, after)
}

// List answers with every computer, this one first. A computer that does not
// answer costs only its own news.
func (s *Service) List(ctx context.Context) (*computersv1.ListComputersResponse, error) {
	answer := &computersv1.ListComputersResponse{}
	var joined []Joined
	var rented []Rented
	var asking sync.WaitGroup
	asking.Go(func() {
		var err error
		if joined, err = s.Bridge.Joined(ctx); err != nil {
			slog.Warn("other computers are not known", "error", err)
			answer.Unavailable = "Vrooli Bridge does not answer, so we cannot see your other computers now."
		}
	})
	asking.Go(func() { rented, answer.CostsUnknown = s.costs(ctx) })
	asking.Go(func() { answer.Phones = s.phones(ctx) })
	asking.Wait()

	var questions sync.WaitGroup
	if answer.Unavailable == "" {
		answer.CanDiscover = s.Bridge.CanDiscover()
		questions.Go(func() { s.hearQuestions(ctx, joined) })
	}
	mine, theirs := s.hear(ctx, joined)
	questions.Wait()
	waits, err := s.waiting.read(ctx)
	if err != nil {
		return nil, err
	}
	counts := map[string]int32{}
	for _, one := range waits {
		if !one.Dropped {
			counts[one.Target]++
		}
	}
	bills := map[string]Rented{}
	for _, one := range rented {
		bills[one.target()] = one
	}
	var cards []*computersv1.ComputerCard
	for _, one := range joined {
		card := &computersv1.ComputerCard{
			Target: one.ID, Name: one.Name, Os: one.System, Presence: computersv1.Presence_PRESENCE_ASLEEP, Level: one.Level, LimitedThere: one.LimitedThere, Vrooli: one.Vrooli,
			WaitingCount: counts[one.ID], CanRestart: one.CanRestart && one.Online && one.Level == computersv1.Level_LEVEL_ANYTHING,
		}
		if one.Online {
			card.Presence = computersv1.Presence_PRESENCE_ONLINE
		}
		if !one.LastHeard.IsZero() {
			card.LastHeardAt = timestamppb.New(one.LastHeard)
		}
		if news, ok := theirs[one.ID]; ok && one.MayAsk {
			card.HasHouse = true
			show(card, news)
		}
		if bill, ok := bills[one.ID]; ok {
			card.Rental = bill.wire()
			delete(bills, one.ID)
		}
		cards = append(cards, card)
	}
	// A rented computer that never joined costs money all the same.
	for target, bill := range bills {
		card := &computersv1.ComputerCard{Target: target, Name: bill.Name, Os: bill.System, Presence: computersv1.Presence_PRESENCE_ASLEEP, Rental: bill.wire()}
		if bill.On {
			card.Presence = computersv1.Presence_PRESENCE_ONLINE
		}
		cards = append(cards, card)
	}
	slices.SortFunc(cards, func(a, b *computersv1.ComputerCard) int {
		return cmp.Or(naturally(a.Name, b.Name), cmp.Compare(a.Target, b.Target))
	})
	group(cards)
	answer.Computers = append([]*computersv1.ComputerCard{s.card(mine)}, cards...)
	return answer, nil
}

// phones is empty also when nobody can say which there are: a phone is good to
// see and nothing depends on it.
func (s *Service) phones(ctx context.Context) []*computersv1.Phone {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	found, err := s.Phones(ctx)
	if err != nil {
		slog.Info("phones are not known", "error", err)
		return nil
	}
	var phones []*computersv1.Phone
	for _, one := range found {
		phone := &computersv1.Phone{Name: one.Name}
		if !one.LastUsed.IsZero() {
			phone.LastUsedAt = timestamppb.New(one.LastUsed)
		}
		phones = append(phones, phone)
	}
	return phones
}

func show(card *computersv1.ComputerCard, news seen) {
	if news.House != "" {
		card.World = &housev1.World{House: news.House, Place: news.Place, Light: housev1.Light(news.Light)}
	}
	card.AppCount = news.Apps
}

// hear asks every computer that is awake about its house, and answers with what
// is known now, from this moment or an earlier one.
func (s *Service) hear(ctx context.Context, joined []Joined) (seen, map[string]seen) {
	known, err := s.seen.read(ctx)
	if err != nil {
		slog.Warn("what other computers said is lost", "error", err)
	}
	if known == nil {
		known = map[string]seen{}
	}
	asked, cancel := context.WithTimeout(ctx, listPatience)
	defer cancel()
	var mine seen
	news := map[string]*seen{}
	var mu sync.Mutex
	var asking sync.WaitGroup
	seats := make(chan struct{}, askTogether)
	asking.Go(func() {
		if got, err := s.look(asked, Here); err == nil {
			mine = *got
		}
	})
	for _, one := range joined {
		if !one.Online || !one.MayAsk {
			continue
		}
		asking.Go(func() {
			select {
			case seats <- struct{}{}:
				defer func() { <-seats }()
			case <-asked.Done():
				return
			}
			got, err := s.look(asked, one.ID)
			if err != nil && (IsKind(err, Silent) || asked.Err() != nil) {
				return // What it said last still counts.
			}
			mu.Lock()
			defer mu.Unlock()
			// It is too old to answer, or not the computer that was asked: there is
			// no house that can be opened from here.
			news[one.ID] = got
		})
	}
	asking.Wait()
	if len(news) == 0 {
		return mine, known
	}
	update := func(doc *map[string]seen) error {
		if *doc == nil {
			*doc = map[string]seen{}
		}
		for id, got := range news {
			if got == nil {
				delete(*doc, id)
			} else {
				(*doc)[id] = *got
			}
		}
		known = *doc
		return nil
	}
	if err := s.seen.change(ctx, update); err != nil {
		slog.Warn("what other computers said is not kept", "error", err)
		_ = update(&known)
	}
	return mine, known
}

func (s *Service) look(ctx context.Context, target string) (*seen, error) {
	house := s.House(target)
	world, err := house.World(ctx)
	if err != nil {
		return nil, err
	}
	news := &seen{House: world.GetHouse(), Place: world.GetPlace(), Light: int32(world.GetLight()), At: s.Now()}
	if count, err := house.AppCount(ctx); err == nil {
		news.Apps = &count
	}
	return news, nil
}

// group gives computers that differ only in a number at the end of their name one
// group, such as nineteen tills.
func group(cards []*computersv1.ComputerCard) {
	type likeness struct {
		stem, os string
		level    computersv1.Level
	}
	rows := map[likeness][]*computersv1.ComputerCard{}
	for _, card := range cards {
		stem, number := splitNumber(card.Name)
		if stem == "" || number == "" || card.Rental != nil {
			continue
		}
		key := likeness{strings.ToLower(stem), card.Os, card.Level}
		rows[key] = append(rows[key], card)
	}
	for _, row := range rows {
		if len(row) < alike {
			continue
		}
		stem, _ := splitNumber(row[0].Name)
		for _, card := range row {
			card.Group = stem
		}
	}
}

// splitNumber cuts "Till 12" into "Till" and "12".
func splitNumber(name string) (stem, number string) {
	stem = strings.TrimRight(name, "0123456789")
	return strings.TrimRight(stem, " -_#"), name[len(stem):]
}

// naturally puts "Till 2" before "Till 10".
func naturally(a, b string) int {
	stemA, numberA := splitNumber(strings.ToLower(a))
	stemB, numberB := splitNumber(strings.ToLower(b))
	numberA, numberB = strings.TrimLeft(numberA, "0"), strings.TrimLeft(numberB, "0")
	return cmp.Or(cmp.Compare(stemA, stemB), cmp.Compare(len(numberA), len(numberB)), cmp.Compare(numberA, numberB))
}

// find returns one joined computer.
func (s *Service) find(ctx context.Context, target string) (Joined, error) {
	joined, err := s.Bridge.Joined(ctx)
	if err != nil {
		return Joined{}, no(Silent, "Vrooli Bridge does not answer, so your other computers cannot be reached now.")
	}
	at := slices.IndexFunc(joined, func(one Joined) bool { return one.ID == target })
	if at < 0 {
		return Joined{}, no(NotFound, "There is no such computer among yours.")
	}
	return joined[at], nil
}

func sameName(typed, name string) bool {
	return strings.TrimSpace(typed) != "" && strings.EqualFold(strings.TrimSpace(typed), strings.TrimSpace(name))
}

// Answer requires the person's choice. Bridge treats an empty grant as full access.
// An approval is bound to the exact request that is still asking: a missing,
// incomplete, expired or overlong request is refused before Bridge is told.
func (s *Service) Answer(ctx context.Context, id string, yes bool, level computersv1.Level) (string, error) {
	if !yes {
		return s.Bridge.Answer(ctx, id, computersv1.Level_LEVEL_UNSPECIFIED)
	}
	if level < computersv1.Level_LEVEL_LOOK_ONLY || level > computersv1.Level_LEVEL_ANYTHING {
		return "", no(NotNow, "Choose what this computer may do before you let the other one join.")
	}
	knocks, err := s.Bridge.Knocks(ctx)
	if err != nil {
		return "", err
	}
	at := slices.IndexFunc(knocks, func(one *computersv1.Knock) bool { return one.GetId() == id })
	if at < 0 {
		return "", no(NotFound, "This computer no longer asks to join.")
	}
	knock := knocks[at]
	if !completeWords(knock.GetWords()) {
		return "", no(NotNow, "All three words must be visible on both computers. Start a new request.")
	}
	now := s.Now()
	if expires := knock.GetExpiresAt(); expires != nil {
		if !now.Before(expires.AsTime()) {
			return "", no(NotNow, "This request has expired. Ask that computer to start again.")
		}
		if expires.AsTime().After(now.Add(waitsFor)) {
			return "", no(NotNow, "This request lasts too long to approve. Ask that computer to start again.")
		}
	}
	target, err := s.Bridge.Answer(ctx, id, level)
	if err != nil {
		return "", err
	}
	if target == "" || target == Here {
		return "", no(NotNow, "Vrooli Bridge did not name the computer it let in. Ask again.")
	}
	return target, nil
}

func completeWords(words []string) bool {
	return len(words) == 3 && !slices.ContainsFunc(words, func(word string) bool { return strings.TrimSpace(word) == "" })
}

// SetLevel limits what may be done on another computer from here, or lifts such a
// limit. One that a person set over there is theirs.
func (s *Service) SetLevel(ctx context.Context, target string, level computersv1.Level) error {
	if target == Here {
		return no(NotNow, "This is the computer you are at. Everything can be done here.")
	}
	one, err := s.find(ctx, target)
	if err != nil {
		return err
	}
	if one.LimitedThere {
		return no(NotNow, "A person at "+one.Name+" set this limit. Ask them for more.")
	}
	return s.Bridge.SetLevel(ctx, target, level)
}

// Restart restarts a computer whose name the person gave.
func (s *Service) Restart(ctx context.Context, target, name string) error {
	one, err := s.find(ctx, target)
	if err != nil {
		return err
	}
	if !sameName(name, one.Name) {
		return no(NotNow, "That is not the name of this computer.")
	}
	return s.Bridge.Restart(ctx, target)
}

// Forget ends the connection. Nothing on the other computer changes.
func (s *Service) Forget(ctx context.Context, target, name string) error {
	one, err := s.find(ctx, target)
	if err != nil {
		return err
	}
	if !sameName(name, one.Name) {
		return no(NotNow, "That is not the name of this computer.")
	}
	rented, unknown := s.costs(ctx)
	if unknown != "" {
		return no(Silent, "We cannot see now whether this computer costs money, so it stays in your list. Try again later.")
	}
	if slices.ContainsFunc(rented, func(bill Rented) bool { return bill.target() == target }) {
		return no(NotNow, "This computer still costs money. Give it back first.")
	}
	moves, err := s.moves.read(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(moves, func(m move) bool { return !m.Finished && (m.From == target || m.To == target) }) {
		return no(NotNow, "An app is moving there or from there. Wait until that is done.")
	}
	if err := s.Bridge.Forget(ctx, target); err != nil {
		return err
	}
	return errors.Join(
		s.waiting.change(ctx, func(all *[]waiting) error {
			*all = slices.DeleteFunc(*all, func(one waiting) bool { return one.Target == target })
			return nil
		}),
		s.seen.change(ctx, func(all *map[string]seen) error { delete(*all, target); return nil }),
	)
}
