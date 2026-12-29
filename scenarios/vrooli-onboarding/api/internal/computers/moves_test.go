package computers

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

const (
	on       = libraryv1.Mode_MODE_ALWAYS_ON
	needed   = libraryv1.Mode_MODE_WHEN_NEEDED
	away     = libraryv1.Mode_MODE_PUT_AWAY
	attic    = "node-1"
	patience = time.Minute
)

var (
	postKey = Key{LogicalID: "v/post", Field: "token", Name: "Post"}
	mapKey  = Key{LogicalID: "v/map", Field: "key", Name: "Map"}
	skyKey  = Key{LogicalID: "v/sky", Field: "key", Name: "Sky"}
)

// machine is one computer with one app, whose data are real files.
type machine struct {
	t      *testing.T
	pair   *pair
	id     string
	root   string
	app    App
	detail *libraryv1.AppDetail // When set, use the library's answer for App.
	needs  []Key
	keys   []Key // What its store holds.
	// deaf keeps no key that is given to it.
	deaf   bool
	silent bool
	// broken never starts the app.
	broken bool
	// stuck does not stop it.
	stuck bool
	// last is the parcel that came or left last, as the control plane keeps it.
	last struct {
		key, digest string
		taken       bool
	}
}

// pair is two computers and what goes between them. It can end the program that
// moves an app, right before or right after anything it does.
type pair struct {
	*street
	t          *testing.T
	machines   map[string]*machine
	did        int
	dieAt      int
	dieAfter   bool
	die        context.CancelFunc
	log        []string
	afterwards func()
}

func (p *pair) act(what string, do func() error) error {
	p.did++
	p.log = append(p.log, what)
	if p.did == p.dieAt && !p.dieAfter {
		p.die()
		return context.Canceled
	}
	err := do()
	if p.did == p.dieAt && p.dieAfter {
		p.die()
		return context.Canceled
	}
	if p.afterwards != nil {
		p.afterwards()
	}
	return err
}

func (p *pair) running() (ids []string) {
	for _, id := range slices.Sorted(maps.Keys(p.machines)) {
		if p.machines[id].app.State == libraryv1.AppState_APP_STATE_ON {
			ids = append(ids, id)
		}
	}
	return ids
}

func (m *machine) act(what string, do func() error) error {
	return m.pair.act(m.id+" "+what, func() error {
		if m.silent {
			return no(Silent, "That computer does not answer now.")
		}
		return do()
	})
}

func (m *machine) App(context.Context, string) (App, error) {
	if m.silent {
		return App{}, no(Silent, "That computer does not answer now.")
	}
	if m.detail != nil {
		return ReadApp(m.detail, nil)
	}
	return m.app, nil
}
func (m *machine) Keys(context.Context, string) ([]Key, error) {
	if m.silent {
		return nil, no(Silent, "That computer does not answer now.")
	}
	if m.app.Mode == away {
		return nil, nil // It lists only what its apps in use want.
	}
	return m.needs, nil
}

func (m *machine) HasKey(_ context.Context, key Key) (bool, error) {
	if m.silent {
		return false, no(Silent, "That computer does not answer now.")
	}
	return slices.Contains(m.keys, key), nil
}

func (p *pair) GiveKey(_ context.Context, to string, key Key) error {
	return p.machines[to].act("key "+key.Name, func() error {
		if p.machines[to].deaf {
			return no(NotNow, "It could not keep the key.")
		}
		p.machines[to].keys = append(p.machines[to].keys, key)
		return nil
	})
}

func (p *pair) TakeKeyBack(_ context.Context, from string, key Key) error {
	return p.machines[from].act("no key "+key.Name, func() error {
		p.machines[from].keys = slices.DeleteFunc(p.machines[from].keys, func(one Key) bool { return one == key })
		return nil
	})
}
func (m *machine) SetMode(_ context.Context, _ string, mode libraryv1.Mode) error {
	return m.act("mode "+mode.String(), func() error {
		if mode == away && m.stuck {
			return no(NotNow, "It does not stop.")
		}
		m.app.Mode = mode
		switch {
		case mode == away:
			m.app.State = libraryv1.AppState_APP_STATE_ASLEEP
		case mode == on && !m.broken:
			m.app.State = libraryv1.AppState_APP_STATE_ON
		}
		return nil
	})
}
func (m *machine) Wake(context.Context, string) error {
	return m.act("wake", func() error {
		if !m.broken {
			m.app.State = libraryv1.AppState_APP_STATE_ON
		}
		return nil
	})
}

