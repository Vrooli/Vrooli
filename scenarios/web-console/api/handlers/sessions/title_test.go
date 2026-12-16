package sessions

import (
	"context"
	"testing"

	"web-console/internal/backend"
	"web-console/internal/sessionstore"
	"web-console/session"
)

type titleManager struct {
	SessionManager
	live []*session.Session
}

func (m titleManager) List() []*session.Session { return m.live }

func TestSessionTitleList(t *testing.T) {
	ctx := context.Background()
	store := sessionstore.NewInMemory()
	mgr := titleManager{}
	for _, m := range []sessionstore.Metadata{
		{ID: "live", DisplayLabel: "bash"},
		{ID: "named", DisplayLabel: "My project"},
		{ID: "old", AgentType: sessionstore.AgentCodex, RecoveredInto: "new"},
		{ID: "new"},
		{ID: "other", AgentType: sessionstore.AgentClaude},
	} {
		if err := store.Save(ctx, m); err != nil {
			t.Fatal(err)
		}
		if m.ID != "old" {
			mgr.live = append(mgr.live, &session.Session{ID: m.ID, Backend: backend.Persistent, Shell: "/bin/bash"})
		}
	}
	calls := 0
	a := Adapter{Store: store, Manager: mgr, PaneTitles: func(context.Context) map[string]string {
		calls++
		return map[string]string{"live": "⠋ Work item", "named": "override", "new": "\x1b[31mred", "other": "✳ Fix sign-in"}
	}}
	rows, err := a.List(ctx)
	if err != nil || len(rows) != 4 || calls != 1 {
		t.Fatalf("rows=%v calls=%d err=%v", rows, calls, err)
	}
	for i, want := range []string{"Work item", "My project", "Codex", "Fix sign-in"} {
		if got := rows[i].DisplayLabel; got != want {
			t.Errorf("%s got %q want %q", rows[i].ID, got, want)
		}
	}
}
