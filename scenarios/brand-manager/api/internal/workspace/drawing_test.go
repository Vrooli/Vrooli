package workspace

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDrawingBudgetAcrossConcurrentRequests(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	settings := filepath.Join(root, "settings.json")
	require.NoError(t, save(settings, doc{"limit": "1"}, false))

	var wg sync.WaitGroup
	holds := make(chan *DrawingHold, 12)
	for range 12 {
		wg.Go(func() {
			if h, err := holdDrawing(root, "generate", now); err == nil {
				holds <- h
			}
		})
	}
	wg.Wait()
	require.Len(t, holds, 4, "one dollar allows four simultaneous drawing holds")

	// Unverified charges keep their full reservation.
	hold := <-holds
	require.NoError(t, hold.Record("j1", ""))
	require.Error(t, hold.Record("j1", "NaN"))
	require.NoError(t, (<-holds).Record("j2", "0.04"))
	summary, _, err := drawingSummary(root, now)
	require.NoError(t, err)
	require.Equal(t, 75, summary.CommittedCents)
	require.Equal(t, int64(40000), summary.SpentMicros)
	_, err = holdDrawing(root, "edit", now)
	require.Error(t, err, "released unverified charge")

	require.NoError(t, hold.Record("j1", "0"))
	_, err = holdDrawing(root, "edit", now)
	require.NoError(t, err)
	nextMonth := now.Add(time.Minute)
	_, err = holdDrawing(root, "edit", nextMonth)
	require.NoError(t, err)
	require.NoError(t, save(settings, doc{"limit": "0"}, false))
	_, err = holdDrawing(root, "edit", nextMonth)
	require.Error(t, err, "zero monthly budget ignored")
}
