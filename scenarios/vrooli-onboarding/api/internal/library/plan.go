package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/operatorstate"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/appfailure"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Packages plans changes to the files of added apps.
type Packages interface {
	Plan(ctx context.Context, wish appinstall.Wish) (appinstall.Plan, error)
}

// Host knows which tools and settings of this computer are still missing for the
// apps and parts that say so in these files. Warnings name what a check could not
// tell.
type Host interface {
	Missing(ctx context.Context, files []string) (changes []HostChange, warnings []string, err error)
}

// HostChange is one tool to install or one setting to change on this computer.
type HostChange struct {
	Action     apply.Action
	Name       string
	Sentence   string
	Privileged bool
}

// Rules are the house rules: settings that are about no single app.
type Rules interface {
	Plan(ctx context.Context, rule, value string) (RuleChange, error)
}

// RuleChange is what a new value would do. Without a sentence nothing changes.
type RuleChange struct {
	Name, Sentence string
	// Before is the value now, or empty if it cannot be restored.
	Before string
	// Blocked is why it cannot be, in one sentence.
	Blocked string
	// ApplyValue, when set, is the exact value the executor receives instead
	// of the caller's wish value. Rules use it to bind an immutable review
	// digest to the plan and confirmation step.
	ApplyValue string
}

// Step is one change with what the engine does for it.
type Step struct {
	Change     *libraryv1.Change
	Action     apply.Action
	Subject    string
	Value      string
	Privileged bool
	// Needs are the ids of steps that must work first.
	Needs []string
	// Undo is the wish that takes this step back. Final means that there is no way
	// back.
	Undo  *libraryv1.Wish
	Final bool
}

// Plan is what a set of wishes would do.
type Plan struct {
	desktopBinding string
	Revision       string
	Digest         string
	Steps          []Step
	Blockers       []string
	BlockedSpace   []*libraryv1.VolumeCost
	Warnings       []string
	// Lifts are the blockers that a person can lift with another wish.
	Lifts []*libraryv1.Lift
}

// Planner turns wishes into steps against one look at the library.
type Planner struct {
	Library  *Library
	Packages Packages
	Host     Host
	// Rules may be nil. Then there are none.
	Rules Rules
	// Waiting says in one sentence why no app or part can be turned on or off, or
	// taken away, yet. Empty means that they can. It may be nil.
	Waiting func(context.Context) (string, error)
}

// planning is one plan being made.
type planning struct {
	*Planner
	ctx  context.Context
	now  *look
	plan Plan
	// leaving are the apps these wishes put away or remove. A locked one stays,
	// whatever is asked.
	leaving map[string]bool
	// letGo are the leaving apps that need nothing here any more. An app whose
	// mode is only cleared can be started again, so what is stored for it stays.
	letGo map[string]bool
	// dropping are the parts these wishes turn off or remove.
	dropping map[string]bool
	// asked is how these wishes want an app to run.
	asked map[string]libraryv1.Mode
	// withoutCopy are the apps that these wishes add even without room for a copy
	// of what was made with them before.
	withoutCopy map[string]bool
	// tryAgain are the ones they add although that release failed here before.
	tryAgain map[string]bool
	// sources are the private package locators asked for by add or update.
	sources map[string]string
	// sourceApps are verified apps introduced by a source wish when no catalog
	// or installed copy already names them. They never carry a locator.
	sourceApps map[string]*libraryv1.App
	// left are the leaving apps, with the id of the step that stops them.
	left map[string]string
	// arriving are the apps that will work after this plan and do not now, with
	// the id of the step that gets them there.
	arriving map[string]string
	parts    map[string]string
	total    uint64
}

// Plan works out what the wishes would do. It changes nothing.
func (p *Planner) Plan(ctx context.Context, wishes []*libraryv1.Wish) (Plan, error) {
	p.Library.Forget() // A plan is about now, and the yes looks again.
	now, err := p.Library.look(ctx)
	if err != nil {
		return Plan{}, err
	}
	made := &planning{
		Planner: p, ctx: ctx, now: now, plan: Plan{Revision: now.revision}, total: now.memory.GetTotalBytes(),
		leaving: map[string]bool{}, letGo: map[string]bool{}, dropping: map[string]bool{}, asked: map[string]libraryv1.Mode{}, withoutCopy: map[string]bool{}, tryAgain: map[string]bool{}, sources: map[string]string{},
		sourceApps: map[string]*libraryv1.App{},
		left:       map[string]string{}, arriving: map[string]string{}, parts: map[string]string{},
	}
	if p.Library.Files.Bundled {
		made.plan.desktopBinding, err = p.Library.desktopBinding(ctx, now.revision)
		if err != nil {
			return Plan{}, err
		}
	}
	if err := made.prepareSources(ctx, wishes); err != nil {
		return Plan{}, err
	}
	made.refuseContradictions(wishes)
	made.lookAhead(wishes)
	for _, mode := range made.asked {
		if mode == libraryv1.Mode_MODE_ALWAYS_ON || mode == libraryv1.Mode_MODE_WHEN_NEEDED {
			if !p.Library.Files.Bundled {
				made.bringCoreParts()
			}
			break
		}
	}
	for _, wish := range made.inOrder(wishes) {
		if err := made.grant(wish); err != nil {
			return Plan{}, err
		}
	}
	if p.Library.Files.Bundled {
		made.checkSpace()
	} else if err := made.changeHost(); err != nil {
		return Plan{}, err
	}
	if err := made.mayStart(); err != nil {
		return Plan{}, err
	}
	made.plan.Blockers, made.plan.Warnings = unique(made.plan.Blockers), unique(made.plan.Warnings)
	made.plan.Digest = made.plan.digest()
	return made.plan, nil
}

// prepareSources lets a verified local package or HTTPS link introduce an app
// that no catalog or installed copy knows yet. The locator stays in the wish
// and is never copied into the app or the plan.
func (p *planning) prepareSources(ctx context.Context, wishes []*libraryv1.Wish) error {
	for _, wish := range wishes {
		add := wish.GetAddApp()
		if add == nil || add.GetSource() == "" {
			continue
		}
		id := add.GetAppId()
		if p.now.byID[id] != nil {
			continue
		}
		app := &libraryv1.App{
			Id: id, Name: id, Origin: libraryv1.Origin_ORIGIN_PACKAGE,
			Shelf: libraryv1.Shelf_SHELF_AVAILABLE, HasScreen: true,
			Eligibility: &libraryv1.Eligibility{
				State: libraryv1.Availability_AVAILABILITY_NEEDS_APPROVAL, RequiresDesktopWindow: true,
				SupportedModes: []libraryv1.Mode{libraryv1.Mode_MODE_WHEN_NEEDED, libraryv1.Mode_MODE_PUT_AWAY},
			},
		}
		if p.Library.Sources != nil {
			offer, err := p.Library.Sources.InspectPackageSource(ctx, PackageSourceRequest{AppID: id, Location: add.GetSource()})
			if err != nil {
				return err
			}
			if offer.AppID == "" || offer.AppID != id {
				return fmt.Errorf("that package is not for %s", id)
			}
			if offer.Name != "" {
				app.Name = offer.Name
			}
		}
		p.sourceApps[id] = app
	}
	return nil
}