var places = []string{"data", "state"}

// HandOver and TakeIn follow the rules of the control plane's own, which has the
// tests for them: a parcel replaces nothing that was made here.
func (m *machine) HandOver(_ context.Context, _, key string, done bool) (parcel Parcel, err error) {
	err = m.act("hand over", func() error {
		if m.app.State == libraryv1.AppState_APP_STATE_ON {
			return no(NotNow, "It runs.")
		}
		now := m.digest(m.root)
		folder := filepath.Join(m.root, "parcel")
		switch {
		case done || m.last.key == key && !m.last.taken && m.last.digest != now:
			parcel = Parcel{Digest: now}
			return nil
		case m.last.taken || m.last.digest != now || !m.there(folder):
			m.copy(m.root, folder)
		}
		m.last.key, m.last.digest, m.last.taken = key, now, false
		parcel = Parcel{Folder: folder, Digest: now, Bytes: 1}
		return nil
	})
	return parcel, err
}

func (m *machine) PackKeys(context.Context, []string, string) ([]byte, error) { return nil, nil }

func (m *machine) KeptSizes(context.Context, []string) (map[string]uint64, error) { return nil, nil }

func (m *machine) TakeIn(_ context.Context, _ string, parcel Parcel, key string) error {
	return m.act("take in", func() error {
		now, ours := m.digest(m.root), m.last.taken && m.last.key == key
		switch {
		case m.app.State == libraryv1.AppState_APP_STATE_ON:
			return no(NotNow, "It runs.")
		case ours && now == parcel.Digest:
			return nil
		case m.digest(parcel.Folder) != parcel.Digest:
			return no(NotNow, "The copy did not arrive whole.")
		case now != m.digest("") && !ours && now != m.last.digest:
			return no(NotNow, "This app already keeps things of its own there, and they would be lost.")
		}
		m.last.key, m.last.digest, m.last.taken = key, parcel.Digest, true
		m.copy(parcel.Folder, m.root)
		return nil
	})
}

func (m *machine) there(folder string) bool {
	_, err := os.Stat(folder)
	return err == nil
}

// copy makes the places in to what they are in from.
func (m *machine) copy(from, to string) {
	m.t.Helper()
	for _, place := range places {
		if err := os.RemoveAll(filepath.Join(to, place)); err != nil {
			m.t.Fatal(err)
		}
		if from := filepath.Join(from, place); m.there(from) {
			if err := os.CopyFS(filepath.Join(to, place), os.DirFS(from)); err != nil {
				m.t.Fatal(err)
			}
		}
	}
}

func (m *machine) digest(root string) string {
	m.t.Helper()
	var all strings.Builder
	for _, place := range places {
		if root == "" || !m.there(filepath.Join(root, place)) {
			continue
		}
		if err := fs.WalkDir(os.DirFS(root), place, func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			text, err := os.ReadFile(filepath.Join(root, name))
			fmt.Fprintf(&all, "%s=%q\n", name, text)
			return err
		}); err != nil {
			m.t.Fatal(err)
		}
	}
	return "files:" + all.String()
}

func (m *machine) World(context.Context) (*housev1.World, error) { return nil, nil }
func (m *machine) AppCount(context.Context) (int32, error)       { return 1, nil }

