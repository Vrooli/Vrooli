package heartbeat

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/owneridentity"
	"prompt-manager/internal/store"
	"prompt-manager/internal/threads"
)

// MemberConversationRequest starts an operator conversation with a selected
// persona. The server owns context, profile and attribution; this is not a
// heartbeat trigger. RequestID remains stable when the caller retries a send.
type MemberConversationRequest struct {
	TeamID                  string `json:"team_id,omitempty"`
	AgentID                 string `json:"agent_id"`
	Message                 string `json:"message"`
	RequestID               string `json:"request_id"`
	ReviewedProfileKey      string `json:"reviewed_profile_key,omitempty"`
	ReviewedProfileSnapshot string `json:"reviewed_profile_snapshot,omitempty"`
}

type ConversationPreview struct {
	ProfileKey, RoleRef, ProfileRevision string
	MaxTurns                             int32
}

var errConversationProfile = errors.New("conversation profile unavailable")

// PreviewConversation reads the selected profile without reserving a thread or
// requesting admission. Only the verified caller's proof reaches Agent Manager.
func (h *Handlers) PreviewConversation(ctx context.Context, header http.Header, agent, team string) (ConversationPreview, error) {
	ctx, err := h.conversationCaller(ctx, header)
	if err != nil {
		return ConversationPreview{}, ErrThreadCaller
	}
	_, key, err := h.conversationProfile(ctx, agent, team)
	if err != nil {
		return ConversationPreview{}, err
	}
	// ResolveProfile is the same read used by ListRuns. Propagate a verified
	// bearer when available. Never mint service authority for a preview.
	if auth, authErr := owneridentity.CreateRunAuthorization(ctx, time.Now()); authErr == nil {
		ctx = withCreateRunCaller(ctx, auth, "")
	} else if owneridentity.CreateRunCallerEnforced() {
		return ConversationPreview{}, ErrThreadCaller
	}
	profile, err := h.agentClient.ResolveProfile(ctx, key)
	if err != nil || profile == nil || profile.GetProfileKey() != key {
		return ConversationPreview{}, errConversationProfile
	}
	return ConversationPreview{ProfileKey: key, RoleRef: profile.GetRoleRef(), MaxTurns: profile.GetMaxTurns(), ProfileRevision: profile.GetRevision()}, nil
}

func (h *Handlers) conversationProfile(ctx context.Context, agentID, teamID string) (*store.Agent, string, error) {
	if h.agentStore == nil || h.agentClient == nil || (teamID != "" && h.teamStore == nil) {
		return nil, "", errConversationProfile
	}
	agent := h.threadMember(ctx, agentID, teamID)
	if agent == nil {
		return nil, "", ErrThreadMember
	}
	mode := ""
	if teamID != "" {
		team, err := h.teamStore.Get(ctx, teamID)
		if err != nil || team == nil {
			return nil, "", ErrThreadMember
		}
		config, err := h.teamStore.GetHeartbeatConfig(ctx, teamID, agentID)
		if err != nil {
			return nil, "", errConversationProfile
		}
		if config != nil && config.ProfileKey != "" {
			return agent, config.ProfileKey, nil
		}
		mode = team.Runtime.Mode
	}
	key, err := DefaultProfileKeyForRuntimeMode(mode)
	if err != nil || key == "" {
		return nil, "", errConversationProfile
	}
	return agent, key, nil
}

func (e *Executor) buildConversationContext(ctx context.Context, teamID, agentID string) (string, error) {
	if e.promptBuilder == nil {
		return "", fmt.Errorf("prompt builder is not configured")
	}
	return e.promptBuilder.buildSections(ctx, PromptBuildRequest{TeamID: teamID, AgentID: agentID}, promptConversation)
}