// A computer can join before its first app is set up. Locked apps already
// count as selected, so their missing engines would otherwise never appear
// in the plan. Include them once, with the app that requires each one. A
// request to put an app away or change another setting leaves them alone.
func (p *planning) bringCoreParts() {
	for _, part := range p.now.parts {
		if part.State != libraryv1.PartState_PART_STATE_NOT_INSTALLED {
			continue
		}
		for _, link := range part.NeededBy {
			if app := p.now.byID[link.Id]; link.Required && app.GetLock() != nil {
				p.bringPart(app, part)
				break
			}
		}
	}
}

// lookAhead reads how everything ends up. Every wish is judged against that, so
// their order never matters.
func (p *planning) lookAhead(wishes []*libraryv1.Wish) {
	for _, wish := range wishes {
		if id := p.leaves(wish); id != "" && p.now.byID[id].GetLock() == nil {
			p.leaving[id] = true
			p.letGo[id] = wish.GetClearMode() == nil
		}
		if part := wish.GetRemovePart().GetPartId(); part != "" {
			p.dropping[part] = true
		}
		if set := wish.GetSetPart(); set != nil && !set.GetOn() {
			p.dropping[set.GetPartId()] = true
		}
		if set := wish.GetSetMode(); set != nil {
			p.asked[set.GetAppId()] = set.GetMode()
		}
		if add := wish.GetAddApp(); add != nil {
			mode := modeOf(add)
			if p.Library.Files.Bundled && add.Mode == nil {
				mode = libraryv1.Mode_MODE_WHEN_NEEDED
			}
			p.asked[add.GetAppId()], p.withoutCopy[add.GetAppId()], p.tryAgain[add.GetAppId()] = mode, add.GetWithoutCopy(), add.GetTryAgain()
			if add.GetSource() != "" {
				p.sources[add.GetAppId()] = add.GetSource()
			}
		}
		if update := wish.GetUpdateApp(); update != nil && update.GetSource() != "" {
			p.sources[update.GetAppId()] = update.GetSource()
		}
	}
}

// modeOf is how an app runs once it is added.
func modeOf(add *libraryv1.AddApp) libraryv1.Mode {
	if add.Mode == nil {
		return libraryv1.Mode_MODE_ALWAYS_ON
	}
	return add.GetMode()
}

// settled are the actions that need to know how every app runs: they store that,
// or they take away what an app may still use.
var settled = []apply.Action{apply.SetMode, apply.ClearMode, apply.SetEngine, apply.RemoveEngine, apply.RemovePackage}

// mayStart refuses a plan that changes what is on or here while it is not settled
// yet how every app runs.
func (p *planning) mayStart() error {
	waits := slices.ContainsFunc(p.plan.Steps, func(step Step) bool { return slices.Contains(settled, step.Action) })
	if !waits || p.Waiting == nil {
		return nil
	}
	why, err := p.Waiting(p.ctx)
	if why != "" {
		p.block("%s", why)
	}
	return err
}

// digest names exactly what a person said yes to: every step, every warning.
func (p Plan) digest() string {
	hash := sha256.New()
	if p.desktopBinding != "" {
		_, _ = fmt.Fprintln(hash, p.desktopBinding)
	}
	for _, step := range p.Steps {
		said := step.Change
		if said.GetData() != nil || len(said.GetSpace()) > 0 {
			// Free space and live data move. Recheck fit on apply, but bind
			// every cost, allowance and reserve the person actually saw.
			said = proto.CloneOf(said)
			if said.Data != nil {
				said.Data.Bytes = 0
			}
			for _, cost := range said.Space {
				cost.FreeBytes = 0
			}
		}
		change, _ := proto.MarshalOptions{Deterministic: true}.Marshal(said)
		undo, _ := proto.MarshalOptions{Deterministic: true}.Marshal(step.Undo)
		_, _ = fmt.Fprintf(hash, "%x|%x|%s|%s|%s|%t|%q\n", change, undo, step.Action, step.Subject, step.Value, step.Privileged, step.Needs)
	}
	_, _ = fmt.Fprintf(hash, "%q\n%q\n", p.Blockers, p.Warnings)
	return hex.EncodeToString(hash.Sum(nil))
}

func (p *planning) block(format string, values ...any) {
	p.plan.Blockers = append(p.plan.Blockers, fmt.Sprintf(format, values...))
}

func (p *planning) warn(warnings ...string) {
	p.plan.Warnings = append(p.plan.Warnings, warnings...)
}

func (p *planning) add(step Step) string {
	if step.Change.SubjectId == "" {
		step.Change.SubjectId = step.Subject
	}
	step.Change.Id = string(step.Action) + ":" + step.Subject
	step.Change.Lasting = step.Change.Lasting || step.Final
	p.plan.Steps = append(p.plan.Steps, step)
	return step.Change.Id
}

// subject says what a wish is about: a key that two wishes about the same thing
// share, and the id a person knows it by. A room is only a look, so a wish for a
// room goes with any other wish for that app.
func subject(wish *libraryv1.Wish) (key, id string) {
	kind := "app"
	switch wish := wish.GetWish().(type) {
	case *libraryv1.Wish_SetMode:
		id = wish.SetMode.GetAppId()
	case *libraryv1.Wish_ClearMode:
		id = wish.ClearMode.GetAppId()
	case *libraryv1.Wish_AddApp:
		id = wish.AddApp.GetAppId()
	case *libraryv1.Wish_RemoveApp:
		id = wish.RemoveApp.GetAppId()
	case *libraryv1.Wish_ResetApp:
		id = wish.ResetApp.GetAppId()
	case *libraryv1.Wish_UpdateApp:
		id = wish.UpdateApp.GetAppId()
	case *libraryv1.Wish_GoBack:
		id = wish.GoBack.GetAppId()
	case *libraryv1.Wish_KeepMine:
		id = wish.KeepMine.GetAppId()
	case *libraryv1.Wish_RestartApp:
		id = wish.RestartApp.GetAppId()
	case *libraryv1.Wish_SetPart:
		kind, id = "part", wish.SetPart.GetPartId()
	case *libraryv1.Wish_RemovePart:
		kind, id = "part", wish.RemovePart.GetPartId()
	case *libraryv1.Wish_SetRoom:
		kind, id = "room", wish.SetRoom.GetAppId()
	case *libraryv1.Wish_SetRule:
		kind, id = "rule", wish.SetRule.GetRuleId()
	case *libraryv1.Wish_TidyHouse:
		kind, id = "house", "your house"
	}
	return kind + ":" + id, id
}

// refuseContradictions stops two wishes about how one thing should end up.
func (p *planning) refuseContradictions(wishes []*libraryv1.Wish) {
	seen := map[string]bool{}
	for _, wish := range wishes {
		key, id := subject(wish)
		if id != "" && seen[key] {
			name := p.now.nameOf(id)
			if part := p.now.part(id); part != nil {
				name = part.Name
			}
			p.block("You asked for two things at once for %s. Choose one.", name)
		}
		seen[key] = true
	}
}

