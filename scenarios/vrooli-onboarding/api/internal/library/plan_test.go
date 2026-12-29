package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type packagePlans struct {
	blocked map[string]string
	// allow is what a person has to allow first.
	allow appinstall.Allow
	// bytes is how much was made with the app.
	bytes uint64
	// noRoom: a copy of that does not fit.
	noRoom bool
}

func (p packagePlans) Plan(_ context.Context, wish appinstall.Wish) (appinstall.Plan, error) {
	if allow := p.allow; allow != "" && !wish.SetMineAside && !wish.WithoutCopy && !wish.TryAgain {
		return appinstall.Plan{Wish: wish, Blocked: "Not like this.", Allow: allow}, nil
	}
	if why := p.blocked[wish.App]; why != "" {
		return appinstall.Plan{Wish: wish, Blocked: why}, nil
	}
	made := appinstall.Plan{Wish: wish, Digest: "package", Sentences: []string{"The package changes."}, Data: &appinstall.DataPlan{Bytes: p.bytes, Kept: !p.noRoom}}
	if wish.Action != appinstall.ActionRemove {
		made.To = &appinstall.Release{DownloadBytes: 40}
	}
	return made, nil
}

type hostGaps struct {
	changes []HostChange
	err     error
}

func (h hostGaps) Missing(context.Context, []string) ([]HostChange, []string, error) {
	return h.changes, nil, h.err
}

func planner(w *world) *Planner {
	return &Planner{Library: w.library, Packages: packagePlans{}, Host: hostGaps{}}
}

func setMode(id string, mode libraryv1.Mode) *libraryv1.Wish {
	return &libraryv1.Wish{Wish: &libraryv1.Wish_SetMode{SetMode: &libraryv1.SetMode{AppId: id, Mode: mode}}}
}

func addApp(id string) *libraryv1.Wish {
	return &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: id}}}
}

func removeApp(id string, data bool) *libraryv1.Wish {
	return &libraryv1.Wish{Wish: &libraryv1.Wish_RemoveApp{RemoveApp: &libraryv1.RemoveApp{AppId: id, DeleteData: data}}}
}

func setPart(id string, on bool) *libraryv1.Wish { return partWish(id, on) }

func resetApp(id string, deleteData bool) *libraryv1.Wish {
	return &libraryv1.Wish{Wish: &libraryv1.Wish_ResetApp{ResetApp: &libraryv1.ResetApp{AppId: id, DeleteData: deleteData}}}
}

func TestResettingAnAppKeepsItAndWarnsWhenDataIsDeleted(t *testing.T) {
	w := office(t)
	w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	keep := w.plan(planner(w), resetApp("painter", false))
	if len(keep.Steps) != 1 || keep.Steps[0].Change.Kind != libraryv1.ChangeKind_CHANGE_KIND_RESET_APP ||
		keep.Steps[0].Change.Data == nil || len(keep.Warnings) != 0 {
		t.Fatalf("keep reset = %+v", keep)
	}
	if undo := keep.Steps[0].Undo; undo != nil {
		t.Fatalf("reset offers an automatic undo it cannot make: %v", undo)
	}
	drop := w.plan(planner(w), resetApp("painter", true))
	if len(drop.Steps) != 1 || len(drop.Warnings) == 0 || !strings.Contains(strings.Join(drop.Warnings, " "), "cannot be undone") {
		t.Fatalf("delete reset = %+v", drop)
	}
	locked := w.plan(planner(w), resetApp("base", false))
	if len(locked.Steps) != 0 || len(locked.Blockers) != 1 {
		t.Fatalf("locked reset = %q, %v", steps(locked), locked.Blockers)
	}
}

func (w *world) plan(p *Planner, wishes ...*libraryv1.Wish) Plan {
	w.t.Helper()
	w.library.Forget()
	plan, err := p.Plan(context.Background(), wishes)
	if err != nil {
		w.t.Fatal(err)
	}
	return plan
}

func steps(plan Plan) string {
	var ids []string
	for _, step := range plan.Steps {
		id := step.Change.Id
		if agreed, err := apply.ReadAgreedPackage(step.Value); err == nil && agreed.Digest != "" {
			id += "=" + asked(agreed.Wish)
		} else if step.Value != "" {
			id += "=" + step.Value
		}
		if step.Change.BroughtAlong {
			id += "+"
		}
		ids = append(ids, id)
	}
	return strings.Join(ids, " ")
}

// asked says what the installer will be asked for, and nothing that is left out.
func asked(wish appinstall.Wish) string {
	said := []string{string(wish.Action), wish.App}
	for word, is := range map[string]bool{"+data": wish.DeleteData, "+aside": wish.SetMineAside, "+release:" + wish.Release: wish.Release != "", "+copy:" + wish.DataCopy: wish.DataCopy != "", "+nocopy": wish.WithoutCopy, "+again": wish.TryAgain, "+drop:" + wish.DeleteCopy: wish.DeleteCopy != ""} {
		if is {
			said = append(said, word)
		}
	}
	slices.Sort(said[2:])
	return strings.Join(said, " ")
}

