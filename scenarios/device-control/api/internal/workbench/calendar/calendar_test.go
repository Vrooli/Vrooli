package calendar

import (
	"context"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

func TestWorkClockOwnsOneCancellableQueue(t *testing.T) {
	c := New(logrus.New())
	require.False(t, c.IsRunning())
	require.Error(t, c.RegisterReviewSweep(nil))
	callbacks := make(chan context.Context, 2)
	require.NoError(t, c.RegisterReviewSweep(func(ctx context.Context) error { callbacks <- ctx; return nil }))
	require.True(t, c.IsRunning())
	require.Error(t, c.RegisterReviewSweep(func(context.Context) error { return nil }))
	entries := c.timer.Entries()
	require.Len(t, entries, 1)
	entries[0].Job.Run()
	ctx := <-callbacks
	require.NoError(t, ctx.Err())
	require.NoError(t, c.StopContext(t.Context()))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.False(t, c.IsRunning())
	entries[0].Job.Run()
	require.Error(t, c.RegisterReviewSweep(func(context.Context) error { return nil }))
	require.NoError(t, c.StopContext(t.Context()))
}

func TestWorkOccurrenceUsesLocalWallTime(t *testing.T) {
	for _, tc := range []struct{ expression, start, want string }{
		{"30 2 * * *", "2027-03-13T07:30:00Z", "2027-03-15T06:30:00Z"},
		{"7 * * * *", "2026-11-01T05:07:00Z", "2026-11-01T06:07:00Z"},
		{"0 12 * * 1-5", "2026-10-30T16:00:00Z", "2026-11-02T17:00:00Z"},
	} {
		start, err := time.Parse(time.RFC3339, tc.start)
		require.NoError(t, err)
		next, err := NextOccurrence(tc.expression, "America/New_York", start)
		require.NoError(t, err)
		require.Equal(t, tc.want, next.UTC().Format(time.RFC3339))
	}
}