func (m *machine) save(name, text string) {
	m.t.Helper()
	path := filepath.Join(m.root, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) has(name string) string {
	data, err := os.ReadFile(filepath.Join(m.root, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		m.t.Fatal(err)
	}
	return string(data)
}

func newPair(t *testing.T) *pair {
	t.Helper()
	p := &pair{t: t, street: newStreet(awake(attic, "attic", anything)), machines: map[string]*machine{}}
	for _, id := range []string{Here, attic} {
		p.machines[id] = &machine{t: t, pair: p, id: id, root: t.TempDir(), app: App{Name: "Notes", Version: "1.2"}}
	}
	here := p.machines[Here]
	here.app.Mode, here.app.State = on, libraryv1.AppState_APP_STATE_ON
	for _, one := range p.machines {
		one.needs = []Key{postKey, mapKey, skyKey}
	}
	here.keys, p.machines[attic].keys = []Key{postKey, mapKey}, []Key{mapKey}
	here.save("data/notes.db", "all my notes")
	here.save("data/deep/er/list.txt", "milk")
	here.save("state/window", "left")
	p.carry = func(_ context.Context, key, from, to string, parcel Parcel) (folder string, err error) {
		err = p.act("carry", func() error {
			if p.machines[to].silent || p.machines[from].silent {
				return no(Silent, "That computer does not answer now.")
			}
			folder = filepath.Join(p.machines[to].root, "arrived-"+key)
			if p.machines[to].there(folder) {
				return nil
			}
			return os.CopyFS(folder, os.DirFS(parcel.Folder))
		})
		return folder, err
	}
	return p
}

// theKeyIsThere checks that the key went along, or was taken back, and that no
// other one was touched.
func (p *pair) theKeyIsThere(want bool) {
	p.t.Helper()
	if keys := p.machines[attic].keys; slices.Contains(keys, postKey) != want || !slices.Contains(keys, mapKey) || slices.Contains(keys, skyKey) {
		p.t.Fatalf("the other computer has %+v\n%s", keys, strings.Join(p.log, "\n"))
	}
}

func (p *pair) mover(dir string) *Service {
	service := p.service(p.t, dir)
	service.Carrier = p
	service.House = func(target string) House { return p.machines[target] }
	service.Patience = patience
	return service
}

func (p *pair) begin(s *Service, from, to string) string {
	p.t.Helper()
	plan, err := s.PlanMove(p.t.Context(), "notes", from, to)
	if err != nil || len(plan.GetBlockers()) > 0 {
		p.t.Fatalf("plan = %v, %v", plan, err)
	}
	id, err := s.StartMove(p.t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "key "+p.now.String()+from)
	if err != nil {
		p.t.Fatal(err)
	}
	return id
}

func moved(t *testing.T, s *Service, id string) *computersv1.GetMoveResponse {
	t.Helper()
	answer, err := s.GetMove(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

// livesOn checks that one copy runs, there, with everything it kept.
func (p *pair) livesOn(id string) {
	p.t.Helper()
	if got := p.running(); !slices.Equal(got, []string{id}) {
		p.t.Fatalf("it runs on %v, not only on %s\n%s", got, id, strings.Join(p.log, "\n"))
	}
	for name, text := range map[string]string{"data/notes.db": "all my notes", "data/deep/er/list.txt": "milk", "state/window": "left"} {
		if got := p.machines[id].has(name); got != text {
			p.t.Fatalf("%s on %s is %q", name, id, got)
		}
	}
}

func TestAnAppMovesAndTheOldCopyStays(t *testing.T) {
	p := newPair(t)
	service := p.mover(t.TempDir())
	paused := 0
	p.afterwards = func() {
		if len(p.running()) == 0 {
			paused++
		}
	}
	id := p.begin(service, Here, attic)
	service.Once(t.Context())
	answer := moved(t, service, id)
	if !answer.GetFinished() || answer.GetWentBack() || !answer.GetOldCopyKept() || !strings.Contains(answer.GetSentence(), "now runs on attic") {
		t.Fatalf("answer = %v", answer)
	}
	p.livesOn(attic)
	if p.machines[Here].has("data/notes.db") != "all my notes" || p.machines[Here].app.Mode != away {
		t.Error("the old copy is not kept as it was")
	}
	// Resting and being copied, and nothing else.
	if paused != 2 {
		t.Errorf("nothing ran during %d acts\n%s", paused, strings.Join(p.log, "\n"))
	}
	for _, step := range answer.GetSteps() {
		if step.GetState() != libraryv1.StepState_STEP_STATE_DONE {
			t.Errorf("%v", step)
		}
	}
}

func TestAKillAtAnyMomentLeavesOneRunningCopy(t *testing.T) {
	whole := newPair(t)
	service := whole.mover(t.TempDir())
	whole.begin(service, Here, attic)
	service.Once(t.Context())
	for at := 1; at <= whole.did; at++ {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d %s after=%t", at, whole.log[at-1], after), func(t *testing.T) {
				t.Parallel()
				p := newPair(t)
				dir := t.TempDir()
				id := p.begin(p.mover(dir), Here, attic)
				ctx, die := context.WithCancel(t.Context())
				defer die()
				p.dieAt, p.dieAfter, p.die = at, after, die
				p.mover(dir).Once(ctx)
				if ctx.Err() == nil {
					t.Fatal("nothing was killed")
				}
				// A new program finds the journal.
				next := p.mover(dir)
				if moved(t, next, id).GetFinished() {
					t.Fatal("a killed move says it is finished")
				}
				next.Once(t.Context())
				if answer := moved(t, next, id); !answer.GetFinished() || answer.GetWentBack() {
					t.Fatalf("answer = %v", answer)
				}
				p.livesOn(attic)
				p.theKeyIsThere(true)
			})
		}
	}
}

func TestAKillWhileGoingBackLeavesOneRunningCopy(t *testing.T) {
	prepare := func(t *testing.T) (*pair, string, string) {
		p := newPair(t)
		p.machines[attic].broken = true
		dir := t.TempDir()
		id := p.begin(p.mover(dir), Here, attic)
		p.carry = later(p, p.carry)
		return p, dir, id
	}
	whole, dir, _ := prepare(t)
	whole.mover(dir).Once(t.Context())
	for at := 1; at <= whole.did; at++ {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d %s after=%t", at, whole.log[at-1], after), func(t *testing.T) {
				t.Parallel()
				p, dir, id := prepare(t)
				ctx, die := context.WithCancel(t.Context())
				defer die()
				p.dieAt, p.dieAfter, p.die = at, after, die
				p.mover(dir).Once(ctx)
				next := p.mover(dir)
				next.Once(t.Context())
				if answer := moved(t, next, id); !answer.GetFinished() || !answer.GetWentBack() || !strings.Contains(answer.GetSentence(), "runs on desk, as before") {
					t.Fatalf("answer = %v", answer)
				}
				p.livesOn(Here)
				p.theKeyIsThere(false)
				if p.machines[attic].app.Mode != away {
					t.Error("the copy that did not work may still start")
				}
			})
		}
	}
}