// office is an app that needs a helper and an engine, next to a locked one.
func office(t *testing.T) *world {
	w := newWorld(t)
	w.engine("postgres", "Records", controlplane.StateNotInstalled)
	w.engine("whisper", "Speech", controlplane.StateRunning)
	w.app("base", true, nil, nil)
	w.runs("base", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.app("writer", false, map[string]bool{"postgres": must, "whisper": extra}, map[string]bool{"speller": must, "painter": extra})
	w.app("speller", false, nil, nil)
	w.app("painter", false, nil, nil)
	return w
}

func TestAddingAnAppBringsAlongWhatItCannotWorkWithout(t *testing.T) {
	w := office(t)
	plan := w.plan(planner(w), addApp("writer"))
	if got := steps(plan); got != "set_mode:speller=when_needed+ set_engine:postgres=on+ set_mode:writer=always_on" {
		t.Fatalf("steps = %q", got)
	}
	last := plan.Steps[2]
	if !slices.Equal(last.Needs, []string{"set_mode:speller", "set_engine:postgres"}) {
		t.Errorf("writer waits for %v", last.Needs)
	}
	if last.Change.Kind != libraryv1.ChangeKind_CHANGE_KIND_ADD_APP || plan.Steps[1].Change.Kind != libraryv1.ChangeKind_CHANGE_KIND_INSTALL_PART {
		t.Errorf("kinds = %v", plan.Steps)
	}
	if len(plan.Blockers)+len(plan.Warnings) != 0 {
		t.Errorf("blockers %v, warnings %v", plan.Blockers, plan.Warnings)
	}
}

func TestToolsOfThisComputerComeFirst(t *testing.T) {
	w := office(t)
	p := planner(w)
	p.Host = hostGaps{changes: []HostChange{{Action: apply.InstallTool, Name: "ffmpeg", Sentence: "ffmpeg is installed on this computer.", Privileged: true}}}
	plan := w.plan(p, addApp("painter"))
	if got := steps(plan); got != "install_tool:ffmpeg+ set_mode:painter=always_on" {
		t.Fatalf("steps = %q", got)
	}
	if !slices.Contains(plan.Steps[1].Needs, "install_tool:ffmpeg") || !plan.Steps[0].Privileged {
		t.Errorf("steps = %+v", plan.Steps)
	}
	p.Host = hostGaps{err: errors.New("no answer")}
	w.library.Forget()
	if _, err := p.Plan(context.Background(), []*libraryv1.Wish{addApp("painter")}); err == nil {
		t.Error("a plan was made without knowing what this computer needs")
	}
}

// An app and the part it needs may go in one plan, in whatever order a person
// chose them. The part goes last, and only when the app really stopped.
func TestAppsAndTheirPartGoTogether(t *testing.T) {
	w := office(t)
	w.engine("postgres", "Records", controlplane.StateRunning)
	w.app("clerk", false, map[string]bool{"postgres": extra}, nil)
	for _, id := range []string{"writer", "speller", "painter", "clerk"} {
		w.runs(id, operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	}
	away := []*libraryv1.Wish{setMode("speller", libraryv1.Mode_MODE_PUT_AWAY), setMode("clerk", libraryv1.Mode_MODE_PUT_AWAY), setMode("writer", libraryv1.Mode_MODE_PUT_AWAY)}
	for name, drop := range map[string]*libraryv1.Wish{"set_engine:postgres=off": setPart("postgres", false), "remove_engine:postgres": removePart("postgres", false)} {
		for order, wishes := range map[string][]*libraryv1.Wish{
			"part first": append([]*libraryv1.Wish{drop}, away...),
			"part last":  append(slices.Clone(away), drop),
		} {
			plan := w.plan(planner(w), wishes...)
			if len(plan.Blockers) != 0 {
				t.Fatalf("%s, %s: blockers = %v", name, order, plan.Blockers)
			}
			last := plan.Steps[len(plan.Steps)-1]
			if got := steps(plan); len(plan.Steps) != 4 || !strings.HasSuffix(got, name) {
				t.Errorf("%s, %s: steps = %q", name, order, got)
			}
			slices.Sort(last.Needs)
			if !slices.Equal(last.Needs, []string{"set_mode:clerk", "set_mode:writer"}) {
				t.Errorf("%s, %s: the part waits for %v", name, order, last.Needs)
			}
			for _, step := range plan.Steps {
				if step.Subject == "speller" && !slices.Equal(step.Needs, []string{"set_mode:writer"}) {
					t.Errorf("%s, %s: the helper waits for %v", name, order, step.Needs)
				}
			}
		}
	}
	// One that stays is enough to keep the part.
	plan := w.plan(planner(w), setPart("postgres", false), setMode("clerk", libraryv1.Mode_MODE_PUT_AWAY))
	if len(plan.Blockers) != 1 || !strings.Contains(plan.Blockers[0], "Writer cannot work without Records") {
		t.Errorf("blockers = %v", plan.Blockers)
	}
}

func TestALockedAppKeepsItsPart(t *testing.T) {
	w := office(t)
	w.engine("postgres", "Records", controlplane.StateRunning)
	w.app("base", true, map[string]bool{"postgres": must}, nil)
	w.runs("writer", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	away := []*libraryv1.Wish{setMode("writer", libraryv1.Mode_MODE_PUT_AWAY), setMode("base", libraryv1.Mode_MODE_PUT_AWAY)}
	for _, wishes := range [][]*libraryv1.Wish{append(slices.Clone(away), setPart("postgres", false)), append([]*libraryv1.Wish{removePart("postgres", false)}, away...)} {
		plan := w.plan(planner(w), wishes...)
		said := strings.Join(plan.Blockers, " ")
		if !strings.Contains(said, "Vrooli cannot run without Base") || !strings.Contains(said, "Base cannot work without Records") {
			t.Errorf("blockers = %v", plan.Blockers)
		}
		if strings.Contains(steps(plan), "postgres") {
			t.Errorf("steps = %q", steps(plan))
		}
	}
}

// The way back names an app and its helper. Each comes back the way it was,
// whichever is named first.
func TestAnAppAskedForByItselfIsNotAHelper(t *testing.T) {
	for _, wishes := range [][]*libraryv1.Wish{
		{setMode("writer", libraryv1.Mode_MODE_ALWAYS_ON), setMode("speller", libraryv1.Mode_MODE_ALWAYS_ON)},
		{setMode("speller", libraryv1.Mode_MODE_ALWAYS_ON), setMode("writer", libraryv1.Mode_MODE_ALWAYS_ON)},
	} {
		w := office(t)
		w.engine("postgres", "Records", controlplane.StateRunning)
		w.runs("writer", operatorstate.ModePutAway, controlplane.StateOff)
		w.runs("speller", operatorstate.ModePutAway, controlplane.StateOff)
		if got := steps(w.plan(planner(w), wishes...)); got != "set_mode:speller=always_on set_mode:writer=always_on" {
			t.Errorf("steps = %q", got)
		}
	}
}

func TestNothingIsTurnedOnOrOffBeforeTheSettingsAreMoved(t *testing.T) {
	w := office(t)
	w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	p := planner(w)
	p.Waiting = func(context.Context) (string, error) { return "One step comes first.", nil }
	if plan := w.plan(p, setMode("painter", libraryv1.Mode_MODE_PUT_AWAY)); !slices.Equal(plan.Blockers, []string{"One step comes first."}) || len(plan.Steps) != 1 {
		t.Errorf("blockers = %v, steps = %q", plan.Blockers, steps(plan))
	}
	// Taking something away needs to know who uses it, and that is not settled yet.
	w.engine("postgres", "Records", controlplane.StateAsleep)
	for _, wish := range []*libraryv1.Wish{removePart("postgres", false), removeApp("painter", false), removeApp("painter", true)} {
		if plan := w.plan(p, wish); !slices.Contains(plan.Blockers, "One step comes first.") {
			t.Errorf("%v does not wait: %v", wish, plan.Blockers)
		}
	}
	room := &libraryv1.Wish{Wish: &libraryv1.Wish_SetRoom{SetRoom: &libraryv1.SetRoom{AppId: "painter", Kind: plainKind}}}
	if plan := w.plan(p, room); len(plan.Blockers) != 0 {
		t.Errorf("another room waits too: %v", plan.Blockers)
	}
}

// What Vrooli cannot take back is said before the yes.
func TestALastingChangeSaysSo(t *testing.T) {
	w := office(t)
	w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	p := planner(w)
	p.Host = hostGaps{changes: []HostChange{{Action: apply.InstallTool, Name: "ffmpeg", Sentence: "ffmpeg is installed on this computer."}}}
	plan := w.plan(p, removeApp("painter", true), addApp("speller"))
	for _, step := range plan.Steps {
		if want := step.Action == apply.InstallTool || step.Action == apply.RemovePackage; step.Change.Lasting != want {
			t.Errorf("%s: lasting = %v", step.Change.Id, step.Change.Lasting)
		}
	}
	w.engine("whisper", "Speech", controlplane.StateOff)
	if plan := w.plan(planner(w), removePart("whisper", false)); !plan.Steps[0].Change.Lasting || plan.Steps[0].Undo != nil {
		t.Errorf("removing a part that is off = %v", plan.Steps)
	}
}

func TestALockedAppStays(t *testing.T) {
	w := office(t)
	for name, wish := range map[string]*libraryv1.Wish{
		"put away": setMode("base", libraryv1.Mode_MODE_PUT_AWAY),
		"sleep":    setMode("base", libraryv1.Mode_MODE_WHEN_NEEDED),
		"remove":   removeApp("base", false),
	} {
		plan := w.plan(planner(w), wish)
		if len(plan.Steps) != 0 || len(plan.Blockers) != 1 || !strings.Contains(plan.Blockers[0], "without Base, so it stays on") {
			t.Errorf("%s: steps %q, blockers %v", name, steps(plan), plan.Blockers)
		}
	}
}

func TestPuttingAwayWhatOthersNeedIsRefusedAndNamesThem(t *testing.T) {
	w := office(t)
	w.runs("writer", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.runs("speller", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	plan := w.plan(planner(w), setMode("speller", libraryv1.Mode_MODE_PUT_AWAY))
	if len(plan.Steps) != 0 || len(plan.Blockers) != 1 || !strings.Contains(plan.Blockers[0], "Writer cannot work without Speller") {
		t.Fatalf("steps %q, blockers %v", steps(plan), plan.Blockers)
	}
	// Together they may go, and the one that needs the other goes first.
	both := w.plan(planner(w), setMode("speller", libraryv1.Mode_MODE_PUT_AWAY), setMode("writer", libraryv1.Mode_MODE_PUT_AWAY))
	if got := steps(both); got != "set_mode:writer=put_away set_mode:speller=put_away" || len(both.Blockers) != 0 {
		t.Errorf("steps %q, blockers %v", got, both.Blockers)
	}
}

func TestPuttingAwaySaysWhatIsLost(t *testing.T) {
	w := office(t)
	w.runs("writer", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	plan := w.plan(planner(w), setMode("painter", libraryv1.Mode_MODE_PUT_AWAY))
	if len(plan.Steps) != 1 || !slices.Equal(plan.Warnings, []string{"Writer can do less without Painter."}) {
		t.Errorf("steps %q, warnings %v", steps(plan), plan.Warnings)
	}
}

func TestAPartOthersNeedStaysOn(t *testing.T) {
	w := office(t)
	w.engine("postgres", "Records", controlplane.StateRunning)
	w.runs("writer", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	if plan := w.plan(planner(w), setPart("postgres", false)); len(plan.Steps) != 0 || !strings.Contains(strings.Join(plan.Blockers, ""), "Writer cannot work without Records") {
		t.Errorf("steps %q, blockers %v", steps(plan), plan.Blockers)
	}
	if plan := w.plan(planner(w), setPart("whisper", false)); steps(plan) != "set_engine:whisper=off" || len(plan.Warnings) != 1 {
		t.Errorf("steps %q, warnings %v", steps(plan), plan.Warnings)
	}
}

func TestAPartLargerThanThisComputerIsRefused(t *testing.T) {
	w := office(t)
	w.reading = &Reading{At: w.clock, TotalBytes: 1 << 30, FreeBytes: 1 << 29}
	plan := w.plan(planner(w), addApp("writer"))
	if !strings.Contains(strings.Join(plan.Blockers, ""), "Writer needs Records, which asks for up to 2 GB of memory. This computer has 1 GB.") {
		t.Errorf("blockers = %v", plan.Blockers)
	}
}

func TestAnAppFromTheSiteIsDownloadedThenStarted(t *testing.T) {
	w := office(t)
	w.offer("poet", "Vrooli", "", "", 40)
	plan := w.plan(planner(w), addApp("poet"))
	if got := steps(plan); got != "add_package:poet=add poet set_mode:poet=always_on" {
		t.Fatalf("steps = %q", got)
	}
	if plan.Steps[0].Change.GetDownloadBytes() != 40 || !slices.Equal(plan.Steps[1].Needs, []string{"add_package:poet"}) {
		t.Errorf("steps = %+v", plan.Steps)
	}
	p := planner(w)
	p.Packages = packagePlans{blocked: map[string]string{"poet": "This app is not on offer."}}
	if refused := w.plan(p, addApp("poet")); len(refused.Steps) != 0 || len(refused.Blockers) != 1 {
		t.Errorf("steps %q, blockers %v", steps(refused), refused.Blockers)
	}
}

// A setup says how each app should run, also one that is still to come.
func TestAnAppFromTheSiteArrivesTheWayItWasAskedFor(t *testing.T) {
	w := office(t)
	w.offers.Apps = append(w.offers.Apps, appinstall.App{ID: "tides", Offered: &appinstall.Release{ID: "tides", Version: "1.0.0"}})
	if got := steps(w.plan(planner(w), setMode("tides", libraryv1.Mode_MODE_ALWAYS_ON))); got != "add_package:tides=add tides set_mode:tides=always_on" {
		t.Errorf("steps = %s", got)
	}
	if plan := w.plan(planner(w), setMode("tides", libraryv1.Mode_MODE_PUT_AWAY)); len(plan.Blockers) == 0 {
		t.Error("an app that is not here is put away")
	}
}

func TestDeletingWhatYouMadeIsSaidAndHasNoWayBack(t *testing.T) {
	w := office(t)
	w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	plan := w.plan(planner(w), removeApp("painter", true))
	if steps(plan) != "remove_package:painter=remove painter +data" || !plan.Steps[0].Final || plan.Steps[0].Undo != nil {
		t.Errorf("steps = %+v", plan.Steps)
	}
	if !strings.Contains(strings.Join(plan.Warnings, ""), "cannot be undone") {
		t.Errorf("warnings = %v", plan.Warnings)
	}
}

func TestEveryModeChangeKnowsItsWayBack(t *testing.T) {
	w := office(t)
	w.runs("painter", operatorstate.ModeWhenNeeded, controlplane.StateAsleep)
	if undo := w.plan(planner(w), setMode("painter", libraryv1.Mode_MODE_ALWAYS_ON)).Steps[0].Undo; undo.GetSetMode().GetMode() != libraryv1.Mode_MODE_WHEN_NEEDED {
		t.Errorf("undo = %v", undo)
	}
	// An app that was never set up is not put away by going back: then it would
	// refuse to start for an app that needs it.
	if undo := w.plan(planner(w), addApp("speller")).Steps[0].Undo; undo.GetClearMode().GetAppId() != "speller" {
		t.Errorf("undo = %v", undo)
	}
}

func TestClearingAnAppLeavesItHereAndNotSetUp(t *testing.T) {
	w := office(t)
	w.runs("speller", operatorstate.ModeWhenNeeded, controlplane.StateAsleep)
	plan := w.plan(planner(w), clearWish("speller"))
	if got := steps(plan); got != "clear_mode:speller" || plan.Steps[0].Undo.GetSetMode().GetMode() != libraryv1.Mode_MODE_WHEN_NEEDED {
		t.Errorf("steps %q, undo %v", got, plan.Steps[0].Undo)
	}
	if plan := w.plan(planner(w), clearWish("painter")); len(plan.Steps)+len(plan.Blockers) != 0 {
		t.Errorf("an app that was never set up: %q, %v", steps(plan), plan.Blockers)
	}
	if plan := w.plan(planner(w), clearWish("base")); len(plan.Steps) != 0 || len(plan.Blockers) != 1 {
		t.Errorf("a locked app: %q, %v", steps(plan), plan.Blockers)
	}
	p := planner(w)
	p.Waiting = func(context.Context) (string, error) { return "One step comes first.", nil }
	if plan := w.plan(p, clearWish("speller")); len(plan.Blockers) != 1 {
		t.Errorf("clearing does not wait: %v", plan.Blockers)
	}
}

// Clearing stops an app, so it goes under the same rules as putting it away. It
// can be started again, so what is stored for it stays.
func TestAClearedAppStopsLikeOneThatIsPutAway(t *testing.T) {
	w := office(t)
	w.engine("postgres", "Records", controlplane.StateRunning)
	w.runs("writer", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.runs("speller", operatorstate.ModeWhenNeeded, controlplane.StateRunning)
	if plan := w.plan(planner(w), clearWish("speller")); len(plan.Steps) != 0 || !strings.Contains(strings.Join(plan.Blockers, " "), "Writer cannot work without Speller") {
		t.Errorf("a needed app: %q, %v", steps(plan), plan.Blockers)
	}
	plan := w.plan(planner(w), clearWish("speller"), clearWish("writer"), setPart("postgres", false))
	if got := steps(plan); got != "clear_mode:writer clear_mode:speller set_engine:postgres=off" || len(plan.Blockers) != 0 {
		t.Fatalf("steps %q, blockers %v", got, plan.Blockers)
	}
	for _, later := range plan.Steps[1:] {
		if !slices.Contains(later.Needs, "clear_mode:writer") {
			t.Errorf("%s does not wait for Writer to stop: %v", later.Subject, later.Needs)
		}
	}
	if plan := w.plan(planner(w), clearWish("writer"), removePart("postgres", false)); len(plan.Blockers) == 0 {
		t.Error("the records of an app that can start again are removed")
	}
}

// Going back after a removal gives the app and the way it ran, and nothing more.
func TestARemovedAppComesBackTheWayItWas(t *testing.T) {
	for mode, want := range map[operatorstate.Mode]string{
		operatorstate.ModeAlwaysOn:   "add_package:painter=add painter set_mode:painter=always_on",
		operatorstate.ModeWhenNeeded: "add_package:painter=add painter set_mode:painter=when_needed",
		operatorstate.ModePutAway:    "add_package:painter=add painter set_mode:painter=put_away",
		"":                           "add_package:painter=add painter",
	} {
		w := office(t)
		w.offer("painter", "Vrooli", "", "", 40)
		w.runs("painter", mode, controlplane.StateOff)
		undo := w.plan(planner(w), removeApp("painter", false)).Steps[0].Undo
		if undo == nil {
			t.Fatalf("%q: no way back", mode)
		}
		if err := os.RemoveAll(filepath.Join(w.root, "scenarios", "painter")); err != nil {
			t.Fatal(err)
		}
		w.apps = slices.DeleteFunc(w.apps, func(app controlplane.App) bool { return app.ID == "painter" })
		back := w.plan(planner(w), undo)
		if got := steps(back); got != want || len(back.Blockers) != 0 {
			t.Errorf("%q: steps %q, blockers %v, want %q", mode, got, back.Blockers, want)
		}
	}
}

func TestAskingForWhatIsAlreadySoChangesNothing(t *testing.T) {
	w := office(t)
	w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	plan := w.plan(planner(w), addApp("painter"), setPart("whisper", true), setMode("base", libraryv1.Mode_MODE_ALWAYS_ON))
	if len(plan.Steps)+len(plan.Blockers) != 0 {
		t.Errorf("steps %q, blockers %v", steps(plan), plan.Blockers)
	}
}

func TestTwoWishesForOneAppAreRefused(t *testing.T) {
	w := office(t)
	plan := w.plan(planner(w), addApp("painter"), setMode("painter", libraryv1.Mode_MODE_PUT_AWAY))
	if !strings.Contains(strings.Join(plan.Blockers, ""), "two things at once for Painter") {
		t.Errorf("blockers = %v", plan.Blockers)
	}
}

func TestARoomIsPickedFromTheKindsThereAre(t *testing.T) {
	w := office(t)
	w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	room := func(kind string) *libraryv1.Wish {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_SetRoom{SetRoom: &libraryv1.SetRoom{AppId: "painter", Kind: kind}}}
	}
	if plan := w.plan(planner(w), room("dungeon")); len(plan.Blockers) != 1 {
		t.Errorf("a room nobody has was accepted: %q", steps(plan))
	}
	if plan := w.plan(planner(w), room(plainKind)); steps(plan) != "set_room:painter="+plainKind || !proto.Equal(plan.Steps[0].Undo, room("")) {
		t.Errorf("steps = %+v", plan.Steps)
	}
}

// A yes is to exactly what was read.
// The one that came with Vrooli is under an added one. So taking the added one
// away is no goodbye, and every way back really goes back.
func TestAnAppOverTheOneThatCameWithVrooli(t *testing.T) {
	w := office(t)
	w.runs("speller", operatorstate.ModeWhenNeeded, controlplane.StateAsleep)
	w.runs("writer", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.offer("speller", "Vrooli", repocontract.AppBundled, appinstall.UpdateAvailable, 40)
	update := &libraryv1.Wish{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: "speller"}}}
	back := w.plan(planner(w), update).Steps[0].Undo
	if back.GetRemoveApp().GetAppId() != "speller" {
		t.Fatalf("the update is undone with %v", back)
	}
	w.added("speller", "2-abc")
	// Writer cannot work without it, and does not have to.
	removed := w.plan(planner(w), back)
	if got := steps(removed); got != "remove_package:speller=remove speller" || len(removed.Blockers) != 0 {
		t.Fatalf("steps = %q, blockers = %v", got, removed.Blockers)
	}
	if removed.Steps[0].Undo.GetUpdateApp().GetAppId() != "speller" || removed.Steps[0].Change.Data == nil {
		t.Errorf("removing it is %v, undone with %v", removed.Steps[0].Change, removed.Steps[0].Undo)
	}
}

func TestDeletingAKeptCopyLeavesTheApp(t *testing.T) {
	w := office(t)
	w.runs("writer", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.offer("speller", "Vrooli", repocontract.AppAdded, "", 40)
	w.offers.Apps[0].SetAside = []appinstall.SetAside{{Release: appinstall.Release{ID: "1-mine", Version: "1.0.0"}, SetAsideAt: w.clock, ChangedFileCount: 3}}
	plan := w.plan(planner(w), &libraryv1.Wish{Wish: &libraryv1.Wish_RemoveApp{RemoveApp: &libraryv1.RemoveApp{AppId: "speller", Release: "1-mine"}}})
	if got := steps(plan); got != "remove_package:speller=remove speller +release:1-mine" || len(plan.Blockers) != 0 || !plan.Steps[0].Final {
		t.Fatalf("steps = %q, blockers = %v", got, plan.Blockers)
	}
	if kept := plan.Steps[0].Change.KeptReleases; len(kept) != 1 || kept[0].Release != "1-mine" || kept[0].ChangedFiles != 3 || plan.Steps[0].Change.Data != nil {
		t.Errorf("change = %v", plan.Steps[0].Change)
	}
}

// The app may be gone, and what was made with it is still here.
func TestACopyOfTheDataCanBeDeletedWithoutTheApp(t *testing.T) {
	w := office(t)
	w.runs("writer", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.offers.KeptData = map[string][]appinstall.DataCopy{"gone": {{ID: "k1", Why: appinstall.KeptArrived}}, "speller": {{ID: "k2", Why: appinstall.KeptArrived}, {ID: "k1", Why: appinstall.KeptTried}}}
	for _, id := range []string{"gone", "speller"} {
		plan := w.plan(planner(w), &libraryv1.Wish{Wish: &libraryv1.Wish_RemoveApp{RemoveApp: &libraryv1.RemoveApp{AppId: id, DeleteCopy: "k1"}}})
		if got := steps(plan); got != "remove_package:"+id+"=remove "+id+" +drop:k1" || len(plan.Blockers) != 0 || !plan.Steps[0].Final {
			t.Errorf("steps = %q, blockers = %v", got, plan.Blockers)
		}
		// Only the one that was here before something arrived is easily mixed up.
		if warned := slices.Contains(plan.Warnings, "This is what was on this computer before. The other computer's copy isn't touched."); warned != (id == "gone") {
			t.Errorf("%s: warnings = %v", id, plan.Warnings)
		}
	}
}

func TestAPersonCanLiftWhatIsInTheWay(t *testing.T) {
	w := office(t)
	w.offer("painter", "Vrooli", repocontract.AppAdded, appinstall.UpdateAvailable, 40)
	w.offer("remote", "Vrooli", "", "", 40)
	update, back, add := &libraryv1.UpdateApp{AppId: "painter"}, &libraryv1.GoBack{AppId: "painter"}, &libraryv1.AddApp{AppId: "remote"}
	wishes := []*libraryv1.Wish{{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: update}}, {Wish: &libraryv1.Wish_GoBack{GoBack: back}}, {Wish: &libraryv1.Wish_AddApp{AddApp: add}}}
	p := planner(w)
	p.Packages = packagePlans{allow: appinstall.AllowWithoutCopy}
	for _, wish := range wishes {
		plan := w.plan(p, wish)
		if len(plan.Blockers) != 1 || len(plan.Lifts) != 1 || plan.Lifts[0].Kind != libraryv1.LiftKind_LIFT_KIND_WITHOUT_COPY || !strings.Contains(plan.Lifts[0].Sentence, "cannot be put back") {
			t.Errorf("%v: blockers %v, lifts %v", wish, plan.Blockers, plan.Lifts)
		}
	}
	update.WithoutCopy, back.WithoutCopy, add.WithoutCopy = true, true, true
	for _, wish := range wishes {
		if plan := w.plan(p, wish); len(plan.Blockers)+len(plan.Lifts) != 0 || !strings.Contains(steps(plan), "+nocopy") {
			t.Errorf("%v: %q, blockers %v, lifts %v", wish, steps(plan), plan.Blockers, plan.Lifts)
		}
	}
	p.Packages = packagePlans{noRoom: true}
	for _, wish := range wishes {
		plan := w.plan(p, wish)
		if !slices.ContainsFunc(plan.Warnings, func(line string) bool { return strings.Contains(line, "cannot be put back") }) || !plan.Steps[0].Change.Lasting {
			t.Errorf("%v: warnings %v, lasting %t", wish, plan.Warnings, plan.Steps[0].Change.Lasting)
		}
	}
	if plan := w.plan(p, removeApp("painter", false)); len(plan.Warnings) != 0 {
		t.Errorf("removing an app that leaves its data warns %v", plan.Warnings)
	}
	p.Packages = packagePlans{allow: appinstall.AllowSetMineAside}
	if plan := w.plan(p, &libraryv1.Wish{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: "painter"}}}); len(plan.Lifts) != 1 || plan.Lifts[0].Kind != libraryv1.LiftKind_LIFT_KIND_SET_MINE_ASIDE || plan.Lifts[0].AppId != "painter" {
		t.Errorf("lifts = %v", plan.Lifts)
	}
}

// A person who turns a part on always reads what happens, also when nobody has
// looked at it yet. One that runs has nothing to do.
func TestTurningAPartOnAlwaysSaysSomething(t *testing.T) {
	for state, want := range map[controlplane.State]string{
		controlplane.StateUnknown: "Records is turned on.", controlplane.StateOff: "Records is turned on.", controlplane.StateAsleep: "Records is started.",
		controlplane.StateTrouble: "Records is started again.", controlplane.StateStopped: "Records is started again.", controlplane.StateNotInstalled: "Records is added.", controlplane.StateRunning: "",
	} {
		w := newWorld(t)
		w.engine("postgres", "Records", state)
		plan, said := w.plan(planner(w), setPart("postgres", true)), ""
		for _, step := range plan.Steps {
			said += step.Change.Sentence
		}
		if said != want || len(plan.Blockers) != 0 {
			t.Errorf("%s says %q, want %q (%v)", state, said, want, plan.Blockers)
		}
	}
}

// Somebody put it away. They read that it comes back, and for whom.
func TestAnAppThatWasPutAwayComesBackByName(t *testing.T) {
	w := newWorld(t)
	w.app("speller", false, nil, nil)
	w.app("writer", false, nil, map[string]bool{"speller": must})
	w.runs("speller", operatorstate.ModePutAway, controlplane.StateOff)
	plan := w.plan(planner(w), addApp("writer"))
	at := slices.IndexFunc(plan.Steps, func(step Step) bool { return step.Subject == "speller" })
	if at < 0 || !strings.Contains(plan.Steps[at].Change.Sentence, w.one("speller").Name+" comes back, because "+w.one("writer").Name+" needs it") || !plan.Steps[at].Change.BroughtAlong {
		t.Errorf("plan = %q", steps(plan))
	}
}

// A person reads this plan while the app goes on saving.
func TestWhatIsMadeMeanwhileDoesNotSpoilTheYes(t *testing.T) {
	w := office(t)
	w.offer("painter", "Vrooli", repocontract.AppAdded, appinstall.UpdateAvailable, 40)
	digests := map[string]bool{}
	for _, bytes := range []uint64{1, 2} {
		p := planner(w)
		p.Packages = packagePlans{bytes: bytes}
		plan := w.plan(p, &libraryv1.Wish{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: "painter"}}})
		if data := plan.Steps[0].Change.Data; data.GetBytes() != bytes || !data.GetCopyFirst() {
			t.Errorf("data = %v", data)
		}
		digests[plan.Digest] = true
	}
	if len(digests) != 1 {
		t.Error("the plan is another one when the app saved something")
	}
}

func TestTheDigestIsTheWholePlan(t *testing.T) {
	w := office(t)
	first := w.plan(planner(w), addApp("writer"))
	if again := w.plan(planner(w), addApp("writer")); again.Digest != first.Digest {
		t.Error("the same plan has another digest")
	}
	w.engine("postgres", "Records", controlplane.StateRunning)
	if moved := w.plan(planner(w), addApp("writer")); moved.Digest == first.Digest {
		t.Error("a plan with one change less has the same digest")
	}
}

func TestAppsThatNeedEachOtherDoNotLoop(t *testing.T) {
	w := newWorld(t)
	w.app("left", false, nil, map[string]bool{"right": must})
	w.app("right", false, nil, map[string]bool{"left": must})
	if got := steps(w.plan(planner(w), addApp("left"))); got != "set_mode:right=when_needed+ set_mode:left=always_on" {
		t.Errorf("steps = %q", got)
	}
}

// oneOfEach is one wish of every kind that changes something.
func oneOfEach() []*libraryv1.Wish {
	return []*libraryv1.Wish{
		addApp("remote"), removeApp("painter", false), resetApp("painter", false), setMode("painter", libraryv1.Mode_MODE_WHEN_NEEDED), clearWish("painter"), setPart("whisper", false),
		{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: "painter"}}},
		{Wish: &libraryv1.Wish_GoBack{GoBack: &libraryv1.GoBack{AppId: "painter"}}},
		{Wish: &libraryv1.Wish_RestartApp{RestartApp: &libraryv1.RestartApp{AppId: "painter"}}},
		{Wish: &libraryv1.Wish_SetRoom{SetRoom: &libraryv1.SetRoom{AppId: "painter", Kind: "study"}}},
		{Wish: &libraryv1.Wish_KeepMine{KeepMine: &libraryv1.KeepMine{AppId: "painter", Version: "2.0.0"}}},
		{Wish: &libraryv1.Wish_TidyHouse{TidyHouse: &libraryv1.TidyHouse{}}},
		removePart("whisper", false),
		{Wish: &libraryv1.Wish_SetRule{SetRule: &libraryv1.SetRule{RuleId: "quiet", Value: "22:00"}}},
	}
}

type anyRule struct{}

func (anyRule) Plan(_ context.Context, _, value string) (RuleChange, error) {
	return RuleChange{Name: "Quiet hours", Sentence: "It is quiet from " + value + "."}, nil
}

// The contract grows. Every wish in it gives a step, and every word in a wish
// counts: one that is not read is a promise that is not kept, or an app that is
// removed instead of one old copy.
func TestEveryWordOfEveryWishCounts(t *testing.T) {
	w := office(t)
	w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.app("early", false, nil, nil)
	w.runs("early", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.look()
	w.runs("early", operatorstate.ModePutAway, controlplane.StateOff)
	w.offer("painter", "Vrooli", repocontract.AppAdded, appinstall.UpdateChangedHere, 40)
	w.offer("remote", "Vrooli", "", "", 40)
	w.look()
	p := planner(w)
	p.Rules = anyRule{}
	of := (&libraryv1.Wish{}).ProtoReflect().Descriptor().Oneofs().Get(0)
	tried := map[protoreflect.Name]bool{}
	for _, wish := range oneOfEach() {
		field := wish.ProtoReflect().WhichOneof(of)
		tried[field.Name()] = true
		plain := w.plan(p, wish)
		if len(plain.Steps) == 0 || len(plain.Blockers) != 0 {
			t.Errorf("%s gives no step: %v", field.Name(), plain.Blockers)
		}
		words := field.Message().Fields()
		for index := range words.Len() {
			word := words.Get(index)
			other := proto.CloneOf(wish)
			inside := other.ProtoReflect().Mutable(field).Message()
			switch word.Kind() {
			case protoreflect.BoolKind:
				inside.Set(word, protoreflect.ValueOfBool(!inside.Get(word).Bool()))
			case protoreflect.EnumKind:
				inside.Set(word, protoreflect.ValueOfEnum(protoreflect.EnumNumber(libraryv1.Mode_MODE_PUT_AWAY)))
			case protoreflect.StringKind:
				inside.Set(word, protoreflect.ValueOfString("another"))
			default:
				t.Fatalf("%s: say how to change a %s", word.FullName(), word.Kind())
			}
			if changed := w.plan(p, other); changed.Digest == plain.Digest {
				t.Errorf("%s is not read", word.FullName())
			}
		}
	}
	if len(tried) != of.Fields().Len() {
		t.Errorf("%d of %d wishes are tried", len(tried), of.Fields().Len())
	}
}

func removePart(id string, data bool) *libraryv1.Wish {
	return &libraryv1.Wish{Wish: &libraryv1.Wish_RemovePart{RemovePart: &libraryv1.RemovePart{PartId: id, DeleteData: data}}}
}

func TestAPartNobodyNeedsCanGo(t *testing.T) {
	w := office(t)
	w.engine("postgres", "Records", controlplane.StateAsleep)
	plan := w.plan(planner(w), removePart("postgres", false))
	if got := steps(plan); got != "remove_engine:postgres" || !strings.Contains(plan.Steps[0].Change.Sentence, "stays on this computer") {
		t.Fatalf("plan = %q, %v", got, plan.Steps)
	}
	if back := plan.Steps[0].Undo.GetSetPart(); back.GetPartId() != "postgres" || !back.GetOn() {
		t.Errorf("way back = %v", plan.Steps[0].Undo)
	}
	// Somebody who wants it gone must not be told that it is.
	if plan := w.plan(planner(w), removePart("postgres", true)); len(plan.Blockers) != 1 || len(plan.Steps) != 0 {
		t.Errorf("deleting what is stored = %v, %v", plan.Blockers, plan.Steps)
	}
	w.runs("writer", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	if plan := w.plan(planner(w), removePart("postgres", false)); len(plan.Blockers) != 1 || !strings.Contains(plan.Blockers[0], "Writer cannot work without Records") {
		t.Errorf("blockers = %v", plan.Blockers)
	}
}

// Before the settings are moved nearly no app has a mode. What runs, or was seen
// running, uses its parts all the same.
func TestAnAppThatRunsWithoutAModeIsAUser(t *testing.T) {
	for name, writer := range map[string]controlplane.App{
		"runs":                      {State: controlplane.StateRunning},
		"runs badly":                {State: controlplane.StateTrouble},
		"ran before":                {State: controlplane.StateNotInstalled, EverRan: true},
		"put away, and still there": {Mode: operatorstate.ModePutAway, State: controlplane.StateRunning},
	} {
		w := office(t)
		w.engine("postgres", "Records", controlplane.StateAsleep)
		writer.ID = "writer"
		w.apps = append(w.apps, writer)
		for what, wish := range map[string]*libraryv1.Wish{
			"Writer cannot work without Records": removePart("postgres", false),
			"Writer cannot work without Speller": removeApp("speller", false),
		} {
			if plan := w.plan(planner(w), wish); len(plan.Steps) != 0 || !strings.Contains(strings.Join(plan.Blockers, " "), what) {
				t.Errorf("%s: steps %q, blockers %v", name, steps(plan), plan.Blockers)
			}
		}
		if plan := w.plan(planner(w), removePart("whisper", false)); !strings.Contains(strings.Join(plan.Warnings, " "), "Writer") {
			t.Errorf("%s: nobody says what Writer loses: %v", name, plan.Warnings)
		}
	}
	w := office(t)
	w.engine("postgres", "Records", controlplane.StateAsleep)
	w.apps = append(w.apps, controlplane.App{ID: "writer", Mode: operatorstate.ModePutAway, State: controlplane.StateOff, EverRan: true})
	if plan := w.plan(planner(w), removePart("postgres", false)); len(plan.Blockers) != 0 {
		t.Errorf("an app that was put away keeps its part: %v", plan.Blockers)
	}
}

func TestAPartCannotGoWhileAnAppThatNeedsItComes(t *testing.T) {
	w := office(t)
	w.engine("postgres", "Records", controlplane.StateRunning)
	for _, drop := range []*libraryv1.Wish{setPart("postgres", false), removePart("postgres", false)} {
		if plan := w.plan(planner(w), drop, addApp("writer")); len(plan.Blockers) == 0 {
			t.Errorf("%v goes with adding Writer", drop)
		}
	}
}

// Only a person may say that a changed copy is set aside. Undoing never does.
func TestAChangedCopyIsSetAsideOnlyWhenAsked(t *testing.T) {
	w := office(t)
	w.added("painter", "1-old")
	w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.offer("painter", "Vrooli", repocontract.AppAdded, appinstall.UpdateChangedHere, 40)
	update := func(aside bool) *libraryv1.Wish {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: "painter", SetMineAside: aside}}}
	}
	for aside, want := range map[bool]string{false: "update_package:painter=update painter", true: "update_package:painter=update painter +aside"} {
		plan := w.plan(planner(w), update(aside))
		if got := steps(plan); got != want {
			t.Errorf("aside %v = %q, blockers %v", aside, got, plan.Blockers)
			continue
		}
		if undo := plan.Steps[0].Undo; undo.GetGoBack().GetAppId() != "painter" {
			t.Errorf("aside %v is undone with %v", aside, undo)
		}
	}
	back := w.plan(planner(w), &libraryv1.Wish{Wish: &libraryv1.Wish_GoBack{GoBack: &libraryv1.GoBack{AppId: "painter"}}})
	if undo := back.Steps[0].Undo.GetUpdateApp(); undo == nil || undo.SetMineAside {
		t.Errorf("going back is undone with %v", undo)
	}
}

