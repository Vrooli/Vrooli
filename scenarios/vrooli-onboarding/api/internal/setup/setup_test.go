package setup

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"google.golang.org/protobuf/proto"
)

var errAway = errors.New("not there")

// clock is a shared clock in memory.
type clock struct {
	jobs map[string]controlplane.Job
	err  error
}

func (c *clock) Jobs(context.Context) ([]controlplane.JobStatus, error) {
	var list []controlplane.JobStatus
	for id, job := range c.jobs {
		list = append(list, controlplane.JobStatus{ID: id, Job: job})
	}
	return list, c.err
}

func (c *clock) SaveJob(_ context.Context, id string, job controlplane.Job) error {
	c.jobs[id] = job
	return nil
}

func (c *clock) RemoveJob(_ context.Context, id string) error {
	if _, ok := c.jobs[id]; !ok {
		return controlplane.ErrNotFound
	}
	delete(c.jobs, id)
	return nil
}

type copies struct {
	plans     []CopyPlan
	health    CopyHealth
	practices []Practice
	err       error
	refused   error
	practised []string
}

func (c *copies) Plans(context.Context) ([]CopyPlan, error)     { return c.plans, c.err }
func (c *copies) Health(context.Context) (CopyHealth, error)    { return c.health, c.err }
func (c *copies) Practices(context.Context) ([]Practice, error) { return c.practices, c.err }
func (c *copies) Practise(_ context.Context, plan, _ string) error {
	c.practised = append(c.practised, plan)
	return c.refused
}

func page(_ context.Context, app, path string) string { return "http://" + app + path }

func yes() *bool { return proto.Bool(true) }
func no() *bool  { return proto.Bool(false) }

func twoHelpers(context.Context) []Helper {
	return []Helper{
		{ID: "claude", Name: "Claude Code", Here: true, SignedIn: yes(), Role: "code.default.claude"},
		{ID: "codex", Name: "Codex", Here: true, SignedIn: no(), Missing: "You are signed out of it.", Role: "code.default"},
	}
}

// house is a computer on which every rule has something that follows it.
type house struct {
	clock     *clock
	copies    *copies
	recipient string
	role      string
	person    string
	quiet     []QuietTime
	heavy     string
	asks      string
}

func newHouse() *house {
	return &house{
		clock: &clock{jobs: map[string]controlplane.Job{}}, copies: &copies{plans: []CopyPlan{{ID: "nightly", On: true, Places: []string{"the USB disk"}}}},
		role: "code.default.claude", person: "osuser:1000", heavy: "off", asks: "off",
	}
}

func (h *house) rules() Rules {
	return Rules{
		"stays-on": StaysOn{Watching: func(context.Context) (bool, error) { return true, nil }},
		"updates":  Updates{Clock: h.clock},
		"copy":     Copy{Copies: h.copies, Page: page},
		"work": Work{
			Role: func(context.Context, string) (string, error) { return h.role, nil }, Helpers: twoHelpers, Page: page,
		},
		"alerts": Alerts{
			Recipient: func(context.Context) (string, error) { return h.recipient, nil },
			Store:     func(_ context.Context, name string) error { h.recipient = name; return nil },
			Person:    func(context.Context) string { return h.person },
		},
		"heavy-jobs": Setting{
			Rule: "heavy-jobs", Value: func(context.Context) (string, error) { return h.heavy, nil },
			Store: func(_ context.Context, value string) error { h.heavy = value; return nil },
		},
		"ask-before-paying": Setting{
			Rule: "ask-before-paying", Value: func(context.Context) (string, error) { return h.asks, nil },
			Store: func(_ context.Context, value string) error { h.asks = value; return nil },
		},
		"quiet": Quiet{Times: func(context.Context) ([]QuietTime, error) { return h.quiet, nil }, Page: page},
		"trust": Trust{Posture: func(context.Context) (string, error) { return "personal", nil }},
	}
}

func said(rules Rules) string {
	wired := map[string]*setupv1.Rule{}
	var all []*setupv1.Rule
	for _, one := range rules.read(context.Background()) {
		wired[one.words.ID] = one.wire()
		all = append(all, wired[one.words.ID])
	}
	pieces, _ := Paragraph(data.Paragraph, wired)
	return Read(pieces, all)
}

func TestTheParagraphSaysHowThisComputerIs(t *testing.T) {
	h := newHouse()
	want := "Vrooli stays on, also when I close it. My apps are updated when I say so. If an update breaks an app, the old one comes back by itself. A copy goes to the USB disk. Jobs are done by Claude Code. My coding agents don't have to ask me before they pay for something. Heavy jobs wait until nothing else needs this computer. They may come from me. Alerts go to the owner of this computer. They may ring at any time. Vrooli is set up for personal use."
	if got := said(h.rules()); got != want {
		t.Errorf("it reads\n%s\nand should read\n%s", got, want)
	}
}

