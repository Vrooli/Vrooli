package portfoliosync

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"personal-planner/internal/calendar"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/sourceintake"
	"personal-planner/internal/workspace"
)

var start = time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)

type ownerKey struct{}

// asOwner marks a request from the workspace Portfolio belongs to.
func asOwner(ctx context.Context) context.Context { return context.WithValue(ctx, ownerKey{}, true) }

func ownerOnly(ctx context.Context) bool { owned, _ := ctx.Value(ownerKey{}).(bool); return owned }

// portfolioCLI counts reads and answers with a schedule Portfolio produced
// at the clock's time, fresh for a day, or fails while failing is set.
type portfolioCLI struct {
	clock   *schedule.Fake
	reads   atomic.Int32
	failing atomic.Bool
}

func (p *portfolioCLI) Read(context.Context, string) ([]byte, error) {
	return nil, errors.New("unused")
}

func (p *portfolioCLI) ReadSchedule(context.Context) ([]byte, error) {
	p.reads.Add(1)
	if p.failing.Load() {
		return nil, errors.New("Portfolio is offline")
	}
	now := p.clock.Now().UTC()
	return json.Marshal(map[string]any{
		"contract": "portfolio.schedule", "version": 2, "producer": "portfolio", "revision": now.Format(time.RFC3339Nano),
		"availability": "available", "completeness": "complete", "timezone": "UTC",
		"observedAt": now, "freshUntil": now.Add(24 * time.Hour),
		"sources": []map[string]any{{"id": portfolioread.OperatorScheduleSource, "revision": "r", "availability": "available", "completeness": "complete", "observedAt": now}},
		"roadmap": []any{}, "events": []map[string]any{{
			"id": "launch", "title": "Read the branding page", "status": "planned", "at": now.Add(2 * time.Hour),
			"operator_action": "Open the admin page.", "timeMeaning": "unspecified", "source": map[string]any{"id": portfolioread.OperatorScheduleSource},
		}},
	})
}

func fixture(t *testing.T) (*Sync, *portfolioCLI, *sql.DB, *schedule.Fake) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:sync-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	// Following Content Desk work books through the calendar.
	for _, schema := range []string{workspace.Schema(), calendar.Schema(), portfolioread.Schema(), sourceintake.Schema()} {
		_, err := db.Exec(schema)
		require.NoError(t, err)
	}
	clock := schedule.NewFake(start)
	cli := &portfolioCLI{clock: clock}
	return New(cli, clock, ownerOnly), cli, db, clock
}

func status(t *testing.T, ctx context.Context, w Workspace) portfolioread.SyncStatus {
	t.Helper()
	got, err := w.Current(ctx)
	require.NoError(t, err)
	return got
}

// Reads refresh the owner's copy at most every ReadEvery; the background
// pass every BackgroundEvery; another workspace never reads Portfolio.
func TestRefreshIsThrottledAndOwnerOnly(t *testing.T) {
	ps, cli, db, clock := fixture(t)
	owner, other := asOwner(t.Context()), t.Context()
	workspace := ps.For(db)

	require.NoError(t, workspace.RefreshIfDue(other))
	require.Zero(t, cli.reads.Load(), "another workspace never reads Portfolio")
	require.Equal(t, portfolioread.SyncNone, status(t, other, workspace).State)

	require.NoError(t, workspace.RefreshIfDue(owner))
	require.EqualValues(t, 1, cli.reads.Load())
	clock.Advance(ReadEvery - time.Second)
	require.NoError(t, workspace.RefreshIfDue(owner))
	require.EqualValues(t, 1, cli.reads.Load(), "inside the read throttle")
	clock.Advance(time.Second)
	require.NoError(t, workspace.RefreshIfDue(owner))
	require.EqualValues(t, 2, cli.reads.Load())

	clock.Advance(BackgroundEvery - time.Second)
	require.NoError(t, ps.RefreshInBackground(t.Context(), db))
	require.EqualValues(t, 2, cli.reads.Load())
	clock.Advance(time.Second)
	require.NoError(t, ps.RefreshInBackground(t.Context(), db))
	require.EqualValues(t, 3, cli.reads.Load())

	_, err := ps.Reader().ReadSchedule(other)
	require.ErrorIs(t, err, ErrNotOwner)
	_, err = ps.Reader().ReadSchedule(owner)
	require.NoError(t, err)
}

// Concurrent reads of a stale copy read Portfolio once.
func TestConcurrentReadsRefreshOnce(t *testing.T) {
	ps, cli, db, _ := fixture(t)
	owner := asOwner(t.Context())
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { require.NoError(t, ps.For(db).RefreshIfDue(owner)) })
	}
	wg.Wait()
	require.EqualValues(t, 1, cli.reads.Load())
}

