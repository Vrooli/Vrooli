package computers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

const (
	planLasts = 15 * time.Minute
	keepMoves = 50
)

// Carrier brings a folder from one computer to another. The same key brings it
// once, and asking again follows it.
type Carrier interface {
	// Carry answers the folder's place on the other computer, empty while it is on
	// its way.
	Carry(ctx context.Context, key, from, to string, parcel Parcel) (folder string, err error)
	// GiveKey puts a key of this computer into the key store of another one, and
	// returns when it is there. Its value is never seen here.
	GiveKey(ctx context.Context, to string, key Key) error
	// TakeKeyBack deletes a key there that GiveKey brought.
	TakeKeyBack(ctx context.Context, from string, key Key) error
}

// move is the journal of one move. It is written before every step, so that a
// step that was cut off is done again, and every step can be.
type move struct {
	ID       string         `json:"id"`
	Key      string         `json:"key"`
	App      string         `json:"app"`
	Name     string         `json:"name"`
	From     string         `json:"from"`
	To       string         `json:"to"`
	FromName string         `json:"from_name"`
	ToName   string         `json:"to_name"`
	Mode     libraryv1.Mode `json:"mode"`
	// Woken says that it ran when the move began.
	Woken bool `json:"woken"`
	// Step is the one being done.
	Step   int    `json:"step"`
	Parcel Parcel `json:"parcel"`
	// Arrived is where the parcel is on the other computer.
	Arrived string `json:"arrived,omitempty"`
	// Taken is the key under which the other computer takes the parcel in. A new
	// try after a failed move uses the old one, so it may replace what that left.
	Taken string `json:"taken"`
	// Failed says why it goes back.
	Failed   string    `json:"failed,omitempty"`
	Finished bool      `json:"finished,omitempty"`
	Since    time.Time `json:"since"`
	Silent   string    `json:"silent,omitempty"`
	// Late says that something was saved in the old copy after it was carried.
	Late bool `json:"late,omitempty"`
	// Keys go along, and Brought are those that we put there.
	Keys    []Key `json:"keys,omitempty"`
	Brought []Key `json:"brought,omitempty"`
}

// step is one thing a move does. do returns nil when it is so, also when it was
// so already.
type step struct {
	id   string
	kind libraryv1.ChangeKind
	say  func(m *move) string
	do   func(s *Service, ctx context.Context, m *move) error
	// only, when set, says whether this move has the step.
	only func(m *move) bool
}

func (one step) in(m *move) bool { return one.only == nil || one.only(m) }