func TestKeepingYourOwnVersionStopsTheQuestionUntilThereIsAnother(t *testing.T) {
	w := office(t)
	w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.offer("painter", "Vrooli", repocontract.AppAdded, appinstall.UpdateChangedHere, 40)
	keep := func(id, version string) *libraryv1.Wish {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_KeepMine{KeepMine: &libraryv1.KeepMine{AppId: id, Version: version}}}
	}
	if update := w.one("painter").Update; update != libraryv1.UpdateState_UPDATE_STATE_CHANGED_HERE {
		t.Fatalf("update = %v", update)
	}
	for _, wrong := range []*libraryv1.Wish{keep("painter", "1.9.0"), keep("speller", "2.0.0")} {
		if plan := w.plan(planner(w), wrong); len(plan.Blockers) != 1 {
			t.Errorf("%v = %v", wrong, plan.Steps)
		}
	}
	plan := w.plan(planner(w), keep("painter", "2.0.0"))
	if got := steps(plan); got != "keep_mine:painter=2-abc" {
		t.Fatalf("steps = %q, blockers = %v", got, plan.Blockers)
	}
	if err := w.rooms.KeepMine(t.Context(), plan.Steps[0].Subject, plan.Steps[0].Value); err != nil {
		t.Fatal(err)
	}
	if update := w.one("painter").Update; update != libraryv1.UpdateState_UPDATE_STATE_UNSPECIFIED {
		t.Errorf("it still asks: %v", update)
	}
	if named := w.plan(planner(w), keep("painter", "2-abc")); len(named.Steps)+len(named.Blockers) != 0 {
		t.Errorf("the release itself is not recognised: %v, %v", named.Steps, named.Blockers)
	}
	if again := w.plan(planner(w), keep("painter", "2.0.0")); len(again.Steps)+len(again.Blockers) != 0 {
		t.Errorf("keeping it twice = %v, %v", again.Steps, again.Blockers)
	}
	// The same version number can be used again for another release.
	w.offers.Apps[0].Offered.ID = "2-def"
	if update := w.one("painter").Update; update != libraryv1.UpdateState_UPDATE_STATE_CHANGED_HERE {
		t.Errorf("it does not ask about another release: %v", update)
	}
}