// leaves names the app that is not in use here any more after this wish.
func (p *planning) leaves(wish *libraryv1.Wish) string {
	if remove := wish.GetRemoveApp(); remove != nil && !p.staysAfter(remove) {
		return remove.GetAppId()
	}
	if clear := wish.GetClearMode(); clear != nil {
		return clear.GetAppId()
	}
	if set := wish.GetSetMode(); set.GetMode() == libraryv1.Mode_MODE_PUT_AWAY {
		return set.GetAppId()
	}
	if add := wish.GetAddApp(); add.GetMode() == libraryv1.Mode_MODE_PUT_AWAY {
		return add.GetAppId()
	}
	return ""
}

// inOrder puts apps that leave first, and among those an app before what it needs,
// so nothing loses what it stands on while it still runs.
func (p *planning) inOrder(wishes []*libraryv1.Wish) []*libraryv1.Wish {
	leaving, others := map[string]*libraryv1.Wish{}, make([]*libraryv1.Wish, 0, len(wishes))
	order := make([]*libraryv1.Wish, 0, len(wishes))
	for _, wish := range wishes {
		if id := p.leaves(wish); id != "" {
			leaving[id] = wish
			continue
		}
		others = append(others, wish)
	}
	var visit func(id string)
	visit = func(id string) {
		wish := leaving[id]
		if wish == nil {
			return
		}
		delete(leaving, id)
		for _, link := range p.now.neededBy[id] {
			visit(link.Id)
		}
		order = append(order, wish)
	}
	for _, wish := range wishes {
		visit(p.leaves(wish))
	}
	return append(order, others...)
}

func (p *planning) grant(wish *libraryv1.Wish) error {
	if p.Library.Files.Bundled {
		switch wish.GetWish().(type) {
		case *libraryv1.Wish_SetPart, *libraryv1.Wish_RemovePart:
			p.block("This desktop cannot change shared services. Choose a computer with the required service.")
			return nil
		}
	}
	switch wish := wish.GetWish().(type) {
	case *libraryv1.Wish_SetMode:
		return p.setMode(wish.SetMode)
	case *libraryv1.Wish_ClearMode:
		p.clearMode(wish.ClearMode.GetAppId())
	case *libraryv1.Wish_AddApp:
		return p.addApp(wish.AddApp)
	case *libraryv1.Wish_RemoveApp:
		return p.removeApp(wish.RemoveApp)
	case *libraryv1.Wish_ResetApp:
		return p.resetApp(wish.ResetApp)
	case *libraryv1.Wish_SetPart:
		p.setPart(wish.SetPart)
	case *libraryv1.Wish_UpdateApp:
		return p.updateApp(wish.UpdateApp)
	case *libraryv1.Wish_GoBack:
		return p.goBack(wish.GoBack)
	case *libraryv1.Wish_RestartApp:
		p.restart(wish.RestartApp.GetAppId())
	case *libraryv1.Wish_SetRoom:
		p.setRoom(wish.SetRoom)
	case *libraryv1.Wish_RemovePart:
		p.removePart(wish.RemovePart)
	case *libraryv1.Wish_KeepMine:
		p.keepMine(wish.KeepMine)
	case *libraryv1.Wish_TidyHouse:
		p.tidy()
	case *libraryv1.Wish_SetRule:
		return p.setRule(wish.SetRule)
	default:
		p.block("Say what should change.")
	}
	return nil
}

// app finds the app a wish is about, or says that nobody knows it.
func (p *planning) app(id string) *libraryv1.App {
	app := p.now.byID[id]
	if app == nil {
		app = p.sourceApps[id]
	}
	if app == nil {
		if p.Library.Files.Bundled && slices.Contains(p.now.withdrawn, id) {
			p.block(withdrawnOffer)
			return nil
		}
		p.block("There is no app called %q here.", id)
	}
	return app
}

func (p *planning) onDisk(app *libraryv1.App) bool {
	_, here := p.now.files.apps[app.Id]
	return here
}

func (p *planning) setMode(wish *libraryv1.SetMode) error {
	app := p.app(wish.GetAppId())
	if app == nil {
		return nil
	}
	mode := wish.GetMode()
	switch {
	case mode == app.Mode && needsStart(app):
		return p.arrive(app, mode, "", nil)
	case app.Lock != nil:
		if mode != libraryv1.Mode_MODE_ALWAYS_ON {
			p.block("Vrooli cannot run without %s, so it stays on.", app.Name)
		}
	case !p.onDisk(app) && mode == libraryv1.Mode_MODE_PUT_AWAY:
		p.block("%s is not on this computer.", app.Name)
	case mode == app.Mode:
		// It is like that already.
	case mode == libraryv1.Mode_MODE_PUT_AWAY:
		p.putAway(app)
	default:
		if err := p.arrive(app, mode, "", nil); err != nil {
			return err
		}
		if arrived := p.arriving[app.Id]; arrived != "" && mode == libraryv1.Mode_MODE_WHEN_NEEDED && !isSetUp(app) {
			// Asked for by name, so it is yours, also when other apps use it.
			p.add(Step{
				Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_SET_ROOM, SubjectName: app.Name, Sentence: app.Name + " gets a room."},
				Action: apply.GiveRoom, Subject: app.Id, Needs: []string{arrived},
			})
		}
	}
	return nil
}

func (p *planning) clearMode(id string) {
	app := p.app(id)
	switch {
	case app == nil || app.Mode == libraryv1.Mode_MODE_UNSPECIFIED:
		return
	case app.Lock != nil:
		p.block("Vrooli cannot run without %s, so it stays on.", app.Name)
		return
	case !p.mayLeave(app, "Put them away first.", "Put it away first."):
		return
	}
	p.left[app.Id] = p.add(Step{
		Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_SET_MODE, SubjectName: app.Name, Sentence: app.Name + " is no longer one of your apps. It stops, and stays on this computer."},
		Action: apply.ClearMode, Subject: app.Id, Undo: backTo(app.Id, app.Mode),
		Needs: p.gone(p.now.neededBy[app.Id]),
	})
}

func (p *planning) putAway(app *libraryv1.App) {
	if !p.mayLeave(app, "Put them away first.", "Put it away first.") {
		return
	}
	sentence := app.Name + " is put away. It stops, and stays off until you bring it back."
	if app.Mode == libraryv1.Mode_MODE_UNSPECIFIED {
		sentence = app.Name + " is put away. It stays off until you bring it back."
	}
	p.left[app.Id] = p.add(Step{
		Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_SET_MODE, SubjectName: app.Name, Sentence: sentence},
		Action: apply.SetMode, Subject: app.Id, Value: string(operatorstate.ModePutAway), Undo: backTo(app.Id, app.Mode),
		Needs: p.gone(p.now.neededBy[app.Id]),
	})
}

// gone lists the steps that stop these apps. What an app stands on goes only
// after the app did, and stays when the app does not stop.
func (p *planning) gone(users []*libraryv1.Link) []string {
	var steps []string
	for _, user := range users {
		if step := p.left[user.Id]; step != "" {
			steps = append(steps, step)
		}
	}
	return steps
}