// The status tells the truth: current inside Portfolio's window, stale when
// the window passed or the latest read failed (the last rows stay), and
// unavailable when there are no rows at all.
func TestStatusTellsTheTruth(t *testing.T) {
	ps, cli, db, clock := fixture(t)
	owner := asOwner(t.Context())
	workspace := ps.For(db)

	cli.failing.Store(true)
	require.NoError(t, workspace.RefreshIfDue(owner))
	require.Equal(t, portfolioread.SyncStatus{State: portfolioread.SyncUnavailable}, status(t, owner, workspace))

	cli.failing.Store(false)
	clock.Advance(ReadEvery)
	read := clock.Now().UTC()
	require.NoError(t, workspace.RefreshIfDue(owner))
	got := status(t, owner, workspace)
	require.Equal(t, portfolioread.SyncCurrent, got.State)
	require.True(t, read.Equal(got.ObservedAt))

	cli.failing.Store(true)
	clock.Advance(ReadEvery)
	require.NoError(t, workspace.RefreshIfDue(owner))
	got = status(t, owner, workspace)
	require.Equal(t, portfolioread.SyncStale, got.State, "the latest read failed")
	require.True(t, read.Equal(got.ObservedAt), "the rows shown are the last ones read")

	cli.failing.Store(false)
	clock.Advance(ReadEvery)
	require.NoError(t, workspace.RefreshIfDue(owner))
	require.Equal(t, portfolioread.SyncCurrent, status(t, owner, workspace).State)
	// Past Portfolio's freshness window with no newer read.
	clock.Advance(25 * time.Hour)
	require.Equal(t, portfolioread.SyncStale, status(t, owner, workspace).State)
}

type rawSchedule []byte

func (r rawSchedule) Read(context.Context, string) ([]byte, error) { return nil, errors.New("unused") }
func (r rawSchedule) ReadSchedule(context.Context) ([]byte, error) { return r, nil }

// The background pass reads Portfolio through the owner's observation, so a
// newer revision of Content Desk work Planner took in lands without an open
// page.
func TestBackgroundRefreshFollowsContentDeskRevisions(t *testing.T) {
	_, _, db, clock := fixture(t)
	ctx := t.Context()
	sources := sourceintake.NewStore(db, clock)
	_, err := sources.DeliverContentDesk(ctx, sourceintake.ContentDeskWorkIntent{ID: "cd-1", Revision: 1, SourceRevisionID: "srv-1",
		SemanticType: "review", Status: "open", TimeZone: "UTC", ObservedAt: clock.Now(), OwnerRoute: "/content?workIntentId=cd-1",
		CompletionMeaning: "The draft is approved"}, "seed-cd-1")
	require.NoError(t, err)
	now := clock.Now().UTC()
	ownerWork := map[string]any{
		"contract": portfolioread.OwnerWorkContract, "version": portfolioread.OwnerWorkVersion, "availability": "available", "completeness": "complete",
		"sourceStates": []map[string]any{{"sourceId": "content-desk", "availability": "available", "completeness": "complete", "freshness": "fresh"}},
		"items": []map[string]any{{"sourceId": "content-desk", "sourceItemId": "cd-1", "revision": 2, "sourceRevisionId": "srv-2",
			"sourceFreshness": "fresh", "sourceCompleteness": "complete", "ownerLifecycle": "open",
			"workIntent":    map[string]any{"semanticType": "review", "status": "open"},
			"eventTime":     map[string]any{"value": now.AddDate(0, 0, 2).Format(time.DateOnly), "meaning": "wanted-by", "precision": "date", "timeZone": "UTC"},
			"ownerMetadata": map[string]any{"completionMeaning": "The draft is approved", "observedAt": now.Add(-time.Hour).Format(time.RFC3339Nano), "privacyClass": portfolioread.ApprovedOwnerPrivacyClass},
			"effort":        map[string]any{"state": "unknown"}}},
	}
	feed, err := json.Marshal(map[string]any{
		"contract": "portfolio.schedule", "version": 2, "producer": "portfolio", "revision": "r1", "availability": "available", "completeness": "complete",
		"timezone": "UTC", "observedAt": now, "freshUntil": now.Add(24 * time.Hour),
		"sources": []map[string]any{{"id": portfolioread.OperatorScheduleSource, "revision": "r1", "availability": "available", "completeness": "complete", "observedAt": now}},
		"roadmap": []any{}, "events": []any{}, "ownerWork": ownerWork,
	})
	require.NoError(t, err)
	require.NoError(t, New(rawSchedule(feed), clock, ownerOnly).RefreshInBackground(ctx, db))

	entries, err := sources.List(ctx, sourceintake.ContentDeskSource)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.EqualValues(t, 2, entries[0].Intent.Source.Sequence)
}