func TestTidyingIsOfferedOnlyWhenThereAreGaps(t *testing.T) {
	w := office(t)
	tidy := &libraryv1.Wish{Wish: &libraryv1.Wish_TidyHouse{TidyHouse: &libraryv1.TidyHouse{}}}
	for _, id := range []string{"writer", "speller", "painter"} {
		w.runs(id, operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	}
	w.look()
	if plan := w.plan(planner(w), tidy); len(plan.Steps) != 0 {
		t.Fatalf("a full house is tidied: %v", plan.Steps)
	}
	first := w.look().house.Rooms[0].ID
	w.runs(first, operatorstate.ModePutAway, controlplane.StateOff)
	w.look()
	plan := w.plan(planner(w), tidy)
	if got := steps(plan); got != "tidy_house:house" || !plan.Steps[0].Final || plan.Steps[0].Undo != nil {
		t.Fatalf("steps = %q", got)
	}
	if err := w.rooms.Tidy(t.Context()); err != nil {
		t.Fatal(err)
	}
	if plan := w.plan(planner(w), tidy); len(plan.Steps) != 0 {
		t.Errorf("tidied twice: %v", plan.Steps)
	}
}

type houseRules map[string]string

func (r houseRules) Plan(_ context.Context, rule, value string) (RuleChange, error) {
	before, known := r[rule]
	if !known {
		return RuleChange{Blocked: "There is no such rule."}, nil
	}
	return RuleChange{Name: "Night", Sentence: "The night starts at " + value + ".", Before: before}, nil
}

type tokenRules struct{ token string }

func (r tokenRules) Plan(_ context.Context, rule, value string) (RuleChange, error) {
	return RuleChange{Name: "Stays on", Sentence: "A reviewed sentence.", Before: "on_demand", ApplyValue: value + "@" + r.token}, nil
}

func TestAHouseRuleCarriesItsOriginalReviewTokenIntoThePlanDigest(t *testing.T) {
	w := office(t)
	wish := &libraryv1.Wish{Wish: &libraryv1.Wish_SetRule{SetRule: &libraryv1.SetRule{RuleId: "stays-on", Value: "running"}}}
	first := planner(w)
	first.Rules = tokenRules{token: "aaaa"}
	one := w.plan(first, wish)
	if len(one.Steps) != 1 || one.Steps[0].Value != "running@aaaa" {
		t.Fatalf("steps = %+v", one.Steps)
	}
	second := planner(w)
	second.Rules = tokenRules{token: "bbbb"}
	two := w.plan(second, wish)
	if two.Steps[0].Change.Sentence != one.Steps[0].Change.Sentence || two.Digest == one.Digest {
		t.Fatalf("same sentence and changed review token kept digest: %q vs %q", one.Digest, two.Digest)
	}
}

func TestAHouseRuleKnowsItsWayBack(t *testing.T) {
	w := office(t)
	rule := func(id string) *libraryv1.Wish {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_SetRule{SetRule: &libraryv1.SetRule{RuleId: id, Value: "22:00"}}}
	}
	if plan := w.plan(planner(w), rule("night")); len(plan.Blockers) != 1 {
		t.Errorf("without rules = %v", plan)
	}
	with := planner(w)
	with.Rules = houseRules{"night": "23:00"}
	plan := w.plan(with, rule("night"))
	if got := steps(plan); got != "set_rule:night=22:00" || plan.Steps[0].Undo.GetSetRule().GetValue() != "23:00" {
		t.Errorf("steps = %q, way back = %v", got, plan.Steps)
	}
	if plan := w.plan(with, rule("day")); len(plan.Blockers) != 1 || len(plan.Steps) != 0 {
		t.Errorf("an unknown rule = %v", plan)
	}
	with.Rules = houseRules{"night": ""}
	plan = w.plan(with, rule("night"))
	if step := plan.Steps[0]; step.Undo != nil || !step.Final || !step.Change.GetLasting() {
		t.Errorf("invented an undo for a temporary state: %+v", step)
	}
}

