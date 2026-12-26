package office

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// Planning durations are estimates. A date never proves readiness or approval.
//
//go:embed planning.json
var planJSON []byte

type QuestionChange struct {
	Shop      string            `json:"shop"`
	From      string            `json:"from"`
	Due       string            `json:"due"`
	Source    string            `json:"source"`
	Questions map[string]string `json:"questions"`
}
type rules struct {
	Play struct {
		Cutoff                    string
		Days, Minimum, Permission int
	}
	Papers map[string]struct {
		Days  int
		After string
	}
	Shops   map[string]struct{ Build, Form, Review int }
	Changes []QuestionChange
}

var policy = func() rules {
	var r rules
	if err := json.Unmarshal(planJSON, &r); err != nil {
		panic(err)
	}
	return r
}()

// ApplyChanges returns a copy so a later read cannot mutate the base catalog.
func ApplyChanges(shop ramp.Shop, now time.Time) (ramp.Shop, []QuestionChange) {
	var changes []QuestionChange
	for _, c := range policy.Changes {
		if c.Shop != shop.ID || c.From > now.UTC().Format(time.DateOnly) {
			continue
		}
		if len(changes) == 0 {
			shop.Questions = maps.Clone(shop.Questions)
			if shop.Questions == nil {
				shop.Questions = map[string]string{}
			}
		}
		maps.Copy(shop.Questions, c.Questions)
		c.Questions = maps.Clone(c.Questions)
		changes = append(changes, c)
	}
	return shop, changes
}

type PlayRecord struct {
	Since   string `json:"since"`
	People  int    `json:"people"`
	Checked string `json:"checked"`
	Access  bool   `json:"access"`
}
type PlayStatus struct {
	Today    string `json:"today"`
	Earliest string `json:"earliest,omitempty"`
	PlayRecord
	Minimum  int    `json:"minimum"`
	Duration int    `json:"duration"`
	Day      int    `json:"day"`
	Ends     string `json:"ends,omitempty"`
	Reason   string `json:"reason"`
	Required bool   `json:"required"`
	Pending  bool   `json:"pending"`
}

func date(t time.Time) string { return t.UTC().Format(time.DateOnly) }

func days(from, to string) int {
	a, e1 := time.Parse(time.DateOnly, from)
	b, e2 := time.Parse(time.DateOnly, to)
	if e1 != nil || e2 != nil {
		return 0
	}
	return int(b.Sub(a).Hours() / 24)
}

var appID = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,99}$")

func saveTest(d *State, e Edit, now time.Time) (string, error) {
	r := e.Test
	if !appID.MatchString(e.ID) || !requiresTest(*d, e.ID, now) || r.People < 0 || r.People > 1000000 {
		return "", ErrInvalid
	}
	if d.Play == nil {
		d.Play = map[string]PlayRecord{}
	}
	if r.People < policy.Play.Minimum {
		r.Since = ""
	} else if !validTestStart(d, e.ID, r, now) {
		return "", ErrInvalid
	}
	if r.Access && days(r.Since, date(now)) < policy.Play.Days {
		return "", ErrInvalid
	}
	r.Checked = date(now)
	d.Play[e.ID] = r
	return fmt.Sprintf("%s · Play test · %d opted in", e.ID, r.People), nil
}

// A cohort cannot predate the account or the last reported loss of quorum.
// Both the form and the write path use this boundary.
func earliestStart(d State, id string) string {
	old := d.Play[id]
	if old.People < policy.Play.Minimum {
		return max(d.Seller.PlayJoined, old.Checked)
	}
	return max(d.Seller.PlayJoined, old.Since)
}

func validTestStart(d *State, id string, r PlayRecord, now time.Time) bool {
	_, err := time.Parse(time.DateOnly, r.Since)
	return err == nil && r.Since <= date(now) && r.Since >= earliestStart(*d, id)
}

func playStatus(d State, app string, now time.Time) *PlayStatus {
	p := policy.Play
	t := &PlayStatus{Today: date(now), Earliest: earliestStart(d, app), PlayRecord: d.Play[app], Minimum: p.Minimum, Duration: p.Days}
	switch {
	case d.Seller.Kind == "company":
		t.Reason = "Company account. The personal account test is skipped."
	case d.Seller.Kind != "me":
		t.Reason = "Choose who’s selling before planning the test."
	case d.Seller.PlayJoined != "" && d.Seller.PlayJoined <= p.Cutoff:
		t.Reason = "This personal account predates the testing requirement."
	default:
		t.Required = true
		t.Pending = !t.Access
		if t.People < p.Minimum {
			t.Reason = fmt.Sprintf("Keep the same %d people opted in for %d uninterrupted days.", p.Minimum, p.Days)
			break
		}
		start, _ := time.Parse(time.DateOnly, t.Since)
		t.Ends = date(start.AddDate(0, 0, p.Days))
		t.Day = min(p.Days, max(1, days(t.Since, date(now))+1))
		switch {
		case t.Access:
			t.Reason = "Production access recorded by the operator."
		case date(now) >= t.Ends:
			t.Reason = "Confirm continuous participation and record Google’s production decision."
		case t.Checked < date(now):
			t.Reason = "Check that the same testers are still opted in."
		default:
			t.Reason = "Keep the same testers opted in until the end of the test."
		}
	}
	return t
}