// The old copy runs until the new one has answered. It stops once, briefly, so
// that the copy is whole.
var steps = []step{
	{"rest", libraryv1.ChangeKind_CHANGE_KIND_STOP_APP,
		func(m *move) string {
			return m.Name + " rests on " + m.FromName + " for a moment, so that the copy is whole"
		},
		func(s *Service, ctx context.Context, m *move) error {
			return s.House(m.From).SetMode(ctx, m.App, libraryv1.Mode_MODE_PUT_AWAY)
		}, nil},
	{"copy", libraryv1.ChangeKind_CHANGE_KIND_CHANGE_COMPUTER,
		func(m *move) string { return "What " + m.Name + " keeps is copied" },
		func(s *Service, ctx context.Context, m *move) (err error) {
			m.Parcel, err = s.House(m.From).HandOver(ctx, m.App, m.ID, false)
			if err == nil && m.Parcel.Folder == "" {
				return no(NotNow, "Something was saved in "+m.Name+" while it was copied.")
			}
			return err
		}, nil},
	{"resume", libraryv1.ChangeKind_CHANGE_KIND_START_APP,
		func(m *move) string { return m.Name + " runs on " + m.FromName + " again" },
		func(s *Service, ctx context.Context, m *move) error { return s.run(ctx, m, m.From) }, nil},
	{"carry", libraryv1.ChangeKind_CHANGE_KIND_CHANGE_COMPUTER,
		func(m *move) string { return "The copy goes to " + m.ToName },
		func(s *Service, ctx context.Context, m *move) error {
			for {
				folder, err := s.Carrier.Carry(ctx, m.ID, m.From, m.To, m.Parcel)
				if err != nil || folder != "" {
					m.Arrived = folder
					return err
				}
				if err := rest(ctx, s.Every); err != nil {
					return err
				}
			}
		}, nil},
	{"unpack", libraryv1.ChangeKind_CHANGE_KIND_CHANGE_COMPUTER,
		func(m *move) string { return "The copy is put in its place on " + m.ToName },
		func(s *Service, ctx context.Context, m *move) error {
			return s.House(m.To).TakeIn(ctx, m.App, Parcel{Folder: m.Arrived, Digest: m.Parcel.Digest, Bytes: m.Parcel.Bytes}, m.Taken)
		}, nil},
	{"keys", libraryv1.ChangeKind_CHANGE_KIND_CHANGE_COMPUTER,
		func(m *move) string {
			if len(m.Keys) == 1 {
				return "Its key goes to the key store of " + m.ToName + ", encrypted"
			}
			return "Its keys go to the key store of " + m.ToName + ", encrypted"
		},
		(*Service).giveKeys, func(m *move) bool { return len(m.Keys) > 0 }},
	{"start", libraryv1.ChangeKind_CHANGE_KIND_START_APP,
		func(m *move) string { return m.Name + " starts on " + m.ToName },
		func(s *Service, ctx context.Context, m *move) error { return s.start(ctx, m, m.To) }, nil},
	{"answer", libraryv1.ChangeKind_CHANGE_KIND_START_APP,
		func(m *move) string { return m.Name + " answers on " + m.ToName },
		func(s *Service, ctx context.Context, m *move) error { return s.answers(ctx, m) }, nil},
	{"stop", libraryv1.ChangeKind_CHANGE_KIND_STOP_APP,
		func(m *move) string { return m.Name + " stops on " + m.FromName + ". What it keeps there stays" },
		func(s *Service, ctx context.Context, m *move) error {
			return s.House(m.From).SetMode(ctx, m.App, libraryv1.Mode_MODE_PUT_AWAY)
		}, nil},
	{"compare", libraryv1.ChangeKind_CHANGE_KIND_CHANGE_COMPUTER,
		func(m *move) string { return "The old copy is compared with the new one" },
		func(s *Service, ctx context.Context, m *move) error {
			m.Late = s.savedMeanwhile(ctx, m)
			return ctx.Err()
		}, nil},
}

func stepNamed(id string) int {
	return slices.IndexFunc(steps, func(one step) bool { return one.id == id })
}

var (
	// startsThere is the first step after which the new copy may run, and
	// stopsHere the first after which only the new one does.
	startsThere, stopsHere = 0, 0
)

func init() { startsThere, stopsHere = stepNamed("start"), stepNamed("stop") }

// giveKeys brings the keys that are still missing there. One that somebody put
// there meanwhile stays as it is. Each is written down before it goes, so that a
// move that goes back knows which to take away.
func (s *Service) giveKeys(ctx context.Context, m *move) error {
	for _, key := range m.Keys {
		if there, err := s.House(m.To).HasKey(ctx, key); err != nil {
			return err
		} else if there {
			continue
		}
		if !slices.Contains(m.Brought, key) {
			m.Brought = append(m.Brought, key)
			if err := s.keepMove(ctx, m); err != nil {
				return err
			}
		}
		if err := s.Carrier.GiveKey(ctx, m.To, key); err != nil {
			return err
		}
	}
	return nil
}

// start sets the app going on one computer, in the mode it always had.
func (s *Service) start(ctx context.Context, m *move, on string) error {
	house := s.House(on)
	if err := house.SetMode(ctx, m.App, m.Mode); err != nil {
		return err
	}
	return house.Wake(ctx, m.App)
}

// run lets the app on again as it was before the move.
func (s *Service) run(ctx context.Context, m *move, on string) error {
	if m.Woken {
		return s.start(ctx, m, on)
	}
	return s.House(on).SetMode(ctx, m.App, m.Mode)
}

// answers waits until the new copy runs and passes its own health check.
func (s *Service) answers(ctx context.Context, m *move) error {
	for {
		app, err := s.House(m.To).App(ctx, m.App)
		if err != nil {
			return err
		}
		if app.State == libraryv1.AppState_APP_STATE_ON {
			return nil
		}
		if s.Now().Sub(m.Since) > s.Patience {
			return no(NotNow, cmpText(app.Trouble, m.Name+" did not start on "+m.ToName))
		}
		if err := rest(ctx, s.Every); err != nil {
			return err
		}
	}
}

