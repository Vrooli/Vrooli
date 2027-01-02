package computers

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

// thing is one app on one computer, with what it keeps.
type thing struct {
	mode  libraryv1.Mode
	shelf libraryv1.Shelf
	data  string
	lock  bool
}

// town is an old computer and this one, each with several apps.
type town struct {
	*street
	t      *testing.T
	homes  map[string]map[string]*thing
	parts  []*libraryv1.Part
	keys   []*keysv1.Key
	silent bool
	// broken apps never start here.
	broken map[string]bool
	did    int
	dieAt  int
	die    context.CancelFunc
	// after runs after each thing that changed something.
	after func(what string)
	// mine are the keys that are here, and packed what was locked, in order.
	mine   map[string]string
	putErr error
}

const madeUpWords = "AAAA-BBBB-CCCC-DDDD-EEEE-FFFF"

type home struct {
	*town
	at string
}

func (t *town) act(what string, do func() error) error {
	t.did++
	if t.did == t.dieAt {
		t.die()
		return context.Canceled
	}
	err := do()
	if err == nil && t.after != nil {
		t.after(what)
	}
	return err
}

func (h home) quiet() error {
	if h.silent && h.at == attic {
		return no(Silent, "That computer does not answer now.")
	}
	return nil
}

func (h home) World(context.Context) (*housev1.World, error) { return nil, nil }
func (h home) AppCount(context.Context) (int32, error)       { return 0, nil }
func (h home) App(_ context.Context, id string) (App, error) {
	if err := h.quiet(); err != nil {
		return App{}, err
	}
	one := h.homes[h.at][id]
	if one == nil || one.shelf == libraryv1.Shelf_SHELF_AVAILABLE {
		return App{}, no(NotFound, "Not there.")
	}
	state := libraryv1.AppState_APP_STATE_ASLEEP
	if inUse(one.mode) && !(h.at == Here && h.broken[id]) {
		state = libraryv1.AppState_APP_STATE_ON
	}
	return App{Name: strings.ToUpper(id[:1]) + id[1:], Version: "1", Mode: one.mode, State: state, Locked: one.lock}, nil
}
func (h home) Keys(context.Context, string) ([]Key, error) { return nil, h.quiet() }
func (h home) HasKey(_ context.Context, key Key) (bool, error) {
	_, mine := h.mine[key.LogicalID+":"+key.Field]
	return h.at == Here && mine, h.quiet()
}
func (h home) PackKeys(context.Context, []string, string) ([]byte, error) { return nil, nil }

// One app's size cannot be read.
func (h home) KeptSizes(_ context.Context, ids []string) (map[string]uint64, error) {
	sizes := map[string]uint64{}
	for _, id := range ids {
		if id != "notes" {
			sizes[id] = 100
		}
	}
	return sizes, errors.New("notes: could not be read")
}

func (h home) SetMode(_ context.Context, id string, mode libraryv1.Mode) error {
	if err := h.quiet(); err != nil {
		return err
	}
	return h.act(h.at+" "+id+" "+mode.String(), func() error {
		h.homes[h.at][id].mode = mode
		return nil
	})
}
func (h home) Wake(context.Context, string) error { return h.quiet() }

func (h home) HandOver(_ context.Context, id, _ string, _ bool) (Parcel, error) {
	if err := h.quiet(); err != nil {
		return Parcel{}, err
	}
	return Parcel{Folder: id, Digest: h.homes[h.at][id].data}, nil
}

func (h home) TakeIn(_ context.Context, id string, parcel Parcel, _ string) error {
	return h.act("take in "+id, func() error {
		one := h.homes[h.at][id]
		if one.data != "" && one.data != parcel.Digest {
			return no(NotNow, "This app already keeps things of its own there.")
		}
		one.data = parcel.Digest
		return nil
	})
}

// In puts in the keys of a file that the old computer locked.
func (t *town) keysIn(_ context.Context, file []byte, words string) (kept []string, err error) {
	if words != madeUpWords {
		t.t.Errorf("opened with other words than it was given")
	}
	if t.putErr != nil {
		return nil, t.putErr
	}
	return kept, t.act("put keys", func() error {
		for _, address := range strings.Split(string(file), "\n") {
			if _, here := t.mine[address]; here {
				kept = append(kept, address)
				continue
			}
			t.mine[address] = "from the attic"
		}
		return nil
	})
}

