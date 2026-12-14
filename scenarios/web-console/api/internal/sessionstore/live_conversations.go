package sessionstore

import "context"

// SharedConversation identifies agents that resume directly into a shared
// native store. Codex copies retain their thread ID across private homes,
// so navigation also requires the exact rollout. Launch still claims the
// resolved path independently after any child-to-parent lookup.
type SharedConversation struct {
	Agent       Agent
	NativeID    string
	RolloutPath string
}

func (m Metadata) SharedConversation() (SharedConversation, bool) {
	key := SharedConversation{Agent: m.AgentType, NativeID: m.AgentSessionID}
	switch m.AgentType {
	case AgentClaude, AgentOpenCode:
		return key, key.NativeID != ""
	case AgentCodex:
		if m.NativeThreadID != "" {
			key.NativeID = m.NativeThreadID
		}
		key.RolloutPath = m.LastRolloutPath
		return key, key.NativeID != "" && key.RolloutPath != ""
	default:
		return SharedConversation{}, false
	}
}

// Presence blocks duplicate recovery. An empty value means multiple owners,
// so no single pane is a safe navigation destination.
type LiveConversations map[SharedConversation]string

func (live LiveConversations) record(key SharedConversation, id string) {
	if previous, exists := live[key]; exists && previous != id {
		id = ""
	}
	live[key] = id
}

func (live LiveConversations) Owner(m Metadata) (string, bool) {
	key, shared := m.SharedConversation()
	id, exists := live[key]
	return id, shared && exists
}

func (live LiveConversations) Add(m Metadata) {
	if key, shared := m.SharedConversation(); shared && m.Status == StatusLive && m.ArchivedAt.IsZero() {
		live.record(key, m.ID)
	}
}

func (s *SQLStore) LiveConversations(ctx context.Context) (LiveConversations, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,agent_type,agent_session_id,native_thread_id,last_rollout_path FROM sessions
 WHERE status='live' AND archived_at='' AND (
 (agent_type IN (?,?) AND agent_session_id<>'') OR
 (agent_type=? AND last_rollout_path<>''))`, AgentClaude, AgentOpenCode, AgentCodex)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	live := make(LiveConversations)
	for rows.Next() {
		m := Metadata{Status: StatusLive}
		if err := rows.Scan(&m.ID, &m.AgentType, &m.AgentSessionID, &m.NativeThreadID, &m.LastRolloutPath); err != nil {
			return nil, err
		}
		live.Add(m)
	}
	return live, rows.Err()
}

func (s *InMemoryStore) LiveConversations(context.Context) (LiveConversations, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := make(LiveConversations)
	for _, m := range s.sessions {
		live.Add(m)
	}
	return live, nil
}
