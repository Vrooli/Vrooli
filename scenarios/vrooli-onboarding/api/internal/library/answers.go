package library

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	thisComputer = "local"
	pageSize     = 100
	watchEvery   = time.Second
)

var (
	// ErrNotFound is returned for an app nobody knows.
	ErrNotFound = errors.New("there is no app with that name in the library")
	// ErrPage is returned for a page token this library did not give out.
	ErrPage = errors.New("ask for the first page again")
	// ErrNoControl means this copy can inspect its catalog but cannot start apps.
	ErrNoControl = errors.New("this copy of Vrooli cannot start other apps")
)

// ThisComputer says which computer an answer came from.
func (l *Library) ThisComputer() *libraryv1.Computer {
	computer := l.Computer()
	return &libraryv1.Computer{Target: thisComputer, Name: computer.Name, Os: computer.System, Id: computer.ID}
}

// Overview answers Home.
func (l *Library) Overview(ctx context.Context) (*libraryv1.GetOverviewResponse, error) {
	now, err := l.look(ctx)
	if err != nil {
		return nil, err
	}
	answer := &libraryv1.GetOverviewResponse{Computer: l.ThisComputer(), Revision: now.revision, Attention: now.attention, Recent: now.recent(), Memory: now.memory,
		Installation: &libraryv1.InstallationRoots{StateRoot: l.Installation.StateRoot, Source: l.Installation.Source}}
	for _, room := range now.house.Rooms {
		app := now.byID[room.ID]
		if app == nil {
			continue
		}
		answer.Rooms = append(answer.Rooms, app)
		switch app.State {
		case libraryv1.AppState_APP_STATE_ON:
			answer.OnCount++
		case libraryv1.AppState_APP_STATE_ASLEEP:
			answer.AsleepCount++
		}
	}
	for _, part := range now.parts {
		if part.State != libraryv1.PartState_PART_STATE_NOT_INSTALLED {
			answer.Parts = append(answer.Parts, part)
		}
	}
	return answer, nil
}

// Apps answers one page of the list. Without shelves it is every app except the
// unfinished ones, which are for people who build Vrooli and ask for them.
func (l *Library) Apps(ctx context.Context, request *libraryv1.ListAppsRequest) (*libraryv1.ListAppsResponse, error) {
	if onShelf(&libraryv1.App{Shelf: libraryv1.Shelf_SHELF_AVAILABLE}, request.GetShelves()) {
		if err := l.askSite(ctx, request.GetRefresh() && request.GetPageToken() == ""); err != nil {
			return nil, err
		}
	}
	now, err := l.look(ctx)
	if err != nil {
		return nil, err
	}
	after, err := readToken(request.GetPageToken())
	if err != nil {
		return nil, err
	}
	answer := &libraryv1.ListAppsResponse{Computer: l.ThisComputer(), Revision: now.revision, Site: siteStatus(now.site), KeptApps: now.keptApps()}
	l.stampSite(answer.Site)
	if site := answer.Site; site.Desktop && site.Included && site.Fresh && !site.CanRefresh {
		// Use the whole list, not this page or search. A user may still
		// open an earlier installed package independently.
		for _, offer := range now.offers {
			if offer.Offered == nil {
				continue
			}
			if offer.Offered.Qualified {
				site.ViewOnly = false
				break
			}
			site.ViewOnly = true
		}
	}
	for _, lost := range now.files.unreadable {
		answer.Unreadable = append(answer.Unreadable, &libraryv1.Unreadable{Id: lost.id, Reason: lost.reason})
	}
	size := int(request.GetPageSize())
	if size == 0 {
		size = pageSize
	}
	counts := map[string]int32{}
	terms := strings.Fields(strings.ToLower(request.GetQuery()))
	for _, app := range now.apps {
		if !onShelf(app, request.GetShelves()) || !matches(app, terms) {
			continue
		}
		counts[app.Room.Kind]++
		if kind := request.GetKind(); kind != "" && app.Room.Kind != kind {
			continue
		}
		answer.Total++
		if after != nil && byName(app, after) <= 0 {
			continue
		}
		if len(answer.Apps) == size {
			if answer.NextPageToken == "" {
				answer.NextPageToken = pageToken(answer.Apps[size-1])
			}
			continue
		}
		answer.Apps = append(answer.Apps, app)
	}
	for _, kind := range kinds.kinds {
		if counts[kind.ID] > 0 {
			answer.Kinds = append(answer.Kinds, &libraryv1.KindInfo{Id: kind.ID, Label: kind.Label, Count: counts[kind.ID]})
		}
	}
	return answer, nil
}