// mayLeave refuses when an app that stays cannot work without this one, and
// warns about what the others lose.
func (p *planning) mayLeave(app *libraryv1.App, many, one string) bool {
	var stuck []string
	for _, link := range p.now.neededBy[app.Id] {
		if link.Required && !p.leaving[link.Id] {
			stuck = append(stuck, link.Name)
		}
	}
	if len(stuck) > 0 {
		advice := one
		if len(stuck) > 1 {
			advice = many
		}
		// Every one is named: a person has to be able to act on it.
		p.block("%s cannot work without %s. %s", allOf(stuck), app.Name, advice)
		return false
	}
	p.warn(p.now.lostWithout(app.Id, p.leaving, false)...)
	return true
}

// SetMode saves the preference before starting the app. A retry must finish
// that work without restarting a live process or waking a sleeping app.
func needsStart(app *libraryv1.App) bool {
	return app.Mode == libraryv1.Mode_MODE_ALWAYS_ON && app.State == libraryv1.AppState_APP_STATE_STOPPED
}

func (p *planning) addApp(wish *libraryv1.AddApp) error {
	app := p.app(wish.GetAppId())
	if app == nil {
		return nil
	}
	if p.Library.Files.Bundled && wish.Mode == nil {
		return p.setMode(&libraryv1.SetMode{AppId: app.Id, Mode: libraryv1.Mode_MODE_WHEN_NEEDED})
	}
	if wish.Mode != nil {
		return p.returnApp(app, wish.GetMode())
	}
	switch app.Shelf {
	case libraryv1.Shelf_SHELF_CORE, libraryv1.Shelf_SHELF_YOURS:
		if needsStart(app) {
			return p.arrive(app, app.Mode, "", nil)
		}
		return nil
	case libraryv1.Shelf_SHELF_HELPER:
		p.add(Step{
			Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_ADD_APP, SubjectName: app.Name, Sentence: app.Name + " is here already, for other apps. Now it gets its own room."},
			Action: apply.GiveRoom, Subject: app.Id,
		})
		return nil
	default:
		return p.arrive(app, libraryv1.Mode_MODE_ALWAYS_ON, "", nil)
	}
}

// returnApp brings an app back the way it was. One that was put away or never set
// up comes back just as quiet.
func (p *planning) returnApp(app *libraryv1.App, mode libraryv1.Mode) error {
	quiet := mode == libraryv1.Mode_MODE_UNSPECIFIED || mode == libraryv1.Mode_MODE_PUT_AWAY
	switch here := p.onDisk(app); {
	case here && mode == libraryv1.Mode_MODE_UNSPECIFIED:
		return nil
	case here:
		return p.setMode(&libraryv1.SetMode{AppId: app.Id, Mode: mode})
	case !quiet:
		// Its room is still there, and a helper has none.
		return p.arrive(app, mode, "", nil)
	}
	downloaded, ok, err := p.changePackage(appinstall.Wish{Action: appinstall.ActionAdd}, app, false)
	if err != nil || !ok || mode == libraryv1.Mode_MODE_UNSPECIFIED {
		return err
	}
	p.add(Step{
		Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_SET_MODE, SubjectName: app.Name, Sentence: app.Name + " stays put away until you bring it back."},
		Action: apply.SetMode, Subject: app.Id, Value: string(operatorstate.ModePutAway), Needs: []string{downloaded},
	})
	return nil
}

// arrive makes an app work here, with everything it cannot work without. For a
// helper, because names the app that needs it.
func (p *planning) arrive(app *libraryv1.App, mode libraryv1.Mode, because string, path []string) error {
	if p.Library.Files.Bundled && p.sources[app.Id] == "" {
		app = p.Library.inspected(p.ctx, p.now, app)
		if !p.mayAdd(app) {
			return nil
		}
		if !supportsMode(app, mode) {
			p.block("This desktop runs %s on demand. Choose to open it when needed.", app.Name)
			return nil
		}
	}
	if p.arriving[app.Id] != "" || slices.Contains(path, app.Id) {
		return nil
	}
	path = append(path, app.Id)
	step := Step{
		Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_SET_MODE, SubjectName: app.Name, BroughtAlong: because != ""},
		Action: apply.SetMode, Subject: app.Id, Value: modeValue(mode), Undo: backTo(app.Id, app.Mode),
	}
	isNew := app.Mode == libraryv1.Mode_MODE_UNSPECIFIED
	if isNew {
		step.Change.Kind = libraryv1.ChangeKind_CHANGE_KIND_ADD_APP
		if p.onDisk(app) {
			step.Change.DownloadBytes = proto.Uint64(0)
		}
	}
	if !p.onDisk(app) {
		downloaded, ok, err := p.changePackage(appinstall.Wish{Action: appinstall.ActionAdd}, app, because != "")
		if err != nil || !ok {
			return err
		}
		step.Change.Kind = libraryv1.ChangeKind_CHANGE_KIND_START_APP
		if p.Library.Files.Bundled {
			// Saving the preference does not launch the customer's app.
			step.Change.Kind = libraryv1.ChangeKind_CHANGE_KIND_SET_MODE
		}
		step.Needs = append(step.Needs, downloaded)
		// Taking the files away again takes this back too.
		step.Undo = nil
	} else {
		needs, err := p.bring(app, path)
		if err != nil {
			return err
		}
		step.Needs = append(step.Needs, needs...)
	}
	step.Change.Sentence = arrival(app, mode, because)
	if p.Library.Files.Bundled {
		step.Change.Sentence = app.Name + " runs when you open it."
	}
	if mode == app.Mode && needsStart(app) {
		step.Change.Kind = libraryv1.ChangeKind_CHANGE_KIND_START_APP
		step.Change.Sentence = app.Name + " is started again."
		step.Undo = nil
	}
	p.arriving[app.Id] = p.add(step)
	return nil
}

// SayMode says how an app runs from now on.
func SayMode(name string, mode libraryv1.Mode) string {
	if mode == libraryv1.Mode_MODE_ALWAYS_ON {
		return name + " stays on, and starts with this computer."
	}
	return name + " sleeps when nobody uses it, and wakes when you open it."
}

func arrival(app *libraryv1.App, mode libraryv1.Mode, because string) string {
	what := " is added"
	switch app.Mode {
	case libraryv1.Mode_MODE_PUT_AWAY:
		what = " comes back"
	case libraryv1.Mode_MODE_ALWAYS_ON, libraryv1.Mode_MODE_WHEN_NEEDED:
		return SayMode(app.Name, mode)
	}
	if because != "" {
		return app.Name + what + ", because " + because + " needs it. It sleeps when nothing uses it."
	}
	if mode == libraryv1.Mode_MODE_ALWAYS_ON {
		return app.Name + what + " and stays on."
	}
	return app.Name + what + ". It sleeps when nobody uses it."
}