// Plan, Apply and Change add an app here, put away.
func (h home) Plan(_ context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error) {
	add := wishes[0].GetAddApp()
	if add.GetMode() != libraryv1.Mode_MODE_PUT_AWAY {
		h.t.Errorf("an app is added to run: %v", add)
	}
	return &libraryv1.PlanChangeResponse{PlanId: add.GetAppId(), Changes: []*libraryv1.Change{{}}}, nil
}
func (h home) Apply(_ context.Context, plan, _, _ string) (string, error) {
	return plan, h.act("add "+plan, func() error {
		h.homes[h.at][plan] = &thing{mode: away, shelf: libraryv1.Shelf_SHELF_YOURS}
		return nil
	})
}
func (h home) Change(context.Context, string) (*libraryv1.GetChangeResponse, error) {
	return &libraryv1.GetChangeResponse{Finished: true}, nil
}

func (t *town) contents(_ context.Context, target string) (Contents, error) {
	found := Contents{Parts: t.parts, Keys: &keysv1.ListKeysResponse{Keys: t.keys}}
	for _, id := range slices.Sorted(maps.Keys(t.homes[target])) {
		one := t.homes[target][id]
		app := &libraryv1.App{Id: id, Name: strings.ToUpper(id[:1]) + id[1:], Mode: one.mode, Shelf: one.shelf}
		if one.lock {
			app.Lock = &libraryv1.Lock{}
		}
		found.Apps = append(found.Apps, app)
	}
	return found, nil
}

func (t *town) mover(dir string) *Service {
	service := t.service(t.t, dir)
	service.Carrier = t
	service.House = func(target string) House { return home{t, target} }
	service.Changes = func(target string) Changes { return home{t, target} }
	service.Contents = t.contents
	service.KeysIn = t.keysIn
	service.Patience = patience
	return service
}

func (t *town) Carry(_ context.Context, _, _, _ string, parcel Parcel) (string, error) {
	return parcel.Folder, nil
}

const yours, helper = libraryv1.Shelf_SHELF_YOURS, libraryv1.Shelf_SHELF_HELPER

func newTown(t *testing.T) *town {
	town := &town{t: t, street: newStreet(awake(attic, "attic", anything)), broken: map[string]bool{}, mine: map[string]string{"v/mail:key": "mine"}}
	town.homes = map[string]map[string]*thing{
		attic: {
			"notes":    {mode: on, shelf: yours, data: "all my notes"},
			"radio":    {mode: needed, shelf: yours, data: "stations"},
			"reader":   {mode: needed, shelf: helper, data: "voices"},
			"cellar":   {mode: away, shelf: yours, data: "old things"},
			"ledger":   {mode: on, shelf: yours, data: "sums"},
			"vault":    {mode: on, shelf: yours, data: "secrets", lock: true},
			"homemade": {mode: on, shelf: yours, data: "mine"},
			"diary":    {mode: on, shelf: yours, data: "old diary"},
			"shelved":  {shelf: libraryv1.Shelf_SHELF_AVAILABLE},
		},
		Here: {
			"notes":  {mode: on, shelf: yours}, // runs, keeps nothing yet
			"radio":  {shelf: libraryv1.Shelf_SHELF_AVAILABLE},
			"reader": {shelf: libraryv1.Shelf_SHELF_AVAILABLE},
			"ledger": {shelf: libraryv1.Shelf_SHELF_AVAILABLE},
			"diary":  {mode: needed, shelf: yours, data: "new diary"},
		},
	}
	town.parts = []*libraryv1.Part{{Job: storeJob, Product: "a database", NeededBy: []*libraryv1.Link{{Id: "ledger"}}}}
	key := func(name, id, app string, required bool, state keysv1.KeyState) *keysv1.Key {
		return &keysv1.Key{Name: name, LogicalId: id, Field: "key", State: state, WantedBy: []*libraryv1.Link{{Id: app, Required: required}}}
	}
	const stored, none = keysv1.KeyState_KEY_STATE_STORED, keysv1.KeyState_KEY_STATE_MISSING
	town.keys = []*keysv1.Key{
		key("Weather", "v/sky", "radio", true, stored),
		key("Voices", "v/voices", "notes", false, stored),
		key("Mail", "v/mail", "reader", true, stored),
		key("Maps", "v/maps", "notes", true, none),
		key("Extras", "v/extras", "notes", false, none),
		key("Bank", "v/bank", "ledger", true, stored),
	}
	return town
}

