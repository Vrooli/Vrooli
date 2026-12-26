package portfolioread

import (
	"encoding/json"
	"testing"
	"time"
)

func TestActionableEventsKeepOnlyOpenOwnerActions(t *testing.T) {
	event := func(id, action, status, meaning string) json.RawMessage {
		raw, _ := json.Marshal(map[string]any{"id": id, "title": "Title " + id, "source": map[string]string{"id": OperatorScheduleSource},
			"at": "2026-12-18T15:00:00Z", "operator_action": action, "status": status, "timeMeaning": meaning,
			"portfolioRef": map[string]string{"line": "O15", "milestone": "M" + id}})
		return raw
	}
	agentOnly, _ := json.Marshal(map[string]any{"id": "agent", "source": map[string]string{"id": "portfolio.agent-schedule"}, "operator_action": "Do it"})
	feed := &ScheduleEnvelope{
		Sources: []ScheduleSource{{ID: OperatorScheduleSource, Availability: "available"}},
		Events: []json.RawMessage{
			event("1", "Approve the brief", "", "unspecified"),
			event("1", "Approve the brief", "", "unspecified"),
			event("2", "No operator action for this slot.", "", "unspecified"),
			event("3", "Review", "Completed", "unspecified"),
			event("4", "Join the call", "draft; not scheduled or published", TimeAppointment),
			agentOnly,
		},
		OwnerWork: json.RawMessage(`{"items":[{"sourceId":"content-desk","ownerRoute":"/content?draft=1","effort":{"state":"known","minutes":45},"portfolioRef":{"line":"O15","milestone":"M1"}},
			{"effort":{"state":"unknown"},"portfolioRef":{"line":"O15","milestone":"M4"}}]}`),
	}
	got := ActionableEvents(feed)
	if len(got) != 2 || got[0].ID != "1" || got[1].ID != "4" {
		t.Fatalf("actionable events = %+v", got)
	}
	first := got[0]
	if !first.DateOnly || first.Line != "O15" || first.Milestone != "M1" || first.EffortMinutes == nil || *first.EffortMinutes != 45 ||
		first.OwnerRoute != "/content?draft=1" || first.OwnerApp != "content-desk" || !first.At.Equal(time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC)) {
		t.Fatalf("first event = %+v", first)
	}
	if got[1].DateOnly || got[1].EffortMinutes != nil {
		t.Fatalf("timed event without known effort = %+v", got[1])
	}
	feed.Sources[0].Availability = "unavailable"
	if len(ActionableEvents(feed)) != 0 {
		t.Fatal("an unavailable operator schedule has no actionable rows")
	}
	if ActionableEvents(nil) != nil {
		t.Fatal("no feed has no rows")
	}
}