// Whatever this computer can follow, what is left reads as whole sentences.
func TestTheParagraphReadsWellWithAnyRulesMissing(t *testing.T) {
	ids := []string{"stays-on", "updates", "copy", "work", "alerts", "quiet", "trust", "heavy-jobs", "ask-before-paying"}
	h := newHouse()
	for mask := range 1 << len(ids) {
		rules := h.rules()
		for bit, id := range ids {
			if mask&(1<<bit) == 0 {
				delete(rules, id)
			}
		}
		text := said(rules)
		if mask == 0 {
			if text != "" {
				t.Errorf("without rules it says %q", text)
			}
			continue
		}
		if strings.ContainsAny(text, "{}") || strings.Contains(text, "  ") || strings.Contains(text, "..") || strings.TrimSpace(text) != text || !strings.HasSuffix(text, ".") {
			t.Errorf("rules %b read badly: %q", mask, text)
		}
		for _, sentence := range strings.Split(strings.TrimSuffix(text, "."), ". ") {
			if sentence == "" || strings.ToUpper(sentence[:1]) != sentence[:1] {
				t.Errorf("rules %b have half a sentence: %q", mask, sentence)
			}
		}
	}
}

// A rule nobody follows is left out. It is never shown with a made-up answer.
func TestARuleWithoutItsOwnerIsLeftOut(t *testing.T) {
	away := func(context.Context) (bool, error) { return false, errAway }
	for name, provider := range map[string]Provider{
		"stays-on, nobody asked":   StaysOn{},
		"stays-on, no answer":      StaysOn{Watching: away},
		"updates, no clock":        Updates{},
		"updates, clock is broken": Updates{Clock: &clock{err: errAway}},
		"copy, no app":             Copy{},
		"copy, app is silent":      Copy{Copies: &copies{err: errAway}, Page: page},
		"work, no app":             Work{},
		"work, app is silent":      Work{Role: func(context.Context, string) (string, error) { return "", errAway }, Helpers: twoHelpers},
		"work, no agent":           Work{Role: func(context.Context, string) (string, error) { return "code.other", nil }, Helpers: func(context.Context) []Helper { return nil }},
		"alerts, no settings":      Alerts{},
		"alerts, cannot be read":   Alerts{Recipient: func(context.Context) (string, error) { return "", errAway }},
		"quiet, no app":            Quiet{},
		"quiet, app is silent":     Quiet{Times: func(context.Context) ([]QuietTime, error) { return nil, errAway }, Page: page},
		"trust, no settings":       Trust{},
		"trust, cannot be read":    Trust{Posture: func(context.Context) (string, error) { return "", errAway }},
		"trust, unknown word":      Trust{Posture: func(context.Context) (string, error) { return "odd", nil }},
	} {
		t.Run(name, func(t *testing.T) {
			id, _, _ := strings.Cut(name, ",")
			rules := newHouse().rules()
			rules[id] = provider
			if slices.ContainsFunc(rules.read(context.Background()), func(one reading) bool { return one.words.ID == id }) {
				t.Error("it is shown")
			}
			change, err := rules.Plan(context.Background(), id, "sundays")
			if err != nil || change.Blocked == "" || change.Sentence != "" {
				t.Errorf("a change is planned: %+v, %v", change, err)
			}
		})
	}
}

// Whether agents ask before they pay is never passed over in silence, and never
// guessed.
func TestWhatIsNotKnownAboutPayingIsSaid(t *testing.T) {
	h := newHouse()
	rules := h.rules()
	for name, provider := range map[string]Provider{
		"silent": Setting{Rule: "ask-before-paying", Value: func(context.Context) (string, error) { return "", errAway }},
		"odd":    Setting{Rule: "ask-before-paying", Value: func(context.Context) (string, error) { return "maybe", nil }},
		"broken": broken{},
	} {
		rules["ask-before-paying"] = provider
		if got := said(rules); !strings.Contains(got, "It is not known whether my coding agents ask me before they pay for something.") {
			t.Errorf("%s: it reads %q", name, got)
		}
		if change, err := rules.Plan(context.Background(), "ask-before-paying", "on"); err != nil || change.Blocked == "" {
			t.Errorf("%s: a change is planned: %+v, %v", name, change, err)
		}
		if service, _ := newService(h); service != nil {
			service.Rules = rules
			if exported, err := service.Export(context.Background()); err != nil || exported.GetRules()["ask-before-paying"] != "" || len(exported.GetRules()) == 0 {
				t.Errorf("%s: it is handed on: %v, %v", name, exported, err)
			}
		}
	}
	rules["ask-before-paying"] = Setting{Rule: "ask-before-paying"}
	if got := said(rules); strings.Contains(got, "before they pay") {
		t.Errorf("nothing follows it, and it is said: %q", got)
	}
}

type stuck struct{}

func (stuck) Read(context.Context) (State, error) { select {} }

type broken struct{}

func (broken) Read(context.Context) (State, error) { panic("not built") }