// A release that failed here is not tried again by itself. A person may want it, and
// reads first how much room that has taken so far.
func TestAPersonMayTryAReleaseAgain(t *testing.T) {
	w := office(t)
	w.offer("painter", "Vrooli", repocontract.AppAdded, appinstall.UpdateAvailable, 40)
	w.offer("remote", "Vrooli", "", "", 40)
	w.offers.KeptData = map[string][]appinstall.DataCopy{"painter": {{ID: "k2", Bytes: 700 << 20}, {ID: "k1", Bytes: 500 << 20}}}
	update, add := &libraryv1.UpdateApp{AppId: "painter"}, &libraryv1.AddApp{AppId: "remote"}
	p := planner(w)
	p.Packages = packagePlans{allow: appinstall.AllowTryAgain}
	const say = "It is tried once more. If it fails again, what was made with it then is kept too."
	for want, wish := range map[string]*libraryv1.Wish{
		say + " What was kept so far takes 1.2 GB.": {Wish: &libraryv1.Wish_UpdateApp{UpdateApp: update}},
		say: {Wish: &libraryv1.Wish_AddApp{AddApp: add}},
	} {
		if plan := w.plan(p, wish); len(plan.Blockers) != 1 || len(plan.Lifts) != 1 || plan.Lifts[0].Kind != libraryv1.LiftKind_LIFT_KIND_TRY_AGAIN || plan.Lifts[0].Sentence != want {
			t.Errorf("blockers %v, lifts %v", plan.Blockers, plan.Lifts)
		}
		update.TryAgain, add.TryAgain = true, true
		if plan := w.plan(p, wish); len(plan.Blockers)+len(plan.Lifts) != 0 || !strings.Contains(steps(plan), "+again") {
			t.Errorf("%q, blockers %v", steps(plan), plan.Blockers)
		}
		for _, plain := range WithoutLifts([]*libraryv1.Wish{wish}) {
			if plain.GetUpdateApp().GetTryAgain() || plain.GetAddApp().GetTryAgain() {
				t.Error("somebody else can say it for the person")
			}
		}
		update.TryAgain, add.TryAgain = false, false
	}
}

