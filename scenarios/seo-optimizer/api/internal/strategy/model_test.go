package strategy

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"seo-optimizer-api/internal/workspace"
)

var now = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

func record(kind string, data any, offset int) workspace.Record {
	b, err := json.Marshal(data)
	if err != nil {
		panic(err)
	}
	return workspace.Record{Kind: kind, Key: "current", Data: b, Revision: 1, UpdatedAt: now.Add(time.Duration(offset) * time.Second)}
}
func fact(source, state string, offset int) workspace.Record {
	return record("evidence", Observation{Goal: "Reserve a spot", Check: Check{ID: "journey", Signal: "journey", Source: source, State: state, Seen: "Reached booking step", At: "2026-12-31", TTL: 7}}, offset)
}

// [REQ:SEO-STRATEGY]
func TestScopeAndConflicts(t *testing.T) {
	p := workspace.Project{Name: "Training", Goal: "Reserve a spot"}
	first := fact("manual", "fail", -4)
	fixed := fact("manual", "pass", -3)
	other := fact("device", "fail", -2)
	get := func(rs ...workspace.Record) Decision {
		d, err := Project(p, rs, now)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := get(fixed, first)
	if d.Active != 1 || d.Tasks[0].ID != "receipt" {
		t.Fatal(d)
	}
	p.Name = "Completely unrelated title"
	p.UpdatedAt = now
	if !reflect.DeepEqual(get(first, fixed), d) {
		t.Fatal("rename changed a decision")
	}
	if got := get(other, fixed, first); got.Active != 0 || got.Path[0].Checks[0].State != "conflict" {
		t.Fatal(got)
	}
	p.Goal = "Contact trainer"
	if get(fixed).Active != 0 {
		t.Fatal("goal change accepted old evidence")
	}
	p.Goal = "Reserve a spot"
	p.ScopeChangedAt = now
	if get(fixed).Active != 0 {
		t.Fatal("restored goal accepted superseded evidence")
	}
}
func TestExpiry(t *testing.T) {
	for _, x := range []struct {
		at, source, state, want string
		ttl                     int
	}{
		{"2026-12-31", "doc", "pass", "pass", 7},
		{"2026-12-31", "doc", "pass", "stale", 0},
		{"2026-12-21", "doc", "pass", "stale", 7},
		{"2026-12-31", "", "fail", "unknown", 7},
		{"bad", "doc", "fail", "unknown", 7},
		{"2027-01-01", "doc", "pass", "unknown", 7},
		{"2026-12-31", "doc", "pending", "unknown", 7},
	} {
		c := Check{At: x.at, Source: x.source, State: x.state, TTL: x.ttl, Seen: "Measured"}
		if c.status(now) != x.want {
			t.Fatalf("%+v", x)
		}
	}
}
func TestUnseenSignalAndRollback(t *testing.T) {
	p := workspace.Project{Goal: "Compare regional catalog"}
	plan := starter(p.Goal)
	check := &plan.Path[0].Checks[0]
	check.Signal = "language_mapping"
	check.State = "pass"
	check.Source = "untrusted plan"
	check.At = "2026-12-31"
	check.TTL = 7
	rs := []workspace.Record{record("roadmap", plan, -1)}
	d, _ := Project(p, rs, now)
	if d.Active != 0 || d.Path[0].Checks[0].State != "unknown" {
		t.Fatal("a plan certified itself")
	}
	check.State = "fail"
	rs = append(rs, record("evidence", Observation{Goal: p.Goal, PlanRevision: 1, Check: *check}, 0))
	baseline, _ := Project(p, rs, now)
	rule := Rule{Signal: check.Signal, When: "fail", Action: "Compare reciprocal links"}
	trial, err := Project(p, append(rs, record("trial", Preview{Rule: &rule}, 0)), now)
	if err != nil || trial.Active != 0 || len(trial.Tasks) != len(baseline.Tasks)+1 || trial.Tasks[len(trial.Tasks)-1].Title != rule.Action {
		t.Fatal(trial, err)
	}
	if got, _ := Project(p, rs, now); !reflect.DeepEqual(baseline, got) {
		t.Fatal("rollback failed")
	}
	plan.Path[1].Checks[0].ID = check.ID
	if plan.Validate() == nil {
		t.Fatal("duplicate check")
	}
	plan.Path[1].Checks = nil
	if plan.Validate() == nil {
		t.Fatal("empty check group")
	}
}
func TestCapturePriorityAndPreview(t *testing.T) {
	p := workspace.Project{URL: "https://example.org", Goal: "Inspect guide"}
	capture := record("capture", map[string]any{"url": p.URL, "observedAt": "2026-12-31", "status": "partial", "checks": []any{
		map[string]string{"id": "meta", "status": "unknown", "detail": "No source"},
		map[string]string{"id": "navigation", "status": "fail", "detail": "Wrong route"},
	}}, -1)
	rs := []workspace.Record{capture}
	before, _ := Project(p, rs, now)
	if before.Tasks[0].ID != "capture-navigation" {
		t.Fatal(before)
	}
	d, err := Evaluate(p, rs, now, Preview{ID: "capture-navigation", State: "pass"})
	if err != nil || !d.Simulated || d.Tasks[0].ID != "capture-meta" {
		t.Fatal(d, err)
	}
	if after, _ := Project(p, rs, now); !reflect.DeepEqual(before, after) {
		t.Fatal("simulation persisted")
	}
	p.URL = "https://example.org/private"
	if after, _ := Project(p, rs, now); after.Tasks[0].ID != "journey" {
		t.Fatal("incompatible URL")
	}
}
func TestRuleRejection(t *testing.T) {
	var rule Rule
	if json.Unmarshal([]byte(`{"signal":"journey","when":"fail","action":"Check","publish":true}`), &rule) == nil {
		t.Fatal("unknown effect accepted")
	}
	if _, err := Test(Rule{"grant", "fail", "Ask"}, nil); err == nil {
		t.Fatal("reserved signal")
	}
	good := Rule{"journey", "fail", "Check"}
	p := []Probe{{Signal: "journey", State: "fail", Expect: true}}
	if out, _ := Test(good, p); out.OK {
		t.Fatal("no counterexample")
	}
	p = append(p, Probe{Signal: "journey", State: "unknown"})
	if out, _ := Test(good, p); !out.OK {
		t.Fatal(out)
	}
	if out, _ := Test(Rule{"page_load", "fail", "Check"}, p); out.OK {
		t.Fatal("missed working page with broken action")
	}
}

func TestCaptureGuidanceKeepsUncertainty(t *testing.T) {
	if got := captureDetail("browser", "Desktop: Withheld. Phone: Withheld."); got != "Both screens · Withheld." {
		t.Fatal(got)
	}
	mixed := "Desktop: Ready. Phone: Withheld."
	if got := captureDetail("browser", mixed); got != mixed {
		t.Fatal(got)
	}
	for _, tt := range []struct{ id, state, title string }{
		{"capture-browser", "unknown", "Check both screen sizes"},
		{"capture-ogImage", "fail", "Set the sharing image"},
		{"capture-ogImage", "unknown", "Recheck · Sharing image"},
		{"capture-ogImage", "stale", "Recheck · Sharing image"},
	} {
		got, action := nextAction(Check{ID: tt.id, State: tt.state, Label: "Sharing image"})
		if got != tt.title || action == "" {
			t.Fatal(tt, got, action)
		}
	}
}

func TestUnknownCaptureDoesNotHideReproducedFailure(t *testing.T) {
	p := workspace.Project{Goal: "Reserve a spot", URL: "https://example.org"}
	report := record("capture", map[string]any{"url": p.URL, "observedAt": "2026-12-31", "status": "partial", "checks": []any{
		map[string]string{"id": "browser", "status": "unknown", "detail": "Withheld"},
	}}, -1)
	rs := []workspace.Record{report, fact("independent", "fail", -2)}
	d, err := Project(p, rs, now)
	if err != nil || d.Tasks[0].ID != "journey" || d.Tasks[1].ID != "capture-browser" || !d.Tasks[0].Recommended {
		t.Fatal(d, err)
	}
	after, err := Evaluate(p, rs, now, Preview{ID: "journey", State: "pass"})
	if err != nil || after.Tasks[0].ID != "capture-browser" {
		t.Fatal(after, err)
	}
}
