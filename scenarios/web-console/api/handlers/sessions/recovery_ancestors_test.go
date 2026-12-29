package sessions

import (
	"slices"
	"testing"
	"web-console/internal/sessionstore"
)

func TestRecoveryAncestors(t *testing.T) {
	m := sessionstore.Metadata{AgentSessionID: "thread", Status: sessionstore.StatusDismissed}
	rows := map[string]sessionstore.Metadata{"old": m, "middle": m, "live": m}
	for id, into := range map[string]string{"live": "old", "old": "middle", "middle": "live"} {
		m.ID, m.RecoveredInto = id, into
		rows[id] = m
	}
	prev := map[string]string{"live": "middle", "middle": "old"}
	ids := recoveryAncestors("live", rows, prev)
	if !slices.Equal(sessionToProto(Session{RecoveredFrom: ids}).RecoveredFrom, []string{"middle", "old"}) {
		t.Fatalf("ancestry %v", ids)
	}
	prev["old"] = "live"
	if len(recoveryAncestors("live", rows, prev)) != 0 {
		t.Fatal("accepted cycle")
	}
	delete(prev, "old")
	m = rows["middle"]
	m.AgentSessionID = "other"
	rows["middle"] = m
	if len(recoveryAncestors("live", rows, prev)) != 0 {
		t.Fatal("crossed conversation boundary")
	}
}
