package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/vrooli/api-core/targetmodel"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/shared"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/backend"
	"web-console/internal/policy"
	intSessions "web-console/internal/sessions"
	"web-console/session"
)

// Create implements sessions.RemoteService. Remote sessions use the same
// session.Manager and typed SessionsService as local sessions; the only
// remote-specific data is the Bridge launch specification stored in the
// manager's backend registry.
func (s *Server) Create(ctx context.Context, in sessionsH.CreateInput) (sessionsH.Session, error) {
	target, ok := s.targetByID(strings.TrimSpace(in.TargetID))
	if !ok {
		return sessionsH.Session{}, fmt.Errorf("%w: %s", sessionsH.ErrTargetNotFound, in.TargetID)
	}
	if target.DeviceKind == "local" {
		return sessionsH.Session{}, fmt.Errorf("%w: local target must use the local session backend", sessionsH.ErrTargetUnavailable)
	}
	decision := targetmodel.EvaluateOperationReadiness(target.Target, targetmodel.OperationHeadlessExecution, time.Now().UTC())
	if !decision.Ready {
		reason := decision.Detail
		if reason == "" {
			reason = target.Reason
		}
		if reason == "" {
			reason = "target is not dispatchable"
		}
		return sessionsH.Session{}, fmt.Errorf("%w: %s", sessionsH.ErrTargetUnavailable, reason)
	}
	if in.ExecuteLaunchCommand {
		if err := ensureLaunchCapability(target, in.LaunchCommand); err != nil {
			return sessionsH.Session{}, err
		}
	}
	if s.sessions == nil {
		return sessionsH.Session{}, fmt.Errorf("%w: remote session manager is not configured", sessionsH.ErrRemoteUnavailable)
	}

	cols, rows := in.Cols, in.Rows
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	var sessionPolicy *policy.Policy
	if in.HasPolicy {
		sessionPolicy = &policy.Policy{Mode: policy.Mode(in.Policy.Mode), Duration: in.Policy.Duration}
	}
	baseURL := ""
	if target.BaseURLExplicit {
		baseURL = target.BaseURL
	}
	created, err := s.sessions.CreateRemote(ctx, session.RemoteLaunch{
		BaseURL: baseURL, NodeID: target.NodeID, OwnerToken: target.OwnerToken,
		ReauthToken: target.ReauthToken,
		Cols:        uint16(cols), Rows: uint16(rows), LaunchCommand: in.LaunchCommand,
		ExecuteLaunchCommand: in.ExecuteLaunchCommand,
	}, sessionPolicy)
	if err != nil {
		return sessionsH.Session{}, err
	}
	trackingDegraded := false
	if s.sessionStore != nil {
		if err := s.sessionStore.SetProvenance(ctx, created.ID, "remote", "target:"+target.ID, target.Label); err != nil {
			trackingDegraded = true
			log.Printf("remote session %s: persist provenance: %v", created.ID, err)
		}
	}
	response := intSessions.FromSession(created)
	return sessionsH.Session{
		ID: response.ID, Shell: response.Shell, CreatedAt: response.CreatedAt,
		Cols: response.Cols, Rows: response.Rows, Backend: string(response.Backend),
		SurvivesRestart: true, Policy: sessionsH.Policy{Mode: string(response.Policy.Mode), Duration: response.Policy.Duration},
		TrackingDegraded: trackingDegraded,
		Origin:           "remote", Owner: "target:" + target.ID, DisplayLabel: target.Label,
		Target: targetToProto(target),
	}, nil
}

// ensureLaunchCapability prevents a remote session from being created when
// the command would immediately fail because the selected node does not have
// the requested coding agent. Commands outside the governed agent set remain
// valid shell commands and do not require a capability inventory entry.
func ensureLaunchCapability(target targetConnection, command string) error {
	capability, recognized := launchCapability(command)
	if !recognized {
		return nil
	}
	identity := targetmodel.ReadinessCapabilityPrefix + capability
	for _, fact := range target.Readiness {
		if fact.Identity != identity {
			continue
		}
		state := fact.State
		if state == "" {
			if fact.Passed {
				state = targetmodel.ReadinessReady
			} else {
				state = targetmodel.ReadinessMissing
			}
		}
		if state == targetmodel.ReadinessReady {
			return nil
		}
		// Lead with what the machine actually observed. Reporting only the
		// state and a generic recovery line told an operator that codex was
		// "unknown" and to refresh a probe that was already reporting
		// correctly, while the observation itself said the agent was installed
		// and its Node.js runtime was unreachable.
		return fmt.Errorf("%w: %s on %s is %s%s", sessionsH.ErrTargetUnavailable,
			capabilityName(fact, capability), target.Label, state, capabilityGuidance(fact))
	}
	return fmt.Errorf("%w: capability %q on %s is unknown; refresh the target inventory before launching", sessionsH.ErrTargetUnavailable, capability, target.Label)
}

// capabilityName prefers the machine's own label ("Codex") over the slug, so
// the refusal names the agent the way the operator selected it.
func capabilityName(fact targetmodel.ReadinessCheck, capability string) string {
	if label := strings.TrimSpace(fact.Label); label != "" {
		return label
	}
	return capability
}

