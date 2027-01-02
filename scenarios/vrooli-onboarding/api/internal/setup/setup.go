// Package setup holds the one paragraph that describes this computer: which apps
// there are and which rules they live by. The first day, the house rules, the
// terminal and agents all read and change the same one. It plans; the library
// makes the change.
package setup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"google.golang.org/protobuf/proto"
)

// Library is the list of apps, as far as a setup needs it.
type Library interface {
	ThisComputer() *libraryv1.Computer
	Apps(ctx context.Context, request *libraryv1.ListAppsRequest) (*libraryv1.ListAppsResponse, error)
}

// Planner turns wishes into the changes a person says yes to.
type Planner interface {
	PlanChange(ctx context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error)
}

// Config is everything a setup reads from.
type Config struct {
	Library Library
	Planner Planner
	Rules   Rules
	Look    Look
	Helpers func(ctx context.Context) []Helper
	// JobApps are the services needed for a wish's first job, if any.
	JobApps func(app string) []string
	// Unfinished says whether a change was started and did not end.
	Unfinished func(ctx context.Context) (bool, error)
	Copies     Copies
	// Keys writes the file of a recovery sheet.
	Keys    KeyFile
	Leaving Leaving
	// Page returns the address of a page of another app, empty when it has none.
	Page func(ctx context.Context, app, path string) string
	Now  func() time.Time
}

// Service answers for this computer.
type Service struct {
	Config
	settle time.Duration
}

// New returns a service. It reads nothing until it is asked.
func New(config Config) *Service {
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.Page == nil {
		config.Page = func(context.Context, string, string) string { return "" }
	}
	if config.JobApps == nil {
		config.JobApps = func(string) []string { return nil }
	}
	return &Service{Config: config, settle: 2 * time.Second}
}

// ErrUnknownWant is returned for a wish that is not in the list.
var ErrUnknownWant = errors.New("there is no such wish")

// Get answers with the paragraph, its rules, and what was found here.
func (s *Service) Get(ctx context.Context) (*setupv1.GetSetupResponse, error) {
	apps, site, err := s.apps(ctx)
	if err != nil {
		return nil, err
	}
	var helpers []Helper
	seen := s.Look(ctx)
	var checks []*setupv1.Finding
	if site.GetDesktop() {
		checks = hardwareFindings(seen)
	} else {
		helpers = s.Helpers(ctx)
		checks = findings(seen, helpers)
	}
	answer := &setupv1.GetSetupResponse{Computer: s.Library.ThisComputer(), Site: site, Standing: setupv1.SetupStanding_SETUP_STANDING_NEW, Helpers: WireHelpers(helpers, ""), Findings: append(checks, siteFinding(site))}
	if slices.ContainsFunc(slices.Collect(maps.Values(apps)), yours) {
		answer.Standing = setupv1.SetupStanding_SETUP_STANDING_SET_UP
	}
	unfinished, err := s.Unfinished(ctx)
	if err != nil {
		return nil, fmt.Errorf("the earlier changes cannot be read: %w", err)
	}
	if unfinished {
		answer.Standing = setupv1.SetupStanding_SETUP_STANDING_INTERRUPTED
	}
	rules := map[string]*setupv1.Rule{}
	var all []*setupv1.Rule
	providers := s.Rules
	if work, ok := providers["work"].(Work); ok {
		// The paragraph and the list must agree even if a sign-in changes
		// during this request. Ask each coding agent once.
		providers = maps.Clone(providers)
		work.Helpers = func(context.Context) []Helper { return helpers }
		providers["work"] = work
	}
	for _, one := range providers.read(ctx) {
		rules[one.words.ID] = one.wire()
		all = append(all, rules[one.words.ID])
	}
	var used map[string]bool
	answer.Paragraph, used = Paragraph(data.Paragraph, rules)
	for _, rule := range all {
		if used[rule.Id] && (len(rule.Choices) > 0 || rule.Href != "") {
			answer.Rules = append(answer.Rules, rule)
		} else {
			answer.MoreRules = append(answer.MoreRules, rule)
		}
	}
	answer.Revision = revision(answer)
	return answer, nil
}

func siteFinding(site *libraryv1.SiteStatus) *setupv1.Finding {
	finding := &setupv1.Finding{Id: "site", Label: "App list", Known: true}
	switch {
	case site.GetRefusedReason() != "":
		finding.Detail = "We could not verify the latest list. " + site.GetRefusedReason()
	case site.GetRefreshing():
		finding.Known, finding.Detail = false, "Checking for apps…"
	case site.GetDesktop() && site.GetListedAt() != nil && !site.GetFresh():
		finding.Detail = "The app list has expired. Check for a newer list before adding apps."
	case site.GetReachable():
		finding.Detail = "Connected to vrooli.com. Each app has its own setup requirements."
	case site.GetTriedAt() != nil:
		finding.Detail = "The site did not respond. You can still use installed apps."
	case site.GetIncluded() && site.GetFresh():
		finding.Detail = "Using the verified app list from this installation."
	default:
		finding.Known, finding.Detail = false, "We could not verify the app list yet. You can still use installed apps."
	}
	return finding
}

// revision names what a person sees, so a screen can tell that something changed.
// Free memory moves all the time and is left out.
func revision(answer *setupv1.GetSetupResponse) string {
	quiet := proto.CloneOf(answer)
	quiet.Findings, quiet.Site, quiet.Revision = nil, nil, ""
	text, _ := proto.MarshalOptions{Deterministic: true}.Marshal(quiet)
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:8])
}

func (s *Service) apps(ctx context.Context) (map[string]*libraryv1.App, *libraryv1.SiteStatus, error) {
	return s.readApps(ctx, false)
}

