package computers

import (
	"cmp"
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
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

// Bringing a house is many moves to this computer, one after another. Each is a
// move like any other: the old copy stays, stops only after the new one has
// answered, and a fault goes back. So stopping half way leaves every app running
// on one of the two, and what is kept on the old computer stays there.

// Contents is what one computer has, as far as bringing it along asks.
type Contents struct {
	Apps  []*libraryv1.App
	Parts []*libraryv1.Part
	Keys  *keysv1.ListKeysResponse
}

const (
	bringWaiting = computersv1.BringState_BRING_STATE_WAITING
	bringComing  = computersv1.BringState_BRING_STATE_COMING
	bringArrived = computersv1.BringState_BRING_STATE_ARRIVED
	bringStays   = computersv1.BringState_BRING_STATE_STAYS
)

// bring is the journal of the last house that was brought. It is written before
// every step, so a cut-off one goes on.
type bring struct {
	ID       string    `json:"id"`
	Key      string    `json:"key"`
	From     string    `json:"from"`
	FromName string    `json:"from_name"`
	Apps     []brought `json:"apps"`
	Missing  []string  `json:"missing_keys,omitempty"`
	// Along are the names of the keys that came from the old computer, and Here
	// of those that were here already.
	Along   []string `json:"keys_along,omitempty"`
	Here    []string `json:"keys_here,omitempty"`
	Stopped bool     `json:"stopped,omitempty"`
	// Waiting says why nothing goes on now.
	Waiting string `json:"waiting,omitempty"`
}

type brought struct {
	ID    string                 `json:"id"`
	Name  string                 `json:"name"`
	State computersv1.BringState `json:"state"`
	Why   string                 `json:"why,omitempty"`
	// Move is the one under way, and Was is how the app ran here before it was
	// put away to make room for what comes.
	Move string         `json:"move,omitempty"`
	Was  libraryv1.Mode `json:"was,omitempty"`
}

func (one brought) open() bool { return one.State == bringWaiting || one.State == bringComing }

func (b bring) finished() bool { return !slices.ContainsFunc(b.Apps, brought.open) }

func (one brought) wire() *computersv1.BringApp {
	return &computersv1.BringApp{AppId: one.ID, Name: one.Name, State: one.State, Why: one.Why}
}

// inUse says that an app is one that runs, always or when needed.
func inUse(mode libraryv1.Mode) bool {
	return mode == libraryv1.Mode_MODE_ALWAYS_ON || mode == libraryv1.Mode_MODE_WHEN_NEEDED
}

// staysBecause says why an app of the old computer does not come, or nothing
// when it does.
func staysBecause(app *libraryv1.App, old Contents, here map[string]bool, from string) string {
	if app.GetLock() != nil || app.GetShelf() == libraryv1.Shelf_SHELF_CORE {
		return "Every computer has its own."
	}
	if !inUse(app.GetMode()) {
		return "It is not in use on " + from + "."
	}
	var stores []string
	for _, part := range old.Parts {
		if part.GetJob() == storeJob && slices.ContainsFunc(part.GetNeededBy(), func(link *libraryv1.Link) bool { return link.GetId() == app.GetId() }) {
			stores = append(stores, part.GetProduct())
		}
	}
	if len(stores) > 0 {
		return "It also keeps things in " + strings.Join(stores, " and ") + ". Those cannot move yet."
	}
	if !here[app.GetId()] {
		return "This computer does not have it, and cannot get it."
	}
	return ""
}

type bringPlan struct {
	From    string
	Expires time.Time
	answer  *computersv1.PlanBringResponse
	along   []Key
}

// PlanBring says what of another computer's house would come here. It changes
// nothing.
func (s *Service) PlanBring(ctx context.Context, from string) (*computersv1.PlanBringResponse, error) {
	plan, err := s.planBring(ctx, bringPlan{From: from, Expires: s.Now().Add(planLasts).UTC().Truncate(time.Second)})
	return plan.answer, err
}

func (s *Service) planBring(ctx context.Context, plan bringPlan) (bringPlan, error) {
	answer := &computersv1.PlanBringResponse{}
	plan.answer = answer
	block := func(say string) { answer.Blockers = append(answer.Blockers, say) }
	if plan.From == Here {
		return plan, no(NotNow, "Choose another computer to bring things from.")
	}
	one, err := s.find(ctx, plan.From)
	if err != nil {
		return plan, err
	}
	answer.FromName = one.Name
	if one.Level != computersv1.Level_LEVEL_ANYTHING {
		block(one.Name + " does not let you change anything from here.")
	} else if !one.Online {
		block(one.Name + " sleeps. Wake it first.")
	}
	last, err := s.brought.read(ctx)
	if err != nil {
		return plan, err
	}
	if last.ID != "" && !last.finished() && !last.Stopped {
		block("A house is coming from " + last.FromName + " already.")
	}
	if len(answer.Blockers) == 0 {
		if err := s.judge(ctx, &plan); err != nil {
			return plan, err
		}
	}
	id, err := json.Marshal(plan)
	if err != nil {
		return plan, err
	}
	answer.PlanId = base64.RawURLEncoding.EncodeToString(id)
	var rows []any
	for _, app := range answer.Apps {
		rows = append(rows, []any{app.AppId, app.State, app.Why})
	}
	seen, err := json.Marshal([]any{plan, rows, answer.MissingKeys, answer.KeysAlong, answer.KeysHere, answer.Blockers})
	if err != nil {
		return plan, err
	}
	sum := sha256.Sum256(seen)
	answer.PlanDigest = hex.EncodeToString(sum[:])
	return plan, nil
}

// judge sorts the apps of the old computer into those that come and those that
// stay, and finds the keys that those which come will miss.
func (s *Service) judge(ctx context.Context, plan *bringPlan) error {
	old, err := s.Contents(ctx, plan.From)
	if err != nil {
		return err
	}
	mine, err := s.Contents(ctx, Here)
	if err != nil {
		return err
	}
	here := map[string]bool{}
	for _, app := range mine.Apps {
		here[app.GetId()] = true
	}
	apps := slices.Clone(old.Apps)
	// Helpers first: what others stand on is here before them.
	rank := func(app *libraryv1.App) int {
		if app.GetShelf() == libraryv1.Shelf_SHELF_HELPER {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(apps, func(a, b *libraryv1.App) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.GetName(), b.GetName()))
	})
	var comes, stays []*computersv1.BringApp
	coming := map[string]bool{}
	for _, app := range apps {
		if !slices.Contains(InHouse, app.GetShelf()) {
			continue
		}
		row := &computersv1.BringApp{AppId: app.GetId(), Name: app.GetName(), State: bringWaiting}
		if row.Why = staysBecause(app, old, here, plan.answer.FromName); row.Why != "" {
			row.State, stays = bringStays, append(stays, row)
			continue
		}
		coming[row.AppId], comes = true, append(comes, row)
	}
	ids := make([]string, len(comes))
	for i, row := range comes {
		ids[i] = row.AppId
	}
	// A size that cannot be read is left out, not guessed.
	sizes, err := s.House(plan.From).KeptSizes(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "not every size could be read", "error", err)
	}
	for _, row := range comes {
		if bytes, ok := sizes[row.AppId]; ok {
			row.KeptBytes = &bytes
		}
	}
	plan.answer.Apps = append(comes, stays...)
	if old.Keys.GetTrouble() != "" {
		return no(Silent, old.Keys.GetTrouble())
	}
	// Every key that a coming app can use comes along. One that is here stays.
	for _, key := range old.Keys.GetKeys() {
		wanted := func(required bool) bool {
			return slices.ContainsFunc(key.GetWantedBy(), func(link *libraryv1.Link) bool { return coming[link.GetId()] && (!required || link.GetRequired()) })
		}
		if !wanted(false) {
			continue
		}
		one := Key{LogicalID: key.GetLogicalId(), Field: key.GetField(), Name: key.GetName()}
		here, err := s.House(Here).HasKey(ctx, one)
		if err != nil {
			return err
		}
		there := key.GetState() == keysv1.KeyState_KEY_STATE_STORED || key.GetState() == keysv1.KeyState_KEY_STATE_REFUSED
		switch {
		case here && there:
			plan.answer.KeysHere = append(plan.answer.KeysHere, one.Name)
		case here:
		case there:
			plan.along = append(plan.along, one)
			plan.answer.KeysAlong = append(plan.answer.KeysAlong, one.Name)
			plan.answer.KeyAddresses = append(plan.answer.KeyAddresses, one.address())
		case wanted(true):
			plan.answer.MissingKeys = append(plan.answer.MissingKeys, one.Name)
		}
	}
	return nil
}