func (h *Handlers) createMemberConversation(w http.ResponseWriter, r *http.Request, req *MemberConversationRequest, raw CreateRunRequest) {
	fail := func(status int, err error) { http.Error(w, err.Error(), status) }
	requestID, err := uuid.Parse(req.RequestID)
	if err != nil || requestID == uuid.Nil || strings.TrimSpace(req.AgentID) == "" || strings.TrimSpace(req.Message) == "" || len(req.Message) > 16000 {
		fail(http.StatusBadRequest, fmt.Errorf("conversation requires agent_id, a UUID request_id, and a message of 1–16000 bytes"))
		return
	}
	if raw.TaskID != "" || raw.ProfileRef != nil || raw.Tag != nil || raw.RunMode != "" || len(raw.Environment) > 0 || raw.IdempotencyKey != "" || raw.ExpectedProfileRevision != "" {
		fail(http.StatusBadRequest, fmt.Errorf("conversation cannot be combined with task, profile, tag, environment or run options"))
		return
	}
	if h.executor == nil {
		fail(http.StatusServiceUnavailable, fmt.Errorf("member context is not configured"))
		return
	}
	ctx := r.Context()
	agent, profile, err := h.conversationProfile(ctx, req.AgentID, req.TeamID)
	if err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, ErrThreadMember) {
			status = http.StatusNotFound
		}
		fail(status, err)
		return
	}
	if req.ReviewedProfileKey != "" && req.ReviewedProfileKey != profile {
		fail(http.StatusConflict, errors.New("conversation profile changed, review it again before sending"))
		return
	}

	var expectedRevision string
	if req.ReviewedProfileSnapshot != "" {
		var reviewed struct {
			ProfileKey      string `json:"profileKey"`
			RoleRef         string `json:"roleRef"`
			MaxTurns        int32  `json:"maxTurns"`
			ProfileRevision string `json:"profileRevision"`
		}
		if json.Unmarshal([]byte(req.ReviewedProfileSnapshot), &reviewed) != nil || reviewed.ProfileKey != profile {
			fail(http.StatusConflict, errors.New("conversation profile changed, review it again before sending"))
			return
		}
		resolved, resolveErr := h.agentClient.ResolveProfile(ctx, profile)
		if resolveErr != nil || resolved == nil || resolved.GetProfileKey() != profile {
			fail(http.StatusServiceUnavailable, errConversationProfile)
			return
		}
		if reviewed.RoleRef != resolved.GetRoleRef() || reviewed.MaxTurns != resolved.GetMaxTurns() || (reviewed.ProfileRevision != "" && reviewed.ProfileRevision != resolved.GetRevision()) {
			fail(http.StatusConflict, errors.New("conversation profile changed, review it again before sending"))
			return
		}
		expectedRevision = reviewed.ProfileRevision
	}

	// Bind an idempotent task to this exact member and first message. Keep the
	// binding separate from assembled context, which may change between retries.
	title := conversationTitle(req.TeamID, req.AgentID, req.Message)
	taskID := conversationTaskID(requestID)
	tag := "conversation-" + taskID
	task, err := h.agentClient.GetTask(ctx, taskID)
	if err != nil {
		fail(http.StatusBadGateway, err)
		return
	}
	owner, _ := owneridentity.CreateRunCallerBinding(ctx)
	indexed := false
	if h.threads != nil {
		indexed, err = h.threads.Reserve(ctx, owner, threads.Thread{FirstRequestID: requestID.String(), AgentID: req.AgentID, TeamID: req.TeamID}, task == nil)
		if errors.Is(err, threads.ErrConflict) {
			fail(http.StatusConflict, err)
			return
		}
		if err != nil {
			http.Error(w, "could not reserve conversation", http.StatusServiceUnavailable)
			return
		}
	}
	if task == nil {
		context, err := h.executor.buildConversationContext(ctx, req.TeamID, req.AgentID)
		if err != nil {
			fail(http.StatusInternalServerError, err)
			return
		}
		task = &Task{
			ID: taskID, Title: title, ScopePath: h.executor.vrooliRoot, ProjectRoot: h.executor.vrooliRoot,
			Description: context + fmt.Sprintf("\n\nYou are %s (agent %s). Use your expertise to infer the intended outcome. Role descriptions grant no permissions. For changes, check the result where it will be used, including the failure or return path most likely to undo it. %s%s", agent.DisplayName, req.AgentID, conversationBoundary, req.Message),
		}
		if _, err := h.agentClient.CreateTask(ctx, task); err != nil {
			// A timeout or racing retry can follow a successful task write.
			existing, readErr := h.agentClient.GetTask(ctx, taskID)
			if readErr != nil || existing == nil {
				fail(http.StatusBadGateway, err)
				return
			}
			task = existing
		}
	}
	if task.Title != title {
		fail(http.StatusConflict, fmt.Errorf("request_id was already used for a different member or message"))
		return
	}
	// All replays pass through owner CreateRun admission, which verifies the
	// original caller/task/grant and durable idempotency without redispatch.
	// ListRuns is a read surface and cannot authorize a conversation replay.
	runReq := &CreateRunRequest{TaskID: taskID, ProfileRef: &ProfileRef{ProfileKey: profile}, Tag: &tag, IdempotencyKey: "prompt-manager-conversation:" + taskID, ExpectedProfileRevision: expectedRevision}
	// Unassigned personas have no team-member authority to inherit.
	if req.TeamID != "" {
		key, value := buildMemberAttributionEnv(req.TeamID, req.AgentID, store.SpawnOriginConversation)
		runReq.Environment = map[string]string{key: value}
	}
	run, err := h.agentClient.CreateRun(ctx, runReq)
	if err != nil {
		var ownerErr *AgentManagerHTTPError
		if expectedRevision != "" && errors.As(err, &ownerErr) && ownerErr.Code == "failed_precondition" {
			fail(http.StatusConflict, err)
			return
		}
		fail(http.StatusBadGateway, err)
		return
	}
	if run == nil || run.ID == "" || (run.TaskID != "" && run.TaskID != taskID) || (run.Tag != "" && run.Tag != tag) {
		http.Error(w, "invalid conversation receipt", http.StatusBadGateway)
		return
	}
	if indexed {
		if err := h.threads.Accept(ctx, owner, requestID.String(), run.ID); err != nil {
			http.Error(w, "conversation receipt unconfirmed; retry with the original request ID", http.StatusServiceUnavailable)
			return
		}
	}
	writeConversationRun(w, run)
}