// movePlan is everything a yes is about. Its digest binds the yes to it.
type movePlan struct {
	App, From, To string
	Expires       time.Time
	answer        *computersv1.PlanMoveResponse
	begin         move
}

// PlanMove says what a move would do. It changes nothing.
func (s *Service) PlanMove(ctx context.Context, app, from, to string) (*computersv1.PlanMoveResponse, error) {
	plan, err := s.planMove(ctx, movePlan{App: app, From: from, To: to, Expires: s.Now().Add(planLasts).UTC().Truncate(time.Second)})
	return plan.answer, err
}

func (s *Service) planMove(ctx context.Context, plan movePlan) (movePlan, error) {
	answer := &computersv1.PlanMoveResponse{GoesAlong: []string{"What it knows", "Its rules"}}
	plan.answer = answer
	block := func(say string) { answer.Blockers = append(answer.Blockers, say) }
	if plan.From == plan.To {
		return plan, no(NotNow, "Choose another computer to move it to.")
	}
	names := map[string]string{Here: s.Me().Name}
	for _, target := range []string{plan.From, plan.To} {
		if target == Here {
			continue
		}
		one, err := s.find(ctx, target)
		if err != nil {
			return plan, err
		}
		names[target] = one.Name
		if one.Level != computersv1.Level_LEVEL_ANYTHING {
			block(one.Name + " does not let you change anything from here.")
		} else if !one.Online {
			block(one.Name + " sleeps. Wake it first, then move the app.")
		}
	}
	if plan.From != Here && plan.To != Here {
		block("Move it to this computer first, and from here to the other one.")
	}
	there, here := names[plan.To], names[plan.From]
	moves, err := s.moves.read(ctx)
	if err != nil {
		return plan, err
	}
	if slices.ContainsFunc(moves, func(m move) bool { return !m.Finished && m.App == plan.App }) {
		block("This app is moving already.")
	}
	if len(answer.Blockers) == 0 {
		old, err := s.House(plan.From).App(ctx, plan.App)
		if err != nil {
			return plan, err
		}
		if old.Locked {
			block(old.Name + " belongs to this computer and cannot leave it.")
		}
		if old.Mode == libraryv1.Mode_MODE_UNSPECIFIED || old.Mode == libraryv1.Mode_MODE_PUT_AWAY {
			block(old.Name + " is not in use on " + here + ".")
		}
		if len(old.Stores) > 0 {
			block(fmt.Sprintf("%s also keeps things in %s. Those cannot move yet.", old.Name, strings.Join(old.Stores, " and ")))
		}
		plan.begin = move{Name: old.Name, FromName: here, ToName: there, Mode: old.Mode, Woken: old.State == libraryv1.AppState_APP_STATE_ON || old.State == libraryv1.AppState_APP_STATE_STARTING}
		answer.Warnings = append(answer.Warnings,
			old.Name+" pauses for a moment while it is copied.",
			"What you save in it while it moves stays on "+here+".")
		fresh, err := s.House(plan.To).App(ctx, plan.App)
		switch {
		case IsKind(err, NotFound):
			block(old.Name + " is not on " + there + ". Add it there first, and leave it put away.")
		case err != nil:
			return plan, err
		case fresh.Mode == libraryv1.Mode_MODE_ALWAYS_ON || fresh.Mode == libraryv1.Mode_MODE_WHEN_NEEDED:
			block(old.Name + " is in use on " + there + " already.")
		case fresh.Version != old.Version:
			block(fmt.Sprintf("%s is not the same version on both computers. Update it first.", old.Name))
		}
		if plan.begin.Keys, err = s.planKeys(ctx, plan, answer); err != nil {
			answer.Warnings = append(answer.Warnings, "We could not see which keys are missing on "+there+".")
		}
	}
	id, err := json.Marshal(plan)
	if err != nil {
		return plan, err
	}
	answer.PlanId = base64.RawURLEncoding.EncodeToString(id)
	seen, err := json.Marshal([]any{plan, plan.begin.Mode, answer.GoesAlong, answer.MissingThere, plan.begin.Keys, answer.Blockers, answer.Warnings})
	if err != nil {
		return plan, err
	}
	sum := sha256.Sum256(seen)
	answer.PlanDigest = hex.EncodeToString(sum[:])
	return plan, nil
}