type Segment struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Days int    `json:"days"`
}
type Opening struct {
	Date  string      `json:"date"`
	Days  int         `json:"days"`
	Steps []Segment   `json:"steps"`
	Play  *PlayStatus `json:"play,omitempty"`
}

func (o *Opening) add(label, kind string, n int) {
	if n <= 0 {
		return
	}
	o.Days += n
	o.Steps = append(o.Steps, Segment{label, kind, n})
}

// Independent paperwork can proceed in parallel. Only the longest chain
// determines the opening estimate. A completed account still depends on
// its seller's business number when the seller is a company.
func Estimate(d State, papers []Paper, shop, app, platform string, paid bool, now time.Time) *Opening {
	durations, known := policy.Shops[shop]
	if !known || d.Seller.Kind == "" {
		return nil
	}

	result := longestWait(d, papers, shop, platform, paid, now)
	// An empty attendance report does not imply that a test build exists.
	if shop != "play" || d.Play[app].People == 0 {
		result.add("Prepare and check", "a", durations.Build)
		result.add("Your store page", "y", durations.Form)
	}
	if shop == "play" {
		t := playStatus(d, app, now)
		result.Play = t
		if t.Pending {
			remaining := t.Duration
			if t.Ends != "" {
				// The cohort is already running while the seller finishes
				// paperwork. Only the portion beyond that wait extends the plan.
				remaining = max(0, days(date(now), t.Ends)-result.Days)
			}
			result.add("Closed test", "w", remaining)
			result.add("Production access", "w", policy.Play.Permission)
		}
	}
	result.add("Store review", "w", durations.Review)
	result.Date = date(now.AddDate(0, 0, max(0, result.Days-1)))
	return result
}

func requiresTest(d State, id string, now time.Time) bool {
	return d.Seller.Kind == "me" && playStatus(d, id, now).Required
}

func longestWait(d State, papers []Paper, shop, platform string, paid bool, now time.Time) *Opening {
	chain := paperChain(papers, now)
	result := &Opening{}
	for _, p := range papers {
		if !applies(p, shop, platform, paid) {
			continue
		}
		branch := &Opening{}
		chain(p.ID, branch)
		if branch.Days > result.Days {
			result = branch
		}
	}

	return result
}

func paperChain(papers []Paper, now time.Time) func(string, *Opening) {
	available := map[string]Paper{}
	for _, p := range papers {
		available[p.ID] = p
	}
	var chain func(string, *Opening)
	chain = func(id string, line *Opening) {
		p, ok := available[id]
		if !ok {
			return
		}
		step := policy.Papers[id]
		if step.After != "" {
			chain(step.After, line)
		}
		if p.State == "ok" || p.State == "soon" {
			return
		}
		wait := max(1, step.Days)
		if p.FollowUp != "" {
			wait = max(1, days(date(now), p.FollowUp))
		}
		line.add(p.Name, "w", wait)
	}

	return chain
}

func applies(p Paper, shop, platform string, paid bool) bool {
	if !slices.Contains(p.Shops, shop) {
		return false
	}
	if slices.Contains([]string{"bank", "applepay", "googlepay"}, p.ID) && !paid {
		return false
	}
	return p.ID != "signature" || platform == "windows" || platform == "win"
}

func (o *Opening) TestParts() []ramp.Part {
	if o == nil || o.Play == nil || !o.Play.Pending {
		return nil
	}
	return []ramp.Part{{Who: "you", OfficeID: "play", What: o.Play.Reason, Minutes: 2, Proof: "Google Play Console production access"}}
}

func ChangeNotices(shop ramp.Shop, draft *ramp.Listing, now time.Time) (ramp.Shop, []QuestionChange) {
	shop, changes := ApplyChanges(shop, now)
	if draft == nil {
		return shop, changes
	}
	for _, c := range changes {
		for key := range c.Questions {
			if strings.TrimSpace(draft.Facts[key].Value) != "" {
				delete(c.Questions, key)
			}
		}
	}
	return shop, slices.DeleteFunc(changes, func(c QuestionChange) bool { return len(c.Questions) == 0 })
}
