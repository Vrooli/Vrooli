package requests

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/goals"
	"personal-planner/internal/placement"
	"personal-planner/internal/placement/autoplace"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/workspace"
)

// Portfolio never calls Planner: Planner reads Portfolio's schedule
// (internal/portfoliosync) and, on every placement pass, turns what it asks
// of the owner into time requests from the apps that own them:
//   - owner actions become requests from "portfolio", due on their Portfolio
//     day (an appointment strongly prefers its stated time);
//   - recurring operator time of an active line becomes one request per
//     occurrence in this week and the next, each due by the end of its week;
//   - Content Desk owner work Portfolio relays becomes requests from
//     "content-desk".
//
// From there they are flexible work like any app's, under the owner's
// per-app policy. Milestones and reviews are day markers, not time.
const (
	portfolioApp   = "portfolio"
	contentDeskApp = "content-desk"
)

// PortfolioSource is the placement contributor that reads Portfolio.
type PortfolioSource struct{ Clock schedule.Clock }

var _ autoplace.Contributor = PortfolioSource{}

// Sync upserts a request for each owner action and each piece of open
// Content Desk work in the saved Portfolio schedule. When the schedule says
// something is gone, its request is withdrawn; an unreadable or stale
// schedule withdraws nothing.
func (p PortfolioSource) Sync(ctx context.Context, pass *autoplace.Pass) error {
	store := &Store{clock: p.Clock, newID: uuid.NewString}
	view, err := portfolioread.NewScheduleStore(pass.Tx).CurrentAt(ctx, pass.Now)
	if err != nil {
		return err
	}
	feed := view.Shown()
	if feed == nil || !portfolioread.ScheduleAvailable(feed) {
		return nil
	}
	plan := portfolioread.PlanFrom(feed)
	location, err := workspace.ReadTimezone(ctx, pass.Tx, pass.Owner)
	if err != nil {
		return err
	}
	want := map[string]map[string]Input{portfolioApp: {}, contentDeskApp: {}}
	contentDesk := portfolioread.ContentDeskOwnerWork(feed)
	events := plan.Actions
	lineTitles := map[string]string{}
	for _, event := range events {
		if event.Line != "" && event.Title != "" {
			lineTitles[event.Line+"\x00"+event.Milestone] = event.Title
		}
	}
	contentLines := map[string]bool{}
	for _, item := range contentDesk {
		in := contentDeskInput(item, lineTitles[item.Line+"\x00"+item.Milestone])
		want[contentDeskApp][in.ExternalID] = in
		if item.Line != "" {
			contentLines[item.Line+"\x00"+item.Milestone] = true
		}
	}
	for _, event := range events {
		// Content Desk work arrives as Content Desk's own request above.
		if contentLines[event.Line+"\x00"+event.Milestone] {
			continue
		}
		in := actionInput(event)
		want[portfolioApp][in.ExternalID] = in
	}
	for _, recurring := range plan.Recurring {
		// A held or parked line asks for no time until it is active again.
		if recurring.LineStatus != "" && recurring.LineStatus != "active" {
			continue
		}
		for _, in := range recurringInputs(recurring, pass.Now.In(location)) {
			want[portfolioApp][in.ExternalID] = in
		}
	}
	// Portfolio's lines become this workspace's goals, and its milestones their
	// milestones. The owner is unknown on the first pass of a fresh workspace, so
	// the projection simply waits for it; otherwise Portfolio stays the source of
	// the framing while the owner stays the source of completion.
	if pass.Owner != "" {
		if err := goals.SyncPortfolio(ctx, pass.Tx, pass.Owner, pass.Now.Unix(), PortfolioGoalLines(plan.Milestones)); err != nil {
			return err
		}
	}
	for app, inputs := range want {
		registered, err := requestingApp(app)
		if err != nil {
			return err
		}
		for _, in := range inputs {
			in, err := validate(registered, in)
			if err != nil {
				// A row Planner cannot represent is skipped, not withdrawn.
				continue
			}
			if _, err := store.upsertTx(ctx, pass.Tx, app, in); err != nil {
				return err
			}
		}
		open, err := loadRows(ctx, pass.Tx, `WHERE r.app_id=? AND r.status='open'`, app)
		if err != nil {
			return err
		}
		for _, r := range open {
			if _, still := inputs[r.externalID]; !still {
				if _, err := store.withdrawTx(ctx, pass.Tx, app, r.externalID); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// PortfolioGoalLines groups Portfolio's dated milestones into the lines the
// goals projection turns into goals. Order follows Portfolio's own.
func PortfolioGoalLines(milestones []portfolioread.Milestone) []goals.PortfolioLine {
	byLine := map[string]*goals.PortfolioLine{}
	var order []string
	for _, m := range milestones {
		if m.Line == "" || m.ID == "" {
			continue
		}
		line, ok := byLine[m.Line]
		if !ok {
			title := m.LineTitle
			if title == "" {
				title = m.Line
			}
			line = &goals.PortfolioLine{Ref: m.Line, Title: title}
			byLine[m.Line] = line
			order = append(order, m.Line)
		}
		line.Milestones = append(line.Milestones, goals.PortfolioMilestone{Ref: m.Ref, Title: m.Title, DueDate: m.Date})
	}
	out := make([]goals.PortfolioLine, 0, len(order))
	for _, ref := range order {
		out = append(out, *byLine[ref])
	}
	return out
}

func (PortfolioSource) Shapes(context.Context, *autoplace.Pass) (map[string]autoplace.Shape, error) {
	return nil, nil
}

func (PortfolioSource) Items(context.Context, *autoplace.Pass) ([]placement.Item, error) {
	return nil, nil
}

func (PortfolioSource) Settle(context.Context, *autoplace.Pass) error { return nil }

// actionInput is a Portfolio owner action as a request, due on its
// Portfolio day, its published effort long or the kind's default. An
// appointment keeps its day and strongly prefers its stated time.
func actionInput(event portfolioread.ActionableEvent) Input {
	in := Input{ExternalID: externalID(event.ID), Title: clip(event.Title, maxTitleRunes), Note: clip(event.Action, maxNoteRunes),
		Kind: "action", DueDate: event.DueDate}
	if in.Title == "" {
		in.Title = clip(event.Action, maxTitleRunes)
	}
	if event.EffortMinutes != nil && *event.EffortMinutes > 0 {
		in.Minutes = min(*event.EffortMinutes, maxMinutes)
	}
	if event.TimeMeaning == portfolioread.TimeAppointment {
		start, err := time.ParseInLocation(time.DateOnly, event.DueDate, event.At.Location())
		if err == nil {
			minute := int(event.At.Sub(start) / time.Minute)
			length := in.Minutes
			if length == 0 {
				length = workspace.DefaultFlexibleMinutes
			}
			in.EarliestDate = event.DueDate
			in.Preferred = []Window{{StartMinute: minute, EndMinute: min(minute+length, 1440), Strength: 1}}
		}
	}
	in.SourceRevision = factsRevision(in.Title, in.Note, in.DueDate, strconv.Itoa(in.Minutes), event.TimeMeaning, event.At.UTC().Format(time.RFC3339))
	return in
}

// recurringWeeks is how many weeks of recurring operator time are asked
// for at once: this one and the next.
const recurringWeeks = 2

// recurringInputs are the occurrences of weekly operator time in this week
// and the next. A fractional rate keeps its long-run average: 0.5 a week is
// one occurrence in every even ISO week, 1.5 alternates one and two.
func recurringInputs(r portfolioread.RecurringTime, today time.Time) []Input {
	monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	var out []Input
	for week := range recurringWeeks {
		start := monday.AddDate(0, 0, 7*week)
		year, number := start.ISOWeek()
		index := year*53 + number
		count := int(math.Floor(float64(index+1)*r.PerWeek)) - int(math.Floor(float64(index)*r.PerWeek))
		for n := range count {
			in := Input{ExternalID: externalID(fmt.Sprintf("%s:%d-W%02d:%d", r.ID, year, number, n+1)), Title: clip(r.Title, maxTitleRunes),
				Note: clip(r.LineTitle, maxNoteRunes), Kind: "operator_time", Minutes: min(r.Minutes, maxMinutes),
				EarliestDate: start.Format(time.DateOnly), DueDate: start.AddDate(0, 0, 6).Format(time.DateOnly)}
			in.SourceRevision = factsRevision(in.Title, in.Note, strconv.Itoa(in.Minutes))
			out = append(out, in)
		}
	}
	return out
}

// contentDeskTitles name each Content Desk work kind Planner holds time for.
var contentDeskTitles = map[string]string{
	"prepare":        "Prepare Content Desk work",
	"review":         "Review Content Desk work",
	"approve":        "Approve Content Desk work",
	"prepare-assets": "Prepare Content Desk assets",
}

// contentDeskInput is open Content Desk owner work as a request. Portfolio's
// schedule names the work better than its kind does, when it has a title.
func contentDeskInput(item portfolioread.ContentDeskWork, scheduleTitle string) Input {
	title := scheduleTitle
	if title == "" {
		title = contentDeskTitles[item.SemanticType]
	}
	if title == "" {
		title = "Content Desk work"
	}
	in := Input{ExternalID: externalID(item.SourceItemID), Title: clip(title, maxTitleRunes), Note: clip(item.CompletionMeaning, maxNoteRunes),
		Kind: "content_work", DueDate: item.WantedByDate, OpenRoute: item.OwnerRoute}
	if item.EffortMinutes != nil && *item.EffortMinutes > 0 {
		in.Minutes = min(*item.EffortMinutes, maxMinutes)
	}
	in.SourceRevision = factsRevision(strconv.FormatInt(item.Revision, 10), item.SourceRevisionID, in.Title, in.DueDate, strconv.Itoa(in.Minutes))
	return in
}

// externalID keeps a Portfolio id when it is a valid request id, else a
// stable digest of it.
func externalID(id string) string {
	if identifier.MatchString(id) {
		return id
	}
	sum := sha256.Sum256([]byte(id))
	return "h:" + hex.EncodeToString(sum[:16])
}

func factsRevision(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

// clip makes Portfolio text fit a request: one line, trimmed, bounded.
func clip(text string, runes int) string {
	out := []rune(strings.Join(strings.Fields(text), " "))
	if len(out) > runes {
		out = out[:runes]
	}
	return string(out)
}