func (t *town) begin(s *Service) string {
	t.t.Helper()
	plan, err := s.PlanBring(t.t.Context(), attic)
	if err != nil || len(plan.GetBlockers()) > 0 {
		t.t.Fatalf("plan = %v, %v", plan, err)
	}
	id, err := s.StartBring(t.t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "yes", locked(plan))
	if err != nil {
		t.t.Fatal(err)
	}
	return id
}

func states(t *testing.T, s *Service) (map[string]computersv1.BringState, *computersv1.GetBringResponse) {
	t.Helper()
	now, err := s.GetBring(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]computersv1.BringState{}
	for _, app := range now.GetApps() {
		found[app.GetAppId()] = app.GetState()
	}
	return found, now
}

// theWholeHouse is what is true when everything that can come has come.
func (t *town) theWholeHouse(s *Service) {
	t.t.Helper()
	found, now := states(t.t, s)
	want := map[string]computersv1.BringState{
		"reader": bringArrived, "notes": bringArrived, "radio": bringArrived,
		"diary": bringStays, "cellar": bringStays, "ledger": bringStays, "vault": bringStays, "homemade": bringStays,
	}
	if !maps.Equal(found, want) || !now.GetFinished() {
		t.t.Fatalf("finished %v: %v", now.GetFinished(), now.GetApps())
	}
	for id, state := range want {
		old, new := t.homes[attic][id], t.homes[Here][id]
		if state == bringArrived {
			if inUse(old.mode) || !inUse(new.mode) || new.data != old.data {
				t.t.Errorf("%s: there %+v, here %+v", id, old, new)
			}
		} else if id != "cellar" && !inUse(old.mode) {
			t.t.Errorf("%s no longer runs where it stayed: %+v", id, old)
		}
	}
	// What was here already is not replaced, and runs as before.
	if diary := t.homes[Here]["diary"]; diary.data != "new diary" || diary.mode != needed {
		t.t.Errorf("the diary here is %+v", diary)
	}
	for id, kept := range map[string]string{"notes": "all my notes", "radio": "stations", "reader": "voices", "cellar": "old things", "diary": "old diary"} {
		if t.homes[attic][id].data != kept {
			t.t.Errorf("the old computer lost %s: %q", id, t.homes[attic][id].data)
		}
	}
}

func TestAHouseComesAppByApp(t *testing.T) {
	town := newTown(t)
	s := town.mover(t.TempDir())
	plan, err := s.PlanBring(t.Context(), attic)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	why := map[string]string{}
	for _, app := range plan.GetApps() {
		order, why[app.GetAppId()] = append(order, app.GetAppId()), app.GetWhy()
	}
	// The helper is first, then by name, then what stays.
	if want := []string{"reader", "diary", "notes", "radio"}; !slices.Equal(order[:4], want) {
		t.Errorf("order = %v", order)
	}
	for id, part := range map[string]string{"cellar": "not in use", "ledger": "a database", "vault": "its own", "homemade": "does not have it"} {
		if !strings.Contains(why[id], part) {
			t.Errorf("%s stays because %q", id, why[id])
		}
	}
	// Only keys of what comes. One that is here stays as it is.
	if !slices.Equal(plan.GetKeysAlong(), []string{"Weather", "Voices"}) || !slices.Equal(plan.GetKeysHere(), []string{"Mail"}) || !slices.Equal(plan.GetMissingKeys(), []string{"Maps"}) {
		t.Errorf("along %v, here %v, missing %v", plan.GetKeysAlong(), plan.GetKeysHere(), plan.GetMissingKeys())
	}
	if town.did != 0 {
		t.Errorf("planning changed something %d times", town.did)
	}
	town.begin(s)
	s.Once(t.Context())
	town.theWholeHouse(s)
}

