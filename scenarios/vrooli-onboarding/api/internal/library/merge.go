package library

import (
	"fmt"
	"slices"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	desktopcomponent "github.com/vrooli/vrooli/packages/desktop-component"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// youPublisher is said of an app somebody made on this computer.
const youPublisher = "you"

var modes = map[operatorstate.Mode]libraryv1.Mode{
	operatorstate.ModeAlwaysOn:   libraryv1.Mode_MODE_ALWAYS_ON,
	operatorstate.ModeWhenNeeded: libraryv1.Mode_MODE_WHEN_NEEDED,
	operatorstate.ModePutAway:    libraryv1.Mode_MODE_PUT_AWAY,
}

// WireMode is a mode as every answer says it.
func WireMode(mode operatorstate.Mode) libraryv1.Mode { return modes[mode] }

var appStates = map[controlplane.State]libraryv1.AppState{
	controlplane.StateRunning:  libraryv1.AppState_APP_STATE_ON,
	controlplane.StateStarting: libraryv1.AppState_APP_STATE_STARTING,
	controlplane.StateAsleep:   libraryv1.AppState_APP_STATE_ASLEEP,
	controlplane.StateOff:      libraryv1.AppState_APP_STATE_ASLEEP,
	controlplane.StateStopped:  libraryv1.AppState_APP_STATE_STOPPED,
	controlplane.StateTrouble:  libraryv1.AppState_APP_STATE_TROUBLE,
}

var origins = map[repocontract.AppOrigin]libraryv1.Origin{
	repocontract.AppBundled: libraryv1.Origin_ORIGIN_BUNDLED,
	repocontract.AppAdded:   libraryv1.Origin_ORIGIN_PACKAGE,
	repocontract.AppOwn:     libraryv1.Origin_ORIGIN_OWN,
}

var updates = map[appinstall.UpdateState]libraryv1.UpdateState{
	appinstall.UpdateCurrent:        libraryv1.UpdateState_UPDATE_STATE_CURRENT,
	appinstall.UpdateAvailable:      libraryv1.UpdateState_UPDATE_STATE_AVAILABLE,
	appinstall.UpdateChangedHere:    libraryv1.UpdateState_UPDATE_STATE_CHANGED_HERE,
	appinstall.UpdateWithdrawn:      libraryv1.UpdateState_UPDATE_STATE_WITHDRAWN,
	appinstall.UpdateOtherPublisher: libraryv1.UpdateState_UPDATE_STATE_OTHER_PUBLISHER,
}

// merge makes one row for every id that is on this disk or on the site's list.
func (now *look) merge(desktop bool) {
	for _, record := range now.files.apps {
		now.add(now.onThisDisk(record))
	}
	for id, offer := range now.offers {
		if _, here := now.files.apps[id]; !here && (offer.Offered != nil || desktop && offer.Name != "") {
			app := fromSite(offer)
			// A list entry does not prove there is a screen. The desktop
			// checks the signed package and its target separately.
			app.HasScreen = !desktop
			now.add(app)
		}
	}
	slices.SortFunc(now.apps, byName)
	now.shelve()
}

func (now *look) add(app *libraryv1.App) {
	now.apps = append(now.apps, app)
	now.byID[app.Id] = app
}

// onThisDisk is the row of an app whose files are here. What runs comes from the
// computer. The tagline and what is newer come from the site.
func (now *look) onThisDisk(record appRecord) *libraryv1.App {
	app := &libraryv1.App{
		Id: record.id, Name: record.name, Line: record.line, Origin: origins[record.origin], HasScreen: record.hasScreen,
		Room: now.room(record.id, record.kinds),
	}
	if record.icon != "" {
		app.IconPath = IconPath(record.id)
	}
	if record.locked {
		app.Lock = &libraryv1.Lock{Reason: capital(controlplane.ErrLocked.Error()) + "."}
	}
	running := now.control[record.id]
	app.Mode, app.State, app.Trouble = modes[running.Mode], appStates[running.State], running.Trouble
	if !running.Use.LastOpenedAt.IsZero() {
		app.LastOpenedAt = timestamppb.New(running.Use.LastOpenedAt)
	}
	offer := now.offers[record.id]
	app.Update = updates[offer.Update]
	if app.Update == libraryv1.UpdateState_UPDATE_STATE_OTHER_PUBLISHER {
		// Same id, somebody else's app. Nothing of theirs is shown as if it were this one.
		return app
	}
	if app.Update == libraryv1.UpdateState_UPDATE_STATE_CHANGED_HERE && now.keeps(offer) {
		app.Update = libraryv1.UpdateState_UPDATE_STATE_UNSPECIFIED
	}
	app.DownloadBytes = downloadSize(offer)
	if offer.Tagline != "" {
		app.Line = offer.Tagline
	}
	return app
}

func fromSite(offer appinstall.App) *libraryv1.App {
	found := kinds.classify(offer.Name, nil, offer.Tagline)
	app := &libraryv1.App{
		Id: offer.ID, Name: offer.Name, Line: offer.Tagline, Origin: libraryv1.Origin_ORIGIN_SITE, HasScreen: true,
		DownloadBytes: downloadSize(offer), Room: &libraryv1.Room{Kind: found[0], Alternatives: found[1:]},
	}
	if app.Name == "" {
		app.Name = offer.ID
	}
	return app
}

// keeps reports whether a person said no to exactly this release.
func (now *look) keeps(offer appinstall.App) bool {
	return offer.Offered != nil && now.house.Kept[offer.ID] == offer.Offered.ID
}

func downloadSize(offer appinstall.App) *uint64 {
	if offer.Offered != nil && (offer.Offered.Included || offer.Offered.Reused) {
		return proto.Uint64(0)
	}
	if offer.Offered == nil || offer.Offered.DownloadBytes == 0 {
		return nil
	}
	return proto.Uint64(offer.Offered.DownloadBytes)
}

// publisher is who made the copy that is on this disk.
func (now *look) publisher(record appRecord) string {
	if installed := now.offers[record.id].Installed; installed != nil {
		return installed.Publisher
	}
	if record.origin == repocontract.AppOwn {
		return youPublisher
	}
	return desktopcomponent.VrooliPublisher
}

func (now *look) room(id string, found []string) *libraryv1.Room {
	room := &libraryv1.Room{Kind: found[0], Alternatives: found[1:]}
	if chosen := now.house.Kinds[id]; kinds.known(chosen) {
		room.ChosenHere = true
		room.Kind = chosen
		room.Alternatives = slices.DeleteFunc(slices.Clone(found), func(kind string) bool { return kind == chosen })
	}
	return room
}

// shelve puts every app on exactly one shelf.
func (now *look) shelve() {
	for _, app := range now.apps {
		app.Shelf = now.shelfOf(app)
	}
	// A helper is there only because another app cannot work without it. It is
	// yours once you asked for it: then it has a room.
	wanted := map[string]bool{}
	for _, app := range now.apps {
		if !now.inUse(app) {
			continue
		}
		for _, other := range now.files.apps[app.Id].apps {
			if other.required {
				wanted[other.id] = true
			}
		}
	}
	for _, app := range now.apps {
		if app.Shelf == libraryv1.Shelf_SHELF_YOURS && app.Mode == libraryv1.Mode_MODE_WHEN_NEEDED && wanted[app.Id] && !now.house.Has(app.Id) {
			app.Shelf = libraryv1.Shelf_SHELF_HELPER
		}
	}
}

func (now *look) shelfOf(app *libraryv1.App) libraryv1.Shelf {
	switch {
	case app.Lock != nil:
		return libraryv1.Shelf_SHELF_CORE
	case app.Mode == libraryv1.Mode_MODE_PUT_AWAY:
		return libraryv1.Shelf_SHELF_PUT_AWAY
	case app.Mode != libraryv1.Mode_MODE_UNSPECIFIED:
		return libraryv1.Shelf_SHELF_YOURS
	}
	// The site answers for what it lists, also when it has no download for this
	// kind of computer.
	offered := now.offers[app.Id].Publisher != ""
	if app.Origin == libraryv1.Origin_ORIGIN_BUNDLED && !offered {
		return libraryv1.Shelf_SHELF_UNFINISHED
	}
	return libraryv1.Shelf_SHELF_AVAILABLE
}

// isSetUp reports whether an app is meant to work on this computer.
func isSetUp(app *libraryv1.App) bool {
	switch app.Shelf {
	case libraryv1.Shelf_SHELF_YOURS, libraryv1.Shelf_SHELF_HELPER, libraryv1.Shelf_SHELF_CORE:
		return true
	default:
		return false
	}
}

// inUse reports whether an app counts as a user of what it needs. An app that
// runs does, whatever its mode says. So does one that ran here before and was
// never put away: somebody can start it again and must find everything there.
func (now *look) inUse(app *libraryv1.App) bool {
	if isSetUp(app) {
		return true
	}
	seen := now.control[app.Id]
	switch seen.State {
	case controlplane.StateRunning, controlplane.StateStarting, controlplane.StateTrouble:
		return true
	}
	return seen.EverRan && app.Mode != libraryv1.Mode_MODE_PUT_AWAY
}

// link turns "I need" around, for the apps that are in use here.
func (now *look) link() {
	for _, app := range now.apps {
		if !now.inUse(app) {
			continue
		}
		for _, other := range now.files.apps[app.Id].apps {
			now.neededBy[other.id] = append(now.neededBy[other.id], linkTo(app, other.required))
		}
	}
}

// introduceHelpers says for whom a helper is here.
func (now *look) introduceHelpers() {
	const named = 3
	for _, app := range now.apps {
		if app.Shelf == libraryv1.Shelf_SHELF_HELPER {
			names := linkNames(now.neededBy[app.Id], true)
			app.CameWith = names[:min(named, len(names))]
		}
	}
}

func linkTo(app *libraryv1.App, required bool) *libraryv1.Link {
	return &libraryv1.Link{Id: app.Id, Name: app.Name, Required: required}
}

func (now *look) nameOf(id string) string {
	if app := now.byID[id]; app != nil {
		return app.Name
	}
	return id
}

func capital(text string) string {
	if text == "" {
		return ""
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

// count says "1 app" or "28 apps".
func count(number int, thing string) string {
	if number == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", number, thing)
}

// list says "A", "A and B" or "A, B and 3 others".
func list(names []string) string {
	const shown = 3
	switch {
	case len(names) == 0:
		return ""
	case len(names) == 1:
		return names[0]
	case len(names) <= shown:
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	default:
		return fmt.Sprintf("%s and %d others", strings.Join(names[:shown-1], ", "), len(names)-shown+1)
	}
}

func linkNames(links []*libraryv1.Link, required bool) []string {
	names := make([]string, 0, len(links))
	for _, link := range links {
		if link.Required == required {
			names = append(names, link.Name)
		}
	}
	return names
}