func TestRoomOfCopies(t *testing.T) {
	for want, copies := range map[string][]appinstall.DataCopy{
		"":               nil,
		"less than 1 MB": {{Bytes: 5}},
		"10 MB":          {{Bytes: 5 << 20}, {Bytes: 7 << 20}},
		"1 GB":           {{Bytes: 1023 << 20}},
		"1.3 GB":         {{Bytes: 5 << 28}},
		"2.5 GB":         {{Bytes: 5 << 29}},
	} {
		if got := roomOf(copies); got != want {
			t.Errorf("room = %q, want %q", got, want)
		}
	}
}

func TestRetryStartsAnAlwaysOnAppWhoseModeSurvivedAFailedStart(t *testing.T) {
	w := office(t)
	for _, wish := range []*libraryv1.Wish{addApp("painter"), setMode("painter", libraryv1.Mode_MODE_ALWAYS_ON)} {
		w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateStopped)
		plan := w.plan(planner(w), wish)
		if got := steps(plan); got != "set_mode:painter=always_on" || len(plan.Blockers) != 0 {
			t.Fatalf("retry %v gave %q with blockers %v", wish, got, plan.Blockers)
		}
		if step := plan.Steps[0]; step.Change.Kind != libraryv1.ChangeKind_CHANGE_KIND_START_APP || step.Undo != nil {
			t.Errorf("retry should only start the app, got %+v", step)
		}
		for _, state := range []controlplane.State{controlplane.StateRunning, controlplane.StateStarting, controlplane.StateTrouble} {
			w.runs("painter", operatorstate.ModeAlwaysOn, state)
			if got := steps(w.plan(planner(w), wish)); got != "" {
				t.Errorf("retry should leave an active app alone (%s), got %q", state, got)
			}
		}
	}
	w.runs("painter", operatorstate.ModeWhenNeeded, controlplane.StateAsleep)
	if got := steps(w.plan(planner(w), addApp("painter"))); got != "" {
		t.Errorf("retry should preserve a sleeping app's schedule, got %q", got)
	}
}