func (s *Service) readApps(ctx context.Context, refresh bool) (map[string]*libraryv1.App, *libraryv1.SiteStatus, error) {
	// Setup needs the whole catalog. Ask for a full page, since each call
	// reads the current settings and inventory again.
	apps, request := map[string]*libraryv1.App{}, &libraryv1.ListAppsRequest{Refresh: refresh, PageSize: 500, Shelves: []libraryv1.Shelf{
		libraryv1.Shelf_SHELF_YOURS, libraryv1.Shelf_SHELF_HELPER, libraryv1.Shelf_SHELF_PUT_AWAY, libraryv1.Shelf_SHELF_CORE, libraryv1.Shelf_SHELF_AVAILABLE, libraryv1.Shelf_SHELF_UNFINISHED,
	}}
	for {
		page, err := s.Library.Apps(ctx, request)
		if err != nil {
			return nil, nil, err
		}
		for _, app := range page.GetApps() {
			apps[app.GetId()] = app
		}
		if page.GetNextPageToken() == "" {
			return apps, page.GetSite(), nil
		}
		request.Refresh = false
		request.PageToken = page.GetNextPageToken()
	}
}

func yours(app *libraryv1.App) bool { return app.GetShelf() == libraryv1.Shelf_SHELF_YOURS }

// Plan turns a described setup into one plan. The same setup gives the same plan,
// whoever sends it and in whatever order it was written.
func (s *Service) Plan(ctx context.Context, setup *setupv1.Setup) (*libraryv1.PlanChangeResponse, error) {
	apps, site, err := s.apps(ctx)
	if err != nil {
		return nil, err
	}
	modes := map[string]libraryv1.Mode{}
	also := map[string]bool{}
	for _, id := range setup.GetWants() {
		at := slices.IndexFunc(wants, func(want wantData) bool { return want.ID == id })
		if at < 0 {
			return nil, fmt.Errorf("%w: %q", ErrUnknownWant, id)
		}
		want := wants[at]
		if site.GetDesktop() {
			task := s.task(ctx, want, apps, site)
			if !task.Available {
				return &libraryv1.PlanChangeResponse{Computer: s.Library.ThisComputer(), Desktop: true, Blockers: []string{task.WhyNot}}, nil
			}
		}
		for _, id := range s.JobApps(want.App) {
			switch apps[id].GetMode() {
			case libraryv1.Mode_MODE_UNSPECIFIED, libraryv1.Mode_MODE_PUT_AWAY:
				also[id] = true
			}
		}
		// Preserve a person's always-on choice even for a wish that can
		// sleep. The library checks whether that choice has taken effect
		// and whether the computer still needs a required part.
		app := apps[want.App]
		if want.StaysOn || modes[want.App] == libraryv1.Mode_MODE_ALWAYS_ON || (yours(app) && app.GetMode() == libraryv1.Mode_MODE_ALWAYS_ON) {
			modes[want.App] = libraryv1.Mode_MODE_ALWAYS_ON
		} else {
			modes[want.App] = libraryv1.Mode_MODE_WHEN_NEEDED
		}
	}
	// What is said about an app itself wins over what a wish would make of it.
	for _, choice := range setup.GetApps() {
		mode := choice.GetMode()
		if mode == libraryv1.Mode_MODE_UNSPECIFIED {
			mode = libraryv1.Mode_MODE_WHEN_NEEDED
		}
		modes[choice.GetAppId()] = mode
	}
	var wishes []*libraryv1.Wish
	for _, id := range slices.Sorted(maps.Keys(modes)) {
		delete(also, id)
		if apps[id].GetShelf() == libraryv1.Shelf_SHELF_HELPER && modes[id] == apps[id].GetMode() {
			// A helper already runs this way. Asking for it gives it a room.
			wishes = append(wishes, &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: id}}})
			continue
		}
		wishes = append(wishes, &libraryv1.Wish{Wish: &libraryv1.Wish_SetMode{SetMode: &libraryv1.SetMode{AppId: id, Mode: modes[id]}}})
	}
	// Keep the app the person asked for first. Existing modes are preserved,
	// and newly needed services appear in the same plan before any work starts.
	for _, id := range slices.Sorted(maps.Keys(also)) {
		wishes = append(wishes, &libraryv1.Wish{Wish: &libraryv1.Wish_SetMode{SetMode: &libraryv1.SetMode{AppId: id, Mode: libraryv1.Mode_MODE_WHEN_NEEDED}}})
	}
	for _, id := range slices.Sorted(maps.Keys(setup.GetRules())) {
		wishes = append(wishes, &libraryv1.Wish{Wish: &libraryv1.Wish_SetRule{SetRule: &libraryv1.SetRule{RuleId: id, Value: setup.GetRules()[id]}}})
	}
	return s.Planner.PlanChange(ctx, wishes)
}

// Export describes this computer in the shape Plan reads. Helpers are left out,
// because they come along by themselves, and so are answers about a person. It
// never holds a key.
func (s *Service) Export(ctx context.Context) (*setupv1.Setup, error) {
	apps, _, err := s.apps(ctx)
	if err != nil {
		return nil, err
	}
	setup := &setupv1.Setup{Rules: map[string]string{}}
	for _, id := range slices.Sorted(maps.Keys(apps)) {
		if app := apps[id]; yours(app) && app.GetMode() != libraryv1.Mode_MODE_UNSPECIFIED {
			setup.Apps = append(setup.Apps, &setupv1.AppChoice{AppId: id, Mode: app.GetMode()})
		}
	}
	for _, one := range s.Rules.read(ctx) {
		if one.changeable() && one.state.Value != "" && !one.words.Personal {
			setup.Rules[one.words.ID] = one.state.Value
		}
	}
	return setup, nil
}
