package review

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/focus"
	"personal-planner/internal/goals"
)

func TestReviewUsesElapsedWorkAndWorkspaceCivilDays(t *testing.T) {
	cases := []struct {
		name, zone           string
		startUTC, endUTC     string
		startLabel, endLabel string
		dayHours             int
		days                 []string
		minutes              []int64
	}{
		{"spring forward", "America/New_York", "2026-03-08T06:45:00Z", "2026-03-08T07:15:00Z",
			"01:45 -0500", "03:15 -0400", 23, []string{"2026-03-08"}, []int64{30}},
		{"fall back", "America/New_York", "2026-11-01T05:15:00Z", "2026-11-01T06:15:00Z",
			"01:15 -0400", "01:15 -0500", 25, []string{"2026-11-01"}, []int64{60}},
		{"cross midnight in a zone without seasonal changes", "Asia/Tokyo", "2026-11-01T14:50:00Z", "2026-11-01T15:25:00Z",
			"23:50 +0900", "00:25 +0900", 24, []string{"2026-11-01", "2026-11-02"}, []int64{10, 25}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			loc, err := time.LoadLocation(tc.zone)
			require.NoError(t, err)
			start, err := time.Parse(time.RFC3339, tc.startUTC)
			require.NoError(t, err)
			end, err := time.Parse(time.RFC3339, tc.endUTC)
			require.NoError(t, err)
			require.Equal(t, tc.startLabel, start.In(loc).Format("15:04 -0700"))
			require.Equal(t, tc.endLabel, end.In(loc).Format("15:04 -0700"))
			day, err := time.ParseInLocation(time.DateOnly, tc.days[0], loc)
			require.NoError(t, err)
			require.Equal(t, time.Duration(tc.dayHours)*time.Hour, day.AddDate(0, 0, 1).Sub(day))

			db := databasetest.NewSQLite(t)
			_, err = db.Exec(focus.Schema() + goals.Schema() + calendar.Schema() + Schema())
			require.NoError(t, err)
			clock := schedule.NewFake(start)
			sessions := focus.NewService(focus.NewSQLiteRepository(db, clock), clock)
			session, err := sessions.Start(t.Context(), focus.StartInput{Mode: focus.ModeOpen, Title: "Synthetic evening work", IdempotencyKey: "start"})
			require.NoError(t, err)
			clock.Advance(end.Sub(start))
			finished, err := sessions.Transition(t.Context(), focus.TransitionInput{SessionID: session.ID, ExpectedRevision: session.Revision, Action: focus.ActionEnd, IdempotencyKey: "end"})
			require.NoError(t, err)
			require.EqualValues(t, end.Sub(start)/time.Second, finished.ActiveSeconds)

			reviews := NewWorkspaceService(db, clock, func(context.Context) (*time.Location, time.Weekday, error) {
				return loc, time.Monday, nil
			}, nil, nil)
			var total int64
			for i, localDate := range tc.days {
				summary, err := reviews.Daily(t.Context(), localDate)
				require.NoError(t, err)
				require.EqualValues(t, tc.minutes[i], summary.RecordedActiveMinutes)
				require.EqualValues(t, 1-i, summary.FocusSessionCount)
				total += summary.RecordedActiveMinutes
			}
			require.EqualValues(t, end.Sub(start)/time.Minute, total)
			if len(tc.days) == 2 {
				for i, date := range tc.days {
					week, err := reviews.Weekly(t.Context(), date)
					require.NoError(t, err)
					expected := total
					if i == 1 {
						expected = tc.minutes[i]
					}
					require.Equal(t, expected, week.RecordedActiveMinutes)
				}
			}
			defaultDay, err := reviews.Daily(t.Context(), "")
			require.NoError(t, err)
			require.Equal(t, tc.days[len(tc.days)-1], defaultDay.LocalDate)
			t.Logf("%s labels %s–%s; %s; elapsed %s; day lengths begin at %dh",
				tc.zone, tc.startLabel, tc.endLabel, fmt.Sprint(tc.minutes), end.Sub(start), tc.dayHours)
		})
	}
}
