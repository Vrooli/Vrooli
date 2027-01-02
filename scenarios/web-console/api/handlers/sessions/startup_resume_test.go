package sessions

import (
	"context"
	"errors"
	"testing"
	"time"

	"web-console/internal/backend"
	"web-console/internal/events"
	"web-console/internal/metrics"
	"web-console/internal/pty"
	"web-console/internal/ptyfake"
	"web-console/internal/sessionstore"
	"web-console/session"
)

func TestStartupResumeRechecksSourceBeforeReplacing(t *testing.T) {
	ctx := context.Background()
	store := sessionstore.NewInMemory()
	mgr := session.NewManagerWithFactory(ptyfake.NewFactory())
	mgr.SetStore(store)
	defer mgr.Shutdown()
	a := &Adapter{Manager: mgr, Store: store, Events: events.NewLogger(5), Metrics: metrics.New(), AgentHistoryPresent: func(sessionstore.Metadata) bool { return true }}
	at := time.Now().UTC().Truncate(time.Second)
	for _, id := range []string{"archived", "replaced"} {
		if err := store.Save(ctx, sessionstore.Metadata{ID: id, Shell: "/bin/sh", Detached: true, Backend: backend.Persistent, Origin: sessionstore.OriginUI, AgentType: sessionstore.AgentCodex, AgentSessionID: "thread-" + id, Status: sessionstore.StatusAwaitingRecovery, OrphanedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.MarkArchived(ctx, "archived", time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	if err := a.ResumeAtStartup(ctx, "archived", at); err == nil {
		t.Fatal("reopened archived session")
	}
	if err := a.ResumeAtStartup(ctx, "replaced", at.Add(-time.Hour)); err == nil {
		t.Fatal("reopened stale interruption")
	}
	if err := a.ResumeAtStartup(ctx, "replaced", at); err != nil {
		t.Fatal(err)
	}
	source, err := store.Get(ctx, "replaced")
	if err != nil || source.Status != sessionstore.StatusDismissed || source.RecoveredInto == "" {
		t.Fatalf("source=%+v err=%v", source, err)
	}
	replacement, err := store.Get(ctx, source.RecoveredInto)
	if err != nil || replacement.Backend != backend.Persistent || replacement.AgentSessionID != "thread-replaced" {
		t.Fatalf("replacement=%+v err=%v", replacement, err)
	}
}

func TestRecoverReattachesBeforeReplacement(t *testing.T) {
	for _, tc := range []string{"manual", "startup", "appeared during planning", "inventory failure", "attach failure", "conversation already open", "peer opened during planning"} {
		t.Run(tc, func(t *testing.T) {
			ctx := context.Background()
			store := sessionstore.NewInMemory()
			at := time.Now().UTC().Truncate(time.Second)
			old := sessionstore.Metadata{ID: "original", Cols: 80, Rows: 24, Backend: backend.Persistent, Detached: true, AgentType: sessionstore.AgentClaude, AgentSessionID: "conversation", Status: sessionstore.StatusAwaitingRecovery, OrphanedAt: at}
			if err := store.Save(ctx, old); err != nil {
				t.Fatal(err)
			}
			if tc == "conversation already open" {
				peer := old
				peer.ID = "peer"
				peer.Status = sessionstore.StatusLive
				if err := store.Save(ctx, peer); err != nil {
					t.Fatal(err)
				}
			}
			mgr := session.NewManagerWithFactory(func(pty.LaunchSpec) (pty.PTY, error) { t.Fatal("created a second terminal"); return nil, nil })
			mgr.SetStore(store)
			defer mgr.Shutdown()
			scans, attaches := 0, 0
			mgr.SetTmuxHooks(func(name string) (pty.PTY, error) {
				attaches++
				if name != "wc-original" {
					t.Fatalf("attached %s", name)
				}
				if tc == "attach failure" {
					return nil, errors.New("connection lost")
				}
				return ptyfake.NewFakePTYWithOutput(), nil
			}, func() ([]string, error) {
				scans++
				if tc == "inventory failure" {
					return nil, errors.New("unavailable")
				}
				if (tc == "appeared during planning" || tc == "peer opened during planning") && scans == 1 {
					return nil, nil
				}
				return []string{"original"}, nil
			}, func(string) {}, func(string) { t.Error("killed surviving pane") }, "wc-")
			a := &Adapter{Manager: mgr, Store: store, Events: events.NewLogger(5), AgentHistoryPresent: func(sessionstore.Metadata) bool {
				if tc == "peer opened during planning" {
					peer := old
					peer.ID = "new-peer"
					peer.Status = sessionstore.StatusLive
					if err := store.Save(ctx, peer); err != nil {
						t.Fatal(err)
					}
					return true
				}
				return tc == "appeared during planning"
			}}
			var err error
			var result RecoverResult
			if tc == "startup" {
				err = a.ResumeAtStartup(ctx, old.ID, at)
			} else {
				result, err = a.Recover(ctx, RecoverInput{ID: old.ID})
			}
			m, getErr := store.Get(ctx, old.ID)
			if getErr != nil || m.RecoveredInto != "" {
				t.Fatalf("lost original: %+v %v", m, getErr)
			}
			switch tc {
			case "inventory failure", "attach failure", "conversation already open", "peer opened during planning":
				if !errors.Is(err, ErrFailedPrecondition) || m.Status != sessionstore.StatusAwaitingRecovery || len(mgr.List()) != 0 {
					t.Fatalf("status=%s err=%v", m.Status, err)
				}
				if (tc == "conversation already open" || tc == "peer opened during planning") && attaches != 0 {
					t.Fatal("attached duplicate conversation")
				}
			default:
				if err != nil || attaches != 1 || m.Status != sessionstore.StatusLive || !m.OrphanedAt.IsZero() {
					t.Fatalf("row=%+v attaches=%d err=%v", m, attaches, err)
				}
				if _, ok := mgr.Get(old.ID); !ok {
					t.Fatal("original missing from manager")
				}
				if tc != "startup" && (result.OldSessionID != old.ID || result.NewSessionID != old.ID || result.CommandSent != "") {
					t.Fatalf("result=%+v", result)
				}
			}
		})
	}
}
