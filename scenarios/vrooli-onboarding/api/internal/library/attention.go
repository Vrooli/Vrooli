package library

import (
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/controlplane"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

// One cause gives one message. An engine that is down with 28 apps waiting is
// one thing to fix, not 29.

func broken(app *libraryv1.App) bool {
	return app.State == libraryv1.AppState_APP_STATE_STOPPED || app.State == libraryv1.AppState_APP_STATE_TROUBLE
}

// blame names the part behind an app's trouble, when there is one.
func (now *look) blame() {
	for _, app := range now.apps {
		if !isSetUp(app) || !broken(app) {
			continue
		}
		for _, engine := range now.files.apps[app.Id].engines {
			if part := now.part(engine.id); engine.required && down(part) {
				app.CausePart, app.Trouble = part.Id, "It waits for "+part.Name+"."
				break
			}
		}
	}
}

// rootOf follows broken apps to the one that started it.
func (now *look) rootOf(app *libraryv1.App) *libraryv1.App {
	seen := map[string]bool{}
	for {
		seen[app.Id] = true
		next := app
		for _, other := range now.files.apps[app.Id].apps {
			needed := now.byID[other.id]
			if other.required && needed != nil && !seen[needed.Id] && isSetUp(needed) && broken(needed) {
				next = needed
				break
			}
		}
		if next == app {
			return app
		}
		app = next
	}
}

func (now *look) whatNeedsAPerson(engines []controlplane.Engine) []*libraryv1.Attention {
	// Parts share a trouble badge, but Home can distinguish a failed check
	// from a stopped process using the same observation that built the list.
	states := make(map[string]controlplane.State, len(engines))
	for _, engine := range engines {
		states[engine.ID] = engine.State
	}
	byPart, byApp := map[string][]*libraryv1.App{}, map[string][]*libraryv1.App{}
	for _, app := range now.apps {
		if !isSetUp(app) || !broken(app) {
			continue
		}
		root := now.rootOf(app)
		if root.CausePart != "" {
			byPart[root.CausePart] = append(byPart[root.CausePart], app)
			continue
		}
		byApp[root.Id] = append(byApp[root.Id], app)
	}
	items := make([]*libraryv1.Attention, 0, len(byPart)+len(byApp))
	for _, part := range now.parts {
		// A part that is down matters as soon as one app cannot work without it,
		// also before that app has noticed.
		waiting := linkNames(part.NeededBy, true)
		if down(part) && len(waiting) > 0 && (part.State == libraryv1.PartState_PART_STATE_TROUBLE || len(byPart[part.Id]) > 0) {
			items = append(items, partAttention(part, states[part.Id], byPart[part.Id]))
		}
	}
	for _, app := range now.apps {
		if touched := byApp[app.Id]; len(touched) > 0 {
			items = append(items, now.appAttention(app, touched))
		}
	}
	// What stops the most comes first.
	slices.SortStableFunc(items, func(a, b *libraryv1.Attention) int { return len(b.AppIds) - len(a.AppIds) })
	return items
}

func partAttention(part *libraryv1.Part, state controlplane.State, touched []*libraryv1.App) *libraryv1.Attention {
	ids := map[string]bool{}
	for _, link := range part.NeededBy {
		ids[link.Id] = ids[link.Id] || link.Required
	}
	for _, app := range touched {
		ids[app.Id] = true
	}
	item := &libraryv1.Attention{Id: "part:" + part.Id, PartId: part.Id}
	for id, waits := range ids {
		if waits {
			item.AppIds = append(item.AppIds, id)
		}
	}
	slices.Sort(item.AppIds)
	verb := " depends"
	if len(item.AppIds) != 1 {
		verb = " depend"
	}
	action := "Start it again"
	switch state {
	case controlplane.StateOff:
		item.Title, action = part.Name+" is turned off", "Turn it on"
	case controlplane.StateNotInstalled:
		item.Title, action = part.Name+" is missing", "Add it"
	case controlplane.StateStopped:
		item.Title = part.Name + " stopped"
	case controlplane.StateTrouble:
		item.Title = part.Name + " failed its health check"
	}
	// Dependencies describe potential impact. Detailed probe output belongs
	// on the part itself and can include local addresses.
	item.Detail = count(len(item.AppIds), "app") + verb + " on it."
	item.Actions = []*libraryv1.AttentionAction{{
		Label: action, Recommended: true,
		Act: &libraryv1.AttentionAction_Wish{Wish: &libraryv1.Wish{Wish: &libraryv1.Wish_SetPart{SetPart: &libraryv1.SetPart{PartId: part.Id, On: true}}}},
	}}
	return item
}

func (now *look) appAttention(app *libraryv1.App, touched []*libraryv1.App) *libraryv1.Attention {
	item := &libraryv1.Attention{Id: "app:" + app.Id}
	others := make([]string, 0, len(touched))
	for _, one := range touched {
		item.AppIds = append(item.AppIds, one.Id)
		if one != app {
			others = append(others, one.Name)
		}
	}
	item.Title = app.Name + " does not answer"
	if app.State == libraryv1.AppState_APP_STATE_STOPPED {
		item.Title = app.Name + " stopped"
	}
	details := make([]string, 0, 2)
	if app.Trouble != "" {
		details = append(details, sentence(app.Trouble))
	}
	if len(others) > 0 {
		details = append(details, capital(list(others))+" cannot work without it.")
	}
	if class := now.verification(app.Id, now.offers[app.Id]); class != "" {
		if reason := class.Reason(); reason != "" {
			details = append(details, sentence(reason))
			item.Detail = strings.Join(details, " ")
			return item
		}
	}
	item.Detail = strings.Join(details, " ")
	if !canRestart(app) {
		item.Detail = strings.TrimSpace(item.Detail + " Close the app window and open it again.")
		return item
	}
	item.Actions = []*libraryv1.AttentionAction{{
		Label: "Start it again", Recommended: true,
		Act: &libraryv1.AttentionAction_Wish{Wish: &libraryv1.Wish{Wish: &libraryv1.Wish_RestartApp{RestartApp: &libraryv1.RestartApp{AppId: app.Id}}}},
	}}
	return item
}

func sentence(text string) string {
	text = capital(strings.TrimSpace(text))
	if text == "" || strings.ContainsAny(text[len(text)-1:], ".!?") {
		return text
	}
	return text + "."
}
