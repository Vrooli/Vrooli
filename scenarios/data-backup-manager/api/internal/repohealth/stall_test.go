package repohealth

import (
	"strings"
	"testing"
	"time"
)

func daysAgo(days int) time.Time { return fixedNow.AddDate(0, 0, -days) }

// backedUp is an item whose only good backup, everywhere, is days old.
func backedUp(target, app string, days int) ItemStatus {
	return ItemStatus{Target: target, App: app, LastGood: daysAgo(days), Anywhere: daysAgo(days), PlannedSince: daysAgo(100)}
}

func daily(name string, items ...ItemStatus) PlanStatus {
	return PlanStatus{PlanID: name, Name: name, Enabled: true, Schedule: "24h", Items: items, TargetCount: len(items)}
}

func TestStalledNoticeGivesTheAgeOfEachAppsLastGoodBackup(t *testing.T) {
	never := ItemStatus{Target: "w", App: "wallet", PlannedSince: daysAgo(5)}
	notices := EvaluateStalled(fixedNow, []PlanStatus{
		// One fresh item must not hide the old one next to it.
		daily("files", backedUp("a", "mail", 12), backedUp("b", "clock", 0), never),
		daily("databases", backedUp("c", "notes", 7), backedUp("a", "mail", 12)),
	}, NoticeState{})
	if len(notices) != 1 {
		t.Fatalf("notices = %+v, want one for everything that shares a cause", notices)
	}
	n := notices[0]
	if n.Category != CategoryStalled || n.Title != "3 apps have no recent good backup, the oldest from 12 days ago, 1 never backed up in full" {
		t.Fatalf("title = %q (%s)", n.Title, n.Category)
	}
	if !strings.Contains(n.Body, "- wallet: never\n- mail: 12 days\n- notes: 7 days") || !strings.Contains(n.Body, "Plans: databases, files.") {
		t.Fatalf("body = %q", n.Body)
	}
	if strings.Contains(n.Body, "clock") {
		t.Fatalf("an app with a fresh backup is listed: %q", n.Body)
	}
}

func TestStalledNoticeStaysAwayWhenNothingIsLate(t *testing.T) {
	young := ItemStatus{Target: "n", App: "new", PlannedSince: fixedNow.Add(-time.Hour)}
	notThere := ItemStatus{Target: "r", App: "mail", PlannedSince: daysAgo(100), Gone: true}
	disappeared := backedUp("s", "mail", 40)
	disappeared.Gone = true
	off := daily("off", backedUp("x", "old", 90))
	off.Enabled = false
	weekly := daily("weekly", backedUp("y", "archive", 10))
	weekly.Schedule = "168h"
	if got := EvaluateStalled(fixedNow, []PlanStatus{daily("a", backedUp("m", "mail", 1), young, notThere, disappeared), off, weekly}, NoticeState{}); len(got) != 0 {
		t.Fatalf("notices = %+v", got)
	}
	got := EvaluateStalled(fixedNow, []PlanStatus{daily("a", backedUp("m", "mail", 9), notThere, disappeared)}, NoticeState{})
	if len(got) != 1 || !strings.Contains(got[0].Body, "- mail: 9 days\n") || !strings.Contains(got[0].Body, "Not counted: 1 item that is no longer there") {
		t.Fatalf("notices = %+v, want the file that disappeared told apart from a late backup", got)
	}
}

func TestStalledNoticeTellsALateSecondCopyFromNoBackup(t *testing.T) {
	item := backedUp("a", "mail", 30)
	item.Anywhere = fixedNow.Add(-time.Hour)
	got := EvaluateStalled(fixedNow, []PlanStatus{daily("second-disk", item)}, NoticeState{})
	if len(got) != 1 || got[0].Title != "A second copy is out of date for 1 app" || !strings.Contains(got[0].Body, "- mail: 30 days") {
		t.Fatalf("notices = %+v", got)
	}
}

func TestStalledNoticesRepeatDailyAndForPlansWithoutAScheduleWeekly(t *testing.T) {
	asked := daily("elements", backedUp("e", "codex", 82))
	asked.Waiting = []Question{{ID: "q1", Subject: "Backups to the Elements drive have been stopped for 82 days"}}
	byHand := daily("by-hand", backedUp("h", "archive", 40), backedUp("m", "mail", 9))
	byHand.Schedule = ""
	plans := []PlanStatus{daily("scheduled", backedUp("m", "mail", 9)), asked, byHand}
	state := NoticeState{}
	titlesAt := func(at time.Time) string {
		var titles []string
		for _, n := range EvaluateStalled(at, plans, state) {
			titles = append(titles, n.Title)
			state[n.Key] = at
			if strings.Contains(n.Body, "elements") && !strings.Contains(n.Body, "still waiting for your answer") {
				t.Errorf("the notice omits the open question: %q", n.Body)
			}
		}
		return strings.Join(titles, " | ")
	}
	first := titlesAt(fixedNow)
	for _, want := range []string{"1 app has no recent good backup, the oldest from 82 days ago", "1 app has no recent", "1 app in plans without a schedule has no recent"} {
		if !strings.Contains(first, want) {
			t.Errorf("first notices %q omit %q", first, want)
		}
	}
	if again := titlesAt(fixedNow.Add(23 * time.Hour)); again != "" {
		t.Errorf("repeated within a day: %q", again)
	}
	if next := titlesAt(fixedNow.Add(24 * time.Hour)); strings.Count(next, "|") != 1 || strings.Contains(next, "without a schedule") {
		t.Errorf("after a day = %q, want the two scheduled ones", next)
	}
	if later := titlesAt(fixedNow.AddDate(0, 0, 7)); !strings.Contains(later, "without a schedule") {
		t.Errorf("after a week = %q", later)
	}
}

// A question is about a destination. Eleven plans that write to it were eleven
// notices a day about one question.
func TestOneQuestionIsOneNoticeHoweverManyPlansItHoldsUp(t *testing.T) {
	disk, other := Question{ID: "q1", Subject: "The drive needs a repair"}, Question{ID: "q2", Subject: "The second drive is full"}
	waiting := func(p PlanStatus, on ...Question) PlanStatus { p.Waiting = on; return p }
	plans := []PlanStatus{
		waiting(daily("mail", backedUp("m", "mail", 9)), disk),
		waiting(daily("photos", backedUp("p", "photos", 12)), disk, other),
		waiting(daily("fresh", backedUp("f", "clock", 0)), disk),
	}
	state := NoticeState{}
	got := EvaluateStalled(fixedNow, plans, state)
	if len(got) != 2 {
		t.Fatalf("notices = %+v, want one for each question", got)
	}
	n := got[0]
	if n.Title != "2 apps have no recent good backup, the oldest from 12 days ago" ||
		!strings.Contains(n.Body, "Plans: mail, photos.") || !strings.Contains(n.Body, `"The drive needs a repair"`) {
		t.Fatalf("notice = %+v", n)
	}
	if !strings.Contains(got[1].Body, "Plan: photos.") || !strings.Contains(got[1].Body, `"The second drive is full"`) {
		t.Fatalf("notice = %+v", got[1])
	}
	for _, sent := range got {
		state[sent.Key] = fixedNow
	}
	plans = append(plans, waiting(daily("late", backedUp("l", "letters", 30)), disk))
	if again := EvaluateStalled(fixedNow.Add(time.Hour), plans, state); len(again) != 0 {
		t.Fatalf("another plan brought the same question up again on the same day: %+v", again)
	}
}