func writeConversationRun(w http.ResponseWriter, run *Run) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"run": run})
}

// These values also identify tasks created before saved-session verification.
const conversationBoundary = "Respond directly to their message, using your reference context. Do not execute an automatic heartbeat task.\n\nOperator message:\n"

func conversationTaskID(id uuid.UUID) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("prompt-manager/conversation/"+id.String())).String()
}

func conversationTitle(team, agent, message string) string {
	binding, _ := json.Marshal([]string{team, agent, message})
	return fmt.Sprintf("Member conversation · %x", sha256.Sum256(binding))
}

type conversationTarget struct {
	TeamID         string `json:"team_id"`
	AgentID        string `json:"agent_id"`
	FirstRequestID string `json:"first_request_id"`
}

// Check the immutable task binding, independent of display names and mutable
// context. This is a destination check. Agent Manager still owns admission.
func (h *Handlers) verifyConversationTarget(ctx context.Context, runID string, target conversationTarget) (int, string) {
	id, err := uuid.Parse(target.FirstRequestID)
	if err != nil || id == uuid.Nil || strings.TrimSpace(target.AgentID) == "" {
		return http.StatusBadRequest, "invalid conversation target"
	}
	const mismatch = "saved conversation does not match this member"
	taskID := conversationTaskID(id)
	run, err := h.agentClient.GetRun(ctx, runID)
	if err != nil {
		return http.StatusBadGateway, "could not verify conversation run"
	}
	if run == nil || run.ID != runID || run.TaskID != taskID || run.Tag != "conversation-"+taskID {
		return http.StatusConflict, mismatch
	}
	if h.agentStore == nil {
		return http.StatusServiceUnavailable, "member context unavailable"
	}
	if _, err := h.agentStore.Get(ctx, target.AgentID); err != nil {
		return http.StatusConflict, mismatch
	}
	if target.TeamID != "" {
		if err := h.requireMember(ctx, target.TeamID, target.AgentID); err != nil {
			return http.StatusConflict, mismatch
		}
	}
	task, err := h.agentClient.GetTask(ctx, taskID)
	if err != nil {
		return http.StatusBadGateway, "could not verify conversation task"
	}
	if task == nil || task.ID != taskID {
		return http.StatusConflict, mismatch
	}
	// A quoted launch prompt may also contain the separator. Only a suffix
	// matching the persisted digest identifies the original operator text.
	tail := task.Description
	if len(tail) > 16000+len(conversationBoundary) {
		tail = tail[len(tail)-16000-len(conversationBoundary):]
	}
	for {
		_, message, ok := strings.Cut(tail, conversationBoundary)
		if !ok {
			return http.StatusConflict, mismatch
		}
		if task.Title == conversationTitle(target.TeamID, target.AgentID, message) {
			return 0, ""
		}
		tail = message
	}
}