func TestAnOwnerThatHangsOrBreaksCostsOnlyItsOwnRule(t *testing.T) {
	rules := newHouse().rules()
	rules["trust"] = broken{}
	rules["quiet"] = stuck{}
	began := time.Now()
	if got := said(rules); !strings.HasSuffix(got, "Alerts go to the owner of this computer.") {
		t.Errorf("it reads %q", got)
	}
	if time.Since(began) > 2*readTimeout {
		t.Error("one rule held the page")
	}
}

func TestEveryRuleThatCanBeChangedIsChanged(t *testing.T) {
	for _, change := range []struct{ rule, value, sentence, reads string }{
		{"updates", "sundays", "Your apps are updated on Sundays at 04:00.", "on Sundays at 04:00"},
		{"updates", "nightly", "Your apps are updated every night at 04:00.", "every night at 04:00"},
		{"alerts", "osuser:1000", "Alerts go to osuser:1000.", "me"},
		{"heavy-jobs", "on", "Heavy jobs may come from me and my coding agents.", "me and my coding agents"},
		{"ask-before-paying", "on", "Your coding agents ask you before they pay for something.", "My coding agents ask me before they pay for something"},
	} {
		h := newHouse()
		rules := h.rules()
		ctx := context.Background()
		planned, err := rules.Plan(ctx, change.rule, change.value)
		if err != nil || planned.Blocked != "" || planned.Sentence != change.sentence {
			t.Errorf("%s=%s is planned as %+v, %v", change.rule, change.value, planned, err)
		}
		if err := rules.Set(ctx, change.rule, change.value); err != nil {
			t.Fatal(err)
		}
		state, err := rules.readOne(ctx, change.rule)
		if err != nil || state.Value != change.value || state.Label != change.reads {
			t.Errorf("%s reads %+v, %v", change.rule, state, err)
		}
		if again, _ := rules.Plan(ctx, change.rule, change.value); again.Sentence != "" || again.Blocked != "" {
			t.Errorf("saying it again is a change: %+v", again)
		}
		// The way back is a wish like any other.
		if back, _ := rules.Plan(ctx, change.rule, planned.Before); back.Sentence == "" {
			t.Errorf("there is no way back to %q", planned.Before)
		}
	}
}

func TestUpdatesAreAJobOnTheClock(t *testing.T) {
	h := newHouse()
	updates := Updates{Clock: h.clock}
	if err := updates.Set(context.Background(), "sundays"); err != nil {
		t.Fatal(err)
	}
	words := WordsFor("updates")
	job := h.clock.jobs[words.Job.ID]
	if !job.On || job.App != words.Job.App || !slices.Equal(job.Command, words.Job.Command) || job.Schedule.At != "04:00" || !slices.Equal(job.Schedule.Days, []string{"sun"}) {
		t.Errorf("the clock has %+v", job)
	}
	for range 2 {
		if err := updates.Set(context.Background(), "ask"); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.clock.jobs) != 0 {
		t.Error("the job is still on the clock")
	}
}

func TestTemporaryPaymentPauseIsNotAPermanentSwitch(t *testing.T) {
	h := newHouse()
	h.asks = "paused"
	s, _ := newService(h)
	rule, err := s.Rules.readOne(t.Context(), "ask-before-paying")
	if err != nil || rule.Value != "" || !strings.Contains(rule.Label, "paused") || len(rule.Answers) != 2 {
		t.Fatalf("payment pause: %+v, %v", rule, err)
	}
	exported, err := s.Export(t.Context())
	if _, ok := exported.GetRules()["ask-before-paying"]; ok || err != nil {
		t.Fatalf("pause exported: %v, %v", exported, err)
	}
	for _, value := range []string{"on", "off"} {
		change, err := s.Rules.Plan(t.Context(), "ask-before-paying", value)
		if err != nil || change.Sentence == "" || change.Before != "" {
			t.Errorf("pause cannot be restored as a permanent switch: %+v, %v", change, err)
		}
	}
}

func TestATimeThatWasSetElsewhereIsKept(t *testing.T) {
	h := newHouse()
	id := WordsFor("updates").Job.ID
	h.clock.jobs[id] = controlplane.Job{On: true, Schedule: operatorstate.ClockTimes{At: "13:30", Days: []string{"mon", "fri"}}}
	rules := h.rules()
	state, err := rules.readOne(context.Background(), "updates")
	if err != nil || state.Label != "on Mondays and Fridays at 13:30" {
		t.Fatalf("it reads %+v, %v", state, err)
	}
	if err := rules.Set(context.Background(), "updates", "ask"); err != nil {
		t.Fatal(err)
	}
	if err := (Updates{Clock: h.clock}).Set(context.Background(), state.Value); err != nil {
		t.Fatal(err)
	}
	if got := h.clock.jobs[id].Schedule; got.At != "13:30" || !sameDays(got.Days, []string{"fri", "mon"}) {
		t.Errorf("going back gives %+v", got)
	}
	for _, wrong := range []string{"", "25:00 ", "04:00", "04:00 someday"} {
		if err := (Updates{Clock: h.clock}).Set(context.Background(), wrong); err == nil {
			t.Errorf("%q is taken as a time", wrong)
		}
	}
}