// capabilityGuidance appends what the machine observed, then what to do about
// it, skipping whichever the observation did not carry. The detail comes first
// because it is evidence from the machine itself; the recovery action is
// advice derived from the state alone.
func capabilityGuidance(fact targetmodel.ReadinessCheck) string {
	parts := make([]string, 0, 2)
	for _, value := range []string{fact.Detail, fact.RecoveryAction} {
		if value = strings.TrimSpace(value); value != "" {
			parts = append(parts, value)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "; " + strings.Join(parts, " — ")
}

func launchCapability(command string) (string, bool) {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(command)))
	if len(fields) == 0 {
		return "", false
	}
	base := func(value string) string {
		value = strings.TrimSpace(value)
		if index := strings.LastIndex(value, "/"); index >= 0 {
			value = value[index+1:]
		}
		return value
	}
	for index, field := range fields {
		switch base(field) {
		case "claude", "claude-code":
			return "claude", true
		case "codex":
			return "codex", true
		case "opencode":
			return "opencode", true
		case "grok":
			return "grok", true
		case "agy", "antigravity":
			return "agy", true
		case "vrooli-agent-launcher":
			for _, arg := range fields[index+1:] {
				if strings.HasPrefix(arg, "--agent=") {
					return normalizeLaunchRunner(strings.TrimPrefix(arg, "--agent="))
				}
			}
		case "vrooli":
			if index+2 < len(fields) && fields[index+1] == "agent" && fields[index+2] == "launch" {
				for offset := index + 3; offset < len(fields); offset++ {
					if strings.HasPrefix(fields[offset], "--runner=") {
						return normalizeLaunchRunner(strings.TrimPrefix(fields[offset], "--runner="))
					}
				}
				return "claude", true
			}
		}
	}
	return "", false
}

func normalizeLaunchRunner(runner string) (string, bool) {
	switch runner {
	case "claude", "claude-code":
		return "claude", true
	case "codex":
		return "codex", true
	case "opencode":
		return "opencode", true
	case "grok":
		return "grok", true
	case "agy", "antigravity":
		return "agy", true
	default:
		return "", false
	}
}

func (s *Server) List(ctx context.Context) ([]sessionsH.Session, error) {
	items := make([]sessionsH.Session, 0)
	if s.sessions == nil {
		return items, nil
	}
	currentSessions := s.sessions.List()
	var targetsByID map[string]targetConnection
	for _, current := range currentSessions {
		if current != nil && current.Backend == backend.Remote {
			targetsByID = s.remoteTargetIndex()
			break
		}
	}
	for _, current := range currentSessions {
		if current != nil && current.Backend == backend.Remote {
			items = append(items, s.managerRemoteSession(ctx, current, targetsByID))
		}
	}
	return items, nil
}

func (s *Server) Get(ctx context.Context, id string) (sessionsH.Session, error) {
	if s.sessions == nil {
		return sessionsH.Session{}, fmt.Errorf("%w: remote session manager is not configured", sessionsH.ErrRemoteUnavailable)
	}
	current, ok := s.sessions.Get(id)
	if !ok || current.Backend != backend.Remote {
		return sessionsH.Session{}, fmt.Errorf("%w: %s", sessionsH.ErrNotFound, id)
	}
	return s.managerRemoteSession(ctx, current, s.remoteTargetIndex()), nil
}

// remoteTargetIndex snapshots the live target catalog once per session-list
// request. Resolving a target through targetByID for every row performs a
// Bridge registry request per remote session; on an unavailable Bridge that
// turned a normal list into N sequential three-second waits.
func (s *Server) remoteTargetIndex() map[string]targetConnection {
	index := make(map[string]targetConnection)
	for _, target := range s.remoteTargets() {
		index[target.ID] = target
	}
	return index
}

func (s *Server) managerRemoteSession(ctx context.Context, current *session.Session, targets map[string]targetConnection) sessionsH.Session {
	response := intSessions.FromSession(current)
	owner, label := "target:", "Remote target"
	if s.sessionStore != nil {
		if metadata, err := s.sessionStore.Get(ctx, current.ID); err == nil {
			if strings.TrimSpace(metadata.Owner) != "" {
				owner = metadata.Owner
			}
			if strings.TrimSpace(metadata.DisplayLabel) != "" {
				label = metadata.DisplayLabel
			}
		}
	}
	var target *sharedv1.Target
	if strings.HasPrefix(owner, "target:") {
		targetID := strings.TrimPrefix(owner, "target:")
		if candidate, ok := targets[targetID]; ok {
			target = targetToProto(candidate)
		} else if targetID != "" {
			// Keep the persisted session's target identity visible when the live
			// Bridge catalog cannot currently resolve it. The manager still owns
			// the session and its transcript; this projection makes the missing
			// control-plane detail explicit instead of rendering an unbound
			// remote session that looks like it lost its owner.
			target = targetToProto(targetConnection{Target: targetmodel.Target{
				ID: targetID, Label: label, DeviceKind: "bridge-node",
				Available: false, Mode: "unavailable",
				Reason:     "selected target is not present in the current Bridge catalog",
				NextAction: "Refresh the target catalog; the existing session remains available when its owner returns",
			}})
		}
	}
	// Remote is a backend fact even when old or damaged provenance has no
	// target owner. Keep it visibly remote instead of letting clients infer the
	// local target from a missing target field.
	if target == nil {
		target = targetToProto(targetConnection{Target: targetmodel.Target{
			ID: "remote-unknown", Label: label, DeviceKind: "bridge-node",
			Available: false, Mode: "unavailable",
			Reason: "remote target identity is unavailable",
		}})
	}
	return sessionsH.Session{
		ID: response.ID, Shell: response.Shell, CreatedAt: response.CreatedAt,
		Cols: response.Cols, Rows: response.Rows, Backend: string(response.Backend),
		SurvivesRestart: true, Policy: sessionsH.Policy{Mode: string(response.Policy.Mode), Duration: response.Policy.Duration},
		Origin: "remote", Owner: owner, DisplayLabel: label, Target: target,
	}
}
