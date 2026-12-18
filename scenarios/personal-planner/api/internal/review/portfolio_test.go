package review

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/shared"

	"personal-planner/internal/portfolioread"
	"personal-planner/internal/workspaceaccess"
)

type portfolioFixture struct{ calls int }

func (f *portfolioFixture) ReadSchedule(context.Context) ([]byte, error) {
	f.calls++
	if f.calls > 1 {
		return nil, errors.New("offline")
	}
	return []byte(`{"contract":"portfolio.schedule","version":2,"producer":"portfolio","revision":"r1","availability":"available","completeness":"partial","timezone":"America/New_York","observedAt":"2026-12-12T14:00:00Z","freshUntil":"2026-12-13T14:00:00Z","sources":[{"id":"portfolio.operator-schedule","revision":"r1","availability":"available","completeness":"partial","observedAt":"2026-12-12T14:00:00Z"}],"roadmap":[],"events":[{"id":"a","source":{"id":"portfolio.operator-schedule"},"at":"2026-12-13T01:00:00Z","operator_action":"private-fixture-secret","timeMeaning":"unspecified"},{"id":"b","source":{"id":"portfolio.operator-schedule"},"at":"2026-12-13T01:30:00Z","operator_action":"private-fixture-secret","timeMeaning":"unspecified"}]}`), nil
}

func TestPortfolioDispatchGroupedByWorkspaceDay(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	_, err := db.ExecContext(ctx, portfolioread.Schema())
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO actor_planning_profiles VALUES (?,'default','America/New_York','monday',480,60,45,1,0)`, fixtureOwner)
	require.NoError(t, err)
	clock := schedule.NewFake(time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC))
	h := &syntheticHub{received: make(map[string]*shared.Notification)}
	reader := &portfolioFixture{}
	d := Dispatcher{Clock: clock, Hub: loopbackSender(t, h), Portfolio: reader}
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	require.NoError(t, d.Dispatch(ctx, db, key))
	require.Zero(t, reader.calls)
	require.NoError(t, SaveDeliverySettings(ctx, db, fixtureOwner, DeliverySettings{Kinds: []string{"portfolio"}}))
	for range 3 {
		require.NoError(t, d.Dispatch(ctx, db, key))
		clock.Advance(time.Minute)
	}
	calls, accepted := h.history()
	require.Equal(t, 1, reader.calls)
	require.Equal(t, 1, accepted)
	require.Len(t, calls, 2)
	require.Equal(t, calls[0], calls[1])
	// The same two UTC timestamps fall on tomorrow in UTC.
	require.False(t, d.portfolioActionsToday(ctx, db, clock.Now()))
	clock.Advance(15 * time.Minute)
	require.False(t, d.portfolioActionsToday(ctx, db, clock.Now()))
	view, err := portfolioread.NewScheduleStore(db).CurrentAt(ctx, clock.Now())
	require.NoError(t, err)
	require.Equal(t, "unavailable", view.Observation.State)
	require.Len(t, view.Current.Events, 2)
}

func TestPortfolioExcludesNonActionsReplaysAndStaleRows(t *testing.T) {
	now := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)
	raw, err := (&portfolioFixture{}).ReadSchedule(t.Context())
	require.NoError(t, err)
	feed, obs, err := portfolioread.DecodeSchedule(raw, now)
	require.NoError(t, err)
	view := portfolioread.ScheduleView{Observation: obs, Current: &feed}
	event := func(id, status, action string, at time.Time) json.RawMessage {
		b, err := json.Marshal(map[string]any{"id": id, "source": map[string]string{"id": "portfolio.operator-schedule"}, "at": at, "operator_action": action, "status": status, "timeMeaning": "unspecified"})
		require.NoError(t, err)
		return b
	}
	open := event("review", "draft; not scheduled or published", "Choose a title", now)
	feed.Events = []json.RawMessage{event("agent", "open", "No operator action for this slot.", now), event("closed", "Completed", "Do this", now), event("empty", "open", " ", now), event("old", "review", "Review yesterday", now.AddDate(0, 0, -1)), open, open}
	require.Equal(t, []Reminder{{ID: "portfolio-review", Kind: "portfolio", Body: "Choose a title", StartDate: "2026-12-12"}}, actionablePortfolioRows(view, now))
	require.Empty(t, actionablePortfolioRows(view, now.Add(16*time.Minute)))
	view.Observation.State = "unavailable"
	require.Empty(t, actionablePortfolioRows(view, now))
}