// bring adds what an app cannot work without: other apps first, then parts.
func (p *planning) bring(app *libraryv1.App, path []string) ([]string, error) {
	record := p.now.files.apps[app.Id]
	var needs []string
	for _, other := range record.apps {
		if !other.required {
			continue
		}
		needed := p.now.byID[other.id]
		switch {
		case needed == nil:
			p.block("%s needs %s, and that is not on this computer.", app.Name, other.id)
			continue
		case p.leaving[needed.Id]:
			// The wish that puts it away is refused or reordered on its own.
			p.block("%s cannot work without %s, and you asked to put that away.", app.Name, needed.Name)
			continue
		case isSetUp(needed):
			continue
		}
		// Asked for by itself too, it comes the way it was asked for.
		mode, because := p.asked[needed.Id], ""
		if mode == libraryv1.Mode_MODE_UNSPECIFIED {
			mode, because = libraryv1.Mode_MODE_WHEN_NEEDED, app.Name
		}
		if err := p.arrive(needed, mode, because, path); err != nil {
			return nil, err
		}
		if id := p.arriving[needed.Id]; id != "" {
			needs = append(needs, id)
		}
	}
	for _, engine := range record.engines {
		if part := p.now.part(engine.id); engine.required && part != nil {
			if id := p.bringPart(app, part); id != "" {
				needs = append(needs, id)
			}
		}
	}
	return needs, nil
}

func (p *planning) bringPart(app *libraryv1.App, part *libraryv1.Part) string {
	if p.dropping[part.Id] {
		p.block("%s cannot work without %s, and you asked to do without that.", app.Name, part.Name)
		return ""
	}
	if asks := part.GetMemoryLimitBytes(); p.total > 0 && asks > p.total {
		p.block("%s needs %s, which asks for up to %s of memory. This computer has %s.", app.Name, part.Name, appinstall.Size(asks), appinstall.Size(p.total))
		return ""
	}
	return p.turnOn(part, app.Name)
}

// howItStarts is for a part that a person turns on and that is not off. When nobody
// has looked at it yet, only the end is sure.
var howItStarts = map[libraryv1.PartState]string{
	libraryv1.PartState_PART_STATE_UNSPECIFIED: " is turned on",
	libraryv1.PartState_PART_STATE_ASLEEP:      " is started",
	libraryv1.PartState_PART_STATE_TROUBLE:     " is started again",
}

// turnOn adds the step that gets a part going, once, when it needs one.
func (p *planning) turnOn(part *libraryv1.Part, because string) string {
	if id := p.parts[part.Id]; id != "" {
		return id
	}
	change := &libraryv1.Change{SubjectName: part.Name, BroughtAlong: because != ""}
	switch part.State {
	case libraryv1.PartState_PART_STATE_NOT_INSTALLED:
		change.Kind, change.Sentence = libraryv1.ChangeKind_CHANGE_KIND_INSTALL_PART, part.Name+" is added"
	case libraryv1.PartState_PART_STATE_OFF:
		change.Kind, change.Sentence = libraryv1.ChangeKind_CHANGE_KIND_START_PART, part.Name+" is turned on"
	case libraryv1.PartState_PART_STATE_AWAKE, libraryv1.PartState_PART_STATE_SLOW:
		return ""
	default:
		if because != "" {
			// It starts with the app. Said here, a part that falls asleep or answers
			// late between the plan and the yes would make a person say yes twice.
			return ""
		}
		change.Kind, change.Sentence = libraryv1.ChangeKind_CHANGE_KIND_START_PART, part.Name+howItStarts[part.State]
	}
	if because != "" {
		change.Sentence += ", because " + because + " needs it"
	}
	change.Sentence += "."
	step := Step{Change: change, Action: apply.SetEngine, Subject: part.Id, Value: apply.On}
	if part.State == libraryv1.PartState_PART_STATE_NOT_INSTALLED || part.State == libraryv1.PartState_PART_STATE_OFF {
		step.Undo = partWish(part.Id, false)
	}
	p.parts[part.Id] = p.add(step)
	return p.parts[part.Id]
}

func (p *planning) setPart(wish *libraryv1.SetPart) {
	part := p.now.part(wish.GetPartId())
	if part == nil {
		p.block("There is no shared part called %q here.", wish.GetPartId())
		return
	}
	if wish.GetOn() {
		p.turnOn(part, "")
		return
	}
	if part.State == libraryv1.PartState_PART_STATE_OFF || part.State == libraryv1.PartState_PART_STATE_NOT_INSTALLED {
		return
	}
	if !p.mayDrop(part, p.leaving) {
		return
	}
	p.add(Step{
		Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_STOP_PART, SubjectName: part.Name, Sentence: part.Name + " is turned off, and stays off until you turn it on."},
		Action: apply.SetEngine, Subject: part.Id, Value: apply.Off, Undo: partWish(part.Id, true), Needs: p.gone(part.NeededBy),
	})
}

// mayDrop refuses when an app that stays cannot work without this part, and warns
// about what the others lose.
func (p *planning) mayDrop(part *libraryv1.Part, leaving map[string]bool) bool {
	names := map[bool][]string{}
	for _, link := range part.NeededBy {
		if !leaving[link.Id] {
			names[link.Required] = append(names[link.Required], link.Name)
		}
	}
	if stuck := names[true]; len(stuck) > 0 {
		p.block("%s cannot work without %s. Put away what you do not need first.", allOf(stuck), part.Name)
		return false
	}
	if poorer := names[false]; len(poorer) > 0 {
		p.warn(suffers(poorer, part.Name, false))
	}
	return true
}

func (p *planning) removePart(wish *libraryv1.RemovePart) {
	part := p.now.part(wish.GetPartId())
	switch {
	case part == nil:
		p.block("There is no shared part called %q here.", wish.GetPartId())
		return
	case wish.GetDeleteData():
		// The control plane has no way to do this. Leaving the data and saying
		// nothing would be a lie to somebody who wants it gone.
		p.block("What is stored in %s cannot be deleted from here. Remove it and keep what is stored.", part.Name)
		return
	case part.State == libraryv1.PartState_PART_STATE_NOT_INSTALLED || !p.mayDrop(part, p.letGo):
		return
	}
	step := Step{
		Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_REMOVE_PART, SubjectName: part.Name, Sentence: part.Name + " is removed. What is stored in it stays on this computer."},
		Action: apply.RemoveEngine, Subject: part.Id, Undo: partWish(part.Id, true), Needs: p.gone(part.NeededBy),
	}
	if part.State == libraryv1.PartState_PART_STATE_OFF {
		// The way back would turn it on, and that is not how it was.
		step.Undo, step.Final = nil, true
	}
	p.add(step)
}

func (p *planning) keepMine(wish *libraryv1.KeepMine) {
	app := p.app(wish.GetAppId())
	if app == nil {
		return
	}
	offer := p.now.offers[app.Id]
	// Versions repeat and releases do not, so the release is asked for when the
	// caller knows it.
	same := offer.Offered != nil && (wish.GetVersion() == offer.Offered.ID || wish.GetVersion() == offer.Offered.Version)
	switch {
	case p.now.keeps(offer) && same:
		return
	case offer.Update != appinstall.UpdateChangedHere || offer.Offered == nil:
		p.block("There is no new version of %s that would replace your changes.", app.Name)
		return
	case !same:
		p.block("Meanwhile there is another new version of %s. Look at that one first.", app.Name)
		return
	}
	p.add(Step{
		Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_KEEP_MINE, SubjectName: app.Name, Sentence: app.Name + " stays the way you made it. We ask again when there is another new version."},
		Action: apply.KeepMine, Subject: app.Id, Value: offer.Offered.ID, Final: true,
	})
}