// later lets the clock run while the app is asked whether it answers, so that
// patience ends.
func later(p *pair, carry func(context.Context, string, string, string, Parcel) (string, error)) func(context.Context, string, string, string, Parcel) (string, error) {
	p.afterwards = func() {
		if strings.HasSuffix(p.log[len(p.log)-1], "wake") && strings.HasPrefix(p.log[len(p.log)-1], attic) {
			go func() {
				time.Sleep(5 * time.Millisecond)
				p.street.mu.Lock()
				defer p.street.mu.Unlock()
				p.now = p.now.Add(2 * patience)
			}()
		}
	}
	return carry
}

func TestAComputerThatStopsAnsweringHalfWay(t *testing.T) {
	for _, one := range []struct {
		name, when string
		started    bool
	}{
		{"before the copy arrives", Here + " wake", false},
		{"before the copy is unpacked", "carry", false},
		{"before the key goes along", attic + " take in", false},
		{"before the app starts", attic + " key Post", true},
		{"after the app started", attic + " wake", true},
	} {
		t.Run(one.name, func(t *testing.T) {
			p := newPair(t)
			service := p.mover(t.TempDir())
			id := p.begin(service, Here, attic)
			p.afterwards = func() {
				if p.log[len(p.log)-1] == one.when {
					p.machines[attic].silent = true
				}
			}
			service.Once(t.Context())
			answer := moved(t, service, id)
			if answer.GetFinished() || answer.GetWentBack() || !strings.Contains(answer.GetSentence(), "We try again") || !slices.Contains(p.running(), Here) {
				t.Fatalf("at first: %v, runs on %v", answer, p.running())
			}
			p.now = p.now.Add(2 * patience)
			service.Once(t.Context())
			answer = moved(t, service, id)
			if !answer.GetWentBack() || answer.GetFinished() == one.started || !slices.Contains(p.running(), Here) {
				t.Fatalf("after a long time: %v, runs on %v", answer, p.running())
			}
			p.afterwards, p.machines[attic].silent = nil, false
			service.Once(t.Context())
			if !moved(t, service, id).GetFinished() {
				t.Fatal("it never ends")
			}
			p.livesOn(Here)
			// The next try may replace what the failed one left there.
			p.now = p.now.Add(time.Minute)
			p.machines[attic].app.Mode = away
			again := p.begin(service, Here, attic)
			service.Once(t.Context())
			if answer := moved(t, service, again); !answer.GetFinished() || answer.GetWentBack() {
				t.Fatalf("the next try: %v", answer)
			}
			p.livesOn(attic)
		})
	}
}