// The first app selection arrives after a connection-only setup. The locked
// apps count as selected even when their engines have never been installed.
func TestAppSelectionIncludesMissingRequiredCoreParts(t *testing.T) {
	w := office(t)
	w.engine("whisper", "Speech", controlplane.StateNotInstalled)
	w.app("base", true, map[string]bool{"postgres": must, "whisper": extra}, nil)
	w.runs("base", operatorstate.ModeAlwaysOn, controlplane.StateStopped)
	w.runs("painter", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	for _, wish := range []*libraryv1.Wish{addApp("painter"), setMode("painter", libraryv1.Mode_MODE_ALWAYS_ON)} {
		plan := w.plan(planner(w), wish)
		if got := steps(plan); got != "set_engine:postgres=on+" || len(plan.Blockers) > 0 || !strings.Contains(plan.Steps[0].Change.Sentence, "Base") {
			t.Errorf("repeat selection has steps %q, blockers %v", got, plan.Blockers)
		}
	}
	for _, wishes := range [][]*libraryv1.Wish{nil, {setMode("painter", libraryv1.Mode_MODE_PUT_AWAY)}, {setPart("whisper", true)}} {
		if got := steps(w.plan(planner(w), wishes...)); strings.Contains(got, "postgres") {
			t.Errorf("unrelated action installed a part: %s", got)
		}
	}
	conflict := w.plan(planner(w), addApp("painter"), setPart("postgres", false))
	if len(conflict.Blockers) == 0 || strings.Contains(steps(conflict), "postgres=on") {
		t.Fatalf("explicit opt-out was ignored: steps %q, blockers %v", steps(conflict), conflict.Blockers)
	}
	plan := w.plan(planner(w), addApp("writer"))
	if got := steps(plan); strings.Count(got, "set_engine:postgres") != 1 || !slices.Contains(plan.Steps[len(plan.Steps)-1].Needs, "set_engine:postgres") {
		t.Fatalf("shared requirement was not used once: %q", got)
	}
	for _, state := range []controlplane.State{controlplane.StateRunning, controlplane.StateOff, controlplane.StateAsleep} {
		w.engine("postgres", "Records", state)
		if got := steps(w.plan(planner(w), addApp("painter"))); got != "" {
			t.Errorf("selection changed an existing part (%s): %q", state, got)
		}
	}
}