func (p *planning) tidy() {
	if p.now.house.IsTidy() {
		return
	}
	p.add(Step{
		Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_TIDY_HOUSE, SubjectName: "Your house", Sentence: "Every room gets a new place, without gaps. The old places are not kept."},
		Action: apply.TidyHouse, Subject: "house", Final: true,
	})
}

func (p *planning) setRule(wish *libraryv1.SetRule) error {
	if p.Rules == nil {
		p.block("There is no house rule called %q.", wish.GetRuleId())
		return nil
	}
	planned, err := p.Rules.Plan(p.ctx, wish.GetRuleId(), wish.GetValue())
	switch {
	case err != nil:
		return err
	case planned.Blocked != "":
		p.block("%s", planned.Blocked)
	case planned.Sentence != "":
		value := planned.ApplyValue
		if value == "" {
			value = wish.GetValue()
		}
		step := Step{
			Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_SET_RULE, SubjectName: planned.Name, Sentence: planned.Sentence},
			Action: apply.SetRule, Subject: wish.GetRuleId(), Value: value,
			Final: planned.Before == "",
		}
		if !step.Final {
			step.Undo = &libraryv1.Wish{Wish: &libraryv1.Wish_SetRule{SetRule: &libraryv1.SetRule{RuleId: wish.GetRuleId(), Value: planned.Before}}}
		}
		p.add(step)
	}
	return nil
}

// staysAfter reports that a removal leaves the app in use: only a copy that was
// kept goes, or the one that came with Vrooli takes its place again.
func (p *planning) staysAfter(wish *libraryv1.RemoveApp) bool {
	return wish.GetRelease() != "" || wish.GetDeleteCopy() != "" || p.now.files.apps[wish.GetAppId()].shadows
}

// wasHereBefore reports a copy that made way for what another computer sent. It is
// easily taken for what was sent.
func (p *planning) wasHereBefore(app, copy string) bool {
	return slices.ContainsFunc(p.now.kept[app], func(kept appinstall.DataCopy) bool { return kept.ID == copy && kept.Why == appinstall.KeptArrived })
}

func (p *planning) removeApp(wish *libraryv1.RemoveApp) error {
	app := p.now.byID[wish.GetAppId()]
	if app == nil && wish.GetDeleteCopy() != "" {
		// A copy of what was made can outlive the app.
		if app = p.now.goneApp(wish.GetAppId()); app == nil {
			p.block("There is no copy of what was made with %q here.", wish.GetAppId())
			return nil
		}
	} else if app == nil {
		app = p.app(wish.GetAppId())
	}
	asked := appinstall.Wish{Action: appinstall.ActionRemove, DeleteData: wish.GetDeleteData(), Release: wish.GetRelease(), DataCopy: wish.GetDataCopy(), DeleteCopy: wish.GetDeleteCopy()}
	switch {
	case app == nil:
		return nil
	case p.staysAfter(wish):
		_, ok, err := p.changePackage(asked, app, false)
		p.warnDeleted(ok && wish.GetDeleteData(), app)
		if ok && p.wasHereBefore(app.Id, wish.GetDeleteCopy()) {
			p.warn("This is what was on this computer before. The other computer's copy isn't touched.")
		}
		return err
	case app.Lock != nil:
		p.block("Vrooli cannot run without %s, so it stays on.", app.Name)
		return nil
	case !p.mayLeave(app, "Remove them first.", "Remove it first."):
		return nil
	}
	step, ok, err := p.changePackage(asked, app, false)
	p.left[app.Id] = step
	p.warnDeleted(ok && wish.GetDeleteData(), app)
	return err
}

func (p *planning) warnDeleted(deleted bool, app *libraryv1.App) {
	if deleted {
		p.warn("Everything you made with " + app.Name + " is deleted. This cannot be undone.")
	}
}

// resetApp keeps the app and starts it with empty saved data. A copy is kept
// by default; DeleteData is the explicit irreversible choice.
func (p *planning) resetApp(wish *libraryv1.ResetApp) error {
	app := p.app(wish.GetAppId())
	if app == nil {
		return nil
	}
	if app.Lock != nil {
		p.block("Vrooli cannot run without %s, so its data cannot be reset here.", app.Name)
		return nil
	}
	if app.Shelf == libraryv1.Shelf_SHELF_PUT_AWAY {
		p.block("%s is put away. Bring it back first, then reset its data.", app.Name)
		return nil
	}
	_, ok, err := p.changePackage(appinstall.Wish{Action: appinstall.ActionReset, DeleteData: wish.GetDeleteData()}, app, false)
	if ok && wish.GetDeleteData() {
		p.warnDeleted(true, app)
	}
	return err
}

func (p *planning) updateApp(wish *libraryv1.UpdateApp) error {
	if app := p.app(wish.GetAppId()); app != nil {
		_, _, err := p.changePackage(appinstall.Wish{Action: appinstall.ActionUpdate, Source: wish.GetSource(), SetMineAside: wish.GetSetMineAside(), WithoutCopy: wish.GetWithoutCopy(), TryAgain: wish.GetTryAgain()}, app, false)
		return err
	}
	return nil
}

func (p *planning) goBack(wish *libraryv1.GoBack) error {
	if app := p.app(wish.GetAppId()); app != nil {
		_, _, err := p.changePackage(appinstall.Wish{Action: appinstall.ActionGoBack, Release: wish.GetRelease(), DataCopy: wish.GetDataCopy(), WithoutCopy: wish.GetWithoutCopy()}, app, false)
		return err
	}
	return nil
}

var packageChanges = map[appinstall.Action]struct {
	kind   libraryv1.ChangeKind
	action apply.Action
}{
	appinstall.ActionAdd:    {libraryv1.ChangeKind_CHANGE_KIND_ADD_APP, apply.AddPackage},
	appinstall.ActionUpdate: {libraryv1.ChangeKind_CHANGE_KIND_UPDATE_APP, apply.UpdatePackage},
	appinstall.ActionGoBack: {libraryv1.ChangeKind_CHANGE_KIND_GO_BACK, apply.GoBackPackage},
	appinstall.ActionRemove: {libraryv1.ChangeKind_CHANGE_KIND_REMOVE_APP, apply.RemovePackage},
	appinstall.ActionReset:  {libraryv1.ChangeKind_CHANGE_KIND_RESET_APP, apply.RemovePackage},
}

// lifts are what a person may allow, and what that means for them.
var lifts = map[appinstall.Allow]struct {
	kind     libraryv1.LiftKind
	sentence string
}{
	appinstall.AllowSetMineAside: {libraryv1.LiftKind_LIFT_KIND_SET_MINE_ASIDE, "Your changed copy is kept beside the new one until you delete it, and you can go back to it."},
	appinstall.AllowWithoutCopy:  {libraryv1.LiftKind_LIFT_KIND_WITHOUT_COPY, "No copy is made first. If it goes wrong, what you made may be changed and cannot be put back."},
	appinstall.AllowTryAgain:     {libraryv1.LiftKind_LIFT_KIND_TRY_AGAIN, "It is tried once more. If it fails again, what was made with it then is kept too."},
}

