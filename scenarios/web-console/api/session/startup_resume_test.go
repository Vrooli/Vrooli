package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"web-console/internal/backend"
	"web-console/internal/sessionstore"
)

func TestStartupResumeOnlyNewlyInterruptedPersistentAgents(t *testing.T) {
	ctx := context.Background()
	store := sessionstore.NewInMemory()
	sm := NewManagerWithFactory(nil)
	sm.tmuxDiscoverFunc = func() ([]string, error) { return nil, nil }
	for _, id := range []string{"one", "two", "failed", "older", "programmatic", "shell", "archived", "managed", "paid"} {
		m := sessionstore.Metadata{ID: id, Detached: true, Backend: backend.Persistent, Origin: sessionstore.OriginUI, AgentType: sessionstore.AgentCodex}
		switch id {
		case "older":
			m.Status = sessionstore.StatusAwaitingRecovery
		case "programmatic":
			m.Origin = sessionstore.OriginProgrammatic
		case "shell":
			m.AgentType = sessionstore.AgentNone
		case "archived":
			m.ArchivedAt = time.Now()
		case "managed":
			m.LaunchMode = sessionstore.LaunchModeCodexAppServer
		case "paid":
			m.BusinessAccountID = "account"
		}
		if err := store.Save(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	report := sm.RecoverWithResume(ctx, store, func(ctx context.Context, id string, at time.Time) error {
		m, err := store.Get(ctx, id)
		if err != nil || !sm.RecoveryProgress().InProgress || !at.Equal(m.OrphanedAt) || m.Status != sessionstore.StatusAwaitingRecovery {
			t.Errorf("invalid interruption %s: %+v (%v)", id, m, err)
		}
		switch id {
		case "one", "two":
			return store.MarkDismissed(ctx, id, "replacement-"+id)
		case "failed":
			return errors.New("provider unavailable")
		default:
			t.Errorf("unexpected startup resume %q", id)
			return errors.New("unexpected")
		}
	})
	p := sm.RecoveryProgress()
	if report.Recovered != 2 || report.AwaitingRecovery != 4 || p.InProgress || p.Total != 6 || p.Recovered != 2 || p.AwaitingRecovery != 4 {
		t.Fatalf("report=%+v progress=%+v", report, p)
	}
	for _, id := range []string{"failed", "older"} {
		if m, err := store.Get(ctx, id); err != nil || m.Status != sessionstore.StatusAwaitingRecovery {
			t.Fatalf("missing manual recovery for %s", id)
		}
	}
}