func TestStoppingHalfWayLeavesBothHousesUsable(t *testing.T) {
	town := newTown(t)
	s := town.mover(t.TempDir())
	id := ""
	town.after = func(what string) {
		if what == "add reader" {
			if err := s.HoldBring(t.Context(), id, true); err != nil {
				t.Error(err)
			}
		}
	}
	id = town.begin(s)
	s.Once(t.Context())
	found, now := states(t, s)
	if found["reader"] != bringArrived || found["notes"] != bringWaiting || found["radio"] != bringWaiting || !now.GetStopped() || now.GetFinished() {
		t.Fatalf("stopped: %v", now)
	}
	for _, app := range []string{"notes", "radio"} {
		if !inUse(town.homes[attic][app].mode) {
			t.Errorf("%s does not run on the old computer", app)
		}
	}
	town.after = nil
	s.Once(t.Context())
	if found, _ := states(t, s); found["notes"] != bringWaiting {
		t.Errorf("it went on by itself: %v", found)
	}
	if err := s.HoldBring(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	s.Once(t.Context())
	town.theWholeHouse(s)
}

func TestASilentOldComputerIsWaitedFor(t *testing.T) {
	town := newTown(t)
	s := town.mover(t.TempDir())
	town.after = func(what string) {
		if what == "add reader" {
			town.silent = true
		}
	}
	town.begin(s)
	s.Once(t.Context())
	found, now := states(t, s)
	if now.GetWaiting() == "" || now.GetFinished() || slices.Contains(slices.Collect(maps.Values(found)), bringArrived) || found["notes"] != bringWaiting {
		t.Fatalf("while it is silent: %v", now)
	}
	town.silent, town.after = false, nil
	s.Once(t.Context())
	town.theWholeHouse(s)
}

func TestAHouseGoesOnAfterBeingCutOffAnywhere(t *testing.T) {
	whole := newTown(t)
	s := whole.mover(t.TempDir())
	whole.begin(s)
	s.Once(t.Context())
	for at := 1; at <= whole.did; at++ {
		town, dir := newTown(t), t.TempDir()
		s := town.mover(dir)
		town.begin(s)
		ctx, die := context.WithCancel(t.Context())
		town.dieAt, town.die = at, die
		s.Once(ctx)
		die()
		again := town.mover(dir)
		for range 3 {
			again.Once(t.Context())
		}
		town.theWholeHouse(again)
		if t.Failed() {
			t.Fatalf("cut off at thing %d of %d", at, whole.did)
		}
	}
}

func TestOneYesBringsOneHouse(t *testing.T) {
	town := newTown(t)
	s := town.mover(t.TempDir())
	plan, err := s.PlanBring(t.Context(), attic)
	if err != nil {
		t.Fatal(err)
	}
	town.homes[attic]["radio"].mode = away
	if _, err := s.StartBring(t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "yes", locked(plan)); !IsKind(err, Changed) {
		t.Errorf("a yes to an older house: %v", err)
	}
	town.homes[attic]["radio"].mode = needed
	id := town.begin(s)
	if again, err := s.StartBring(t.Context(), "", "", "yes", LockedKeys{}); err != nil || again != id {
		t.Errorf("asked twice: %q, %v", again, err)
	}
	second, err := s.PlanBring(t.Context(), attic)
	if err != nil || len(second.GetBlockers()) == 0 {
		t.Errorf("a second house at once: %v, %v", second, err)
	}
}

// The move is written in its own journal first. Cut off right after that, the
// house does not know of it yet.
func TestAMoveThatBeganJustBeforeTheCutIsFound(t *testing.T) {
	town, dir := newTown(t), t.TempDir()
	s := town.mover(dir)
	town.begin(s)
	ctx, die := context.WithCancel(t.Context())
	town.die = die
	town.after = func(what string) {
		if what == "add reader" {
			town.dieAt = town.did + 1 // the first thing its move does
		}
	}
	s.Once(ctx)
	die()
	town.after = nil
	if err := s.brought.change(t.Context(), func(house *bring) error {
		for i := range house.Apps {
			house.Apps[i].Move = ""
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	again := town.mover(dir)
	again.Once(t.Context())
	town.theWholeHouse(again)
}

// The journal of moves keeps only the last ones. A move that ended and was let go
// of still counts: the app runs here and is put away over there.
func TestAnAppThatArrivedIsNotTakenAwayAgain(t *testing.T) {
	town := newTown(t)
	s := town.mover(t.TempDir())
	town.begin(s)
	town.homes[attic]["notes"].mode = away
	town.homes[Here]["notes"].data = "all my notes"
	if err := s.brought.change(t.Context(), func(house *bring) error {
		at := slices.IndexFunc(house.Apps, func(one brought) bool { return one.ID == "notes" })
		house.Apps[at].State, house.Apps[at].Move = bringComing, "move-that-was-let-go"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Once(t.Context())
	if found, now := states(t, s); found["notes"] != bringArrived || town.homes[Here]["notes"].mode != on {
		t.Errorf("notes: %v, here %+v", now.GetApps(), town.homes[Here]["notes"])
	}
}

// plan is what a window holds before its yes.
func (t *town) plan(s *Service) *computersv1.PlanBringResponse {
	plan, err := s.PlanBring(t.t.Context(), attic)
	if err != nil {
		t.t.Fatal(err)
	}
	return plan
}

func locked(plan *computersv1.PlanBringResponse) LockedKeys {
	return LockedKeys{File: []byte(strings.Join(plan.GetKeyAddresses(), "\n")), Words: madeUpWords}
}

func TestOnlyKeysThatAreNotHereAreAskedFor(t *testing.T) {
	town := newTown(t)
	plan := town.plan(town.mover(t.TempDir()))
	if !slices.Equal(plan.GetKeyAddresses(), []string{"v/sky:key", "v/voices:key"}) {
		t.Errorf("asked for %v", plan.GetKeyAddresses())
	}
	for _, app := range plan.GetApps() {
		known := app.GetState() == bringWaiting && app.GetAppId() != "notes"
		if (app.KeptBytes != nil) != known {
			t.Errorf("%s keeps %v", app.GetAppId(), app.KeptBytes)
		}
	}
}

func TestKeysComeWithTheYesAndNoneIsReplaced(t *testing.T) {
	town := newTown(t)
	dir := t.TempDir()
	s := town.mover(dir)
	var order []string
	town.after = func(what string) { order = append(order, what) }
	plan := town.plan(s)
	keys := locked(plan)
	// One of them was here after all, besides what the plan saw.
	keys.File = append(keys.File, "\nv/mail:key"...)
	if _, err := s.StartBring(t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "yes", keys); err != nil {
		t.Fatal(err)
	}
	s.Once(t.Context())
	if len(order) == 0 || order[0] != "put keys" || town.mine["v/mail:key"] != "mine" || town.mine["v/sky:key"] == "" {
		t.Errorf("order %v, here %v", order, town.mine)
	}
	_, now := states(t, s)
	if !slices.Equal(now.GetKeysAlong(), []string{"Weather", "Voices"}) || !slices.Equal(now.GetKeysHere(), []string{"Mail"}) || !slices.Equal(now.GetMissingKeys(), []string{"Maps"}) {
		t.Errorf("along %v, here %v, missing %v", now.GetKeysAlong(), now.GetKeysHere(), now.GetMissingKeys())
	}
	town.theWholeHouse(s)
	journal, err := os.ReadFile(filepath.Join(dir, "computers", "brought.json"))
	if err != nil || strings.Contains(string(journal), madeUpWords) || strings.Contains(string(journal), "v/sky:key\n") {
		t.Errorf("the journal holds what it must not: %v", err)
	}
}

func TestWithoutTheirFileKeysAreNamedAsMissing(t *testing.T) {
	town := newTown(t)
	s := town.mover(t.TempDir())
	plan := town.plan(s)
	if _, err := s.StartBring(t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "yes", LockedKeys{}); err != nil {
		t.Fatal(err)
	}
	s.Once(t.Context())
	_, now := states(t, s)
	if len(now.GetKeysAlong()) != 0 || !slices.Equal(now.GetMissingKeys(), []string{"Maps", "Weather", "Voices"}) {
		t.Errorf("along %v, missing %v", now.GetKeysAlong(), now.GetMissingKeys())
	}
	town.theWholeHouse(s)
}

func TestKeysThatCannotBePutInStartNothing(t *testing.T) {
	town := newTown(t)
	s := town.mover(t.TempDir())
	plan := town.plan(s)
	town.putErr = errors.New("locked")
	if _, err := s.StartBring(t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "yes", locked(plan)); !IsKind(err, NotNow) {
		t.Fatal(err)
	}
	if _, now := states(t, s); now.GetBringId() != "" {
		t.Errorf("began %v", now)
	}
}

// An app that is here but put away is here: what comes can go into it.
func TestEveryShelfIsAsked(t *testing.T) {
	for number := range libraryv1.Shelf_name {
		if shelf := libraryv1.Shelf(number); shelf != libraryv1.Shelf_SHELF_UNSPECIFIED && !slices.Contains(EveryShelf, shelf) {
			t.Errorf("%s is not asked for", shelf)
		}
	}
}