// WithoutLifts takes out what only a person may allow. Whoever asks for another
// reads the lifts of the plan, and the person says there whether they want them.
func WithoutLifts(wishes []*libraryv1.Wish) []*libraryv1.Wish {
	plain := make([]*libraryv1.Wish, 0, len(wishes))
	for _, wish := range wishes {
		wish = proto.CloneOf(wish)
		if add := wish.GetAddApp(); add != nil {
			add.WithoutCopy, add.TryAgain = false, false
		}
		if update := wish.GetUpdateApp(); update != nil {
			update.SetMineAside, update.WithoutCopy, update.TryAgain = false, false, false
		}
		if back := wish.GetGoBack(); back != nil {
			back.WithoutCopy = false
		}
		plain = append(plain, wish)
	}
	return plain
}

// changePackage asks the installer what it would do, and ties the step to exactly
// that. The installer decides what it refuses, and says why.
func (p *planning) changePackage(wish appinstall.Wish, app *libraryv1.App, along bool) (string, bool, error) {
	wish.App = app.Id
	if wish.Source == "" {
		wish.Source = p.sources[app.Id]
	}
	if wish.Action == appinstall.ActionAdd {
		if p.sources[app.Id] == "" {
			app = p.Library.inspected(p.ctx, p.now, app)
			if !p.mayAdd(app) {
				return "", false, nil
			}
		}
		wish.WithoutCopy, wish.TryAgain = p.withoutCopy[app.Id], p.tryAgain[app.Id]
	}
	planned, err := p.Packages.Plan(p.ctx, wish)
	if err != nil {
		code := appinstall.FailureCodeOf(err)
		if sentence, ok := appfailure.Sentence(err); ok {
			slog.Default().Warn("an app change was refused while planning", "code", code)
			p.block("%s", sentence)
			return "", false, nil
		}
		slog.Default().Warn("an app change could not be planned", "code", code)
		return "", false, appfailure.Fail(err)
	}
	if planned.Blocked != "" {
		p.block("%s: %s", app.Name, planned.Blocked)
		if p.Library.Files.Bundled {
			p.plan.BlockedSpace = append(p.plan.BlockedSpace, wireSpace(planned.Space)...)
		}
		if lift, can := lifts[planned.Allow]; can {
			sentence := lift.sentence
			if taken := roomOf(p.now.kept[app.Id]); planned.Allow == appinstall.AllowTryAgain && taken != "" {
				sentence += " What was kept so far takes " + taken + "."
			}
			p.plan.Lifts = append(p.plan.Lifts, &libraryv1.Lift{AppId: app.Id, Kind: lift.kind, Sentence: sentence})
		}
		return "", false, nil
	}
	does := packageChanges[wish.Action]
	agreedWish, err := wish.MarshalPrivate()
	if err != nil {
		return "", false, err
	}
	agreed, err := json.Marshal(struct {
		Wish   json.RawMessage `json:"wish"`
		Digest string          `json:"digest"`
	}{Wish: agreedWish, Digest: planned.Digest})
	if err != nil {
		return "", false, err
	}
	change := &libraryv1.Change{Kind: does.kind, SubjectName: app.Name, Sentence: strings.Join(planned.Sentences, " "), BroughtAlong: along, KeptReleases: keptReleases(p.now.offers[app.Id].SetAside)}
	if planned.To != nil {
		change.SourceKind, change.SourceFingerprint, change.Publisher = wireSourceKind(planned.To.SourceKind), planned.To.SourceFingerprint, planned.To.Publisher
	}
	if wish.Source != "" && change.SourceFingerprint == "" {
		// Bind the exact private source to this plan without ever exposing it.
		// Match the installer's fingerprint domain so an offer inspected from
		// the same location shows the same opaque identity.
		kind := appinstall.SourceLocalFile
		if strings.HasPrefix(strings.ToLower(wish.Source), "https://") {
			kind = appinstall.SourceHTTPSLink
		}
		sum := sha256.Sum256([]byte(string(kind) + "\x00" + wish.Source))
		change.SourceFingerprint = hex.EncodeToString(sum[:])
		change.SourceKind = wireSourceKind(kind)
	}
	step := Step{
		Change: change,
		Action: does.action, Subject: app.Id, Value: string(agreed), Undo: p.packageUndo(wish, app),
	}
	step.Final = step.Undo == nil
	if wish.Action == appinstall.ActionRemove {
		step.Needs = p.gone(p.now.neededBy[app.Id])
	}
	if planned.Data != nil && (planned.To != nil || p.now.files.apps[app.Id].shadows || wish.Action == appinstall.ActionReset) {
		step.Change.Data = appData(planned.Data)
	}
	if planned.Data != nil && !planned.Data.Kept && wish.Action != appinstall.ActionRemove {
		// The app can go back. What was made with it cannot.
		step.Change.Lasting = true
		p.warn("There is not enough room to copy what you made with " + app.Name + " first. If this goes wrong, it may be changed and cannot be put back.")
	}
	packageCost(step.Change, planned)
	if p.Library.Files.Bundled && (wish.Action == appinstall.ActionAdd || wish.Action == appinstall.ActionUpdate) && (step.Change.DownloadBytes == nil || len(step.Change.Space) == 0) {
		p.block("We could not measure all required files for %s. Check for a newer version before adding it.", app.Name)
		return "", false, nil
	}
	return p.add(step), true, nil
}

// packageUndo is the wish that takes a package change back, or nothing when no
// wish does. Undoing never says for a person that a changed copy may be set aside.
func (p *planning) packageUndo(wish appinstall.Wish, app *libraryv1.App) *libraryv1.Wish {
	remove := &libraryv1.Wish{Wish: &libraryv1.Wish_RemoveApp{RemoveApp: &libraryv1.RemoveApp{AppId: app.Id}}}
	update := &libraryv1.Wish{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: app.Id}}}
	record, offered := p.now.files.apps[app.Id], p.now.offers[app.Id].Offered != nil
	switch {
	case wish.Action == appinstall.ActionAdd:
		return remove
	case wish.Action == appinstall.ActionReset:
		return nil
	case wish.Action == appinstall.ActionUpdate && record.origin == repocontract.AppBundled:
		// The one that came with Vrooli is under the new one, and has no earlier one.
		return remove
	case wish.Action == appinstall.ActionUpdate:
		return &libraryv1.Wish{Wish: &libraryv1.Wish_GoBack{GoBack: &libraryv1.GoBack{AppId: app.Id}}}
	case !offered || wish.DeleteData || wish.DataCopy != "" || wish.Action == appinstall.ActionRemove && wish.Release+wish.DeleteCopy != "":
		return nil
	case wish.Action == appinstall.ActionGoBack || record.shadows:
		return update
	}
	return &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: app.Id, Mode: app.Mode.Enum()}}}
}

