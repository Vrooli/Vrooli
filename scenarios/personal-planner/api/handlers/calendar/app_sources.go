package calendar

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	d "personal-planner/internal/calendar"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/sourceintake"
)

// The composition root joins the calendar to the boundaries it shows but
// does not own: registered apps (source intake) and Portfolio's schedule.
// Everything contributed here is information; none of it counts.

// portfolioName is Portfolio's owner-facing source name.
const portfolioName = "Portfolio"

// appRegistry lists registered intake apps plus Portfolio. Portfolio is
// always listed: its actions reach the Inbox, Today and the calendar whether
// or not a schedule has been read yet. Fixture sources never appear.
func appRegistry() d.AppRegistry {
	return func(context.Context) ([]d.AppSource, error) {
		var apps []d.AppSource
		for _, capability := range sourceintake.Capabilities() {
			if capability.ID == sourceintake.AgentWorkSource {
				continue
			}
			apps = append(apps, d.AppSource{
				ID: capability.ID, Name: capability.DisplayName,
				Work:     slices.Contains(capability.SupportedKinds, sourceintake.KindHumanWork),
				Activity: capability.Activity != nil,
			})
		}
		return append(apps, d.AppSource{ID: d.PortfolioApp, Name: portfolioName, Work: true}), nil
	}
}

// feedContributors takes the app resolver that turns owner routes into the
// absolute addresses feed items carry as OpenURL.
func feedContributors(db *database.RoutedDB, clock schedule.Clock, resolve sourceintake.URLResolver) []d.FeedContributor {
	intake := sourceintake.NewStore(db, clock)
	return []d.FeedContributor{
		intakeDateTags(intake, resolve),
		portfolioDateTags(db, clock),
		machineActivity(db, clock, resolve),
	}
}

// intakeDateTags shows app work that names a day but has not been placed:
// a preferred date, else the date it is wanted by.
func intakeDateTags(intake *sourceintake.Store, resolve sourceintake.URLResolver) d.FeedContributor {
	return func(ctx context.Context, start, end string, _ *time.Location) ([]d.FeedItem, error) {
		links := sourceintake.NewOwnerLinks(ctx, resolve)
		var items []d.FeedItem
		for _, capability := range sourceintake.Capabilities() {
			if capability.ID == sourceintake.AgentWorkSource || !slices.Contains(capability.SupportedKinds, sourceintake.KindHumanWork) {
				continue
			}
			entries, err := intake.List(ctx, capability.ID)
			if err != nil {
				return nil, err
			}
			for _, entry := range entries {
				timing := entry.Intent.Timing
				if entry.State != "pending" && entry.State != "ready" || timing == nil || len(timing.EligibleWindows) > 0 {
					continue
				}
				date, status := timing.PreferredDate, "preferred"
				if date == "" {
					date, status = timing.WantedByDate, "wanted_by"
				}
				if date == "" || date < start || date > end {
					continue
				}
				item := dateTag("intake:"+entry.ID, d.AppSourceID(capability.ID), entry.Intent.Title, date, status, entry.ID, entry.Intent.OwnerRoute)
				item.OpenURL = links.OpenURL(capability.ID, entry.Intent.OwnerRoute)
				items = append(items, item)
			}
		}
		return items, nil
	}
}

// portfolioDateTags shows the dated events of the Portfolio schedule the
// Inbox shows too (the latest valid observation, else the last complete one).
// An event's day is read in its own offset, so a date-only promise never
// shifts across the workspace's midnight.
func portfolioDateTags(db database.SQLExecutor, clock schedule.Clock) d.FeedContributor {
	return func(ctx context.Context, start, end string, _ *time.Location) ([]d.FeedItem, error) {
		view, err := portfolioread.NewScheduleStore(db).CurrentAt(ctx, clock.Now())
		shown := view.Shown()
		if err != nil || shown == nil {
			return nil, err
		}
		var items []d.FeedItem
		for _, raw := range shown.Events {
			var event struct {
				ID, Title, Status string
				At                time.Time
			}
			if json.Unmarshal(raw, &event) != nil || event.ID == "" || event.At.IsZero() {
				continue
			}
			date := event.At.Format(time.DateOnly)
			if date < start || date > end {
				continue
			}
			items = append(items, dateTag("portfolio:"+event.ID, d.AppSourceID(d.PortfolioApp), event.Title, date, strings.TrimSpace(event.Status), event.ID, ""))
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
func machineActivity(db database.SQLExecutor, clock schedule.Clock, resolve sourceintake.URLResolver) d.FeedContributor {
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
		items := make([]d.FeedItem, 0, len(activities))
		for _, activity := range sourceintake.NewOwnerLinks(ctx, resolve).Activities(activities) {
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
