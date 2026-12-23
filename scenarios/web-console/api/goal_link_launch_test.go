package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"web-console/internal/pty"

	"github.com/vrooli/api-core/identity"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/backend"
	"web-console/internal/sessionstore"
	"web-console/internal/workspace"
)

func TestGoalLinkLaunch(t *testing.T) {
	ctx := context.Background()
	s := &Server{workspace: workspace.NewMemStore(), sessionStore: sessionstore.NewInMemory()}
	m := sessionstore.Metadata{ID: "parent", Owner: "me", Origin: sessionstore.OriginUI, Status: sessionstore.StatusLive, Backend: backend.Persistent, CWD: t.TempDir(), Shell: "/bin/bash", LaunchCommand: "codex resume private", AgentSessionID: "private"}
	if err := s.sessionStore.Save(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := s.workspace.UpsertPane(ctx, workspace.Pane{SessionID: m.ID, Name: "Original", ThemeID: "night", SortOrder: 4}); err != nil {
		t.Fatal(err)
	}
	prompt := "Investigate this blocker\n$(echo example)"
	rule := goalRule{Agent: "opencode"}
	child := "one"
	calls := 0
	s.desktopCreateSession = func(ctx context.Context, in sessionsH.CreateInput) (sessionsH.Session, error) {
		calls++
		if in.WorkingDir != m.CWD || in.Owner != m.Owner || in.LaunchCommand != rule.Agent || !in.ExecuteLaunchCommand || in.RestartSummary != prompt || in.AgentLaunch.AgentID != rule.Agent || in.TargetID != "local" || in.HumanOwnerCredentials != nil {
			t.Fatalf("unexpected launch %+v", in)
		}
		if b, ok := ctx.Value(codingBackupContextKey{}).(codingBackupLaunch); !ok || !b.Subscription {
			t.Fatal("linked launch permitted backup credits")
		}
		return sessionsH.Session{ID: child, Owner: in.Owner}, nil
	}
	p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourcePersonalLocal, Verified: true, Subject: m.Owner}
	if err := s.validateGoalLink(identity.WithPrincipal(ctx, p), m.ID, rule); err != nil {
		t.Fatal(err)
	}
	p.Subject = "foreign"
	if s.validateGoalLink(identity.WithPrincipal(ctx, p), m.ID, rule) == nil || s.validateGoalLink(ctx, m.ID, rule) == nil {
		t.Fatal("accepted unverified owner")
	}
	worker := context.WithValue(ctx, goalLinkOwnerKey{}, m.Owner)
	for _, bad := range []goalRule{{Agent: "codex; echo extra"}, {Agent: "opencode", Model: "not-a-real-model"}} {
		if _, err := s.launchGoalLink(worker, m.ID, bad, prompt); err == nil {
			t.Fatal("invalid launch accepted")
		}
	}
	if _, err := s.launchGoalLink(context.WithValue(ctx, goalLinkOwnerKey{}, "foreign"), m.ID, rule, prompt); err == nil || calls != 0 {
		t.Fatal("owner not rechecked")
	}
	for _, id := range []string{"one", "two"} {
		child = id
		if got, err := s.launchGoalLink(worker, m.ID, rule, prompt); err != nil || got != child {
			t.Fatal(got, err)
		}
		rule.Agent = "codex"
	}
	layout, err := s.workspace.GetLayout(ctx)
	if err != nil || len(layout.Groups) != 1 || len(layout.Panes) != 3 || calls != 2 {
		t.Fatal(layout, err)
	}
	for _, pane := range layout.Panes {
		if pane.GroupID != layout.Groups[0].ID || pane.GroupID == "" {
			t.Fatal(pane)
		}
		if pane.SessionID == m.ID && (pane.Name != "Original" || pane.ThemeID != "night" || pane.SortOrder != 4) {
			t.Fatal(pane)
		}
	}
	child = "three"
	s.workspace = goalLinkBrokenWorkspace{s.workspace}
	if got, err := s.launchGoalLink(worker, m.ID, rule, prompt); got != child || err == nil {
		t.Fatal("lost partial launch", got, err)
	}
}

type goalLinkBrokenWorkspace struct{ workspace.Store }

func (goalLinkBrokenWorkspace) PatchPane(context.Context, workspace.UpdatePaneRequest) (workspace.Pane, error) {
	return workspace.Pane{}, errors.New("write failed")
}

func TestGoalLinkTerminalDelivery(t *testing.T) {
	for _, agent := range []string{"codex", "opencode"} {
		t.Run(agent, func(t *testing.T) {
			fake, input := stdinCapture(t)
			var summary string
			s := newFakeTestServerWithFactory(func(spec pty.LaunchSpec) (pty.PTY, error) {
				summary = spec.Env["WC_RESTART_SUMMARY"]
				return fake, nil
			})
			defer s.sessions.Shutdown()
			s.sessionStore = sessionstore.NewInMemory()
			s.sessions.SetStore(s.sessionStore)
			adapter := &sessionsH.Adapter{Manager: s.sessions, Store: s.sessionStore, Events: s.events, Metrics: s.metrics, Workspace: s.workspace, ComposeAgentLaunch: s.composeAgentLaunch, ResolveCodingBackup: s.resolveCodingBackup}
			s.desktopCreateSession = adapter.Create
			ctx := context.WithValue(t.Context(), goalLinkOwnerKey{}, "me")
			if err := s.sessionStore.Save(ctx, sessionstore.Metadata{ID: "parent", Owner: "me", Origin: sessionstore.OriginUI, Status: sessionstore.StatusLive, Backend: backend.Persistent, CWD: t.TempDir(), Shell: "/bin/bash", Cols: 80, Rows: 24}); err != nil {
				t.Fatal(err)
			}
			prompt := "Check the blocker\n$(echo example)"
			child, err := s.launchGoalLink(ctx, "parent", goalRule{Agent: agent}, prompt)
			if err != nil {
				t.Fatal(err)
			}
			m, err := s.sessionStore.Get(ctx, child)
			if err != nil || m.LaunchCommand != agent || m.Owner != "me" || summary != prompt {
				t.Fatal(m, err, summary)
			}
			want := agent
			if agent == "opencode" {
				want += " --prompt"
			}
			select {
			case line := <-input:
				if !strings.Contains(string(line), want+` "$wc_restart_text"`) || strings.Contains(string(line), "example") {
					t.Fatalf("unsafe command %q", line)
				}
			case <-time.After(time.Second):
				t.Fatal("missing launch")
			}
		})
	}
}
