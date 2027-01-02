package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/backend"
	"web-console/internal/events"
	"web-console/internal/sessionstore"
	"web-console/internal/workspace"
)

// The background worker carries only the owner of the approved rule. It
// cannot use that value to authorize a new rule or mint a human principal.
type goalLinkOwnerKey struct{}

func goalLinkOwner(ctx context.Context) string {
	p, ok := identity.PrincipalFromContext(ctx)
	if !ok || !p.IsHuman() || p.Source != identity.SourcePersonalLocal || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
		return ""
	}
	return p.OwnerSubject()
}

func (s *Server) validateGoalLink(ctx context.Context, parentID string, rule goalRule) error {
	_, err := s.goalLinkInput(ctx, parentID, goalLinkOwner(ctx), rule)
	return err
}

func (s *Server) goalLinkInput(ctx context.Context, parentID, owner string, rule goalRule) (sessionsH.CreateInput, error) {
	var in sessionsH.CreateInput
	if owner == "" || s.sessionStore == nil || s.workspace == nil || s.desktopCreateSession == nil {
		return in, goalInvalid("Linked sessions require a verified local owner and a workspace.")
	}
	if rule.Agent != "opencode" && rule.Agent != "codex" {
		return in, goalInvalid("Choose OpenCode or Codex for the linked session.")
	}
	m, err := s.sessionStore.Get(ctx, parentID)
	if err != nil || m.ID != parentID || m.Owner != owner || m.Origin != sessionstore.OriginUI || m.Status != sessionstore.StatusLive || m.Retired() || m.RecoveredInto != "" || m.Backend != backend.Persistent || m.BusinessAccountID != "" || m.ManagedToolProfile != "" || m.LaunchMode == sessionstore.LaunchModeCodexAppServer {
		return in, goalInvalid("Choose a live local terminal session you own for linked work.")
	}
	launch := &sessionsH.AgentLaunch{AgentID: rule.Agent, Model: rule.Model}
	if rule.Model != "" {
		catalog := s.GetRoleModelChoices(ctx, rule.Agent, "local", rule.Agent)
		choice := resolveLaunchChoice(catalog.Choices, rule.Model, "")
		if choice == nil || choice.Metered || choice.Source == "vrooli-credits" || catalog.ModelFlag == "" {
			return in, goalInvalid("Choose an available non-metered model or the harness default.")
		}
		launch.Provider = choice.Source
	}
	return sessionsH.CreateInput{
		AgentLaunch: launch, Shell: m.Shell, Cols: int(m.Cols), Rows: int(m.Rows), Backend: string(m.Backend),
		Policy: sessionsH.Policy{Mode: string(m.Policy.Mode), Duration: m.Policy.Duration}, HasPolicy: m.Policy.Mode != "",
		LaunchCommand: rule.Agent, ExecuteLaunchCommand: true, AgentType: rule.Agent,
		Origin: "ui", Owner: owner, TargetID: "local", WorkingDir: m.CWD, DisplayLabel: "Linked goal · " + rule.Agent,
	}, nil
}

func (s *Server) launchGoalLink(ctx context.Context, parentID string, rule goalRule, prompt string) (string, error) {
	owner, _ := ctx.Value(goalLinkOwnerKey{}).(string)
	if _, ok := identity.PrincipalFromContext(ctx); ok && goalLinkOwner(ctx) != owner {
		return "", errors.New("linked session owner changed")
	}
	in, err := s.goalLinkInput(ctx, parentID, owner, rule)
	if err != nil {
		return "", err
	}
	if text := strings.TrimSpace(prompt); text == "" || strings.HasPrefix(text, "-") || strings.ContainsRune(text, 0) {
		return "", errors.New("invalid linked session prompt")
	}
	// Reuse the continuation transport. The prompt is a quoted argument,
	// separate from persisted launch metadata and the shell input.
	in.RestartSummary = prompt
	ctx = context.WithValue(ctx, codingBackupContextKey{}, codingBackupLaunch{Subscription: true})
	child, err := s.desktopCreateSession(ctx, in)
	if err != nil {
		return child.ID, err
	}
	if child.ID == "" || child.ID == parentID {
		return "", errors.New("linked session creation returned no new session")
	}
	if child.Owner != owner {
		return child.ID, errors.New("could not verify linked session ownership")
	}
	// Finish publishing a session already launched even if the worker times out.
	publish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return child.ID, s.groupGoalLink(publish, parentID, child.ID, in.DisplayLabel)
}

func (s *Server) groupGoalLink(ctx context.Context, parentID, childID, label string) error {
	layout, err := s.workspace.GetLayout(ctx)
	if err != nil {
		return err
	}
	var group string
	next := 0
	for _, pane := range layout.Panes {
		if pane.SessionID == parentID {
			group = pane.GroupID
		}
		next = max(next, pane.SortOrder+1)
	}
	if s.events != nil {
		defer s.events.Emit(events.WorkspaceLayoutUpdated, childID, nil)
	}
	if group == "" {
		g, err := s.workspace.CreateGroup(ctx, "Linked goal", "#0d9488")
		if err != nil {
			return err
		}
		group = g.ID
		if _, err = s.workspace.PatchPane(ctx, workspace.UpdatePaneRequest{SessionID: parentID, HasGroupID: true, GroupID: group}); err != nil {
			_, cleanup := s.workspace.DeleteGroup(ctx, group)
			return errors.Join(err, cleanup)
		}
	}
	_, err = s.workspace.PatchPane(ctx, workspace.UpdatePaneRequest{SessionID: childID, HasGroupID: true, GroupID: group, HasName: true, Name: label, HasSortOrder: true, SortOrder: next, HasSupportsMessagesView: true, SupportsMessagesView: true})
	return err
}

func (s *Server) goalChildBinding(ctx context.Context, id, owner string) (string, error) {
	m, err := s.sessionStore.Get(ctx, id)
	if err != nil || m.ID != id || m.Owner != owner || m.Retired() || m.Status != sessionstore.StatusLive || m.Origin != sessionstore.OriginUI {
		return "", goalInvalid("Could not verify the linked session.")
	}
	return initialGoalBinding(goalSessionMetadata(m), ""), nil
}
