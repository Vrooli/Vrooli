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
	helpers := s.Helpers(ctx)
	answer := &setupv1.GetSetupResponse{Computer: s.Library.ThisComputer(), Standing: setupv1.SetupStanding_SETUP_STANDING_NEW, Helpers: WireHelpers(helpers, ""), Findings: append(findings(s.Look(ctx), helpers), siteFinding(site))}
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
	for _, one := range s.Rules.read(ctx) {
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
	finding := &setupv1.Finding{Id: "site", Label: "vrooli.com", Detail: "It does not answer. What is on this computer still works.", Known: true}
	if site.GetReachable() {
		finding.Detail = "It answers, so new apps can be added."
	}
	return finding
}

// revision names what a person sees, so a screen can tell that something changed.
// Free memory moves all the time and is left out.
func revision(answer *setupv1.GetSetupResponse) string {
	quiet := proto.CloneOf(answer)
	quiet.Findings, quiet.Revision = nil, ""
	text, _ := proto.MarshalOptions{Deterministic: true}.Marshal(quiet)
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:8])
}

func (s *Service) apps(ctx context.Context) (map[string]*libraryv1.App, *libraryv1.SiteStatus, error) {
	apps, request := map[string]*libraryv1.App{}, &libraryv1.ListAppsRequest{Shelves: []libraryv1.Shelf{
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
		request.PageToken = page.GetNextPageToken()
	}
}

func yours(app *libraryv1.App) bool { return app.GetShelf() == libraryv1.Shelf_SHELF_YOURS }

// Wants answers "What do you want?".
func (s *Service) Wants(ctx context.Context) ([]*setupv1.Want, error) {
	apps, _, err := s.apps(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]*setupv1.Want, 0, len(wants))
	for _, want := range wants {
		app := apps[want.App]
		one := &setupv1.Want{Id: want.ID, Sentence: want.Sentence, AppId: want.App, NeedsToStayOn: want.StaysOn, Available: app != nil}
		if app == nil {
			one.WhyNot = "The app for this is not on this computer, and vrooli.com does not offer it now."
		} else {
			one.AppName, one.Room = app.GetName(), app.GetRoom()
		}
		list = append(list, one)
	}
	return list, nil
}

// Plan turns a described setup into one plan. The same setup gives the same plan,
// whoever sends it and in whatever order it was written.
func (s *Service) Plan(ctx context.Context, setup *setupv1.Setup) (*libraryv1.PlanChangeResponse, error) {
	apps, _, err := s.apps(ctx)
	if err != nil {
		return nil, err
	}
	modes := map[string]libraryv1.Mode{}
	for _, id := range setup.GetWants() {
		at := slices.IndexFunc(wants, func(want wantData) bool { return want.ID == id })
		if at < 0 {
			return nil, fmt.Errorf("%w: %q", ErrUnknownWant, id)
		}
		want := wants[at]
		if app := apps[want.App]; app != nil && yours(app) && (!want.StaysOn || app.GetMode() == libraryv1.Mode_MODE_ALWAYS_ON) {
			continue // It is here, and it runs as this wish needs.
		}
		if want.StaysOn || modes[want.App] == libraryv1.Mode_MODE_ALWAYS_ON {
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
		wishes = append(wishes, &libraryv1.Wish{Wish: &libraryv1.Wish_SetMode{SetMode: &libraryv1.SetMode{AppId: id, Mode: modes[id]}}})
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
		if one.changeable() && !one.words.Personal {
			setup.Rules[one.words.ID] = one.state.Value
		}
	}
	return setup, nil
}
