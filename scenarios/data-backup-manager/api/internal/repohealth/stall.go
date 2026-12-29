package repohealth

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"data-backup-manager/internal/backupage"

	"github.com/vrooli/api-core/operatordecision"
)

const (
	// NoticeInterval is how often a lasting condition is repeated.
	NoticeInterval = 24 * time.Hour
	// byHandInterval is how often plans without a schedule are mentioned.
	byHandInterval = 7 * 24 * time.Hour
	// MinStallThreshold is the shortest silence worth telling the operator about.
	MinStallThreshold = 48 * time.Hour
)

// StallThreshold is how long a plan may go without a successful backup before it
// counts as stalled: twice its schedule, never less than 48 hours. A plan with
// no (or an unreadable) schedule uses 48 hours.
func StallThreshold(schedule string) time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(schedule))
	if err != nil || d <= 0 {
		return MinStallThreshold
	}
	if t := 2 * d; t > MinStallThreshold {
		return t
	}
	return MinStallThreshold
}

// PlanStatus is what the notice evaluator needs to know about one plan.
type PlanStatus struct {
	PlanID   string
	Name     string
	Enabled  bool
	Schedule string
	Items    []ItemStatus
	// TargetCount is how many items the plan names, Unprotected how many of
	// them have no other recent copy.
	TargetCount int
	Unprotected int
	// Waiting are the unanswered questions about this plan's destinations.
	Waiting []Question
}

// Question is one the operator was asked and has not answered.
type Question struct{ ID, Subject string }

// ItemStatus is one item of a plan. Zero times mean there is no good backup.
type ItemStatus struct {
	Target, App string
	// LastGood is the newest good backup on the destinations of this plan,
	// Anywhere the newest one of any plan.
	LastGood, Anywhere time.Time
	// PlannedSince is from when a first backup was due.
	PlannedSince time.Time
	// Gone means the app no longer has it, or never had it.
	Gone bool
}

func (i ItemStatus) late(now time.Time, threshold time.Duration) bool {
	since := i.LastGood
	if since.IsZero() {
		since = i.PlannedSince
	}
	return !i.Gone && !since.IsZero() && now.Sub(since) > threshold
}

// Notice is one operator notification the evaluator wants sent.
type Notice struct {
	Key      string
	Kind     string
	Category string
	Title    string
	Body     string
	Urgency  string
}

// Notice kinds and their hub categories.
const (
	KindStalled          = "stalled"
	KindDisabledUnprotec = "disabled_unprotected"
	KindExceptionActive  = "exception_active"

	CategoryStalled          = "backup-stalled"
	CategoryDisabledUnprotec = "backup-plan-disabled"
	CategoryExceptionActive  = "backup-exception-active"
)

// NoticeState records when each notice key was last sent.
type NoticeState map[string]time.Time

// due reports whether a repeating notice should be sent now.
func (s NoticeState) due(key string, now time.Time, interval time.Duration) bool {
	last, ok := s[key]
	return !ok || now.Sub(last) >= interval
}

// maxAppsInNotice keeps a notice readable on a phone.
const maxAppsInNotice = 25