func TestWhoDoesTheWorkIsChangedInItsApp(t *testing.T) {
	rules := newHouse().rules()
	state, err := rules.readOne(context.Background(), "work")
	if err != nil || state.Value != "claude" || len(state.Answers) != 0 || state.Href == "" {
		t.Errorf("it reads %+v, %v", state, err)
	}
	h := newHouse()
	h.role = "code.other"
	if state, err := h.rules().readOne(context.Background(), "work"); err != nil || state.Label != "one of your coding agents" {
		t.Errorf("without a fixed agent it reads %+v, %v", state, err)
	}
	if err := rules.Set(context.Background(), "work", "codex"); err == nil {
		t.Error("it is changed from here")
	}
	h.role = "code.default"
	if state, err := h.rules().readOne(t.Context(), "work"); err != nil || state.Label != "Codex once it is ready" {
		t.Errorf("signed-out agent was offered as ready: %+v, %v", state, err)
	}
}

func TestOnlyAPersonChoosesWhoGetsAlerts(t *testing.T) {
	h := newHouse()
	h.person = ""
	h.recipient = "somebody"
	change, _ := h.rules().Plan(context.Background(), "alerts", owner)
	if change.Blocked == "" {
		t.Error("a program changes who gets the alerts")
	}
	// Somebody at the first computer may change it, but alerts do not reach them here.
	h.person, h.recipient = "other-computer:osuser:1000", ""
	far, err := h.rules()["alerts"].Read(context.Background())
	if err != nil || len(far.Answers) != 1 || far.Answers[0].Value != owner || far.Answers[0].Blocked != "" {
		t.Errorf("from another computer it offers %+v, %v", far.Answers, err)
	}
	h.person = "osuser:1000"
	if err := h.rules().Set(context.Background(), "alerts", owner); err != nil || h.recipient != "" {
		t.Errorf("the owner is stored as %q, %v", h.recipient, err)
	}
}

func TestQuietHoursAreSaidInWords(t *testing.T) {
	everyDay := func(start, end string) []QuietTime {
		var times []QuietTime
		for day := range 7 {
			times = append(times, QuietTime{Weekday: day, Start: start, End: end})
		}
		return times
	}
	for want, times := range map[string][]QuietTime{
		"at any time": nil,
		"at any time, except from 22:00 to 07:00":              everyDay("22:00", "07:00"),
		"at any time, except from 22:00 to 07:00 on some days": everyDay("22:00", "07:00")[:5],
		"at any time, except in my quiet hours":                append(everyDay("22:00", "07:00"), QuietTime{Start: "12:00", End: "13:00"}),
	} {
		h := newHouse()
		h.quiet = times
		if state, _ := h.rules()["quiet"].Read(context.Background()); state.Label != want || state.Href != "http://notification-hub/settings" {
			t.Errorf("it reads %+v, want %q", state, want)
		}
	}
}

func TestWhenInWords(t *testing.T) {
	for want, days := range map[string][]string{
		"every day at 02:00": nil, "every weekday at 02:00": {"fri", "mon", "tue", "wed", "thu"}, "on Sundays at 02:00": {"sun"}, "on Mondays, Wednesdays and Sundays at 02:00": {"sun", "wed", "mon"},
	} {
		if got := When(operatorstate.ClockTimes{At: "02:00", Days: days}); got != want {
			t.Errorf("%v is %q, want %q", days, got, want)
		}
	}
}

// computer is a list of apps, and a planner that keeps what was asked.
type computer struct {
	apps   []*libraryv1.App
	wishes []*libraryv1.Wish
}

func (c *computer) ThisComputer() *libraryv1.Computer { return &libraryv1.Computer{Name: "Desk"} }
func (c *computer) Apps(_ context.Context, request *libraryv1.ListAppsRequest) (*libraryv1.ListAppsResponse, error) {
	// One app a page, so that a reader that forgets the next page is found out.
	at := 0
	if request.GetPageToken() != "" {
		at = slices.IndexFunc(c.apps, func(app *libraryv1.App) bool { return app.Id == request.GetPageToken() })
	}
	answer := &libraryv1.ListAppsResponse{Site: &libraryv1.SiteStatus{Reachable: true}}
	if at < len(c.apps) {
		answer.Apps = c.apps[at : at+1]
	}
	if at+1 < len(c.apps) {
		answer.NextPageToken = c.apps[at+1].Id
	}
	return answer, nil
}

func (c *computer) PlanChange(_ context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error) {
	c.wishes = wishes
	return &libraryv1.PlanChangeResponse{}, nil
}

func app(id string, shelf libraryv1.Shelf, mode libraryv1.Mode) *libraryv1.App {
	return &libraryv1.App{Id: id, Name: strings.ToUpper(id), Shelf: shelf, Mode: mode, HasScreen: true}
}