// LockedKeys are keys of the old computer in the file it locked, and the words
// that open it. They arrive with a person's yes and are kept nowhere.
type LockedKeys struct {
	File  []byte
	Words string
}

func (k Key) address() string { return k.LogicalID + ":" + k.Field }

// putKeys adds the keys that came and sorts their names: those that are here
// now, those that were already, and those that did not come.
func (s *Service) putKeys(ctx context.Context, begun *bring, along []Key, keys LockedKeys) error {
	if len(along) == 0 {
		return nil
	}
	if len(keys.File) == 0 {
		for _, key := range along {
			begun.Missing = append(begun.Missing, key.Name)
		}
		return nil
	}
	kept, err := s.KeysIn(ctx, keys.File, keys.Words)
	if err != nil {
		slog.WarnContext(ctx, "the keys did not come along", "error", err)
		return no(NotNow, "The keys could not be put in, so nothing was started. Try again.")
	}
	for _, key := range along {
		if slices.Contains(kept, key.address()) {
			begun.Here = append(begun.Here, key.Name)
		} else {
			begun.Along = append(begun.Along, key.Name)
		}
	}
	return nil
}

// StartBring is the yes to one exact plan. The same key starts one.
func (s *Service) StartBring(ctx context.Context, id, digest, key string, keys LockedKeys) (string, error) {
	last, err := s.brought.read(ctx)
	if err != nil {
		return "", err
	}
	if last.Key == key {
		return last.ID, nil
	}
	var plan bringPlan
	data, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil || json.Unmarshal(data, &plan) != nil || plan.From == "" {
		return "", no(Changed, "This plan is not one we made. Ask for it again.")
	}
	if !s.Now().Before(plan.Expires) {
		return "", no(Changed, "You looked at this a while ago. Look again, then say yes.")
	}
	if plan, err = s.planBring(ctx, plan); err != nil {
		return "", err
	}
	if len(plan.answer.Blockers) > 0 {
		return "", no(NotNow, strings.Join(plan.answer.Blockers, " "))
	}
	if plan.answer.PlanDigest != digest {
		return "", no(Changed, "Something changed since you were asked, so nothing was done. Look again.")
	}
	begun := bring{ID: "bring-" + strings.ToLower(rand.Text()), Key: key, From: plan.From, FromName: plan.answer.FromName, Missing: plan.answer.MissingKeys, Here: plan.answer.KeysHere}
	for _, app := range plan.answer.Apps {
		begun.Apps = append(begun.Apps, brought{ID: app.AppId, Name: app.Name, State: app.State, Why: app.Why})
	}
	if begun.finished() {
		return "", no(NotNow, "There is nothing to bring.")
	}
	// Keys first: an app without its key does not answer.
	if err := s.putKeys(ctx, &begun, plan.along, keys); err != nil {
		return "", err
	}
	err = s.brought.change(ctx, func(kept *bring) error {
		switch {
		case kept.Key == key:
			begun = *kept
		case kept.ID != "" && !kept.finished() && !kept.Stopped:
			return no(NotNow, "A house is coming from "+kept.FromName+" already.")
		default:
			*kept = begun
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	s.wakeWork()
	return begun.ID, nil
}

// GetBring says how far the last house is.
func (s *Service) GetBring(ctx context.Context) (*computersv1.GetBringResponse, error) {
	last, err := s.brought.read(ctx)
	if err != nil || last.ID == "" {
		return &computersv1.GetBringResponse{}, err
	}
	answer := &computersv1.GetBringResponse{
		BringId: last.ID, From: last.From, FromName: last.FromName, MissingKeys: last.Missing, KeysHere: last.Here,
		Finished: last.finished(), Stopped: last.Stopped, Waiting: last.Waiting, KeysAlong: last.Along,
	}
	for _, app := range last.Apps {
		answer.Apps = append(answer.Apps, app.wire())
	}
	return answer, nil
}

// HoldBring stops the house that is coming, or lets it go on.
func (s *Service) HoldBring(ctx context.Context, id string, stopped bool) error {
	err := s.brought.change(ctx, func(kept *bring) error {
		if kept.ID != id {
			return no(NotFound, "There is no such house under way.")
		}
		kept.Stopped = stopped
		return nil
	})
	if err == nil {
		s.wakeWork()
	}
	return err
}

// keepApp writes one app of the journal, and why it waits. It leaves alone what
// a person may change meanwhile.
func (s *Service) keepApp(ctx context.Context, id string, app brought, waiting string) error {
	return s.brought.change(ctx, func(kept *bring) error {
		at := slices.IndexFunc(kept.Apps, func(one brought) bool { return one.ID == app.ID })
		if kept.ID != id || at < 0 {
			return fmt.Errorf("%s is not in the journal of what is brought", app.ID)
		}
		kept.Apps[at], kept.Waiting = app, waiting
		return nil
	})
}

// carryBring takes the house as far as it goes. It returns when every app has
// arrived or stays, when a person stopped it, or when a computer is silent.
func (s *Service) carryBring(ctx context.Context) error {
	for ctx.Err() == nil {
		house, err := s.brought.read(ctx)
		if err != nil || house.ID == "" {
			return err
		}
		// The one under way is finished, also when a person said stop.
		at := slices.IndexFunc(house.Apps, func(one brought) bool { return one.State == bringComing })
		if at < 0 && !house.Stopped {
			at = slices.IndexFunc(house.Apps, brought.open)
		}
		if at < 0 {
			return nil
		}
		app := house.Apps[at]
		err = s.bringOn(ctx, house, &app)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case IsKind(err, Silent):
			return s.keepApp(ctx, house.ID, app, Sentence(err.Error())+" We try again.")
		case err != nil:
			if err := s.stay(ctx, &app, Sentence(err.Error())); err != nil {
				return s.keepApp(ctx, house.ID, app, Sentence(err.Error())+" We try again.")
			}
		}
		if err := s.keepApp(ctx, house.ID, app, ""); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// bringOn takes one app one step further. An error that is not silence is why
// the app stays.
func (s *Service) bringOn(ctx context.Context, house bring, app *brought) error {
	// The move may have begun just before this was cut off.
	if app.Move == "" {
		moves, err := s.moves.read(ctx)
		if err != nil {
			return err
		}
		if at := slices.IndexFunc(moves, func(m move) bool { return m.Key == house.ID+"-"+app.ID }); at >= 0 {
			app.Move = moves[at].ID
		}
	}
	if app.Move != "" {
		return s.followBrought(ctx, app)
	}
	old, err := s.find(ctx, house.From)
	if err != nil {
		return err
	}
	if !old.Online {
		return no(Silent, old.Name+" sleeps.")
	}
	mine, err := s.House(Here).App(ctx, app.ID)
	if err != nil && !IsKind(err, NotFound) {
		return err
	}
	add := err != nil
	if app.State == bringWaiting {
		app.State = bringComing
		if !add && inUse(mine.Mode) {
			app.Was = mine.Mode
		}
		if err := s.keepApp(ctx, house.ID, *app, ""); err != nil {
			return err
		}
	}
	if !add && inUse(mine.Mode) {
		// Cut off after the move ended and before that was written down.
		there, err := s.House(house.From).App(ctx, app.ID)
		if err != nil {
			return err
		}
		if there.Mode == libraryv1.Mode_MODE_PUT_AWAY {
			app.State, app.Was = bringArrived, libraryv1.Mode_MODE_UNSPECIFIED
			return nil
		}
		if err := s.House(Here).SetMode(ctx, app.ID, libraryv1.Mode_MODE_PUT_AWAY); err != nil {
			return err
		}
	}
	if add {
		if err := s.addPutAway(ctx, house.ID, app.ID); err != nil {
			return err
		}
	}
	plan, err := s.PlanMove(ctx, app.ID, house.From, Here)
	if err != nil {
		return err
	}
	if len(plan.GetBlockers()) > 0 {
		return no(NotNow, strings.Join(plan.GetBlockers(), " "))
	}
	app.Move, err = s.StartMove(ctx, plan.GetPlanId(), plan.GetPlanDigest(), house.ID+"-"+app.ID)
	return err
}

// addPutAway gets an app that is not here, and lets it not start: what comes
// from the old computer must find it empty.
func (s *Service) addPutAway(ctx context.Context, house, app string) error {
	changes := s.Changes(Here)
	plan, err := changes.Plan(ctx, []*libraryv1.Wish{{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: app, Mode: libraryv1.Mode_MODE_PUT_AWAY.Enum()}}}})
	if err != nil {
		return err
	}
	if len(plan.GetBlockers()) > 0 {
		return no(NotNow, strings.Join(plan.GetBlockers(), " "))
	}
	if len(plan.GetChanges()) == 0 {
		return nil
	}
	id, err := changes.Apply(ctx, plan.GetPlanId(), plan.GetPlanDigest(), house+"-add-"+app)
	if err != nil {
		return err
	}
	return follow(ctx, changes, id, s.Every, s.Patience)
}

// followBrought carries the move of one app, unless that is under way, and
// reads how it went.
func (s *Service) followBrought(ctx context.Context, app *brought) error {
	for {
		moves, err := s.moves.read(ctx)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(moves, func(m move) bool { return m.ID == app.Move })
		if at < 0 {
			// Its journal let go of it. Look again from the start.
			app.Move = ""
			return nil
		}
		m := moves[at]
		switch {
		case m.Finished && m.Failed != "":
			return s.stay(ctx, app, m.Failed)
		case m.Finished:
			app.State, app.Move, app.Was = bringArrived, "", libraryv1.Mode_MODE_UNSPECIFIED
			return nil
		}
		if _, busy := s.busy.LoadOrStore(m.ID, true); !busy {
			err = s.carryOn(ctx, &m)
			s.busy.Delete(m.ID)
			if err != nil {
				return err
			}
			if !m.Finished && m.Silent != "" {
				return no(Silent, m.Silent)
			}
			if m.Finished {
				continue
			}
		}
		if err := rest(ctx, s.Every); err != nil {
			return err
		}
	}
}

// stay leaves an app where it was, and lets it run here as it did before.
func (s *Service) stay(ctx context.Context, app *brought, why string) error {
	if app.Was != libraryv1.Mode_MODE_UNSPECIFIED {
		if err := s.House(Here).SetMode(ctx, app.ID, app.Was); err != nil {
			return err
		}
	}
	app.State, app.Why, app.Move, app.Was = bringStays, why, "", libraryv1.Mode_MODE_UNSPECIFIED
	return nil
}