func TestAnOldCopyThatDoesNotStopIsStoppedLater(t *testing.T) {
	p := newPair(t)
	service := p.mover(t.TempDir())
	id := p.begin(service, Here, attic)
	p.afterwards = func() { p.machines[Here].stuck = p.log[len(p.log)-1] == attic+" wake" || p.machines[Here].stuck }
	service.Once(t.Context())
	p.now = p.now.Add(100 * patience)
	service.Once(t.Context())
	answer := moved(t, service, id)
	if answer.GetFinished() || answer.GetWentBack() || !strings.Contains(answer.GetSentence(), "could not be stopped yet") {
		t.Fatalf("answer = %v", answer)
	}
	p.afterwards, p.machines[Here].stuck = nil, false
	service.Once(t.Context())
	if !moved(t, service, id).GetFinished() {
		t.Fatal("it never ends")
	}
	p.livesOn(attic)
}

func TestThereAndBackWithNothingMissing(t *testing.T) {
	p := newPair(t)
	p.machines[Here].app.Mode = needed
	service := p.mover(t.TempDir())
	p.begin(service, Here, attic)
	service.Once(t.Context())
	p.livesOn(attic)
	p.machines[attic].save("data/new.txt", "written in the attic")
	p.now = p.now.Add(time.Hour)
	id := p.begin(service, attic, Here)
	service.Once(t.Context())
	if answer := moved(t, service, id); !answer.GetFinished() || answer.GetWentBack() {
		t.Fatalf("back = %v", answer)
	}
	p.livesOn(Here)
	if p.machines[Here].has("data/new.txt") != "written in the attic" || p.machines[Here].app.Mode != needed {
		t.Error("something is missing after the way back")
	}
}

func TestWhatWasSavedMeanwhileIsNeverLost(t *testing.T) {
	p := newPair(t)
	here := p.machines[Here]
	service := p.mover(t.TempDir())
	id := p.begin(service, Here, attic)
	p.afterwards = func() {
		if p.log[len(p.log)-1] == "carry" {
			here.save("data/late.txt", "one more thing")
		}
	}
	service.Once(t.Context())
	if answer := moved(t, service, id); !answer.GetFinished() || !strings.Contains(answer.GetSentence(), "only in the old copy") {
		t.Fatalf("answer = %v", answer)
	}
	p.livesOn(attic)
	// The way back would replace the old copy, and with it the only one of late.txt.
	p.afterwards = nil
	p.now = p.now.Add(time.Hour)
	back := p.begin(service, attic, Here)
	service.Once(t.Context())
	if answer := moved(t, service, back); !answer.GetWentBack() || here.has("data/late.txt") != "one more thing" {
		t.Fatalf("back = %v, late = %q", answer, here.has("data/late.txt"))
	}
	p.livesOn(attic)
}

func TestThingsThatWereMadeThereAreNeverReplaced(t *testing.T) {
	p := newPair(t)
	p.machines[attic].save("data/notes.db", "other notes")
	service := p.mover(t.TempDir())
	id := p.begin(service, Here, attic)
	service.Once(t.Context())
	if answer := moved(t, service, id); !answer.GetWentBack() || !strings.Contains(answer.GetSentence(), "things of its own") {
		t.Fatalf("answer = %v", answer)
	}
	if p.machines[attic].has("data/notes.db") != "other notes" {
		t.Fatal("they are gone")
	}
	p.livesOn(Here)
}