func wireSourceKind(kind appinstall.SourceKind) libraryv1.PackageSourceKind {
	switch kind {
	case appinstall.SourceOfficial:
		return libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_OFFICIAL
	case appinstall.SourceLocalFile:
		return libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_LOCAL_FILE
	case appinstall.SourceHTTPSLink:
		return libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_HTTPS_LINK
	default:
		return libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_UNSPECIFIED
	}
}

func appData(data *appinstall.DataPlan) *libraryv1.AppData {
	return &libraryv1.AppData{Bytes: data.Bytes, CopyFirst: data.Kept, Copies: keptData(data.Copies)}
}

// keptWhy are the reasons a person can meet. Any other is just kept.
var keptWhy = map[string]libraryv1.KeptWhy{
	string(appinstall.KeptTried):     libraryv1.KeptWhy_KEPT_WHY_TRIED,
	string(appinstall.KeptCutOff):    libraryv1.KeptWhy_KEPT_WHY_CUT_OFF,
	string(appinstall.KeptMeanwhile): libraryv1.KeptWhy_KEPT_WHY_MADE_MEANWHILE,
	string(appinstall.KeptReplaced):  libraryv1.KeptWhy_KEPT_WHY_REPLACED,
	string(appinstall.KeptArrived):   libraryv1.KeptWhy_KEPT_WHY_BEFORE_ARRIVAL,
	string(appinstall.KeptReset):     libraryv1.KeptWhy_KEPT_WHY_RESET,
}

// roomOf says how much copies take, and nothing when there are none.
func roomOf(copies []appinstall.DataCopy) string {
	var bytes uint64
	for _, one := range copies {
		bytes += one.Bytes
	}
	if len(copies) == 0 {
		return ""
	}
	return appinstall.Size(bytes)
}

func keptData(copies []appinstall.DataCopy) []*libraryv1.KeptData {
	kept := make([]*libraryv1.KeptData, 0, len(copies))
	for _, one := range copies {
		kept = append(kept, &libraryv1.KeptData{Id: one.ID, Release: one.Release, KeptAt: timestamppb.New(one.KeptAt), Bytes: one.Bytes, Why: keptWhy[string(one.Why)]})
	}
	return kept
}

func keptReleases(aside []appinstall.SetAside) []*libraryv1.KeptRelease {
	kept := make([]*libraryv1.KeptRelease, 0, len(aside))
	for _, one := range aside {
		kept = append(kept, &libraryv1.KeptRelease{Release: one.ID, Version: one.Version, KeptAt: timestamppb.New(one.SetAsideAt), ChangedFiles: uint32(max(one.ChangedFileCount, 0))})
	}
	return kept
}

func (p *planning) restart(id string) {
	app := p.app(id)
	if app == nil {
		return
	}
	if class := p.now.verification(id, p.now.offers[id]); class != "" {
		if reason := class.Reason(); reason != "" {
			p.block("%s", reason)
			return
		}
	}
	if !canRestart(app) {
		p.block("Close the %s window and open it again.", app.Name)
		return
	}
	if !p.now.inUse(app) {
		p.block("%s is not in use here, so there is nothing to start again.", app.Name)
		return
	}
	p.add(Step{
		Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_RESTART_APP, SubjectName: app.Name, Sentence: app.Name + " is started again."},
		Action: apply.RestartApp, Subject: app.Id,
	})
}

func (p *planning) setRoom(wish *libraryv1.SetRoom) {
	app := p.app(wish.GetAppId())
	if app == nil {
		return
	}
	kind := wish.GetKind()
	if kind != "" && !kinds.known(kind) {
		p.block("There is no room called %q.", kind)
		return
	}
	before := ""
	if app.Room.ChosenHere {
		before = app.Room.Kind
	}
	if kind == before {
		return
	}
	sentence := app.Name + " gets the room that fits its own words again."
	if kind != "" {
		sentence = fmt.Sprintf("%s gets another room: %s.", app.Name, kinds.labelOf(kind))
	}
	p.add(Step{
		Change: &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_SET_ROOM, SubjectName: app.Name, Sentence: sentence},
		Action: apply.SetRoom, Subject: app.Id, Value: kind,
		Undo: &libraryv1.Wish{Wish: &libraryv1.Wish_SetRoom{SetRoom: &libraryv1.SetRoom{AppId: app.Id, Kind: before}}},
	})
}

// changeHost adds the tools and settings that arriving apps and parts still need.
// They come first, because nothing starts without them.
func (p *planning) changeHost() error {
	if p.Host == nil || (len(p.arriving) == 0 && len(p.parts) == 0) {
		return nil
	}
	var files []string
	for id := range p.arriving {
		if record, here := p.now.files.apps[id]; here {
			files = append(files, record.file)
		}
	}
	for id := range p.parts {
		if record, here := p.now.files.engines[id]; here {
			files = append(files, record.file)
		}
	}
	slices.Sort(files)
	missing, warnings, err := p.Host.Missing(p.ctx, files)
	if err != nil {
		return err
	}
	p.warn(warnings...)
	first := make([]Step, 0, len(missing))
	ids := make([]string, 0, len(missing))
	for _, change := range missing {
		id := string(change.Action) + ":" + change.Name
		ids = append(ids, id)
		first = append(first, Step{
			Change: &libraryv1.Change{Id: id, Kind: libraryv1.ChangeKind_CHANGE_KIND_CHANGE_COMPUTER, SubjectId: change.Name, SubjectName: change.Name, Sentence: change.Sentence, BroughtAlong: true, Lasting: true},
			// A tool stays when the rest is undone. It does nothing by itself.
			Action: change.Action, Subject: change.Name, Privileged: change.Privileged,
		})
	}
	for index := range p.plan.Steps {
		step := &p.plan.Steps[index]
		if p.arriving[step.Subject] == step.Change.Id || p.parts[step.Subject] == step.Change.Id {
			step.Needs = append(step.Needs, ids...)
		}
	}
	p.plan.Steps = append(first, p.plan.Steps...)
	return nil
}

func modeValue(mode libraryv1.Mode) string {
	for value, wire := range modes {
		if wire == mode {
			return string(value)
		}
	}
	return ""
}

func clearWish(id string) *libraryv1.Wish {
	return &libraryv1.Wish{Wish: &libraryv1.Wish_ClearMode{ClearMode: &libraryv1.ClearMode{AppId: id}}}
}

// backTo returns an app that is still here to how it ran.
func backTo(id string, before libraryv1.Mode) *libraryv1.Wish {
	if before == libraryv1.Mode_MODE_UNSPECIFIED {
		return clearWish(id)
	}
	return &libraryv1.Wish{Wish: &libraryv1.Wish_SetMode{SetMode: &libraryv1.SetMode{AppId: id, Mode: before}}}
}

func partWish(id string, on bool) *libraryv1.Wish {
	return &libraryv1.Wish{Wish: &libraryv1.Wish_SetPart{SetPart: &libraryv1.SetPart{PartId: id, On: on}}}
}

func unique(texts []string) []string {
	var once []string
	for _, text := range texts {
		if !slices.Contains(once, text) {
			once = append(once, text)
		}
	}
	return once
}

func allOf(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