// EvaluateStalled returns the notices about apps whose last good backup is too
// old. A plan is judged by each of its items, not by its newest one: a single
// fresh item says nothing about the others. All scheduled plans share one daily
// notice, because they usually stop for the same reason. An open question has a
// notice of its own for all plans it holds up. Plans that only run by hand are
// mentioned once a week, so they do not bury the ones that should have run.
func EvaluateStalled(now time.Time, plans []PlanStatus, state NoticeState) []Notice {
	var out []Notice
	var scheduled, byHand lateApps
	var questions []Question // In the order of the plans.
	held := map[string]*lateApps{}
	for _, p := range plans {
		if !p.Enabled {
			continue
		}
		for _, q := range p.Waiting {
			if held[q.ID] == nil {
				held[q.ID] = &lateApps{}
				questions = append(questions, q)
			}
			held[q.ID].add(now, p)
		}
		switch {
		case len(p.Waiting) > 0:
		case strings.TrimSpace(p.Schedule) == "":
			byHand.add(now, p)
		default:
			scheduled.add(now, p)
		}
	}
	for _, q := range questions {
		if key := KindStalled + ":" + q.ID; held[q.ID].any() && state.due(key, now, NoticeInterval) {
			out = append(out, held[q.ID].notice(now, key, "",
				fmt.Sprintf("I asked you a question about this and it is still waiting for your answer: %q.", q.Subject)))
		}
	}
	if key := KindStalled + "-scheduled"; scheduled.any() && state.due(key, now, NoticeInterval) {
		out = append(out, scheduled.notice(now, key, "",
			"Nothing is waiting on you in the inbox. The backups are tried again on their schedule; if these ages keep growing, something stops them."))
	}
	for target := range scheduled.late {
		delete(byHand.late, target) // Said once is enough.
	}
	if key := KindStalled + "-by-hand"; byHand.any() && state.due(key, now, byHandInterval) {
		n := byHand.notice(now, key, " in plans without a schedule", "These plans run only when you start them. Give them a schedule if they should keep up by themselves.")
		n.Urgency = "normal"
		out = append(out, n)
	}
	return out
}

// lateApps collects the late items of one or more plans.
type lateApps struct {
	late    map[string]backupage.Item // By target; its newest good backup anywhere.
	copies  map[string]backupage.Item // Late here, although there is a recent one elsewhere.
	gone    map[string]bool
	plans   []string
	noOther bool
}

func (l *lateApps) add(now time.Time, p PlanStatus) {
	if l.late == nil {
		l.late, l.copies, l.gone = map[string]backupage.Item{}, map[string]backupage.Item{}, map[string]bool{}
	}
	threshold := StallThreshold(p.Schedule)
	found := false
	for _, item := range p.Items {
		switch {
		case item.Gone && !item.Anywhere.IsZero():
			l.gone[item.Target] = true
		case !item.late(now, threshold):
		case !item.Anywhere.IsZero() && now.Sub(item.Anywhere) <= threshold:
			l.copies[item.Target], found = backupage.Item{App: item.App, LastGood: item.LastGood}, true
		default:
			l.late[item.Target], found = backupage.Item{App: item.App, LastGood: item.Anywhere}, true
		}
	}
	if found {
		l.plans = append(l.plans, p.Name)
		l.noOther = l.noOther || p.Unprotected > 0
	}
}

func (l *lateApps) any() bool { return len(l.late)+len(l.copies) > 0 }

func (l *lateApps) notice(now time.Time, key, which, next string) Notice {
	apps := backupage.ByApp(slices.Collect(maps.Values(l.late)))
	copies := backupage.ByApp(slices.Collect(maps.Values(l.copies)))
	var title string
	var body []string
	if len(apps) > 0 {
		title = fmt.Sprintf("%d %s%s %s no recent good backup, %s", len(apps), operatordecision.Plural(len(apps), "app", "apps"), which, operatordecision.Plural(len(apps), "has", "have"), oldest(apps, now))
		body = append(body, "Age of the last good backup:\n- "+backupage.List(apps, now, maxAppsInNotice, "\n- "))
	} else {
		title = fmt.Sprintf("A second copy%s is out of date for %d %s", which, len(copies), operatordecision.Plural(len(copies), "app", "apps"))
	}
	if len(copies) > 0 {
		body = append(body, "Backed up recently, but not to every place the plan names (age there):\n- "+backupage.List(copies, now, maxAppsInNotice, "\n- "))
	}
	if n := len(l.gone); n > 0 {
		body = append(body, fmt.Sprintf("Not counted: %d %s no longer there. Earlier backups are kept.", n, operatordecision.Plural(n, "item that is", "items that are")))
	}
	slices.Sort(l.plans)
	body = append(body, operatordecision.Plural(len(l.plans), "Plan", "Plans")+": "+strings.Join(l.plans, ", ")+".", next)
	urgency := "normal"
	if l.noOther {
		urgency = "high"
	}
	return Notice{Key: key, Kind: KindStalled, Category: CategoryStalled, Urgency: urgency, Title: title, Body: strings.Join(body, "\n\n")}
}