func TestAPlanSaysWhatIsInTheWay(t *testing.T) {
	for name, one := range map[string]struct {
		set  func(p *pair)
		says string
	}{
		"look only":      {func(p *pair) { p.joined[0].Level = look }, "does not let you"},
		"run jobs":       {func(p *pair) { p.joined[0].Level = jobs }, "does not let you"},
		"asleep":         {func(p *pair) { p.joined[0].Online = false }, "sleeps"},
		"locked":         {func(p *pair) { p.machines[Here].app.Locked = true }, "cannot leave"},
		"a shared store": {func(p *pair) { p.machines[Here].app.Stores = []string{"PostgreSQL"} }, "PostgreSQL"},
		"not there":      {func(p *pair) { p.machines[attic].detail = &libraryv1.AppDetail{} }, "Add it there first"},
		"only kept data": {func(p *pair) {
			// An app with no version must not match the empty version of a removed one.
			p.machines[Here].app.Version = ""
			p.machines[attic].detail = &libraryv1.AppDetail{
				App:      &libraryv1.App{Id: "notes", Name: "Notes"},
				KeptData: []*libraryv1.KeptData{{Id: "old-notes"}},
			}
		}, "Add it there first"},
		"only on offer": {func(p *pair) {
			p.machines[attic].detail = &libraryv1.AppDetail{
				App:     &libraryv1.App{Id: "notes", Shelf: libraryv1.Shelf_SHELF_AVAILABLE, Origin: libraryv1.Origin_ORIGIN_SITE},
				Version: p.machines[Here].app.Version,
			}
		}, "Add it there first"},
		"in use there":    {func(p *pair) { p.machines[attic].app.Mode = needed }, "in use on attic already"},
		"another version": {func(p *pair) { p.machines[attic].app.Version = "1.1" }, "same version"},
		"put away":        {func(p *pair) { p.machines[Here].app.Mode = away }, "not in use on desk"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPair(t)
			one.set(p)
			service := p.mover(t.TempDir())
			plan, err := service.PlanMove(t.Context(), "notes", Here, attic)
			if err != nil || !strings.Contains(strings.Join(plan.GetBlockers(), " "), one.says) {
				t.Fatalf("plan = %v, %v", plan, err)
			}
			if _, err := service.StartMove(t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "k"); err == nil || p.did != 0 {
				t.Fatalf("it began anyway: %v, %v", err, p.log)
			}
		})
	}
}

func TestAnAppWithKeptDataMustStillBeThereWhenTheMoveStarts(t *testing.T) {
	for _, origin := range []libraryv1.Origin{libraryv1.Origin_ORIGIN_PACKAGE, libraryv1.Origin_ORIGIN_BUNDLED, libraryv1.Origin_ORIGIN_OWN} {
		p := newPair(t)
		p.machines[Here].app.Version = ""
		p.machines[attic].detail = &libraryv1.AppDetail{
			App:      &libraryv1.App{Id: "notes", Name: "Notes", Origin: origin, Shelf: libraryv1.Shelf_SHELF_PUT_AWAY, Mode: away},
			KeptData: []*libraryv1.KeptData{{Id: "old-notes"}},
		}
		service := p.mover(t.TempDir())
		plan, err := service.PlanMove(t.Context(), "notes", Here, attic)
		if err != nil || len(plan.GetBlockers()) != 0 {
			t.Fatalf("origin %v, plan = %v, %v", origin, plan, err)
		}
		p.machines[attic].detail.App = &libraryv1.App{Id: "notes", Name: "Notes"}
		if _, err := service.StartMove(t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "k"); !IsKind(err, NotNow) || p.did != 0 {
			t.Fatalf("origin %v, after removal: %v, %v", origin, err, p.log)
		}
	}
}

