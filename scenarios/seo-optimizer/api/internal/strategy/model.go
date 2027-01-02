// Package strategy turns scoped evidence into private suggestions. Decisions carry
// no permissions and never certify a deployment, placement, or customer outcome.
package strategy

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"seo-optimizer-api/internal/capture"
	"seo-optimizer-api/internal/workspace"
)

type Check struct {
	ID     string `json:"id"`
	Signal string `json:"signal"`
	Label  string `json:"label"`
	Action string `json:"action"`
	Test   string `json:"test"`
	Seen   string `json:"seen"`
	State  string `json:"state"`
	Source string `json:"source"`
	At     string `json:"at"`
	TTL    int    `json:"ttl"`
}
type Stage struct {
	Name   string  `json:"name"`
	Checks []Check `json:"checks"`
	Open   int     `json:"open"`
}
type Plan struct {
	Goal      string  `json:"goal"`
	Audience  string  `json:"audience"`
	Rival     string  `json:"rival"`
	Question  string  `json:"question"`
	Asset     string  `json:"asset"`
	Measure   string  `json:"measure"`
	Stop      string  `json:"stop"`
	Path      []Stage `json:"path"`
	Owner     string  `json:"owner,omitempty"`
	Review    string  `json:"review,omitempty"`
	Milestone string  `json:"milestone,omitempty"`
	Risk      string  `json:"risk,omitempty"`
}
type Task struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Check       string `json:"check"`
	Source      string `json:"source"`
	Recommended bool   `json:"recommended"`
}
type Decision struct {
	Plan
	PlanRevision int64   `json:"planRevision"`
	Active       int     `json:"active"`
	Tasks        []Task  `json:"tasks"`
	Warning      string  `json:"warning,omitempty"`
	Trial        *Replay `json:"trial,omitempty"`
	Simulated    bool    `json:"simulated,omitempty"`
}

func starter(goal string) Plan {
	if goal == "" {
		goal = "Complete the main action"
	}
	return Plan{Goal: goal, Audience: "Visitors trying to " + goal,
		Rival:    "Compare this path with doing nothing, a free alternative and a direct introduction.",
		Question: "How can I " + goal + "?",
		Asset:    "Try the existing page first. Show the exact steps, the outcome and where it can fail.",
		Measure:  "Count unique completed actions among eligible visitors. Exclude tests, bots and repeat receipts.",
		Stop:     "Pause promotion if the offer is unavailable, the action fails or a simpler alternative works just as well.",
		Path: []Stage{
			{Name: "Verify the path", Checks: []Check{
				{ID: "journey", Signal: "journey", Label: "Try the visitor’s next step", Seen: "A working page alone cannot prove this action.", Action: "Follow the page to “" + goal + "”. Stop before a real submission.", Test: "Repeat the action on phone and desktop. Compare with a failed attempt."}}},
			{Name: "Measure success", Checks: []Check{
				{ID: "receipt", Signal: "completion", Label: "Check completion tracking", Seen: "No independent receipt yet.", Action: "Trace one eligible attempt from arrival through completion in an approved test.", Test: "Require one receipt and verify reloads and failed attempts add none."}}},
			{Name: "Find demand", Checks: []Check{
				{ID: "demand", Signal: "intent", Label: "Identify a real question", Seen: "Search demand is unconfirmed.", Action: "Compare the current page with the strongest free answer to the same question.", Test: "Find a distinct unmet need and a qualified action before adding a page."}}},
		}}
}