func onShelf(app *libraryv1.App, shelves []libraryv1.Shelf) bool {
	if len(shelves) == 0 {
		return app.Shelf != libraryv1.Shelf_SHELF_UNFINISHED
	}
	return slices.Contains(shelves, app.Shelf)
}

// matches looks for every word in what a person can see of the app.
func matches(app *libraryv1.App, terms []string) bool {
	text := strings.ToLower(strings.Join([]string{app.Name, app.Id, app.Line, kinds.labelOf(app.Room.Kind)}, " "))
	return !slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(text, term) })
}

func siteStatus(site appinstall.SiteStatus) *libraryv1.SiteStatus {
	status := &libraryv1.SiteStatus{Reachable: site.Reachable, RefusedReason: site.RefusedReason,
		Fresh: site.Fresh, Included: site.Included, CanRefresh: site.CanRefresh, Sequence: site.Sequence}
	if !site.TriedAt.IsZero() {
		status.TriedAt = timestamppb.New(site.TriedAt)
	}
	if !site.ListedAt.IsZero() {
		status.ListedAt = timestamppb.New(site.ListedAt)
	}
	return status
}

// A page token is the last app of the page before. A list that changed in
// between then neither repeats nor skips a row that stayed.
func pageToken(last *libraryv1.App) string {
	return base64.RawURLEncoding.EncodeToString([]byte(last.Id + "\n" + last.Name))
}