func TestAYesIsForOnePlanAndOneMove(t *testing.T) {
	p := newPair(t)
	openAI := []Key{{Name: "OpenAI"}}
	p.machines[Here].needs = openAI
	service := p.mover(t.TempDir())
	plan, err := service.PlanMove(t.Context(), "notes", Here, attic)
	if err != nil || !slices.Equal(plan.GetMissingThere(), []string{"OpenAI"}) || len(plan.GetWarnings()) == 0 {
		t.Fatalf("plan = %v, %v", plan, err)
	}
	p.machines[Here].needs = nil
	if _, err := service.StartMove(t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "k"); !IsKind(err, Changed) {
		t.Fatalf("a yes to another plan: %v", err)
	}
	p.machines[Here].needs = openAI
	first, err := service.StartMove(t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "k")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := service.StartMove(t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "k"); err != nil || again != first {
		t.Fatalf("the same press began %q and %q, %v", first, again, err)
	}
	if _, err := service.StartMove(t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "k2"); err == nil {
		t.Fatal("one app moves twice at once")
	}
	if err := service.Forget(t.Context(), attic, "attic"); err == nil {
		t.Fatal("a computer was forgotten while an app moves there")
	}
	p.now = p.now.Add(planLasts)
	if _, err := service.StartMove(t.Context(), plan.GetPlanId(), plan.GetPlanDigest(), "k3"); !IsKind(err, Changed) {
		t.Fatalf("an old yes: %v", err)
	}
}

func TestAKeyGoesAlongOnlyWhenItIsHereAndMissingThere(t *testing.T) {
	p := newPair(t)
	service := p.mover(t.TempDir())
	plan, err := service.PlanMove(t.Context(), "notes", Here, attic)
	if err != nil || !slices.Equal(plan.GetKeysAlong(), []string{"Post"}) || !slices.Equal(plan.GetMissingThere(), []string{"Sky"}) {
		t.Fatalf("along %v, missing %v, %v", plan.GetKeysAlong(), plan.GetMissingThere(), err)
	}
	id := p.begin(service, Here, attic)
	service.Once(t.Context())
	step := func(answer *computersv1.GetMoveResponse) string {
		at := slices.IndexFunc(answer.GetSteps(), func(one *libraryv1.Step) bool { return one.GetChange().GetId() == "keys" })
		if at < 0 {
			return ""
		}
		return answer.GetSteps()[at].GetChange().GetSentence()
	}
	if got := step(moved(t, service, id)); got != "Its key goes to the key store of attic, encrypted." {
		t.Errorf("the step reads %q", got)
	}
	// No computer hands out its keys, so none comes back with the app.
	p.machines[Here].keys = []Key{postKey}
	plan, err = service.PlanMove(t.Context(), "notes", attic, Here)
	if err != nil || len(plan.GetKeysAlong()) != 0 || !slices.Equal(plan.GetMissingThere(), []string{"Map", "Sky"}) {
		t.Fatalf("on the way back: along %v, missing %v, %v", plan.GetKeysAlong(), plan.GetMissingThere(), err)
	}
	p.now = p.now.Add(time.Hour)
	id = p.begin(service, attic, Here)
	service.Once(t.Context())
	if answer := moved(t, service, id); !answer.GetFinished() || answer.GetWentBack() || step(answer) != "" {
		t.Errorf("a move without keys: %v", answer)
	}
}

func TestAKeyThatSomebodyPutThereStays(t *testing.T) {
	p := newPair(t)
	p.machines[attic].broken = true
	p.carry = later(p, p.carry)
	service := p.mover(t.TempDir())
	id := p.begin(service, Here, attic)
	p.machines[attic].keys = append(p.machines[attic].keys, postKey)
	service.Once(t.Context())
	if answer := moved(t, service, id); !answer.GetFinished() || !answer.GetWentBack() {
		t.Fatalf("answer = %v", answer)
	}
	if !slices.Contains(p.machines[attic].keys, postKey) || strings.Contains(strings.Join(p.log, "|"), "key Post") {
		t.Errorf("their own key was touched\n%s", strings.Join(p.log, "\n"))
	}
}

func TestAnAppDoesNotStartWithoutItsKey(t *testing.T) {
	p := newPair(t)
	p.machines[attic].deaf = true
	service := p.mover(t.TempDir())
	id := p.begin(service, Here, attic)
	service.Once(t.Context())
	if answer := moved(t, service, id); !answer.GetFinished() || !answer.GetWentBack() || !strings.Contains(answer.GetSentence(), "could not keep the key") {
		t.Fatalf("answer = %v", answer)
	}
	p.livesOn(Here)
	p.theKeyIsThere(false)
	if slices.Contains(p.log, attic+" wake") {
		t.Error("it was started there")
	}
}
