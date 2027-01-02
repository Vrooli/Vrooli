package calendar

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/apps"
	d "personal-planner/internal/calendar"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/requests"
	"personal-planner/internal/sourceintake"
)

// The composition root joins the calendar to the boundaries it shows but
// does not own: registered apps (internal/apps), their time requests that do
// not need the owner, Portfolio's day markers and machine activity.
// Everything contributed here is information; none of it counts.

// appRegistry lists the registered apps (internal/apps/apps.json): an app
// that requests time has a work row, an app that reports machine activity a
// machine row. Portfolio is listed like any other app.
func appRegistry() d.AppRegistry {
	return func(context.Context) ([]d.AppSource, error) {
		var out []d.AppSource
		for _, app := range apps.All() {
			source := d.AppSource{ID: app.ID, Name: app.DisplayName, ColorToken: app.ColorToken, Work: app.RequestsTime(), Activity: app.Activity != nil}
			if app.Activity != nil {
				source.ActivityColorToken = app.Activity.ColorToken
			}
			out = append(out, source)
		}
		return out, nil
	}
}

// feedContributors takes the app resolver that turns app routes into the
// absolute addresses feed items carry as OpenURL.
func feedContributors(db *database.RoutedDB, clock schedule.Clock, resolve apps.URLResolver) []d.FeedContributor {
	return []d.FeedContributor{
		requestsBeside(db, resolve),
		portfolioMarkers(db, clock),
		machineActivity(db, clock, resolve),
	}
}

// requestsBeside shows where the planner placed requests that do not need
// the owner (a delivery window, a machine's slot): timed, never counted.
func requestsBeside(db database.SQLExecutor, resolve apps.URLResolver) d.FeedContributor {
	return func(ctx context.Context, start, end string, _ *time.Location) ([]d.FeedItem, error) {
		placed, err := requests.PlacedBeside(ctx, db, start, end)
		if err != nil {
			return nil, err
		}
		links := apps.NewLinks(ctx, resolve)
		items := make([]d.FeedItem, 0, len(placed))
		for _, p := range placed {
			finish := p.Block.StartMinute + p.Block.Minutes
			items = append(items, d.FeedItem{
				ID: fmt.Sprintf("request:%s:%s:%d", p.RequestID, p.Block.LocalDate, p.Block.StartMinute), Kind: d.FeedTimeRequest,
				SourceID: d.AppSourceID(p.AppID), Title: p.Title, StartDate: p.Block.LocalDate, StartMinute: p.Block.StartMinute,
				EndDate: p.Block.LocalDate, EndMinute: finish, ReadOnly: true, RefID: p.RequestID, Link: p.OpenRoute,
				OpenURL: links.OpenURL(p.AppID, p.OpenRoute), Flexible: true, DueDate: p.DueDate, MissesDue: p.Late,
			})
		}
		return items, nil
	}
}

// portfolioMarkers shows Portfolio's true day markers: milestone dates and
// line review days. Owner actions are not markers: they are flexible work
// the planner places (internal/requests), and events that ask nothing of
// the owner never reach the calendar.
func portfolioMarkers(db database.SQLExecutor, clock schedule.Clock) d.FeedContributor {
	return func(ctx context.Context, start, end string, _ *time.Location) ([]d.FeedItem, error) {
		view, err := portfolioread.NewScheduleStore(db).CurrentAt(ctx, clock.Now())
		if err != nil {
			return nil, err
		}
		plan := view.Plan()
		source := d.AppSourceID(d.PortfolioApp)
		var items []d.FeedItem
		for _, m := range plan.Milestones {
			if m.Date >= start && m.Date <= end {
				items = append(items, dateTag("portfolio:milestone:"+m.Ref, source, m.LineTitle+" · "+m.Title, m.Date, m.DateSource, m.Ref, ""))
			}
		}
		for _, r := range plan.Reviews {
			if r.Date >= start && r.Date <= end {
				items = append(items, dateTag("portfolio:review:"+r.Line, source, "Review "+r.LineTitle, r.Date, "review", r.Line, ""))
			}
		}
		return items, nil
	}
}

func dateTag(id, source, title, date, status, ref, link string) d.FeedItem {
	end, _ := time.Parse(time.DateOnly, date)
	return d.FeedItem{
		ID: id, Kind: d.FeedDateTag, SourceID: source, Title: title, StartDate: date,
		EndDate: end.AddDate(0, 0, 1).Format(time.DateOnly), DateOnly: true, ReadOnly: true,
		RefID: ref, Status: status, Link: link,
	}
}

// machineActivity shows what the machine is doing in the FYI lane.
func machineActivity(db database.SQLExecutor, clock schedule.Clock, resolve apps.URLResolver) d.FeedContributor {
	return func(ctx context.Context, start, end string, location *time.Location) ([]d.FeedItem, error) {
		first, err := time.ParseInLocation(time.DateOnly, start, location)
		if err != nil {
			return nil, err
		}
		last, err := time.ParseInLocation(time.DateOnly, end, location)
		if err != nil {
			return nil, err
		}
		activities, err := sourceintake.ReadActivities(ctx, db, first, last.AddDate(0, 0, 1), clock.Now())
		if err != nil {
			if strings.Contains(err.Error(), "no such table") {
				return nil, nil
			}
			return nil, err
		}
		links := apps.NewLinks(ctx, resolve)
		items := make([]d.FeedItem, 0, len(activities))
		for _, activity := range activities {
			activity.OpenURL = links.OpenURL(activity.Source, activity.OwnerRoute)
			from, to := activity.Start.In(location), activity.End.In(location)
			items = append(items, d.FeedItem{
				ID: "activity:" + activity.ID, Kind: d.FeedActivity, SourceID: d.MachineSourceID(activity.Source),
				Title: activity.Title, StartDate: from.Format(time.DateOnly), StartMinute: from.Hour()*60 + from.Minute(),
				EndDate: to.Format(time.DateOnly), EndMinute: to.Hour()*60 + to.Minute(),
				ReadOnly: true, RefID: activity.ID, Status: string(activity.State), Link: activity.OwnerRoute, OpenURL: activity.OpenURL,
			})
		}
		return items, nil
	}
}