func readToken(token string) (*libraryv1.App, error) {
	if token == "" {
		return nil, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(token)
	id, name, ok := strings.Cut(string(data), "\n")
	if err != nil || !ok {
		return nil, ErrPage
	}
	return &libraryv1.App{Id: id, Name: name}, nil
}

// App answers everything about one app.
func (l *Library) App(ctx context.Context, id string) (*libraryv1.GetAppResponse, error) {
	now, err := l.look(ctx)
	if err != nil {
		return nil, err
	}
	app := l.inspected(ctx, now, now.byID[id])
	if app == nil {
		app = now.goneApp(id)
		if l.Files.Bundled && slices.Contains(now.withdrawn, id) {
			// Keep details readable for an open review or an old link.
			// This record never appears in the list or an executable plan.
			reason := withdrawnOffer
			if app == nil {
				app = now.absentApp(id)
			} else {
				reason += " Your saved data stays on this computer."
			}
			app.Update = libraryv1.UpdateState_UPDATE_STATE_WITHDRAWN
			app.Eligibility = &libraryv1.Eligibility{RequiresDesktopWindow: true,
				State: libraryv1.Availability_AVAILABILITY_UNAVAILABLE, Reason: reason,
			}
		} else if app != nil && l.Files.Bundled {
			app.Eligibility = &libraryv1.Eligibility{RequiresDesktopWindow: true,
				State:  libraryv1.Availability_AVAILABILITY_UNAVAILABLE,
				Reason: "The app list does not offer this app. Your saved data stays on this computer.",
			}
		}
	}
	if app == nil {
		return nil, ErrNotFound
	}
	detail := &libraryv1.AppDetail{App: app, NeededBy: now.neededBy[id], KeptData: keptData(now.kept[id])}
	if bytes, ok := now.retained[id]; ok {
		detail.RetainedBytes = &bytes
	}
	for index, kept := range now.kept[id] {
		detail.KeptData[index].Folder = kept.Folder
	}
	if record, here := now.files.apps[id]; here {
		detail.Keys, detail.Platforms, detail.Publisher = namesOfKeys(record.asks), record.platforms, now.publisher(record)
		detail.Description, detail.Version = record.description, record.version
		for _, engine := range record.engines {
			// Tools and accounts are not shared parts. They have their own places.
			if file, isEngine := now.files.engines[engine.id]; isEngine {
				name := file.product
				if part := now.part(engine.id); part != nil {
					name = part.Name
				}
				detail.UsesParts = append(detail.UsesParts, &libraryv1.Link{Id: engine.id, Name: name, Required: engine.required})
			}
		}
		for _, other := range record.apps {
			detail.UsesApps = append(detail.UsesApps, &libraryv1.Link{Id: other.id, Name: now.nameOf(other.id), Required: other.required})
		}
	} else if offer := now.offers[id]; offer.Offered != nil {
		detail.Publisher, detail.Version = offer.Publisher, offer.Offered.Version
	}
	offer := now.offers[id]
	if offer.Installed != nil {
		detail.Version = offer.Installed.Version
	}
	detail.ChangedFiles, detail.ChangedFileCount = offer.ChangedFiles, int32(offer.ChangedFileCount)
	newer := app.Update == libraryv1.UpdateState_UPDATE_STATE_AVAILABLE || app.Update == libraryv1.UpdateState_UPDATE_STATE_CHANGED_HERE
	if newer && offer.Offered != nil {
		detail.NewVersion = offer.Offered.Version
	}
	if isSetUp(app) && app.Lock == nil {
		detail.Warnings = now.lostWithout(id, nil, true, false)
	}
	if app.Update == libraryv1.UpdateState_UPDATE_STATE_OTHER_PUBLISHER {
		detail.Warnings = append(detail.Warnings, now.otherPublisher(id))
	}
	if gone := now.offers[id].WithdrawnReason; gone != "" && app.Update == libraryv1.UpdateState_UPDATE_STATE_WITHDRAWN {
		detail.Warnings = append(detail.Warnings, sentence(gone))
	}
	use := now.control[id].Use
	if suggested := modes[use.Suggested]; supportsMode(app, suggested) {
		detail.SuggestedMode, detail.SuggestionReason = suggested, use.SuggestedReason
	}
	return &libraryv1.GetAppResponse{Computer: l.ThisComputer(), Revision: now.revision, Detail: detail}, nil
}

// LogsOf says where the logs of an app can be read: the app that shows them, its
// own address, and the page in it. All are empty while nothing here shows them. Of
// two that do, the one that always runs is taken, and then the first by name.
func (l *Library) LogsOf(ctx context.Context, id string) (shower, address, page string, err error) {
	now, err := l.look(ctx)
	if err != nil {
		return "", "", "", err
	}
	if _, here := now.files.apps[id]; !here {
		return "", "", "", nil
	}
	for _, other := range sortedKeys(now.files.apps) {
		record, running := now.files.apps[other], now.control[other]
		if record.logsPage == "" || record.origin != repocontract.AppBundled || running.URL == "" {
			continue
		}
		if always := running.Mode == operatorstate.ModeAlwaysOn; shower == "" || always {
			shower, address, page = other, running.URL, strings.ReplaceAll(record.logsPage, appInPage, url.PathEscape(id))
			if always {
				break
			}
		}
	}
	return shower, address, page, nil
}

// keptApps are the apps that are not on this computer any more and left something.
func (now *look) keptApps() []*libraryv1.KeptApp {
	var kept []*libraryv1.KeptApp
	ids := make(map[string]bool, len(now.kept)+len(now.retained))
	for id, copies := range now.kept {
		if len(copies) > 0 {
			ids[id] = true
		}
	}
	for id := range now.retained {
		ids[id] = true
	}
	for _, id := range sortedKeys(ids) {
		if _, here := now.files.apps[id]; here {
			continue
		}
		left := &libraryv1.KeptApp{Id: id, Name: now.goneApp(id).Name, Copies: uint32(len(now.kept[id]))}
		if bytes, ok := now.retained[id]; ok {
			left.RetainedBytes = &bytes
		}
		for _, copied := range now.kept[id] {
			left.Bytes += copied.Bytes
		}
		kept = append(kept, left)
	}
	return kept
}

// goneApp stands for an app that was removed and left something here. Only the site
// can still know its name.
func (now *look) goneApp(id string) *libraryv1.App {
	if _, retained := now.retained[id]; !retained && len(now.kept[id]) == 0 {
		return nil
	}
	return now.absentApp(id)
}

const withdrawnOffer = "This app was withdrawn from the list."

func (now *look) absentApp(id string) *libraryv1.App {
	name := now.nameOf(id)
	if name == id {
		name = capital(strings.ReplaceAll(id, "-", " "))
	}
	return &libraryv1.App{Id: id, Name: name}
}

// NameOf is what an app or a part is called here. It answers the id when nobody
// knows a name.
func (l *Library) NameOf(ctx context.Context, id string) string {
	now, err := l.look(ctx)
	if err != nil {
		return id
	}
	if part := now.part(id); part != nil {
		return part.Name
	}
	return now.nameOf(id)
}

// otherPublisher names both, so a person can tell the two apart.
func (now *look) otherPublisher(id string) string {
	return fmt.Sprintf("vrooli.com offers another app under this name, from %s. This one is from %s, so it is left alone.", now.offers[id].Publisher, now.publisher(now.files.apps[id]))
}

// lostWithout says which set-up apps suffer when this one is gone: those that
// cannot work without it, those that can do less, or both. Apps in leaving go at
// the same time and lose nothing.
func (now *look) lostWithout(id string, leaving map[string]bool, which ...bool) []string {
	var warnings []string
	for _, required := range which {
		names := make([]string, 0, len(now.neededBy[id]))
		for _, link := range now.neededBy[id] {
			if link.Required == required && !leaving[link.Id] {
				names = append(names, link.Name)
			}
		}
		if len(names) > 0 {
			warnings = append(warnings, suffers(names, now.nameOf(id), required))
		}
	}
	return warnings
}

func suffers(names []string, without string, required bool) string {
	if required {
		return list(names) + " cannot work without " + without + "."
	}
	return list(names) + " can do less without " + without + "."
}

// Parts answers Shared parts.
func (l *Library) Parts(ctx context.Context) (*libraryv1.ListPartsResponse, error) {
	now, err := l.look(ctx)
	if err != nil {
		return nil, err
	}
	return &libraryv1.ListPartsResponse{
		Computer: l.ThisComputer(), Revision: now.revision, Parts: now.parts, Jobs: jobInfos(),
		ToolboxCount: int32(len(now.toolbox)), Toolbox: now.toolbox, Memory: now.memory,
	}, nil
}

// longestWait is shorter than what any relay on the way allows for one answer.
const longestWait = 10 * time.Second

// Await returns when the library differs from the revision, or after the wait.
func (l *Library) Await(ctx context.Context, revision string, wait time.Duration) (*libraryv1.AwaitChangeResponse, error) {
	wait = min(wait, longestWait)
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	for {
		now, err := l.look(ctx)
		if err != nil {
			return nil, err
		}
		answer := &libraryv1.AwaitChangeResponse{Computer: l.ThisComputer(), Revision: now.revision, Changed: now.revision != revision}
		if answer.Changed || wait <= 0 {
			return answer, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return answer, nil
		case <-tick.C:
		}
	}
}

// Open wakes an app when it sleeps and answers with its address.
func (l *Library) Open(ctx context.Context, id string) (*libraryv1.OpenAppResponse, error) {
	if l.Control == nil {
		return nil, ErrNoControl
	}
	if l.Files.Bundled {
		l.Forget()
		now, err := l.look(ctx)
		if err != nil {
			return nil, err
		}
		app := now.byID[id]
		if app == nil || app.Origin != libraryv1.Origin_ORIGIN_PACKAGE {
			return nil, ErrNotFound
		}
		if app.GetEligibility().GetState() != libraryv1.Availability_AVAILABILITY_READY {
			return nil, errors.New("this app is not ready to open in this Vrooli installation")
		}
	}
	woken, err := l.Control.Wake(ctx, id)
	if err != nil {
		if errors.Is(err, controlplane.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	l.Forget()
	return &libraryv1.OpenAppResponse{Computer: l.ThisComputer(), State: appStates[woken.State], Url: woken.URL, DesktopWindow: l.Files.Bundled}, nil
}
