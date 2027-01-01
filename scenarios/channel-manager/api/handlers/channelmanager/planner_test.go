package channelmanager

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/vrooli/api-core/timerequests"
	"testing"
	"time"
)

type testMarkers struct{ removed []string }

func (m *testMarkers) List(context.Context, int64) ([]timerequests.View, int64, error) {
	return []timerequests.View{{ExternalID: "post-1"}, {ExternalID: "post-2"}, {ExternalID: "unrelated"}}, 0, nil
}
func (m *testMarkers) Upsert(_ context.Context, r timerequests.Request) (timerequests.View, error) {
	return timerequests.View{State: timerequests.StatePlaced, Placements: []timerequests.Placement{{LocalDate: r.DueDate, StartMinute: r.NotBeforeMinute}}}, nil
}
func (m *testMarkers) Withdraw(_ context.Context, id string) (timerequests.View, error) {
	m.removed = append(m.removed, id)
	return timerequests.View{}, nil
}
func TestReminderSyncRetainsOnlyCurrentMarkers(t *testing.T) {
	var d workspaceDocument
	if err := json.Unmarshal([]byte(fmt.Sprintf(initialWorkspace, approved, "")), &d); err != nil {
		t.Fatal(err)
	}
	requests, err := markers(d, time.Date(2028, 1, 1, 9, 0, 0, 0, time.UTC))
	if err != nil || len(requests) != 1 || requests[0].NotBeforeMinute != 620 || requests[0].NotAfterMinute != 625 {
		t.Fatal(requests, err)
	}
	client := &testMarkers{}
	report := markerReport{}
	if err = report.sync(t.Context(), client, requests); err != nil || report.Matched != 1 || len(client.removed) != 1 || client.removed[0] != "post-2" {
		t.Fatal(report, err)
	}
	d.S.Paused = true
	if items, _ := markers(d, time.Time{}); len(items) != 0 {
		t.Fatal("paused campaign shared")
	}
}