// planKeys says which keys go along: those that are missing there and are here. A
// key never comes from another computer to this one: no computer hands them out.
// What the app needs is asked where it is in use.
func (s *Service) planKeys(ctx context.Context, plan movePlan, answer *computersv1.PlanMoveResponse) (along []Key, err error) {
	needed, err := s.House(plan.From).Keys(ctx, plan.App)
	if err != nil {
		return nil, err
	}
	for _, key := range needed {
		there, err := s.House(plan.To).HasKey(ctx, key)
		if err != nil {
			return nil, err
		}
		if there {
			continue
		}
		here := false
		if plan.From == Here {
			if here, err = s.House(Here).HasKey(ctx, key); err != nil {
				return nil, err
			}
		}
		if here {
			along = append(along, key)
			answer.KeysAlong = append(answer.KeysAlong, key.Name)
		} else {
			answer.MissingThere = append(answer.MissingThere, key.Name)
		}
	}
	return along, nil
}

// StartMove is the yes to one exact plan. The same key starts one move.
func (s *Service) StartMove(ctx context.Context, id, digest, key string) (string, error) {
	moves, err := s.moves.read(ctx)
	if err != nil {
		return "", err
	}
	byKey := func(m move) bool { return m.Key == key }
	if at := slices.IndexFunc(moves, byKey); at >= 0 {
		return moves[at].ID, nil
	}
	var plan movePlan
	data, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil || json.Unmarshal(data, &plan) != nil || plan.App == "" {
		return "", no(Changed, "This plan is not one we made. Ask for it again.")
	}
	if !s.Now().Before(plan.Expires) {
		return "", no(Changed, "You looked at this a while ago. Look again, then say yes.")
	}
	if plan, err = s.planMove(ctx, plan); err != nil {
		return "", err
	}
	if len(plan.answer.Blockers) > 0 {
		return "", no(NotNow, strings.Join(plan.answer.Blockers, " "))
	}
	if plan.answer.PlanDigest != digest {
		return "", no(Changed, "Something changed since you were asked, so nothing was done. Look again.")
	}
	begun := plan.begin
	begun.ID, begun.Key, begun.App, begun.From, begun.To, begun.Since = "move-"+strings.ToLower(rand.Text()), key, plan.App, plan.From, plan.To, s.Now()
	begun.Taken = begun.ID
	err = s.moves.change(ctx, func(all *[]move) error {
		if at := slices.IndexFunc(*all, byKey); at >= 0 {
			begun = (*all)[at]
			return nil
		}
		for _, old := range *all {
			if old.App != begun.App {
				continue
			}
			if !old.Finished {
				return no(NotNow, "This app is moving already.")
			}
			// The last try between these two decides what may be replaced there.
			if old.From == begun.From && old.To == begun.To {
				begun.Taken = begun.ID
				if old.Failed != "" {
					begun.Taken = old.Taken
				}
			}
		}
		*all = append(*all, begun)
		if extra := len(*all) - keepMoves; extra > 0 {
			*all = slices.DeleteFunc(*all, func(m move) bool { extra--; return m.Finished && extra >= 0 })
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	s.wakeWork()
	return begun.ID, nil
}

// GetMove says how a move goes, in the words the person agreed to.
func (s *Service) GetMove(ctx context.Context, id string) (*computersv1.GetMoveResponse, error) {
	moves, err := s.moves.read(ctx)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(moves, func(m move) bool { return m.ID == id })
	if at < 0 {
		return nil, no(NotFound, "There is no such move.")
	}
	m := moves[at]
	answer := &computersv1.GetMoveResponse{Finished: m.Finished, OldCopyKept: true, WentBack: m.Failed != "", Sentence: m.sentence()}
	for i, one := range steps {
		if !one.in(&m) {
			continue
		}
		state := libraryv1.StepState_STEP_STATE_WAITING
		switch {
		case i < m.Step || m.Finished && m.Failed == "":
			state = libraryv1.StepState_STEP_STATE_DONE
		case i == m.Step && m.Failed != "":
			state = libraryv1.StepState_STEP_STATE_FAILED
		case i == m.Step:
			state = libraryv1.StepState_STEP_STATE_WORKING
		case m.Failed != "":
			state = libraryv1.StepState_STEP_STATE_BLOCKED
		}
		shown := &libraryv1.Step{State: state, Change: &libraryv1.Change{Id: one.id, Kind: one.kind, SubjectId: m.App, SubjectName: m.Name, Sentence: one.say(&m) + "."}}
		if state == libraryv1.StepState_STEP_STATE_FAILED {
			shown.Error = m.Failed
		}
		answer.Steps = append(answer.Steps, shown)
	}
	return answer, nil
}

func (m *move) sentence() string {
	switch {
	case m.Failed != "" && m.Finished:
		return m.Failed + " " + m.Name + " runs on " + m.FromName + ", as before."
	case m.Failed != "":
		say := m.Failed + " We are putting everything back."
		if m.Silent != "" {
			say += " " + m.Silent
		}
		return say
	case m.Finished && m.Late:
		return fmt.Sprintf("%s now runs on %s. Something was saved on %s while it moved. That is only in the old copy, which stays until you delete it.", m.Name, m.ToName, m.FromName)
	case m.Finished:
		return fmt.Sprintf("%s now runs on %s. The old copy stays on %s until you delete it.", m.Name, m.ToName, m.FromName)
	case m.Silent != "":
		return m.Silent
	}
	return steps[m.Step].say(m) + "."
}

func (s *Service) keepMove(ctx context.Context, m *move) error {
	return s.moves.change(ctx, func(all *[]move) error {
		at := slices.IndexFunc(*all, func(old move) bool { return old.ID == m.ID })
		if at < 0 {
			return fmt.Errorf("move %s is not in its journal", m.ID)
		}
		(*all)[at] = *m
		return nil
	})
}

// carryOn takes one move as far as it goes. It returns nil when the move is
// finished, or when it waits for a computer that does not answer.
func (s *Service) carryOn(ctx context.Context, m *move) error {
	for !m.Finished && m.Failed == "" {
		err := steps[m.Step].do(s, ctx, m)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case err == nil:
			for m.Step++; m.Step < len(steps) && !steps[m.Step].in(m); m.Step++ {
			}
			m.Since, m.Silent, m.Finished = s.Now(), "", m.Step == len(steps)
		case m.Step >= stopsHere:
			// The new copy has answered, so there is no way back. The old one is
			// stopped as soon as that works.
			m.Silent = fmt.Sprintf("%s runs on %s. The old copy on %s could not be stopped yet: %s We try again.", m.Name, m.ToName, m.FromName, Sentence(err.Error()))
			slog.Warn("the old copy still runs", "move", m.ID, "error", err)
			return s.keepMove(ctx, m)
		case IsKind(err, Silent) && s.Now().Sub(m.Since) < s.Patience:
			m.Silent = Sentence(err.Error()) + " We try again."
			return s.keepMove(ctx, m)
		default:
			slog.Warn("a move goes back", "move", m.ID, "step", steps[m.Step].id, "error", err)
			m.Failed, m.Silent = Sentence(err.Error()), ""
		}
		if err := s.keepMove(ctx, m); err != nil {
			return err
		}
	}
	if m.Finished {
		return nil
	}
	return s.goBack(ctx, m)
}

// goBack lets the old copy run as before, and only then stops the new one, which
// may have started, and takes back the keys that went along. A computer that is
// silent is asked until it answers.
func (s *Service) goBack(ctx context.Context, m *move) error {
	err := s.run(ctx, m, m.From)
	if err == nil && m.Step >= startsThere {
		err = s.House(m.To).SetMode(ctx, m.App, libraryv1.Mode_MODE_PUT_AWAY)
	}
	for _, key := range m.Brought {
		if err == nil {
			err = s.Carrier.TakeKeyBack(ctx, m.To, key)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		m.Silent = Sentence(err.Error()) + " We try again."
		return s.keepMove(ctx, m)
	}
	m.Finished, m.Silent = true, ""
	return s.keepMove(ctx, m)
}

// savedMeanwhile looks whether the old copy changed after it was carried, and
// lets go of the parcel.
func (s *Service) savedMeanwhile(ctx context.Context, m *move) bool {
	after, err := s.House(m.From).HandOver(ctx, m.App, m.ID, true)
	if err != nil {
		slog.Warn("whether the old copy changed is not known", "move", m.ID, "error", err)
		return false
	}
	return after.Digest != m.Parcel.Digest
}