func oldest(apps []backupage.App, now time.Time) string {
	at, never := time.Time{}, 0
	for _, app := range apps {
		if app.Never > 0 {
			never++
		}
		if !app.Oldest.IsZero() && (at.IsZero() || app.Oldest.Before(at)) {
			at = app.Oldest
		}
	}
	switch {
	case at.IsZero():
		return "never backed up"
	case never > 0:
		return fmt.Sprintf("the oldest from %s ago, %d never backed up in full", backupage.Days(now, at), never)
	default:
		return fmt.Sprintf("the oldest from %s ago", backupage.Days(now, at))
	}
}

// EvaluateDisabledUnprotected returns one consolidated notice, sent once per
// distinct set of switched-off plans, for plans that are disabled yet protect
// items nothing else protects. A silent disabled plan was the failure this
// feature exists to prevent.
func EvaluateDisabledUnprotected(plans []PlanStatus, state NoticeState) (Notice, bool) {
	var rows []PlanStatus
	for _, p := range plans {
		if !p.Enabled && p.Unprotected > 0 {
			rows = append(rows, p)
		}
	}
	if len(rows) == 0 {
		return Notice{}, false
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].PlanID < rows[j].PlanID })
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, fmt.Sprintf("%s:%d", r.PlanID, r.Unprotected))
	}
	sum := sha256.Sum256([]byte(strings.Join(ids, ",")))
	key := KindDisabledUnprotec + ":" + hex.EncodeToString(sum[:8])
	if _, sent := state[key]; sent {
		return Notice{}, false
	}
	lines := make([]string, 0, len(rows))
	for i, r := range rows {
		if i == 8 {
			lines = append(lines, fmt.Sprintf("and %d more", len(rows)-8))
			break
		}
		lines = append(lines, fmt.Sprintf("%s (%d %s)", r.Name, r.Unprotected, operatordecision.Plural(r.Unprotected, "item", "items")))
	}
	return Notice{
		Key: key, Kind: KindDisabledUnprotec, Category: CategoryDisabledUnprotec, Urgency: "normal",
		Title: fmt.Sprintf("%d switched-off backup %s protect things nothing else protects", len(rows), operatordecision.Plural(len(rows), "plan", "plans")),
		Body: "These backup plans are turned off, and the items in them have no other backup copy, so those items are not being backed up at all: " +
			strings.Join(lines, "; ") + ". I will not repeat this unless the list changes. Turn a plan back on if it should be running.",
	}, true
}

// EvaluateExceptionActive returns the standing warning for a destination whose
// backups run under recorded exceptions, at most once per day.
func EvaluateExceptionActive(now time.Time, destinationID, driveName string, active []Exception, state NoticeState) (Notice, bool) {
	if len(active) == 0 {
		return Notice{}, false
	}
	key := KindExceptionActive + ":" + destinationID
	if !state.due(key, now, NoticeInterval) {
		return Notice{}, false
	}
	first := active[0]
	for _, e := range active {
		if e.ApprovedAt.Before(first.ApprovedAt) {
			first = e
		}
	}
	return Notice{
		Key: key, Kind: KindExceptionActive, Category: CategoryExceptionActive, Urgency: "low",
		Title: fmt.Sprintf("Backups to %s run with %d accepted unreadable %s", driveName, len(active), operatordecision.Plural(len(active), "file", "files")),
		Body: fmt.Sprintf("Backups to %s are running, but %d unreadable leftover %s you accepted on %s still %s on the drive. Any other unreadable file, or a change to these, stops backups and I will ask again. A repair or a fresh backup set would remove this warning.",
			driveName, len(active), operatordecision.Plural(len(active), "file", "files"), first.ApprovedAt.Format("2 Jan"), operatordecision.Plural(len(active), "sits", "sit")),
	}, true
}
