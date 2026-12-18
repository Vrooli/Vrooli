package main

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"

	"web-console/internal/sessionstore"
	"web-console/internal/workspaceactor"
)

type workspaceTargetActors struct {
	bindings *workspaceactor.Store
	sessions sessionstore.Store
}

type workspaceActorHandoff struct {
	run       uuid.UUID
	sessionID string
	shared    bool
}

// remember runs after both owners confirm an assignment. Preserve the binding
// even if the caller disconnects after the provider changes drivers.
func (a *workspaceTargetActors) remember(ctx context.Context, target workspaceactor.Target, handoff workspaceActorHandoff) {
	if a == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := a.bindings.Bind(ctx, target, handoff.run, handoff.sessionID, handoff.shared); err != nil {
		// The provider has already moved control.
		log.Print("Aquila target handoff association unavailable")
	}
}

type workspaceActor struct{ label, sessionID string }

type workspaceTargetConversation struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

func (a *workspaceTargetActors) sharedConversations(ctx context.Context, target workspaceactor.Target, owner string) map[string][]workspaceTargetConversation {
	if a == nil || a.bindings == nil || a.sessions == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	bindings, err := a.bindings.SharedSessions(ctx, target)
	if err != nil {
		return nil
	}
	result := make(map[string][]workspaceTargetConversation, len(bindings))
	for targetID, sessions := range bindings {
		for _, id := range sessions {
			meta, err := a.sessions.Get(ctx, id)
			if err == nil && meta.ID == id && meta.Owner == owner &&
				meta.Status == sessionstore.StatusLive && meta.ArchivedAt.IsZero() {
				result[targetID] = append(result[targetID], workspaceTargetConversation{ID: id, Label: workspaceActorLabel(meta)})
			}
		}
	}
	return result
}

func (a *workspaceTargetActors) lookup(ctx context.Context, target workspaceactor.Target, owner string, runs []uuid.UUID) map[uuid.UUID]workspaceActor {
	if a == nil || len(runs) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	bindings, err := a.bindings.Sessions(ctx, target, runs)
	if err != nil {
		return nil
	}
	result := make(map[uuid.UUID]workspaceActor, len(bindings))
	sessions := make(map[string]workspaceActor)
	for run, sessionID := range bindings {
		actor, checked := sessions[sessionID]
		if !checked {
			meta, err := a.sessions.Get(ctx, sessionID)
			if err == nil && meta.ID == sessionID && meta.Owner == owner {
				actor = workspaceActor{label: workspaceActorLabel(meta), sessionID: sessionID}
			}
			sessions[sessionID] = actor
		}
		result[run] = actor
	}
	return result
}

func workspaceActorLabel(meta sessionstore.Metadata) string {
	if label := strings.Join(strings.Fields(meta.DisplayLabel), " "); label != "" {
		const maxLabelRunes = 120
		if runes := []rune(label); len(runes) > maxLabelRunes {
			return string(runes[:maxLabelRunes-1]) + "…"
		}
		return label
	}
	return agentDisplayName(string(meta.AgentType))
}

func (a *workspaceTargetActors) projectTarget(ctx context.Context, target workspaceactor.Target, owner string, payload []byte, handoff workspaceActorHandoff) []byte {
	var body map[string]json.RawMessage
	if json.Unmarshal(payload, &body) != nil || body == nil {
		return payload
	}
	var id, driver string
	_ = json.Unmarshal(body["id"], &id)
	_ = json.Unmarshal(body["driver"], &driver)
	if target.ID == "" {
		target.ID = id
	}
	var actor, returnActor workspaceActor
	if id != "" && id == target.ID {
		switch driver {
		case "agent":
			if run := workspaceActorRun(body["agent_run_id"]); run != uuid.Nil {
				if handoff.run == run {
					a.remember(ctx, target, handoff)
				}
				actor = a.lookup(ctx, target, owner, []uuid.UUID{run})[run]
			}
		case "human":
			if run := workspaceActorRun(body["return_to_run_id"]); run != uuid.Nil {
				returnActor = a.lookup(ctx, target, owner, []uuid.UUID{run})[run]
			}
		}
		setWorkspaceTargetConversations(body, a.sharedConversations(ctx, target, owner)[id])
	} else {
		setWorkspaceTargetConversations(body, nil)
	}
	setWorkspaceActor(body, "actor", actor)
	setWorkspaceActor(body, "return_actor", returnActor)
	payload, _ = json.Marshal(body)
	return payload
}

func (a *workspaceTargetActors) projectTargetInventory(ctx context.Context, target workspaceactor.Target, owner string, payload []byte) []byte {
	var body map[string]json.RawMessage
	var targets []map[string]json.RawMessage
	if json.Unmarshal(payload, &body) != nil || json.Unmarshal(body["targets"], &targets) != nil {
		return payload
	}
	conversations := a.sharedConversations(ctx, target, owner)
	verifiedTargets := targets[:0]
	for _, entry := range targets {
		var id string
		if json.Unmarshal(entry["id"], &id) != nil || id == "" {
			continue
		}
		setWorkspaceTargetConversations(entry, conversations[id])
		verifiedTargets = append(verifiedTargets, entry)
	}
	body["targets"], _ = json.Marshal(verifiedTargets)
	payload, _ = json.Marshal(body)
	return payload
}

func setWorkspaceTargetConversations(body map[string]json.RawMessage, conversations []workspaceTargetConversation) {
	delete(body, "attached_conversations")
	if len(conversations) != 0 {
		body["attached_conversations"], _ = json.Marshal(conversations)
	}
}

func (a *workspaceTargetActors) projectHistory(ctx context.Context, target workspaceactor.Target, owner string, payload []byte) []byte {
	var body map[string]json.RawMessage
	var entries []map[string]json.RawMessage
	if json.Unmarshal(payload, &body) != nil || json.Unmarshal(body["checkpoints"], &entries) != nil {
		return payload
	}
	seen := make(map[uuid.UUID]bool)
	var runs []uuid.UUID
	for _, entry := range entries {
		run := workspaceActorRun(entry["agent_run_id"])
		if run != uuid.Nil && !seen[run] {
			seen[run] = true
			runs = append(runs, run)
		}
	}
	actors := a.lookup(ctx, target, owner, runs)
	for _, entry := range entries {
		setWorkspaceActor(entry, "actor", actors[workspaceActorRun(entry["agent_run_id"])])
	}
	body["checkpoints"], _ = json.Marshal(entries)
	payload, _ = json.Marshal(body)
	return payload
}

func workspaceActorRun(value json.RawMessage) uuid.UUID {
	var run uuid.UUID
	_ = json.Unmarshal(value, &run)
	return run
}

// Only the gateway can attribute a run to a conversation. Provider payloads
// supply run selectors and must never supply a link destination or label.
func setWorkspaceActor(body map[string]json.RawMessage, prefix string, actor workspaceActor) {
	labelKey, sessionKey := prefix+"_label", prefix+"_session_id"
	delete(body, labelKey)
	delete(body, sessionKey)
	if actor.label != "" {
		body[labelKey], _ = json.Marshal(actor.label)
	}
	if actor.sessionID != "" {
		body[sessionKey], _ = json.Marshal(actor.sessionID)
	}
}