func newService(h *house, apps ...*libraryv1.App) (*Service, *computer) {
	list := &computer{apps: apps}
	return New(Config{
		Library: list, Planner: list, Rules: h.rules(), Helpers: twoHelpers, Copies: h.copies, Page: page,
		Look:       func(context.Context) Seen { return Seen{System: "Linux", MemoryBytes: 32 << 30, FreeDisk: 5 << 30} },
		Unfinished: func(context.Context) (bool, error) { return false, nil },
	}), list
}

const (
	alwaysOn    = libraryv1.Mode_MODE_ALWAYS_ON
	whenNeeded  = libraryv1.Mode_MODE_WHEN_NEEDED
	yoursShelf  = libraryv1.Shelf_SHELF_YOURS
	offeredHere = libraryv1.Shelf_SHELF_AVAILABLE
)

func TestSetupSaysHowFarThisComputerIs(t *testing.T) {
	service, list := newService(newHouse())
	standing := func() setupv1.SetupStanding {
		answer, err := service.Get(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return answer.GetStanding()
	}
	if got := standing(); got != setupv1.SetupStanding_SETUP_STANDING_NEW {
		t.Errorf("an empty computer is %s", got)
	}
	list.apps = []*libraryv1.App{app("notes", yoursShelf, whenNeeded)}
	if got := standing(); got != setupv1.SetupStanding_SETUP_STANDING_SET_UP {
		t.Errorf("a computer with an app is %s", got)
	}
	service.Unfinished = func(context.Context) (bool, error) { return true, nil }
	if got := standing(); got != setupv1.SetupStanding_SETUP_STANDING_INTERRUPTED {
		t.Errorf("a cut off change leaves it %s", got)
	}
}

// Every rule is either in the paragraph as something to press, or in the list.
func TestEveryRuleIsShownOnce(t *testing.T) {
	service, _ := newService(newHouse())
	answer, err := service.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pressed := map[string]bool{}
	for _, piece := range answer.GetParagraph() {
		pressed[piece.GetRuleId()] = true
	}
	shown := map[string]int{}
	for _, rule := range answer.GetRules() {
		shown[rule.GetId()]++
		if !pressed[rule.GetId()] || (len(rule.GetChoices()) == 0 && rule.GetHref() == "") {
			t.Errorf("%s is no press", rule.GetId())
		}
	}
	for _, rule := range answer.GetMoreRules() {
		shown[rule.GetId()]++
	}
	for _, words := range data.Rules {
		if shown[words.ID] != 1 {
			t.Errorf("%s is shown %d times", words.ID, shown[words.ID])
		}
	}
}

func TestWhatCouldNotBeSeenIsSaid(t *testing.T) {
	for _, helpers := range [][]Helper{nil, {}} {
		list := findings(Seen{}, helpers)
		if last := list[len(list)-1]; last.GetId() != "helpers" || last.GetKnown() != (helpers != nil) {
			t.Errorf("missing or empty list: %v", last)
		}
	}
	helper := []Helper{{ID: "grok", Name: "Grok", Here: true}, {ID: "away", Name: "Away", Missing: "It is not on this computer yet."}}
	list := findings(Seen{}, helper)
	known := map[string]bool{}
	for _, finding := range list {
		known[finding.GetId()] = finding.GetKnown()
	}
	for _, id := range []string{"system", "memory", "disk", "watching", "helper-grok"} {
		if value, there := known[id]; !there || value {
			t.Errorf("%s: there %v, known %v", id, there, value)
		}
	}
	if _, there := known["helper-away"]; there {
		t.Error("an agent that is not here is said to be found")
	}
	if WireHelpers(helper, "")[0].SignedIn != nil {
		t.Error("a sign-in nobody could see is given as an answer")
	}
}

func TestTheRevisionMovesWithTheRulesAndNotWithFreeMemory(t *testing.T) {
	h := newHouse()
	service, _ := newService(h)
	read := func() string {
		answer, err := service.Get(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return answer.GetRevision()
	}
	first := read()
	service.Look = func(context.Context) Seen { return Seen{System: "Linux", FreeMemoryBytes: 1 << 30} }
	if read() != first {
		t.Error("free memory changes it")
	}
	if err := h.rules().Set(context.Background(), "updates", "nightly"); err != nil {
		t.Fatal(err)
	}
	if read() == first {
		t.Error("another rule does not change it")
	}
}

func words(wishes []*libraryv1.Wish) string {
	var all []string
	for _, wish := range wishes {
		if mode := wish.GetSetMode(); mode != nil {
			all = append(all, mode.GetAppId()+"="+strings.TrimPrefix(mode.GetMode().String(), "MODE_"))
		} else {
			all = append(all, "rule "+wish.GetSetRule().GetRuleId()+"="+wish.GetSetRule().GetValue())
		}
	}
	return strings.Join(all, ", ")
}

func TestASetupBecomesWishesInOneOrder(t *testing.T) {
	service, list := newService(newHouse(), app("web-console", offeredHere, 0), app("audio-tools", yoursShelf, whenNeeded))
	setup := &setupv1.Setup{
		Apps:  []*setupv1.AppChoice{{AppId: "zeta"}, {AppId: "alpha", Mode: alwaysOn}},
		Rules: map[string]string{"updates": "sundays", "alerts": "owner"},
		// One needs an app that is not here, one is there already.
		Wants: []string{"talk", "fix-code"},
	}
	for range 5 {
		if _, err := service.Plan(context.Background(), setup); err != nil {
			t.Fatal(err)
		}
		if got, want := words(list.wishes), "alpha=ALWAYS_ON, audio-tools=WHEN_NEEDED, web-console=ALWAYS_ON, zeta=WHEN_NEEDED, rule alerts=owner, rule updates=sundays"; got != want {
			t.Fatalf("it asks for %s, want %s", got, want)
		}
	}
	if _, err := service.Plan(context.Background(), &setupv1.Setup{Wants: []string{"fly"}}); !errors.Is(err, ErrUnknownWant) {
		t.Errorf("an unknown wish gives %v", err)
	}
}

func TestRepeatingAWishLetsTheLibraryFinishAStoppedApp(t *testing.T) {
	selected := app("web-console", yoursShelf, alwaysOn)
	selected.State = libraryv1.AppState_APP_STATE_STOPPED
	service, list := newService(newHouse(), selected)
	if _, err := service.Plan(t.Context(), &setupv1.Setup{Wants: []string{"fix-code"}}); err != nil {
		t.Fatal(err)
	}
	if got := words(list.wishes); got != "web-console=ALWAYS_ON" {
		t.Fatalf("saved mode hid an incomplete start: %q", got)
	}
}

func TestWhatIsSaidAboutAnAppWinsOverAWish(t *testing.T) {
	service, list := newService(newHouse(), app("web-console", offeredHere, 0))
	if _, err := service.Plan(context.Background(), &setupv1.Setup{Wants: []string{"fix-code"}, Apps: []*setupv1.AppChoice{{AppId: "web-console", Mode: whenNeeded}}}); err != nil {
		t.Fatal(err)
	}
	if got := words(list.wishes); got != "web-console=WHEN_NEEDED" {
		t.Errorf("it asks for %s", got)
	}
}

func TestAnExportHoldsNothingAboutAPerson(t *testing.T) {
	h := newHouse()
	h.recipient = "osuser:1000"
	service, _ := newService(h, app("notes", yoursShelf, alwaysOn), app("clock", libraryv1.Shelf_SHELF_HELPER, whenNeeded), app("old", libraryv1.Shelf_SHELF_PUT_AWAY, libraryv1.Mode_MODE_PUT_AWAY))
	setup, err := service.Export(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(setup.GetApps()) != 1 || setup.GetApps()[0].GetAppId() != "notes" || setup.GetApps()[0].GetMode() != alwaysOn {
		t.Errorf("the apps are %v", setup.GetApps())
	}
	// Who does the work is kept by another app, so it is not ours to hand on.
	if want := map[string]string{"updates": "ask", "heavy-jobs": "off", "ask-before-paying": "off"}; !maps.Equal(setup.GetRules(), want) {
		t.Errorf("the rules are %v, want %v", setup.GetRules(), want)
	}
	if strings.Contains(setup.String(), "1000") {
		t.Error("it names the person")
	}
}

func TestAWishSaysWhyItCannotBeHad(t *testing.T) {
	service, _ := newService(newHouse(), app("web-console", offeredHere, 0))
	list, err := service.Wants(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(wants) {
		t.Fatalf("%d of %d wishes", len(list), len(wants))
	}
	for _, want := range list {
		if want.GetAvailable() != (want.GetAppId() == "web-console") || want.GetAvailable() == (want.GetWhyNot() != "") {
			t.Errorf("%v", want)
		}
	}
}

func TestRecoveryIsSaidOnlyAfterAPracticeThatWorked(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	good, bad := Practice{Worked: true, At: now.Add(-48 * time.Hour)}, Practice{At: now}
	for name, one := range map[string]struct {
		copies    *copies
		available bool
		trouble   string
		practised bool
		running   bool
	}{
		"no app":            {nil, false, "The app that keeps your copies does not answer, so we cannot say whether there is one.", false, false},
		"silent":            {&copies{err: errAway}, false, "The app that keeps your copies does not answer, so we cannot say whether there is one.", false, false},
		"no copy":           {&copies{}, true, "No automatic backup is scheduled to a known destination.", false, false},
		"plan is off":       {&copies{plans: []CopyPlan{{Places: []string{"disk"}}}}, true, "No automatic backup is scheduled to a known destination.", false, false},
		"never finished":    {&copies{plans: []CopyPlan{{On: true, Places: []string{"disk"}}}}, true, "No copy was finished yet.", false, false},
		"never practised":   {&copies{plans: []CopyPlan{{On: true, Places: []string{"disk"}}}, health: CopyHealth{LastAt: now}}, true, "", false, false},
		"practised":         {&copies{plans: []CopyPlan{{On: true, Places: []string{"disk"}}}, health: CopyHealth{LastAt: now}, practices: []Practice{good, {Running: true}}}, true, "", true, true},
		"failed after that": {&copies{plans: []CopyPlan{{On: true, Places: []string{"disk"}}}, health: CopyHealth{LastAt: now}, practices: []Practice{good, bad}}, true, "The last practice did not work.", true, false},
		"partial backup":    {&copies{plans: []CopyPlan{{On: true, Places: []string{"disk"}}}, health: CopyHealth{LastAt: now, Failed: true}, practices: []Practice{good}}, true, "A recent backup run failed for some or all of its items. Check the copies before relying on them.", true, false},
		"late":              {&copies{plans: []CopyPlan{{On: true, Places: []string{"disk"}}}, health: CopyHealth{LastAt: now, Late: 2}}, true, "Not everything was copied in time.", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			service, _ := newService(newHouse())
			service.Copies = nil
			if one.copies != nil {
				service.Copies = one.copies
			}
			answer, err := service.Recovery(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if answer.GetAvailable() != one.available || answer.GetTrouble() != one.trouble || (answer.GetPracticedAt() != nil) != one.practised || answer.GetPracticeRunning() != one.running {
				t.Errorf("it says %v", answer)
			}
		})
	}
}

func TestAPracticeStartsOnceAndSaysWhyNot(t *testing.T) {
	h := newHouse()
	service, _ := newService(h)
	service.settle = time.Second
	if err := service.StartPractice(context.Background()); err != nil || !slices.Equal(h.copies.practised, []string{"nightly"}) {
		t.Fatalf("it practises %v, %v", h.copies.practised, err)
	}
	for want, change := range map[error]func(*copies){
		ErrPracticeDenied: func(c *copies) { c.refused = errAway },
		ErrPractisingNow:  func(c *copies) { c.practices = []Practice{{Running: true}} },
		ErrNoCopies:       func(c *copies) { c.plans = nil },
		ErrCopiesSilent:   func(c *copies) { c.err = errAway },
	} {
		h := newHouse()
		change(h.copies)
		service, _ := newService(h)
		service.settle = time.Second
		if err := service.StartPractice(context.Background()); !errors.Is(err, want) {
			t.Errorf("it says %v, want %v", err, want)
		}
	}
}

type goodbye struct {
	installed Installed
	changes   []HostChange
	err       error
}

func (g goodbye) Installed(context.Context) (Installed, error)      { return g.installed, nil }
func (g goodbye) HostChanges(context.Context) ([]HostChange, error) { return g.changes, g.err }
func (goodbye) Command() string                                     { return "vrooli uninstall --plan" }
func (goodbye) State(context.Context) (LeavingState, error) {
	return LeavingState{Hostname: "studio-pc", Scope: "all"}, nil
}
func (goodbye) Plan(context.Context, string, bool) (LeavingPlan, error) {
	return LeavingPlan{ID: "plan-1", ReviewVersion: "review-1", Hostname: "studio-pc", Scope: "all", ApplyCommand: "vrooli uninstall --apply plan-1"}, nil
}
func (goodbye) Confirm(context.Context, string, string, string, bool) (LeavingPlan, error) {
	return LeavingPlan{ID: "plan-1", ReviewVersion: "review-1", Hostname: "studio-pc", Scope: "all", Recheck: "still matches", ApplyCommand: "vrooli uninstall --apply plan-1"}, nil
}
func (goodbye) Execute(_ context.Context, request LeavingRunRequest) (LeavingRun, error) {
	if request.ApproveIrreversible {
		return LeavingRun{PlanID: request.PlanID, ReviewVersion: request.ReviewVersion, Hostname: "studio-pc", Scope: "all", Complete: true, Outcome: "removed", Message: "Removed.", ReclaimableBytes: 12}, nil
	}
	return LeavingRun{PlanID: request.PlanID, ReviewVersion: request.ReviewVersion, Hostname: "studio-pc", Complete: false, Outcome: "partial", Message: "Stopped partway."}, nil
}
func (goodbye) Verify(_ context.Context, request LeavingRunRequest) (LeavingRun, error) {
	return LeavingRun{PlanID: request.PlanID, ReviewVersion: request.ReviewVersion, Hostname: "studio-pc", Complete: true, Message: "Every frozen entry was observed gone."}, nil
}
func (goodbye) Resume(context.Context) (*LeavingResume, error) { return nil, nil }

func TestLeavingSaysWhatGoesWhatStaysAndWhatCannotBeUndone(t *testing.T) {
	service, _ := newService(newHouse())
	service.Leaving = goodbye{installed: Installed{Programs: 2, Files: 1, Folders: 3, Services: 1, Packages: []string{"ripgrep"}, Kept: []string{"git"}, DataFolder: "/home/me/.vrooli"}, changes: []HostChange{{Name: "swap", Description: "More memory.", Known: true}, {Name: "limits", Description: "More files."}}}
	answer, err := service.GetLeaving(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	read := func(items []*setupv1.LeavingItem) string {
		var all []string
		for _, item := range items {
			all = append(all, item.GetLabel()+": "+item.GetDetail())
		}
		return strings.Join(all, "\n")
	}
	if goes := read(answer.GetGoes()); !strings.Contains(goes, "2 programs") || !strings.Contains(goes, "1 file and 3 folders") || !strings.Contains(goes, "ripgrep") || strings.Contains(goes, "git") {
		t.Errorf("goes:\n%s", goes)
	}
	if stays := read(answer.GetStays()); !strings.Contains(stays, "git") || !strings.Contains(stays, "/home/me/.vrooli") {
		t.Errorf("stays:\n%s", stays)
	}
	if rest := read(answer.GetCannotUndo()); rest != "swap: More memory.\nlimits: More files. We could not check whether this was done." {
		t.Errorf("cannot be undone:\n%s", rest)
	}
	if len(answer.GetPutBack()) != 0 || answer.GetCommand() != "vrooli uninstall --plan" {
		t.Errorf("%v", answer)
	}
	service.Leaving = goodbye{err: errAway}
	if answer, err := service.GetLeaving(context.Background()); err != nil || len(answer.GetCannotUndo()) != 1 {
		t.Errorf("without the checks it says %v, %v", answer, err)
	}
}

func boolRef(value bool) *bool { return &value }

func TestLeavingPlansAndConfirmsThroughReviewedVersion(t *testing.T) {
	service, _ := newService(newHouse())
	service.Leaving = goodbye{}
	plan, err := service.PlanLeaving(context.Background(), &setupv1.PlanLeavingRequest{Scope: "runtime", KeepData: boolRef(true)})
	if err != nil || plan.GetPlanId() != "plan-1" || plan.GetReviewVersion() != "review-1" || plan.GetApplyCommand() == "" {
		t.Fatalf("plan = %v, %v", plan, err)
	}
	if _, err := service.PlanLeaving(context.Background(), &setupv1.PlanLeavingRequest{Scope: "everything"}); !errors.Is(err, ErrLeavingInvalid) {
		t.Errorf("bad scope error = %v", err)
	}
	if _, err := service.ConfirmLeaving(context.Background(), &setupv1.ConfirmLeavingRequest{PlanId: "plan-1", ReviewVersion: "review-1", ConfirmName: "studio-pc", KeepData: boolRef(true)}); err != nil {
		t.Errorf("confirm: %v", err)
	}
	if _, err := service.ConfirmLeaving(context.Background(), &setupv1.ConfirmLeavingRequest{PlanId: "plan-1", ConfirmName: "studio-pc"}); !errors.Is(err, ErrLeavingInvalid) {
		t.Errorf("missing review version = %v", err)
	}
}

func TestWishesRequireAScreenAndJobServices(t *testing.T) {
	target := wants[0]
	here := app(target.App, offeredHere, 0)
	service, list := newService(newHouse(), here)
	service.JobApps = func(id string) []string {
		if id == target.App {
			return []string{"copy-service"}
		}
		return nil
	}
	read := func() *setupv1.Want {
		all, err := service.Wants(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return all[0]
	}
	if want := read(); want.Available || !strings.Contains(want.WhyNot, "copy-service") {
		t.Errorf("no copy service: %v", want)
	}
	list.apps = append(list.apps, app("copy-service", yoursShelf, alwaysOn))
	here.HasScreen = false
	if want := read(); want.Available || !strings.Contains(want.WhyNot, "screen") {
		t.Errorf("no screen: %v", want)
	}
	here.HasScreen = true
	if !read().Available {
		t.Fatal("now both are available")
	}
	if _, err := service.Plan(t.Context(), &setupv1.Setup{Wants: []string{target.ID}}); err != nil || len(list.wishes) != 1 {
		t.Fatalf("the existing service must stay on: %v, %v", list.wishes, err)
	}
}

func TestChoosingAnExistingHelperActuallyGivesItARoom(t *testing.T) {
	at := slices.IndexFunc(wants, func(w wantData) bool { return !w.StaysOn })
	service, list := newService(newHouse(), app(wants[at].App, libraryv1.Shelf_SHELF_HELPER, whenNeeded))
	_, err := service.Plan(t.Context(), &setupv1.Setup{Wants: []string{wants[at].ID}})
	if err != nil || len(list.wishes) != 1 || list.wishes[0].GetAddApp().GetAppId() != wants[at].App {
		t.Fatalf("a chosen helper needs a room: %v, %v", list.wishes, err)
	}
}

func TestRefusedSiteListNeverPromisesDownloads(t *testing.T) {
	got := siteFinding(&libraryv1.SiteStatus{Reachable: true, RefusedReason: "Signature check failed."})
	if !strings.Contains(got.Detail, "Signature check failed") || strings.Contains(got.Detail, "can be added") {
		t.Fatal(got)
	}
}