var validID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,70}$`)
var signal = regexp.MustCompile(`^[a-z][a-z0-9_]{0,50}$`)

func validSignal(s string) bool {
	switch s {
	case "authority", "grant", "spend", "publish", "contact", "delete":
		return false
	}
	return signal.MatchString(s)
}
func (p Plan) Validate() error {
	if strings.TrimSpace(p.Goal) == "" || len(p.Path) == 0 {
		return errors.New("a goal and at least one step are required")
	}
	seen := map[string]bool{}
	for _, s := range p.Path {
		if len(s.Checks) == 0 || strings.TrimSpace(s.Name) == "" {
			return errors.New("each step needs a title and checks")
		}
		for _, c := range s.Checks {
			if !validID.MatchString(c.ID) || strings.HasPrefix(c.ID, "capture-") || seen[c.ID] || !validSignal(c.Signal) || strings.TrimSpace(c.Label) == "" || strings.TrimSpace(c.Action) == "" || strings.TrimSpace(c.Test) == "" {
				return fmt.Errorf("check %q needs a unique ID, valid signal, label, action and test", c.ID)
			}
			seen[c.ID] = true
		}
	}
	return nil
}
func (c Check) status(now time.Time) string {
	switch c.State {
	case "pass", "fail", "conflict", "stale":
	default:
		return "unknown"
	}
	at, err := time.Parse(time.RFC3339Nano, c.At)
	if err != nil {
		at, err = time.Parse(time.DateOnly, c.At)
	}
	if err != nil || at.After(now) || strings.TrimSpace(c.Source) == "" || strings.TrimSpace(c.Seen) == "" {
		return "unknown"
	}
	if c.TTL < 1 || c.TTL > 365 || now.Sub(at) > time.Duration(c.TTL)*24*time.Hour {
		return "stale"
	}
	return c.State
}

type Observation struct {
	Goal         string `json:"goal"`
	PlanRevision int64  `json:"planRevision"`
	Check
}

func resolve(base Check, observations []Observation, now time.Time) Check {
	// A source can correct itself. A second fresh source cannot silently erase a disagreement.
	bySource := map[string]Check{}
	order := []string{}
	for _, o := range observations {
		if o.ID != base.ID || o.Signal != base.Signal {
			continue
		}
		c := base
		c.State, c.At, c.Source, c.Seen, c.TTL = o.State, o.At, strings.TrimSpace(o.Source), o.Seen, o.TTL
		c.State = c.status(now)
		bySource[c.Source] = c
		order = append(order, c.Source)
	}
	if len(order) == 0 {
		base.State = base.status(now)
		return base
	}
	latest := bySource[order[len(order)-1]]
	var pass, fail *Check
	for _, k := range order {
		c := bySource[k]
		switch c.State {
		case "pass":
			pass = &c
		case "fail":
			fail = &c
		}
	}
	if pass != nil && fail != nil {
		latest.State = "conflict"
		latest.Seen = pass.Seen + " / " + fail.Seen
		latest.Source = pass.Source + " / " + fail.Source
	} else if fail != nil {
		latest = *fail
	} else if pass != nil {
		latest = *pass
	}
	return latest
}

// Keep individual receipts intact. Collapse only identical viewport explanations
// when presenting the combined finding, including captures saved before this change.
func captureDetail(id, detail string) string {
	if id == "browser" && strings.HasPrefix(detail, "Desktop: ") {
		desktop, phone, both := strings.Cut(strings.TrimPrefix(detail, "Desktop: "), " Phone: ")
		if both && desktop == phone {
			return "Both screens · " + desktop
		}
	}
	return detail
}

func nextAction(c Check) (string, string) {
	if c.State == "stale" || c.State == "conflict" {
		return "Recheck · " + c.Label, "Get a fresh independent observation before changing the page."
	}
	if c.State == "unknown" && strings.HasPrefix(c.ID, "capture-") {
		switch c.ID {
		case "capture-browser":
			return "Check both screen sizes", "Retry Capture. If the views are still unavailable, open the page on a phone and a computer and record what you see."
		case "capture-h1":
			return "Find the main heading", "Open the rendered page and inspect the heading before editing the source."
		case "capture-navigation":
			return "Test the remaining links", "Try the unverified links by touch and keyboard. Record where each one lands."
		}
		return "Recheck · " + c.Label, "Get a fresh independent observation before changing the page."
	}
	if c.State == "fail" {
		switch c.ID {
		case "capture-ogImage":
			return "Set the sharing image", "Choose an image that shows the offer and add its public address to og:image. Verify that the image loads before sharing."
		case "capture-imageBytes":
			return "Fix the sharing image", "Check that the image address returns a readable image without signing in."
		}
	}
	return c.Label, c.Action
}

func stages(a capture.Report) []Stage {
	path := Stage{Name: "Check the live page"}
	navigation := false
	hasFragment := slices.ContainsFunc(a.Links, func(l capture.Link) bool { return strings.HasPrefix(l.Href, "#") && len(l.Href) > 1 })
	if a.Status == "imported" {
		path.Name = "Check the imported page"
	}

	for _, x := range a.Checks {
		if x.ID == "navigation" && x.Status == "fail" {
			navigation = true
		}
		if !validID.MatchString(x.ID) {
			continue
		}
		if x.ID == "navigation" && x.Status == "unknown" && !hasFragment {
			continue
		}
		state := x.Status
		if a.Status != "verified" && a.Status != "partial" && !(a.Status == "imported" && state == "fail") {
			state = "unknown"
		}
		path.Checks = append(path.Checks, Check{ID: "capture-" + x.ID, Label: x.Label, Signal: strings.ToLower(strings.ReplaceAll(x.ID, "-", "_")), State: state, Seen: captureDetail(x.ID, x.Detail), Action: "Inspect the affected page and prepare the smallest private correction.", Test: "Check “" + x.Label + "” again on the same released URL and a control page.", At: a.ObservedAt, Source: a.URL, TTL: 7})
	}
	for i, l := range a.Links {
		if navigation || l.Status != "fail" {
			continue
		}
		state := "fail"
		if a.Status != "verified" && a.Status != "partial" && !(a.Status == "imported" && state == "fail") {
			state = "unknown"
		}
		path.Checks = append(path.Checks, Check{ID: fmt.Sprintf("capture-link-%d", i), Signal: "journey", Label: "Check " + l.Label, State: state, Seen: l.Detail + " · " + l.Href, Source: a.URL, At: a.ObservedAt, TTL: 7, Action: "Compare the intended link with its resolved destination before preparing a private repair.", Test: "Open the link on phone and desktop, check destination and keyboard focus."})
	}
	if len(path.Checks) == 0 {
		return nil
	}
	// Prioritize reproducible navigation failures over missing metadata.
	slices.SortStableFunc(path.Checks, func(a, b Check) int {
		rank := func(c Check) int {
			if c.State == "fail" {
				if c.Signal == "navigation" || c.Signal == "journey" {
					return 0
				}
				return 1
			}
			return 2
		}
		return rank(a) - rank(b)
	})
	return []Stage{path}
}

type Preview struct {
	ID     string  `json:"id,omitempty"`
	State  string  `json:"state,omitempty"`
	Rule   *Rule   `json:"rule,omitempty"`
	Probes []Probe `json:"probes,omitempty"`
	Plan   *Plan   `json:"plan,omitempty"`
}

func Project(p workspace.Project, records []workspace.Record, now time.Time) (Decision, error) {
	return Evaluate(p, records, now, Preview{})
}
func Evaluate(p workspace.Project, records []workspace.Record, now time.Time, preview Preview) (Decision, error) {
	d := Decision{Plan: starter(p.Goal), Active: -1}
	var rev int64
	var trial Preview
	var report capture.Report
	expectedURL := p.URL
	if u, err := capture.PublicURL(p.URL); err == nil {
		expectedURL = u.String()
	}
	var observations []Observation
	var latest time.Time
	records = slices.Clone(records)
	slices.SortStableFunc(records, func(a, b workspace.Record) int { return a.UpdatedAt.Compare(b.UpdatedAt) })
	for _, r := range records {
		switch r.Kind {
		case "roadmap":
			if r.Key != "current" {
				continue
			}
			var plan Plan
			if json.Unmarshal(r.Data, &plan) != nil || plan.Validate() != nil {
				d.Warning = "Saved journey is invalid. Edit the strategy to replace it."
				continue
			}
			if plan.Goal != d.Goal || r.UpdatedAt.Before(p.ScopeChangedAt) {
				d.Warning = "This project changed. Review the earlier journey before reusing it."
				continue
			}
			d.Plan = plan
			rev = r.Revision
		case "capture":
			var a capture.Report
			if json.Unmarshal(r.Data, &a) == nil && a.URL != "" && (a.URL == p.URL || a.URL == expectedURL) && (a.ProjectID == p.ID) && r.UpdatedAt.After(latest) {
				report = a
				latest = r.UpdatedAt
			}
		case "trial":
			if r.Key == "current" && !r.UpdatedAt.Before(p.ScopeChangedAt) {
				if json.Unmarshal(r.Data, &trial) != nil {
					trial = Preview{}
				}
			}
		}
	}
	d.PlanRevision = rev
	for _, r := range records {
		if r.Kind != "evidence" || r.UpdatedAt.Before(p.ScopeChangedAt) {
			continue
		}
		var o Observation
		if json.Unmarshal(r.Data, &o) == nil && o.Goal == d.Goal && o.PlanRevision == rev {
			observations = append(observations, o)
		}
	}
	if preview.Plan != nil {
		if err := preview.Plan.Validate(); err != nil {
			return d, err
		}
		if preview.Plan.Goal != d.Goal {
			return d, errors.New("set the project goal to match the journey first")
		}
		d.Plan = *preview.Plan
		d.Simulated = true
		observations = nil
	}
	for i, s := range d.Path {
		for j, c := range s.Checks {
			// Research plans describe what to investigate. Only observations can resolve a check.
			c.State = "unknown"
			d.Path[i].Checks[j] = resolve(c, observations, now)
		}
	}
	// A withheld screenshot or missing metadata must not displace a
	// reproduced failure at the first step of the customer journey.
	page := stages(report)
	state := func(c Check) string {
		if preview.ID == c.ID {
			return preview.State
		}
		if strings.HasPrefix(c.ID, "capture-") {
			return c.status(now)
		}
		return c.State
	}
	if len(page) > 0 && len(d.Path) > 0 &&
		slices.ContainsFunc(d.Path[0].Checks, func(c Check) bool { return state(c) == "fail" }) &&
		!slices.ContainsFunc(page[0].Checks, func(c Check) bool { return state(c) == "fail" && (c.Signal == "navigation" || c.Signal == "journey") }) {
		d.Path = slices.Insert(d.Path, 1, page...)
	} else {
		d.Path = append(page, d.Path...)
	}
	if preview.Rule != nil {
		trial = preview
		d.Simulated = true
	}
	if trial.Rule != nil {
		replay, err := Test(*trial.Rule, trial.Probes)
		if err != nil && preview.Rule != nil {
			return d, err
		}
		if err == nil {
			d.Trial = &replay
		}
	}
	seen := map[string]bool{}
	simulated := false
	var extra *Task
	for i, s := range d.Path {
		d.Path[i].Open = 0
		for j, c := range s.Checks {
			if seen[c.ID] {
				return d, errors.New("duplicate check ID")
			}
			seen[c.ID] = true
			if strings.HasPrefix(c.ID, "capture-") {
				c.State = c.status(now)
			}
			if preview.ID == c.ID {
				if preview.State != "pass" && preview.State != "fail" && preview.State != "unknown" {
					return d, errors.New("choose pass, fail or unknown")
				}
				c.State = preview.State
				c.Seen = "What if · " + c.State
				simulated = true
				d.Simulated = true
			}
			d.Path[i].Checks[j] = c
			if extra == nil && d.Trial != nil && d.Trial.OK && d.Trial.Rule.matches(c.Signal, c.State) {
				extra = &Task{ID: "method-" + c.ID, Title: d.Trial.Rule.Action, Description: "Private investigation · " + c.Seen, Source: c.Source, Check: c.Test}
			}
			if c.State == "pass" {
				continue
			}
			if d.Active < 0 {
				d.Active = i
			}
			d.Path[i].Open++
			title, action := nextAction(c)
			d.Tasks = append(d.Tasks, Task{ID: c.ID, Title: title, Description: strings.TrimSpace(c.Seen + " " + action), Check: c.Test, Source: c.Source, Recommended: i == d.Active && d.Path[i].Open <= 2})
		}
	}
	if preview.ID != "" && !simulated {
		return d, errors.New("unknown evidence key")
	}
	if d.Active < 0 {
		d.Tasks = append(d.Tasks, Task{ID: "review", Title: "Review a small trial", Description: d.Rival, Check: d.Stop, Recommended: true})
	}
	if extra != nil {
		d.Tasks = append(d.Tasks, *extra)
	}
	return d, nil
}
