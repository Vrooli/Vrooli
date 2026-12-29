package heartbeat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/owneridentity"

	"prompt-manager/internal/requestpolicy"
	"prompt-manager/internal/store"
	"prompt-manager/internal/teamconfig"
	"prompt-manager/internal/threads"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// Handlers provides HTTP handlers for heartbeat operations
type Handlers struct {
	threads            *threads.Index
	runCallerValidator owneridentity.Validator
	teamStore          *store.FileTeamStore
	agentStore         *store.FileAgentStore
	relationStore      store.RelationStore
	scheduler          *Scheduler
	executor           *Executor
	runRegistry        *RunRegistry
	agentClient        AgentClient
	teamExecStore      *TeamExecutionStore
	controlStore       *HeartbeatControlStore
	manualTriggerMu    sync.Mutex
}

// SetControlStore attaches the heartbeat engagement guard.
func (h *Handlers) SetControlStore(controlStore *HeartbeatControlStore) {
	h.controlStore = controlStore
}

// NewHandlers creates new heartbeat handlers
// HandlersDeps carries what the heartbeat handlers need.
//
// This replaced eight positional parameters, of which most call sites passed
// nil for most. `NewHandlers(nil, nil, nil, nil, nil, nil, mockClient, nil)`
// gave a reader no way to know which nil mattered, and adding a dependency
// meant editing every call site to add one more nil. A named field says which
// collaborator a test actually needs; every other field being absent is then
// information rather than noise.
type HandlersDeps struct {
	Threads            *threads.Index
	RunCallerValidator owneridentity.Validator
	TeamStore          *store.FileTeamStore
	AgentStore         *store.FileAgentStore
	RelationStore      store.RelationStore
	Scheduler          *Scheduler
	Executor           *Executor
	RunRegistry        *RunRegistry
	AgentClient        AgentClient
	TeamExecStore      *TeamExecutionStore
}

func NewHandlers(deps HandlersDeps) *Handlers {
	if deps.RunCallerValidator == nil {
		deps.RunCallerValidator = owneridentity.NewClient(owneridentity.Config{Resolver: discovery.NewResolver(discovery.ResolverConfig{})})
	}
	return &Handlers{
		runCallerValidator: deps.RunCallerValidator,
		threads:            deps.Threads,
		teamStore:          deps.TeamStore,
		agentStore:         deps.AgentStore,
		relationStore:      deps.RelationStore,
		scheduler:          deps.Scheduler,
		executor:           deps.Executor,
		runRegistry:        deps.RunRegistry,
		agentClient:        deps.AgentClient,
		teamExecStore:      deps.TeamExecStore,
	}
}

var errMemberNotFound = errors.New("team member not found")

func (h *Handlers) requireMember(ctx context.Context, teamID, agentID string) error {
	if h.relationStore == nil {
		return errors.New("relation store not configured")
	}
	if agentID == "" {
		return errors.New("agentId is required")
	}
	if _, err := h.relationStore.GetTeamMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errMemberNotFound
		}
		return err
	}
	return nil
}

func (h *Handlers) requireActiveLeadHeartbeatConfig(ctx context.Context, team *store.Team) (*store.HeartbeatConfig, error) {
	if team == nil {
		return nil, fmt.Errorf("team not found")
	}
	if h.relationStore == nil {
		return nil, fmt.Errorf("relation store not configured")
	}

	leadAgentID := strings.TrimSpace(team.Coordination.LeadAgentID)
	if leadAgentID == "" {
		return nil, fmt.Errorf("coordination.leadAgentId is required for leader-led single-process teams")
	}

	membership, err := h.relationStore.GetTeamMember(ctx, team.ID, leadAgentID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || strings.Contains(strings.ToLower(err.Error()), "not found") {
			return nil, fmt.Errorf("coordination.leadAgentId %q must reference an active team member", leadAgentID)
		}
		return nil, fmt.Errorf("validating coordination.leadAgentId %q: %w", leadAgentID, err)
	}
	if membership.Status != store.MemberStatusActive {
		return nil, fmt.Errorf("coordination.leadAgentId %q must reference an active team member", leadAgentID)
	}

	config, err := h.teamStore.GetHeartbeatConfig(ctx, team.ID, leadAgentID)
	if err != nil {
		return nil, fmt.Errorf("validating lead heartbeat config: %w", err)
	}
	if config == nil {
		return nil, fmt.Errorf("leader-led single-process teams require a heartbeat config for lead agent %q", leadAgentID)
	}

	return config, nil
}

// ListHeartbeats handles GET /teams/{id}/heartbeats - lists all heartbeat configs for a team
func (h *Handlers) ListHeartbeats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]

	configs, err := h.teamStore.ListHeartbeatConfigs(ctx, teamID)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, "Team not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	responses := make([]HeartbeatConfigResponse, 0, len(configs))
	for _, config := range configs {
		responses = append(responses, h.toResponse(&config))
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(responses)
}

// PreviewPrompt handles POST /prompt-preview - builds a prompt preview for an agent (optionally within a team).
func (h *Handlers) PreviewPrompt(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req PromptPreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.AgentID) == "" {
		http.Error(w, "agentId is required", http.StatusBadRequest)
		return
	}

	if h.executor == nil {
		http.Error(w, "Prompt preview not available", http.StatusInternalServerError)
		return
	}

	prompt, err := h.executor.BuildPrompt(ctx, req.TeamID, req.AgentID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "not found") {
			http.Error(w, "Agent or team not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(PromptPreviewResponse{
		AgentID: req.AgentID,
		TeamID:  req.TeamID,
		Prompt:  prompt,
	})
}

// PreviewPromptStructured handles POST /prompt-preview-structured - returns the prompt as structured sections.
func (h *Handlers) PreviewPromptStructured(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req PromptPreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.AgentID) == "" {
		http.Error(w, "agentId is required", http.StatusBadRequest)
		return
	}

	if h.executor == nil {
		http.Error(w, "Prompt preview not available", http.StatusInternalServerError)
		return
	}

	sections, err := h.executor.BuildPromptStructured(ctx, req.TeamID, req.AgentID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "not found") {
			http.Error(w, "Agent or team not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(StructuredPromptPreviewResponse{
		AgentID:  req.AgentID,
		TeamID:   req.TeamID,
		Sections: sections,
	})
}

// PreviewPromptMatrix handles GET /teams/{id}/prompt-matrix - returns structured prompts for every member.
func (h *Handlers) PreviewPromptMatrix(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	teamID := mux.Vars(r)["id"]

	// Validate team exists
	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		http.Error(w, "team not found", http.StatusNotFound)
		return
	}

	// List members
	members, err := h.relationStore.ListTeamMembers(ctx, teamID)
	if err != nil {
		http.Error(w, "failed to list team members", http.StatusInternalServerError)
		return
	}

	entries := make([]TeamPromptMatrixEntry, 0, len(members))
	for _, m := range members {
		entry := TeamPromptMatrixEntry{AgentID: m.AgentID}

		// Resolve display name
		if ag, err := h.agentStore.Get(ctx, m.AgentID); err == nil && ag.DisplayName != "" {
			entry.DisplayName = ag.DisplayName
		} else {
			entry.DisplayName = m.AgentID
		}

		// Build structured prompt
		if h.executor == nil {
			entry.Error = "executor not configured"
		} else {
			sections, err := h.executor.BuildPromptStructured(ctx, teamID, m.AgentID)
			if err != nil {
				entry.Error = err.Error()
			} else {
				entry.Sections = sections
			}
		}

		entries = append(entries, entry)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(TeamPromptMatrixResponse{
		TeamID:  teamID,
		Entries: entries,
	})
}

// GetHeartbeat handles GET /teams/{id}/heartbeats/{agentId} - gets heartbeat config
func (h *Handlers) GetHeartbeat(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]
	if err := requestpolicy.RequirePreparationRead(ctx, teamID); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			http.Error(w, "Team member not found", http.StatusNotFound)
			return
		}
		if strings.Contains(err.Error(), "required") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	config, err := h.teamStore.GetHeartbeatConfig(ctx, teamID, agentID)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, "Team not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if config == nil {
		http.Error(w, "Heartbeat config not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.toResponse(config))
}

// CreateHeartbeat handles POST /teams/{id}/heartbeats/{agentId} - creates heartbeat config
func (h *Handlers) CreateHeartbeat(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	if err := h.requireTeamManagement(ctx, teamID); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	var req CreateHeartbeatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if req.Schedule == "" && (req.Enabled == nil || *req.Enabled) {
		http.Error(w, "schedule is required unless explicitly disabled", http.StatusBadRequest)
		return
	}
	if err := req.WakeAdmission.Validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	team, err := h.teamStore.Get(ctx, teamID)
	if err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			http.Error(w, "Team member not found", http.StatusNotFound)
			return
		}
		if strings.Contains(err.Error(), "required") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Check if config already exists
	existing, _ := h.teamStore.GetHeartbeatConfig(ctx, teamID, agentID)
	if existing != nil {
		http.Error(w, "Heartbeat config already exists", http.StatusConflict)
		return
	}

	// Create config
	config := &store.HeartbeatConfig{
		WakeAdmission: req.WakeAdmission,
		TeamID:        teamID,
		AgentID:       agentID,
		Schedule:      req.Schedule,
		ProfileKey:    req.ProfileKey,
		Enabled:       false, // Off by default
	}

	if req.Enabled != nil {
		config.Enabled = *req.Enabled
	}

	if req.TimeoutSeconds > 0 {
		v := req.TimeoutSeconds
		if v < store.MinHeartbeatTimeoutSeconds {
			v = store.MinHeartbeatTimeoutSeconds
		}
		if v > store.MaxHeartbeatTimeoutSeconds {
			v = store.MaxHeartbeatTimeoutSeconds
		}
		config.TimeoutSeconds = v
	}
	engagementEvent, err := h.operatorEngagementEventFromRequest(r, teamID, "heartbeat-config-created")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := h.teamStore.SetHeartbeatConfig(ctx, teamID, agentID, config); err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, "Team not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := h.recordOperatorEngagementEvent(ctx, engagementEvent); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Schedule if enabled
	if config.Enabled && team.Enabled && h.scheduler != nil {
		if err := h.scheduler.Schedule(teamID, agentID, config.Schedule); err != nil {
			// Log error but don't fail - config is saved
			config.Enabled = false
			_ = h.teamStore.SetHeartbeatConfig(ctx, teamID, agentID, config)
			http.Error(w, "Invalid cron schedule: "+err.Error(), http.StatusBadRequest)
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(h.toResponse(config))
}

// UpdateHeartbeat handles PUT /teams/{id}/heartbeats/{agentId} - updates heartbeat config
func (h *Handlers) UpdateHeartbeat(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	team, err := h.teamStore.Get(ctx, teamID)
	if err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			http.Error(w, "Team member not found", http.StatusNotFound)
			return
		}
		if strings.Contains(err.Error(), "required") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var req UpdateHeartbeatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := h.requireTeamManagement(ctx, teamID); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	config, err := h.teamStore.GetHeartbeatConfig(ctx, teamID, agentID)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, "Team not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if config == nil {
		http.Error(w, "Heartbeat config not found", http.StatusNotFound)
		return
	}

	// Apply updates
	if err := req.WakeAdmission.Validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.WakeAdmission != nil {
		config.WakeAdmission = req.WakeAdmission
	}
	if req.Schedule != nil {
		config.Schedule = *req.Schedule
	}
	if req.ProfileKey != nil {
		config.ProfileKey = *req.ProfileKey
	}
	if req.TimeoutSeconds != nil {
		v := *req.TimeoutSeconds
		if v < store.MinHeartbeatTimeoutSeconds {
			v = store.MinHeartbeatTimeoutSeconds
		}
		if v > store.MaxHeartbeatTimeoutSeconds {
			v = store.MaxHeartbeatTimeoutSeconds
		}
		config.TimeoutSeconds = v
	}
	wasEnabled := config.Enabled
	if req.Enabled != nil {
		config.Enabled = *req.Enabled
	}

	if config.Enabled && strings.TrimSpace(config.Schedule) == "" {
		http.Error(w, "enabled heartbeat requires a schedule", http.StatusBadRequest)
		return
	}

	engagementEvent, err := h.operatorEngagementEventFromRequest(r, teamID, "heartbeat-config-updated")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := h.teamStore.SetHeartbeatConfig(ctx, teamID, agentID, config); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := h.recordOperatorEngagementEvent(ctx, engagementEvent); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Handle schedule changes
	if h.scheduler != nil {
		if config.Enabled && team.Enabled && (!wasEnabled || req.Schedule != nil) {
			// Need to (re)schedule
			if err := h.scheduler.Schedule(teamID, agentID, config.Schedule); err != nil {
				config.Enabled = false
				_ = h.teamStore.SetHeartbeatConfig(ctx, teamID, agentID, config)
				http.Error(w, "Invalid cron schedule: "+err.Error(), http.StatusBadRequest)
				return
			}
		} else if (!config.Enabled && wasEnabled) || (!team.Enabled && wasEnabled) {
			// Need to unschedule
			h.scheduler.Unschedule(teamID, agentID)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.toResponse(config))
}

func (h *Handlers) requireTeamManagement(ctx context.Context, teamID string) error {
	if h.teamStore == nil {
		return store.AuthorizeTeamManagement(ctx, nil, teamID)
	}
	return store.AuthorizeTeamManagement(ctx, h.teamStore, teamID)
}

// DeleteHeartbeat handles DELETE /teams/{id}/heartbeats/{agentId} - deletes heartbeat config
func (h *Handlers) DeleteHeartbeat(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	if err := h.requireTeamManagement(ctx, teamID); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			http.Error(w, "Team member not found", http.StatusNotFound)
			return
		}
		if strings.Contains(err.Error(), "required") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Unschedule first
	if h.scheduler != nil {
		h.scheduler.Unschedule(teamID, agentID)
	}

	if err := h.teamStore.DeleteHeartbeatConfig(ctx, teamID, agentID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// TriggerHeartbeat handles POST /teams/{id}/heartbeats/{agentId}/trigger - manual trigger
func (h *Handlers) TriggerHeartbeat(w http.ResponseWriter, r *http.Request) {
	verifier := h.runCallerValidator
	if verifier == nil {
		verifier = owneridentity.NewClient(owneridentity.Config{Resolver: discovery.NewResolver(discovery.ResolverConfig{})})
	}
	// AUTH-01 refuses unverified callers only while VROOLI_AUTH01_ENFORCE is on
	// (P-18). Either way only verified human proof is forwarded for attribution.
	qualified, authErr := owneridentity.AuthorizeCreateRunCaller(r.Context(), r.Header, verifier, time.Now(), owneridentity.CreateRunCallerEnforced())
	if authErr != nil {
		http.Error(w, "verified human heartbeat caller required", http.StatusUnauthorized)
		return
	}
	verifiedAuthorization, _ := owneridentity.CreateRunAuthorization(qualified, time.Now())
	qualified = withCreateRunCaller(qualified, verifiedAuthorization, "")
	r = r.WithContext(qualified)
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	if h.controlStore != nil {
		if paused, err := h.controlStore.AllowStart(ctx, teamID); err != nil {
			if errors.Is(err, ErrHeartbeatPaused) {
				writeHeartbeatPaused(w, paused)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	crossTeamWake := false
	if info, err := parseAttributionHeader(r.Header.Get(attributionHeaderName)); err == nil && info.TeamID != nil && *info.TeamID != teamID {
		if !h.deliveryMemberWakesSupervisor(ctx, r, teamID) {
			http.Error(w, fmt.Sprintf("attribution: team_mismatch — header team_id=%q, URL team_id=%q; only a delivery team member may wake a supervision team member", *info.TeamID, teamID), http.StatusForbidden)
			return
		}
		crossTeamWake = true
	}
	var engagementEvent *HumanEngagementEvent
	if !crossTeamWake {
		event, err := h.operatorEngagementEventFromRequest(r, teamID, "heartbeat-manual-trigger")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		engagementEvent = event
	}
	// force bypasses the once-per-schedule-window manual-trigger dedup. Only an
	// operator may force: an agent-attributed request keeps the dedup, so an
	// agent cannot buy extra runs of an expensive member.
	force := r.URL.Query().Get("force") == "true"
	if force {
		if _, isHuman, _ := attributionFromRequest(r, teamID); r.Header.Get(attributionHeaderName) != "" && !isHuman {
			http.Error(w, "force is reserved for operator triggers", http.StatusForbidden)
			return
		}
	}

	resp, status, err := h.triggerHeartbeatMember(ctx, teamID, agentID, force)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	if err := h.recordOperatorEngagementEvent(ctx, engagementEvent); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *Handlers) triggerHeartbeatMember(ctx context.Context, teamID, agentID string, force bool) (*TriggerHeartbeatResponse, int, error) {
	if h.executor == nil {
		return nil, http.StatusServiceUnavailable, errors.New("Executor not configured")
	}

	team, err := h.teamStore.Get(ctx, teamID)
	if err != nil {
		return nil, http.StatusNotFound, errors.New("Team not found")
	}
	if err := h.requireTeamExecution(ctx, team); err != nil {
		return nil, http.StatusConflict, err
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			return nil, http.StatusNotFound, errors.New("Team member not found")
		}
		if strings.Contains(err.Error(), "required") {
			return nil, http.StatusBadRequest, err
		}
		return nil, http.StatusInternalServerError, err
	}

	// Route through the team execution store so the configured queue policy is enforced.
	if h.teamExecStore != nil {
		// Resolve profile key from heartbeat config; fall back to the
		// runtime-mode default when not explicitly set.
		profileKey, err := DefaultProfileKeyForRuntimeMode(team.Runtime.Mode)
		if err != nil {
			return nil, http.StatusInternalServerError, fmt.Errorf("resolve heartbeat profile: %w", err)
		}

		// A completed manual trigger must remain idempotent until the next
		// scheduled boundary. The queue still owns in-flight duplicate
		// protection; this persisted marker covers retries after completion and
		// survives a prompt-manager restart.
		h.manualTriggerMu.Lock()
		defer h.manualTriggerMu.Unlock()
		config, err := h.teamStore.GetHeartbeatConfig(ctx, teamID, agentID)
		if err != nil {
			return nil, http.StatusInternalServerError, fmt.Errorf("read heartbeat config: %w", err)
		}
		if config != nil && config.ProfileKey != "" {
			profileKey = config.ProfileKey
		}
		// An explicit repeat can resume only its own retained manual intent.
		// This precedes both duplicate rejection and the completed-trigger
		// dedupe window, while the handler's team/member/pause and caller gates
		// above still apply. Capacity retries never rebuild request terms.
		if retried, retryErr := h.teamExecStore.RetryManualDispatch(ctx, teamID, agentID); retried {
			if err := h.teamStore.RecordManualHeartbeatTrigger(ctx, teamID, agentID, time.Now()); err != nil {
				return nil, http.StatusInternalServerError, fmt.Errorf("record manual heartbeat retry: %w", err)
			}
			status := "retrying"
			if retryErr != nil {
				status = "waiting_for_capacity"
				log.Printf("manual heartbeat retry for %s/%s remains unresolved: %v", teamID, agentID, retryErr)
			}
			return &TriggerHeartbeatResponse{TeamID: teamID, AgentID: agentID, Status: status}, http.StatusAccepted, nil
		}
		queueStatus := h.teamExecStore.Status(teamID)
		for _, runningAgentID := range queueStatus.RunningAgentIDs {
			if runningAgentID == agentID {
				return nil, http.StatusConflict, &MemberAlreadyQueuedError{TeamID: teamID, AgentID: agentID}
			}
		}
		for _, deferredAgentID := range queueStatus.AdmissionDeferredAgentIDs {
			if deferredAgentID == agentID {
				return nil, http.StatusConflict, &MemberAlreadyQueuedError{TeamID: teamID, AgentID: agentID}
			}
		}
		for _, queuedAgentID := range queueStatus.Queue {
			if queuedAgentID == agentID {
				return nil, http.StatusConflict, &MemberAlreadyQueuedError{TeamID: teamID, AgentID: agentID}
			}
		}
		if !force && config != nil && withinManualTriggerWindow(config, time.Now().UTC()) {
			return &TriggerHeartbeatResponse{TeamID: teamID, AgentID: agentID, Status: "deduplicated"}, http.StatusAccepted, nil
		}

		enqueueResult, err := h.teamExecStore.Enqueue(ctx, teamID, agentID, profileKey)
		if err != nil {
			if IsMemberAlreadyQueued(err) {
				return nil, http.StatusConflict, err
			}
			if IsTeamDisabled(err) {
				return nil, http.StatusConflict, errors.New("Team is disabled; enable the team to run heartbeats")
			}
			return nil, http.StatusInternalServerError, err
		}
		if err := h.teamStore.RecordManualHeartbeatTrigger(ctx, teamID, agentID, time.Now()); err != nil {
			return nil, http.StatusInternalServerError, fmt.Errorf("record manual heartbeat trigger: %w", err)
		}

		return &TriggerHeartbeatResponse{
			TeamID:   enqueueResult.TeamID,
			AgentID:  enqueueResult.AgentID,
			Status:   enqueueResult.Status,
			Position: enqueueResult.Position,
		}, http.StatusAccepted, nil
	}

	// Fallback: direct execution
	result, err := h.executor.TriggerManual(ctx, teamID, agentID)
	if err != nil {
		if IsTeamDisabled(err) {
			return nil, http.StatusConflict, errors.New("Team is disabled; enable the team to run heartbeats")
		}
		if strings.Contains(err.Error(), "not found") {
			return nil, http.StatusNotFound, err
		}
		return nil, http.StatusInternalServerError, err
	}

	return &TriggerHeartbeatResponse{
		TeamID:  result.TeamID,
		AgentID: result.AgentID,
		RunID:   result.RunID,
		Status:  result.Status,
		LogPath: result.LogPath,
	}, http.StatusAccepted, nil
}

// deliveryMemberWakesSupervisor admits the one cross-team trigger the epoch
// model needs: a member of a delivery team waking a member of a supervision
// team after recording a step-back or repeated workaround in its goal home.
// It is a trigger, not a write, and it keeps the manual-trigger dedup.
func (h *Handlers) deliveryMemberWakesSupervisor(ctx context.Context, r *http.Request, targetTeamID string) bool {
	info, err := parseAttributionHeader(r.Header.Get(attributionHeaderName))
	if err != nil || info.Kind != store.KnowledgeKindAgentMember || info.TeamID == nil || *info.TeamID == targetTeamID {
		return false
	}
	target, err := h.teamStore.Get(ctx, targetTeamID)
	if err != nil || target == nil || target.Purpose != teamconfig.PurposeSupervision {
		return false
	}
	caller, err := h.teamStore.Get(ctx, *info.TeamID)
	return err == nil && caller != nil && caller.Purpose == teamconfig.PurposeDelivery
}

// withinManualTriggerWindow reports whether a manual trigger happened before
// the next occurrence of the member's configured cron schedule. Invalid or
// empty schedules use a conservative one-hour retry window.
func withinManualTriggerWindow(config *store.HeartbeatConfig, now time.Time) bool {
	if config == nil || strings.TrimSpace(config.LastManualTriggerAt) == "" {
		return false
	}
	last, err := time.Parse(time.RFC3339Nano, config.LastManualTriggerAt)
	if err != nil || now.Before(last) {
		return false
	}
	if schedule, err := cronParser.Parse(strings.TrimSpace(config.Schedule)); err == nil {
		return now.Before(schedule.Next(last))
	}
	return now.Sub(last) < time.Hour
}

func (h *Handlers) resolveHeartbeatTargetFromRunTag(ctx context.Context, tag string) (string, string, error) {
	const heartbeatTagPrefix = "heartbeat-"
	const heartbeatTagTimestampLayout = "2006-01-02T15-04-05Z"
	const heartbeatTagTimestampLen = len("2006-01-02T15-04-05Z")

	if !strings.HasPrefix(tag, heartbeatTagPrefix) {
		return "", "", fmt.Errorf("run is not a heartbeat run")
	}
	rest := strings.TrimPrefix(tag, heartbeatTagPrefix)
	if len(rest) <= heartbeatTagTimestampLen+1 {
		return "", "", fmt.Errorf("heartbeat run tag is malformed")
	}
	sepIdx := len(rest) - (heartbeatTagTimestampLen + 1)
	if sepIdx < 1 || rest[sepIdx] != '-' {
		return "", "", fmt.Errorf("heartbeat run tag is malformed")
	}
	if _, err := time.Parse(heartbeatTagTimestampLayout, rest[sepIdx+1:]); err != nil {
		return "", "", fmt.Errorf("heartbeat run tag has invalid timestamp")
	}

	teamAndAgent := rest[:sepIdx]
	teams, err := h.teamStore.List(ctx)
	if err != nil {
		return "", "", fmt.Errorf("list teams: %w", err)
	}
	sort.Slice(teams, func(i, j int) bool {
		return len(teams[i].ID) > len(teams[j].ID)
	})

	for _, team := range teams {
		prefix := team.ID + "-"
		if !strings.HasPrefix(teamAndAgent, prefix) {
			continue
		}
		agentID := strings.TrimPrefix(teamAndAgent, prefix)
		if agentID == "" {
			continue
		}
		if err := h.requireMember(ctx, team.ID, agentID); err == nil {
			return team.ID, agentID, nil
		}
	}

	return "", "", fmt.Errorf("could not resolve heartbeat team/member from run tag")
}

// RetryRun handles POST /runs/{runId}/retry - retries a heartbeat run by re-triggering its team/member heartbeat.
func (h *Handlers) RetryRun(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	runID := vars["runId"]
	if runID == "" {
		http.Error(w, "runId is required", http.StatusBadRequest)
		return
	}
	if h.agentClient == nil {
		http.Error(w, "agent client not configured", http.StatusServiceUnavailable)
		return
	}

	run, err := h.agentClient.GetRun(r.Context(), runID)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if run == nil {
		http.Error(w, "run not found", http.StatusNotFound)
		return
	}
	if strings.TrimSpace(run.Tag) == "" {
		http.Error(w, "run has no tag; cannot map to heartbeat", http.StatusBadRequest)
		return
	}

	teamID, agentID, err := h.resolveHeartbeatTargetFromRunTag(r.Context(), run.Tag)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	resp, status, err := h.triggerHeartbeatMember(r.Context(), teamID, agentID, false)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(resp)
}

// ListTeamLogs handles GET /teams/{id}/heartbeats/logs - lists execution logs across all team members
func (h *Handlers) ListTeamLogs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]

	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}

	// Parse pagination params
	limit := 25
	offset := 0
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if o := r.URL.Query().Get("offset"); o != "" {
		if parsed, err := strconv.Atoi(o); err == nil && parsed >= 0 {
			offset = parsed
		}
	}
	agentIDFilter := r.URL.Query().Get("agentId")

	// Get team members
	members, err := h.teamStore.GetMembers(ctx, teamID)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to get team members: %v", err), http.StatusInternalServerError)
		return
	}

	// Build agent display name lookup
	agentNames := make(map[string]string, len(members))
	for _, m := range members {
		name := m.AgentID
		if agent, err := h.agentStore.Get(ctx, m.AgentID); err == nil {
			name = agent.DisplayName
		}
		agentNames[m.AgentID] = name
	}

	// Collect logs from each member (or just the filtered one)
	var allEntries []TeamLogEntry
	for _, m := range members {
		if agentIDFilter != "" && m.AgentID != agentIDFilter {
			continue
		}
		logs, err := h.teamStore.ListMemberLogs(ctx, teamID, m.AgentID)
		if err != nil {
			continue
		}
		for _, logFile := range logs {
			timestamp := strings.TrimSuffix(logFile, ".log")
			allEntries = append(allEntries, TeamLogEntry{
				AgentID:          m.AgentID,
				AgentDisplayName: agentNames[m.AgentID],
				Filename:         logFile,
				Timestamp:        timestamp,
			})
		}
	}

	// Sort by timestamp descending
	sort.Slice(allEntries, func(i, j int) bool {
		return allEntries[i].Timestamp > allEntries[j].Timestamp
	})

	total := len(allEntries)

	// Apply pagination
	if offset > len(allEntries) {
		allEntries = nil
	} else {
		allEntries = allEntries[offset:]
	}
	if len(allEntries) > limit {
		allEntries = allEntries[:limit]
	}

	hasMore := offset+len(allEntries) < total

	resp := TeamLogListResponse{
		TeamID:  teamID,
		Logs:    allEntries,
		Total:   total,
		HasMore: hasMore,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// ListLogs handles GET /teams/{id}/heartbeats/{agentId}/logs - lists execution logs
func (h *Handlers) ListLogs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			http.Error(w, "Team member not found", http.StatusNotFound)
			return
		}
		if strings.Contains(err.Error(), "required") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	logs, err := h.teamStore.ListMemberLogs(ctx, teamID, agentID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	entries := make([]LogEntry, 0, len(logs))
	for _, log := range logs {
		// Extract timestamp from filename (format: 2006-01-02T15-04-05Z.log)
		timestamp := strings.TrimSuffix(log, ".log")
		entries = append(entries, LogEntry{
			Filename:  log,
			Timestamp: timestamp,
		})
	}

	resp := LogListResponse{
		TeamID:  teamID,
		AgentID: agentID,
		Logs:    entries,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// GetLog handles GET /teams/{id}/heartbeats/{agentId}/logs/{logId} - gets log content
func (h *Handlers) GetLog(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]
	logID := vars["logId"]

	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			http.Error(w, "Team member not found", http.StatusNotFound)
			return
		}
		if strings.Contains(err.Error(), "required") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Ensure logID has .log extension
	if !strings.HasSuffix(logID, ".log") {
		logID += ".log"
	}

	logPath := h.teamStore.GetMemberLogPathForContext(ctx, teamID, agentID, strings.TrimSuffix(logID, ".log"))
	content, err := store.ReadContent(logPath)
	if err != nil {
		http.Error(w, "Log not found", http.StatusNotFound)
		return
	}

	resp := LogContentResponse{
		TeamID:   teamID,
		AgentID:  agentID,
		Filename: logID,
		Content:  content,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// GetResponsibilities handles GET /teams/{id}/members/{agentId}/responsibilities
func (h *Handlers) GetResponsibilities(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			http.Error(w, "Team member not found", http.StatusNotFound)
			return
		}
		if strings.Contains(err.Error(), "required") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	content, err := h.teamStore.GetResponsibilities(ctx, teamID, agentID)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, "Team not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	resp := MemberDocResponse{
		TeamID:  teamID,
		AgentID: agentID,
		Content: content,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// SetResponsibilities handles PUT /teams/{id}/members/{agentId}/responsibilities
func (h *Handlers) SetResponsibilities(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	if err := h.requireTeamManagement(ctx, teamID); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			http.Error(w, "Team member not found", http.StatusNotFound)
			return
		}
		if strings.Contains(err.Error(), "required") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var req MemberDocRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := h.teamStore.SetResponsibilities(ctx, teamID, agentID, req.Content); err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, "Team not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	resp := MemberDocResponse{
		TeamID:  teamID,
		AgentID: agentID,
		Content: req.Content,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// GetHeartbeatInstructions handles GET /teams/{id}/members/{agentId}/heartbeat-instructions
func (h *Handlers) GetHeartbeatInstructions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			http.Error(w, "Team member not found", http.StatusNotFound)
			return
		}
		if strings.Contains(err.Error(), "required") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	content, err := h.teamStore.GetHeartbeatInstructions(ctx, teamID, agentID)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, "Team not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	resp := MemberDocResponse{
		TeamID:  teamID,
		AgentID: agentID,
		Content: content,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// SetHeartbeatInstructions handles PUT /teams/{id}/members/{agentId}/heartbeat-instructions
func (h *Handlers) SetHeartbeatInstructions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	if err := h.requireTeamManagement(ctx, teamID); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			http.Error(w, "Team member not found", http.StatusNotFound)
			return
		}
		if strings.Contains(err.Error(), "required") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var req MemberDocRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := h.teamStore.SetHeartbeatInstructions(ctx, teamID, agentID, req.Content); err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, "Team not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	resp := MemberDocResponse{
		TeamID:  teamID,
		AgentID: agentID,
		Content: req.Content,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// ListRunning handles GET /heartbeats/running - lists all currently running agents
func (h *Handlers) ListRunning(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if h.runRegistry == nil {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(RunningAgentsResponse{Count: 0, Agents: []RunningAgentEntry{}})
		return
	}

	active := h.runRegistry.ListActive()
	entries := make([]RunningAgentEntry, 0, len(active))
	now := time.Now().UTC()

	for _, run := range active {
		entry := RunningAgentEntry{
			TeamID:  run.TeamID,
			AgentID: run.AgentID,
			RunID:   run.RunID,
			State:   run.State,
		}
		if !run.StartedAt.IsZero() {
			entry.StartedAt = run.StartedAt.UTC().Format(time.RFC3339)
			entry.Duration = formatDuration(now.Sub(run.StartedAt))
		}

		// Look up display names (best-effort)
		if h.teamStore != nil {
			if team, err := h.teamStore.Get(ctx, run.TeamID); err == nil && team != nil {
				entry.TeamName = team.DisplayName
			}
		}
		if h.agentStore != nil {
			if agent, err := h.agentStore.Get(ctx, run.AgentID); err == nil && agent != nil {
				entry.AgentName = agent.DisplayName
			}
		}

		entries = append(entries, entry)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(RunningAgentsResponse{
		Count:  len(entries),
		Agents: entries,
	})
}

// StopRunning handles POST /heartbeats/running/{teamId}/{agentId}/stop
func (h *Handlers) StopRunning(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["teamId"]
	agentID := vars["agentId"]

	if h.runRegistry == nil {
		http.Error(w, "Run registry not available", http.StatusServiceUnavailable)
		return
	}

	run, ok := h.runRegistry.GetActiveRun(teamID, agentID)
	if !ok {
		http.Error(w, "No active run found for this agent", http.StatusNotFound)
		return
	}

	// Agent Manager owns execution. Keep the local observer and projection until
	// it confirms the stop; a failed request is not evidence that the run ended.
	if h.agentClient == nil {
		http.Error(w, "Agent Manager is unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := h.agentClient.StopRun(ctx, run.RunID); err != nil {
		log.Printf("heartbeat: StopRun(%s) failed: %v", run.RunID, err)
		http.Error(w, "Could not stop the active run", http.StatusBadGateway)
		return
	}

	// Ask the local waiter to reconcile the now-confirmed terminal owner. It
	// owns projection, registry cleanup, and exact queue-slot release.
	if run.CancelFn != nil {
		run.CancelFn()
	} else if h.executor == nil || !h.executor.WatchConfirmedStoppedRun(teamID, agentID, run.RunID) {
		// Recovered parked owners intentionally have no local waiter. If the
		// owner cannot be reattached now, preserve its obligation for scheduled
		// reconciliation instead of claiming local completion.
		log.Printf("heartbeat: stop confirmed for %s/%s run %s; terminal projection remains pending reconciliation", teamID, agentID, run.RunID)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(StopAgentResponse{
		TeamID:  teamID,
		AgentID: agentID,
		RunID:   run.RunID,
		Status:  "stopped",
	})
}

// GetHeartbeatControl returns global heartbeat pause/policy status.
func (h *Handlers) GetHeartbeatControl(w http.ResponseWriter, r *http.Request) {
	if h.controlStore == nil {
		http.Error(w, "heartbeat control store not configured", http.StatusServiceUnavailable)
		return
	}
	teams, err := h.teamStore.List(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	resp, err := h.controlStore.Status(r.Context(), teams)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// UpdateHeartbeatControlPolicy updates the global auto-pause policy.
func (h *Handlers) UpdateHeartbeatControlPolicy(w http.ResponseWriter, r *http.Request) {
	if h.controlStore == nil {
		http.Error(w, "heartbeat control store not configured", http.StatusServiceUnavailable)
		return
	}
	attr, isHuman, err := attributionFromRequest(r, "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !isHuman {
		http.Error(w, "operator-direct attribution is required", http.StatusForbidden)
		return
	}
	var req HeartbeatControlPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	resp, err := h.controlStore.UpdateGlobalPolicy(r.Context(), req, attr)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// PauseHeartbeatControl manually pauses global heartbeat starts.
func (h *Handlers) PauseHeartbeatControl(w http.ResponseWriter, r *http.Request) {
	h.handleHeartbeatControlPause(w, r, "")
}

// ResumeHeartbeatControl resumes global heartbeat starts.
func (h *Handlers) ResumeHeartbeatControl(w http.ResponseWriter, r *http.Request) {
	h.handleHeartbeatControlResume(w, r, "")
}

// GetTeamHeartbeatControl returns heartbeat pause/policy status for one team.
func (h *Handlers) GetTeamHeartbeatControl(w http.ResponseWriter, r *http.Request) {
	if h.controlStore == nil {
		http.Error(w, "heartbeat control store not configured", http.StatusServiceUnavailable)
		return
	}
	teamID := mux.Vars(r)["id"]
	if _, err := h.teamStore.Get(r.Context(), teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	resp, err := h.controlStore.TeamStatus(r.Context(), teamID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// UpdateTeamHeartbeatControlPolicy updates one team's auto-pause override.
func (h *Handlers) UpdateTeamHeartbeatControlPolicy(w http.ResponseWriter, r *http.Request) {
	if h.controlStore == nil {
		http.Error(w, "heartbeat control store not configured", http.StatusServiceUnavailable)
		return
	}
	teamID := mux.Vars(r)["id"]
	if _, err := h.teamStore.Get(r.Context(), teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	attr, isHuman, err := attributionFromRequest(r, teamID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !isHuman {
		http.Error(w, "operator-direct attribution is required", http.StatusForbidden)
		return
	}
	var req HeartbeatControlTeamPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	resp, err := h.controlStore.UpdateTeamPolicy(r.Context(), teamID, req, attr)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// PauseTeamHeartbeatControl manually pauses heartbeat starts for one team.
func (h *Handlers) PauseTeamHeartbeatControl(w http.ResponseWriter, r *http.Request) {
	h.handleHeartbeatControlPause(w, r, mux.Vars(r)["id"])
}

// ResumeTeamHeartbeatControl resumes heartbeat starts for one team.
func (h *Handlers) ResumeTeamHeartbeatControl(w http.ResponseWriter, r *http.Request) {
	h.handleHeartbeatControlResume(w, r, mux.Vars(r)["id"])
}

// heartbeatControlActor keeps delegated execution distinct from human
// engagement. Agents can operate only approved team control, never global
// control, and cannot use an operator-direct attribution header as authority.
func (h *Handlers) heartbeatControlActor(r *http.Request, teamID string) (store.AttributionInfo, error) {
	p, _ := identity.PrincipalFromContext(r.Context())
	if teamID != "" {
		if err := h.requireTeamManagement(r.Context(), teamID); err != nil {
			return store.AttributionInfo{}, err
		}
		if p.Kind != identity.ActorAgent && !p.IsHuman() {
			return store.AttributionInfo{}, errors.New("verified human or approved agent team-control authority required")
		}
	}
	if p.Kind == identity.ActorAgent {
		if teamID == "" {
			return store.AttributionInfo{}, errors.New("global heartbeat control requires a human operator")
		}
		log.Printf("prompt-manager team heartbeat control delegated caller=%s owner=%s target=%s operation=%s", p.Subject, p.Owner, teamID, r.URL.Path)
		// No synthetic writer category: no human-engagement event is recorded.
		return store.AttributionInfo{}, nil
	}
	attr, isHuman, err := attributionFromRequest(r, teamID)
	if err != nil {
		return store.AttributionInfo{}, err
	}
	if !isHuman {
		return store.AttributionInfo{}, errors.New("operator-direct attribution is required")
	}
	return attr, nil
}

func (h *Handlers) handleHeartbeatControlPause(w http.ResponseWriter, r *http.Request, teamID string) {
	if h.controlStore == nil {
		http.Error(w, "heartbeat control store not configured", http.StatusServiceUnavailable)
		return
	}
	if teamID != "" {
		if _, err := h.teamStore.Get(r.Context(), teamID); err != nil {
			http.Error(w, "Team not found", http.StatusNotFound)
			return
		}
	}
	attr, err := h.heartbeatControlActor(r, teamID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	var req HeartbeatControlPauseRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	resp, err := h.controlStore.Pause(r.Context(), teamID, req.Reason, attr)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.unscheduleHeartbeats(r.Context(), teamID)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *Handlers) handleHeartbeatControlResume(w http.ResponseWriter, r *http.Request, teamID string) {
	if h.controlStore == nil {
		http.Error(w, "heartbeat control store not configured", http.StatusServiceUnavailable)
		return
	}
	if teamID != "" {
		if _, err := h.teamStore.Get(r.Context(), teamID); err != nil {
			http.Error(w, "Team not found", http.StatusNotFound)
			return
		}
	}
	attr, err := h.heartbeatControlActor(r, teamID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	resp, err := h.controlStore.Resume(r.Context(), teamID, attr)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.scheduleEnabledHeartbeats(r.Context(), teamID)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *Handlers) operatorEngagementEventFromRequest(r *http.Request, teamID, reason string) (*HumanEngagementEvent, error) {
	if h.controlStore == nil {
		return nil, nil
	}
	attr, isHuman, err := attributionFromRequest(r, teamID)
	if err != nil {
		return nil, err
	}
	if !isHuman {
		return nil, nil
	}
	return &HumanEngagementEvent{
		TeamID:      teamID,
		Reason:      reason,
		Attribution: attr,
	}, nil
}

func (h *Handlers) recordOperatorEngagementEvent(ctx context.Context, event *HumanEngagementEvent) error {
	if h.controlStore == nil || event == nil {
		return nil
	}
	return h.controlStore.RecordHumanEngagement(ctx, *event)
}

func (h *Handlers) scheduleEnabledHeartbeats(ctx context.Context, teamID string) {
	if h.scheduler == nil {
		return
	}
	teams, err := h.teamStore.List(ctx)
	if err != nil {
		log.Printf("heartbeat control: list teams for resume failed: %v", err)
		return
	}
	for _, team := range teams {
		if teamID != "" && team.ID != teamID {
			continue
		}
		if !team.Enabled {
			continue
		}
		configs, err := h.teamStore.ListHeartbeatConfigs(ctx, team.ID)
		if err != nil {
			log.Printf("heartbeat control: list heartbeat configs for %s failed: %v", team.ID, err)
			continue
		}
		for _, config := range configs {
			if !config.Enabled {
				continue
			}
			if err := h.scheduler.Schedule(config.TeamID, config.AgentID, config.Schedule); err != nil {
				log.Printf("heartbeat control: schedule %s/%s after resume failed: %v", config.TeamID, config.AgentID, err)
			}
		}
	}
}

func (h *Handlers) unscheduleHeartbeats(ctx context.Context, teamID string) {
	if h.scheduler == nil {
		return
	}
	teams, err := h.teamStore.List(ctx)
	if err != nil {
		log.Printf("heartbeat control: list teams for pause failed: %v", err)
		return
	}
	for _, team := range teams {
		if teamID != "" && team.ID != teamID {
			continue
		}
		configs, err := h.teamStore.ListHeartbeatConfigs(ctx, team.ID)
		if err != nil {
			continue
		}
		for _, config := range configs {
			h.scheduler.Unschedule(config.TeamID, config.AgentID)
		}
	}
}

func writeHeartbeatPaused(w http.ResponseWriter, paused *HeartbeatPausedErrorResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusLocked)
	_ = json.NewEncoder(w).Encode(paused)
}

// TriggerTeam handles POST /teams/{id}/trigger - triggers the team according to its runtime and coordination policy.
func (h *Handlers) TriggerTeam(w http.ResponseWriter, r *http.Request) {
	verifier := h.runCallerValidator
	if verifier == nil {
		verifier = owneridentity.NewClient(owneridentity.Config{Resolver: discovery.NewResolver(discovery.ResolverConfig{})})
	}
	// AUTH-01 refuses unverified callers only while VROOLI_AUTH01_ENFORCE is on
	// (P-18). Either way only verified human proof is forwarded for attribution.
	qualified, authErr := owneridentity.AuthorizeCreateRunCaller(r.Context(), r.Header, verifier, time.Now(), owneridentity.CreateRunCallerEnforced())
	if authErr != nil {
		http.Error(w, "verified human heartbeat caller required", http.StatusUnauthorized)
		return
	}
	verifiedAuthorization, _ := owneridentity.CreateRunAuthorization(qualified, time.Now())
	qualified = withCreateRunCaller(qualified, verifiedAuthorization, "")
	r = r.WithContext(qualified)
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]

	if h.executor == nil {
		http.Error(w, "Executor not configured", http.StatusServiceUnavailable)
		return
	}

	team, err := h.teamStore.Get(ctx, teamID)
	if err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}

	if !team.Enabled {
		http.Error(w, "Team is disabled; enable the team to run heartbeats", http.StatusConflict)
		return
	}
	if h.controlStore != nil {
		if paused, err := h.controlStore.AllowStart(ctx, teamID); err != nil {
			if errors.Is(err, ErrHeartbeatPaused) {
				writeHeartbeatPaused(w, paused)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	engagementEvent, err := h.operatorEngagementEventFromRequest(r, teamID, "team-heartbeat-manual-trigger")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	contract := team.Contract()
	if teamconfig.TeamTriggerTargetsLead(contract) {
		leadAgentID := team.Coordination.LeadAgentID
		config, cfgErr := h.requireActiveLeadHeartbeatConfig(ctx, team)
		if cfgErr != nil {
			status := http.StatusBadRequest
			if strings.Contains(strings.ToLower(cfgErr.Error()), "not configured") {
				status = http.StatusServiceUnavailable
			}
			http.Error(w, cfgErr.Error(), status)
			return
		}

		// Route through team execution store if available
		if h.teamExecStore != nil {
			profileKey, profileErr := DefaultProfileKeyForRuntimeMode(team.Runtime.Mode)
			if profileErr != nil {
				http.Error(w, fmt.Sprintf("resolve heartbeat profile: %v", profileErr), http.StatusInternalServerError)
				return
			}
			if config.ProfileKey != "" {
				profileKey = config.ProfileKey
			}

			enqueueResult, enqErr := h.teamExecStore.Enqueue(ctx, teamID, leadAgentID, profileKey)
			if enqErr != nil {
				if IsMemberAlreadyQueued(enqErr) {
					http.Error(w, enqErr.Error(), http.StatusConflict)
					return
				}
				http.Error(w, enqErr.Error(), http.StatusInternalServerError)
				return
			}
			if err := h.recordOperatorEngagementEvent(ctx, engagementEvent); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(TriggerTeamResponse{
				TeamID:              teamID,
				RuntimeMode:         team.Runtime.Mode,
				CoordinationPattern: team.Coordination.Pattern,
				QueuePolicy:         team.Execution.QueuePolicy,
				Triggers:            []TriggerHeartbeatResponse{{TeamID: teamID, AgentID: leadAgentID, Status: enqueueResult.Status}},
			})
			return
		}

		result, err := h.executor.TriggerManual(ctx, teamID, leadAgentID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := h.recordOperatorEngagementEvent(ctx, engagementEvent); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(TriggerTeamResponse{
			TeamID:              teamID,
			RuntimeMode:         team.Runtime.Mode,
			CoordinationPattern: team.Coordination.Pattern,
			QueuePolicy:         team.Execution.QueuePolicy,
			Triggers:            []TriggerHeartbeatResponse{{TeamID: result.TeamID, AgentID: result.AgentID, RunID: result.RunID, Status: result.Status, LogPath: result.LogPath}},
		})
		return
	}

	// Multi-process teams trigger all member heartbeats with configs.
	members, err := h.relationStore.ListTeamMembers(ctx, teamID)
	if err != nil {
		http.Error(w, "failed to list team members", http.StatusInternalServerError)
		return
	}

	var triggers []TriggerHeartbeatResponse
	for _, m := range members {
		// Only trigger members that have heartbeat configs
		config, err := h.teamStore.GetHeartbeatConfig(ctx, teamID, m.AgentID)
		if err != nil || config == nil {
			continue
		}

		// Route through team execution store if available
		if h.teamExecStore != nil {
			profileKey, profileErr := DefaultProfileKeyForRuntimeMode(team.Runtime.Mode)
			if profileErr != nil {
				http.Error(w, fmt.Sprintf("resolve heartbeat profile: %v", profileErr), http.StatusInternalServerError)
				return
			}
			if config.ProfileKey != "" {
				profileKey = config.ProfileKey
			}

			enqueueResult, enqErr := h.teamExecStore.Enqueue(ctx, teamID, m.AgentID, profileKey)
			if enqErr != nil {
				if IsMemberAlreadyQueued(enqErr) {
					log.Printf("Warning: Skipped heartbeat for %s/%s: already queued", teamID, m.AgentID)
					continue
				}
				log.Printf("Warning: Failed to enqueue heartbeat for %s/%s: %v", teamID, m.AgentID, enqErr)
				continue
			}
			triggers = append(triggers, TriggerHeartbeatResponse{
				TeamID:  teamID,
				AgentID: m.AgentID,
				Status:  enqueueResult.Status,
			})
			continue
		}

		result, err := h.executor.TriggerManual(ctx, teamID, m.AgentID)
		if err != nil {
			log.Printf("Warning: Failed to trigger heartbeat for %s/%s: %v", teamID, m.AgentID, err)
			continue
		}
		triggers = append(triggers, TriggerHeartbeatResponse{
			TeamID:  result.TeamID,
			AgentID: result.AgentID,
			RunID:   result.RunID,
			Status:  result.Status,
			LogPath: result.LogPath,
		})
	}

	if err := h.recordOperatorEngagementEvent(ctx, engagementEvent); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(TriggerTeamResponse{
		TeamID:              teamID,
		RuntimeMode:         team.Runtime.Mode,
		CoordinationPattern: team.Coordination.Pattern,
		QueuePolicy:         team.Execution.QueuePolicy,
		Triggers:            triggers,
	})
}

// GetRun handles GET /runs/{runId} - proxies run details to agent-manager.
func (h *Handlers) GetRun(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	runID := vars["runId"]

	if runID == "" {
		http.Error(w, "runId is required", http.StatusBadRequest)
		return
	}
	if !h.allowThreadRun(w, r, runID) {
		return
	}

	if h.agentClient == nil {
		http.Error(w, "agent client not configured", http.StatusServiceUnavailable)
		return
	}

	run, err := h.agentClient.GetRun(r.Context(), runID)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	if run == nil {
		http.Error(w, "run not found", http.StatusNotFound)
		return
	}

	resp := map[string]interface{}{"run": run}
	if tag := strings.TrimSpace(run.Tag); tag != "" {
		if teamID, agentID, err := h.resolveHeartbeatTargetFromRunTag(r.Context(), tag); err == nil {
			resp["team_id"] = teamID
			resp["agent_id"] = agentID
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// GetRunEvents handles GET /runs/{runId}/events - proxies event requests to agent-manager.
func (h *Handlers) GetRunEvents(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	runID := vars["runId"]

	if runID == "" {
		http.Error(w, "runId is required", http.StatusBadRequest)
		return
	}
	if !h.allowThreadRun(w, r, runID) {
		return
	}

	afterSequence := int64(-1)
	if v := r.URL.Query().Get("after_sequence"); v != "" {
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			http.Error(w, "invalid after_sequence", http.StatusBadRequest)
			return
		}
		afterSequence = parsed
	}

	limit := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil {
			http.Error(w, "invalid limit", http.StatusBadRequest)
			return
		}
		limit = parsed
	}

	if h.agentClient == nil {
		http.Error(w, "agent client not configured", http.StatusServiceUnavailable)
		return
	}

	query := r.URL.Query()
	var target *conversationTarget
	if query.Has("first_request_id") {
		target = &conversationTarget{FirstRequestID: query.Get("first_request_id"), TeamID: query.Get("team_id"), AgentID: query.Get("agent_id")}
		if status, reason := h.verifyConversationTarget(r.Context(), runID, *target); status != 0 {
			http.Error(w, reason, status)
			return
		}
	}
	if query.Has("verify_only") {
		if target == nil || query.Get("verify_only") != "true" {
			http.Error(w, "verify_only requires a conversation target and the value true", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"run_id": runID, "verified_conversation": target})
		return
	}
	data, err := h.agentClient.GetRunEvents(r.Context(), runID, afterSequence, limit)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	if target != nil {
		var page map[string]json.RawMessage
		if err := json.Unmarshal(data, &page); err != nil || page == nil {
			http.Error(w, "invalid conversation event page", http.StatusBadGateway)
			return
		}
		page["verified_conversation"], _ = json.Marshal(target)
		data, err = json.Marshal(page)
		if err != nil {
			http.Error(w, "invalid conversation event page", http.StatusBadGateway)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

// ListRuns handles GET /runs - proxies run listing to agent-manager.
func (h *Handlers) ListRuns(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("accounting") == "true" {
		h.listTeamRunAccounting(w, r)
		return
	}
	if h.agentClient == nil {
		http.Error(w, "agent client not configured", http.StatusServiceUnavailable)
		return
	}
	if r.URL.Query().Get("typed_investigations") == "true" {
		limit := 50
		if raw := r.URL.Query().Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 200 {
				http.Error(w, "invalid limit", http.StatusBadRequest)
				return
			}
			limit = parsed
		}
		result, err := h.agentClient.ListTypedInvestigations(r.Context(), limit)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(result)
		return
	}

	opts := ListRunsOptions{
		Status:                    r.URL.Query().Get("status"),
		TagPrefix:                 r.URL.Query().Get("tag_prefix"),
		ProfileKey:                r.URL.Query().Get("profile_key"),
		TaskID:                    r.URL.Query().Get("task_id"),
		InvestigatesRunID:         r.URL.Query().Get("investigates_run_id"),
		AppliesInvestigationRunID: r.URL.Query().Get("applies_investigation_run_id"),
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil {
			http.Error(w, "invalid limit", http.StatusBadRequest)
			return
		}
		opts.Limit = parsed
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil {
			http.Error(w, "invalid offset", http.StatusBadRequest)
			return
		}
		opts.Offset = parsed
	}
	// Agent-scoped reads use the owner profile identity directly. Keep this
	// separate from profile_key: the former is an exact agent-manager profile
	// ID, while the latter requires canonical profile resolution.
	if agentID := r.URL.Query().Get("agent_id"); agentID != "" {
		opts.AgentProfileID = agentID
	}

	// agent-manager list-runs filters by agent_profile_id (UUID), not profile_key.
	// Resolve profile_key to ID before forwarding so UI profile scoping works.
	if opts.ProfileKey != "" {
		resolved, err := h.agentClient.ResolveProfile(r.Context(), opts.ProfileKey)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if resolved == nil || resolved.Id == "" {
			http.Error(w, "failed to resolve profile_key to profile id", http.StatusBadGateway)
			return
		}
		if opts.AgentProfileID != "" && opts.AgentProfileID != resolved.Id {
			http.Error(w, "agent_id conflicts with profile_key", http.StatusBadRequest)
			return
		}
		opts.AgentProfileID = resolved.Id
	}

	result, err := h.agentClient.ListRuns(r.Context(), opts)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

// ListHeartbeatAttempts handles GET /heartbeat-attempts - lists local heartbeat
// dispatch attempts, including failures that happened before agent-manager
// could create a run.
func (h *Handlers) ListHeartbeatAttempts(w http.ResponseWriter, r *http.Request) {
	if h.teamStore == nil {
		http.Error(w, "team store not configured", http.StatusServiceUnavailable)
		return
	}
	if _, provided := r.URL.Query()["cursor"]; provided {
		http.Error(w, "cursor pagination is not supported; use limit and offset within the bounded recent window", http.StatusBadRequest)
		return
	}

	limit := 100
	offset := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil {
			http.Error(w, "invalid limit", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil {
			http.Error(w, "invalid offset", http.StatusBadRequest)
			return
		}
		offset = parsed
	}

	page, err := h.teamStore.ListHeartbeatAttemptPage(
		r.Context(),
		r.URL.Query().Get("team_id"),
		r.URL.Query().Get("agent_id"),
		r.URL.Query().Get("status"),
		r.URL.Query().Get("profile_key"),
		limit,
		offset,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(HeartbeatAttemptListResponse{
		Attempts:      page.Attempts,
		Total:         page.Total,
		TotalExact:    page.TotalExact,
		HasMore:       page.HasMore,
		ScannedEvents: page.ScannedEvents,
	})
}

// runMutationRequest forwards offered proof to the owner for verification.
// Continuation has its own lifecycle policy, independent of CreateRun enforcement.
func (h *Handlers) runMutationRequest(w http.ResponseWriter, r *http.Request, requireProof bool) *http.Request {
	if len(r.Header.Values("Authorization")) > 1 || len(r.Header.Values("X-Agent-Identity-Token")) > 1 {
		http.Error(w, "a single proof per identity channel is required", http.StatusUnauthorized)
		return nil
	}
	if h.agentClient == nil {
		http.Error(w, "agent client not configured", http.StatusServiceUnavailable)
		return nil
	}

	// Preserve offered proof without using a process credential or stored owner.
	// The receiving Agent Manager verifies it; this proxy supplies no grant.
	authorization, runProof := r.Header.Get("Authorization"), r.Header.Get("X-Agent-Identity-Token")
	parts := strings.Fields(authorization)
	if (requireProof && strings.TrimSpace(authorization) == "" && strings.TrimSpace(runProof) == "") ||
		(len(r.Header.Values("Authorization")) != 0 && (len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer"))) ||
		(len(r.Header.Values("X-Agent-Identity-Token")) != 0 && strings.TrimSpace(runProof) == "") {
		http.Error(w, "run operation requires an existing caller proof in its correct channel", http.StatusUnauthorized)
		return nil
	}
	return r.WithContext(withCreateRunCaller(r.Context(), authorization, runProof))
}

// ContinueRun handles POST /runs/{runId}/continue - sends a continue message to a paused run.
func (h *Handlers) ContinueRun(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	runID := vars["runId"]

	if runID == "" {
		http.Error(w, "runId is required", http.StatusBadRequest)
		return
	}
	if !h.allowThreadRun(w, r, runID) {
		return
	}

	r = h.runMutationRequest(w, r, false)
	if r == nil {
		return
	}

	var req struct {
		Conversation *conversationTarget `json:"conversation"`
		Message      string              `json:"message"`
		RequestID    string              `json:"request_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		http.Error(w, "message is required", http.StatusBadRequest)
		return
	}

	// A stable request identity lets the owner deduplicate a retried or reloaded
	// turn. Conversation runs require one so a duplicate send cannot advance the
	// conversation twice; other continues keep the prior best-effort behavior.
	idempotencyKey := ""
	if req.RequestID != "" {
		requestID, err := uuid.Parse(req.RequestID)
		if err != nil || requestID == uuid.Nil {
			http.Error(w, "request_id must be a UUID", http.StatusBadRequest)
			return
		}
		idempotencyKey = "prompt-manager-conversation-turn:" + requestID.String()
	} else {
		existing, err := h.agentClient.GetRun(r.Context(), runID)
		if err != nil {
			http.Error(w, "could not verify run before continuation", http.StatusBadGateway)
			return
		}
		if existing == nil {
			http.Error(w, "run not found", http.StatusNotFound)
			return
		}
		if strings.HasPrefix(existing.Tag, "conversation-") {
			http.Error(w, "conversation turns require a stable request_id", http.StatusBadRequest)
			return
		}
	}

	if req.Conversation != nil {
		if len(req.Message) > 16000 {
			http.Error(w, "conversation message exceeds 16000 bytes", http.StatusBadRequest)
			return
		}
		if status, reason := h.verifyConversationTarget(r.Context(), runID, *req.Conversation); status != 0 {
			http.Error(w, reason, status)
			return
		}
	}
	run, err := h.agentClient.ContinueRun(r.Context(), runID, req.Message, idempotencyKey)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"run": run})
}

// CreateInvestigationRun retains the historical route as a readable compatibility
// boundary, but refuses new legacy writers. First-party diagnosis creation must
// use the typed Agent Manager lifecycle through the typed request adapter.
func (h *Handlers) CreateInvestigationRun(w http.ResponseWriter, r *http.Request) {
	if h.agentClient == nil {
		w.Header().Set("X-Vrooli-Error-Hop", "prompt-manager-api")
		http.Error(w, "agent client not configured", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		RunIDs        []string `json:"run_ids"`
		Depth         string   `json:"depth"`
		CustomContext string   `json:"custom_context"`
		Typed         bool     `json:"typed"`
		RequestKey    string   `json:"request_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !req.Typed {
		http.Error(w, "legacy investigation creation is retired; use the typed investigation lifecycle", http.StatusGone)
		return
	}
	request, err := typedInvestigationRequest(req.RunIDs, req.Depth, req.CustomContext, req.RequestKey)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	result, err := h.agentClient.CreateTypedInvestigation(r.Context(), request)
	if err != nil {
		w.Header().Set("X-Vrooli-Error-Hop", "prompt-manager-api->agent-manager")
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(result)
}

func typedInvestigationRequest(runIDs []string, depth, question, requestKey string) ([]byte, error) {
	cleanIDs := make([]string, 0, len(runIDs))
	seen := make(map[string]struct{}, len(runIDs))
	for _, rawID := range runIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		cleanIDs = append(cleanIDs, id)
	}
	if len(cleanIDs) == 0 {
		return nil, errors.New("at least one subject run is required")
	}
	sort.Strings(cleanIDs)
	if strings.TrimSpace(requestKey) == "" {
		requestKey = "prompt-manager-ui/" + uuid.NewString()
	}
	maxTurns := 8
	switch strings.TrimSpace(depth) {
	case "quick":
		maxTurns = 3
	case "deep":
		maxTurns = 16
	case "", "standard":
	default:
		return nil, fmt.Errorf("invalid investigation depth %q", depth)
	}
	if strings.TrimSpace(question) == "" {
		question = "Provide a bounded diagnosis of the selected agent runs, including supported findings and any unproven predicates."
	}
	return json.Marshal(map[string]any{
		"schemaVersion":   "investigation-request/v1",
		"requestKey":      requestKey,
		"callerAuthority": "service",
		"subject": map[string]any{
			"owner": "agent-manager", "kind": "run-set",
			"ref": "run-set:" + strings.Join(cleanIDs, ","), "revision": "current", "runIds": cleanIDs,
		},
		"question": question,
		"evidencePolicy": map[string]any{
			"mode": "bounded_current", "requiredPlanes": []string{"run_state", "events", "invocations"},
			"optionalPlanes": []string{"receipts", "diff"}, "maxEvents": 512, "maxEvidenceBytes": 262144, "maxReconciliations": 1,
		},
		"budget":               map[string]any{"maxDelegatedRuns": 1, "maxTurns": maxTurns, "wallSeconds": 600, "maxChargeMicroUsd": 1000000},
		"recommendationPolicy": map[string]any{"allowedKinds": []string{"observe", "recommend_action"}, "allowSubjectMutation": false},
		"provenance":           map[string]any{"kind": "prompt-manager-ui"},
	})
}

// CreateInvestigationApplyRun handles POST /runs/investigation-apply - applies an investigation.
func (h *Handlers) CreateInvestigationApplyRun(w http.ResponseWriter, r *http.Request) {
	if h.agentClient == nil {
		w.Header().Set("X-Vrooli-Error-Hop", "prompt-manager-api")
		http.Error(w, "agent client not configured", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		InvestigationRunID string `json:"investigation_run_id"`
		CustomContext      string `json:"custom_context"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	run, err := h.agentClient.CreateInvestigationApplyRun(r.Context(), req.InvestigationRunID, req.CustomContext)
	if err != nil {
		w.Header().Set("X-Vrooli-Error-Hop", "prompt-manager-api->agent-manager")
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"run": run})
}

// CreateTask handles POST /tasks - creates a task via agent-manager.
func (h *Handlers) CreateTask(w http.ResponseWriter, r *http.Request) {
	if h.agentClient == nil {
		http.Error(w, "agent client not configured", http.StatusServiceUnavailable)
		return
	}

	var req CreateTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	task, err := h.agentClient.CreateTask(r.Context(), req.Task)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"task": task})
}

// Review and dispatch share the deployment's caller policy. Private thread
// history always requires a verified owner binding, independent of this switch.
func (h *Handlers) conversationCaller(ctx context.Context, header http.Header) (context.Context, error) {
	verifier := h.runCallerValidator
	if verifier == nil {
		verifier = owneridentity.NewClient(owneridentity.Config{Resolver: discovery.NewResolver(discovery.ResolverConfig{})})
	}
	return owneridentity.AuthorizeCreateRunCaller(ctx, header, verifier, time.Now(), owneridentity.CreateRunCallerEnforced())
}

// CreateRun handles POST /runs - creates a run via agent-manager.
func (h *Handlers) CreateRun(w http.ResponseWriter, r *http.Request) {
	r = h.runMutationRequest(w, r, owneridentity.CreateRunCallerEnforced())
	if r == nil {
		return
	}

	var req struct {
		CreateRunRequest
		Conversation *MemberConversationRequest `json:"conversation,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if req.Conversation != nil {
		ctx, err := h.conversationCaller(r.Context(), r.Header)
		if err != nil {
			http.Error(w, "verified human conversation caller required", http.StatusUnauthorized)
			return
		}
		r = r.WithContext(ctx)
		h.createMemberConversation(w, r, req.Conversation, req.CreateRunRequest)
		return
	}

	run, err := h.agentClient.CreateRun(r.Context(), &req.CreateRunRequest)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"run": run})
}

// GetTeamExecutionStatus handles GET /teams/{id}/execution-status - returns team execution queue state.
func (h *Handlers) GetTeamExecutionStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]

	team, err := h.teamStore.Get(ctx, teamID)
	if err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}

	if h.teamExecStore == nil {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(TeamExecutionStatus{
			TeamID:                         teamID,
			State:                          "idle",
			RunningAgentIDs:                []string{},
			Queue:                          []string{},
			PreparationInterruptedAgentIDs: []string{},
			Owners:                         []TeamExecutionOwner{},
			QueuePolicy:                    team.Execution.QueuePolicy,
			MaxConcurrentRuns:              team.Execution.MaxConcurrentRuns,
		})
		return
	}

	status := h.teamExecStore.Status(teamID)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}

// GetMemberContext handles GET /teams/{id}/members/{agentId}/context
func (h *Handlers) GetMemberContext(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	if h.executor == nil {
		http.Error(w, "Executor not configured", http.StatusServiceUnavailable)
		return
	}

	if _, err := h.teamStore.Get(ctx, teamID); err != nil {
		http.Error(w, "Team not found", http.StatusNotFound)
		return
	}
	if err := h.requireMember(ctx, teamID, agentID); err != nil {
		if errors.Is(err, errMemberNotFound) {
			http.Error(w, "Team member not found", http.StatusNotFound)
			return
		}
		if strings.Contains(err.Error(), "required") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	prompt, err := h.executor.BuildContext(ctx, teamID, agentID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(MemberContextResponse{
		TeamID:  teamID,
		AgentID: agentID,
		Prompt:  prompt,
	})
}

// formatDuration returns a human-readable duration string.
func formatDuration(d time.Duration) string {
	d = d.Round(time.Second)
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	if m > 0 {
		return fmt.Sprintf("%dm %ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

// toResponse converts a HeartbeatConfig to API response
func (h *Handlers) toResponse(config *store.HeartbeatConfig) HeartbeatConfigResponse {
	teamEnabled, effectiveState, effectiveReason, controlState, scheduled := h.effectiveExecutionState(context.Background(), config)
	resp := HeartbeatConfigResponse{
		TeamID:              config.TeamID,
		AgentID:             config.AgentID,
		Enabled:             config.Enabled,
		TeamEnabled:         teamEnabled,
		EffectiveState:      effectiveState,
		EffectiveReason:     effectiveReason,
		ControlState:        controlState,
		Scheduled:           scheduled,
		Schedule:            config.Schedule,
		ProfileKey:          config.ProfileKey,
		TimeoutSeconds:      config.TimeoutSeconds,
		ConsecutiveFailures: config.ConsecutiveFailures,
		LifecycleState:      config.LifecycleState,
		CreatedAt:           config.CreatedAt,
		UpdatedAt:           config.UpdatedAt,
	}

	if team, err := h.teamStore.Get(context.Background(), config.TeamID); err == nil {
		resp.CreationProof = team.CreationProof
	}

	if h.scheduler != nil {
		state := h.scheduler.State()
		resp.SchedulerState = &state
		resp.SchedulerRegistered = h.scheduler.IsScheduled(config.TeamID, config.AgentID)
	}

	resp.WakeAdmission = config.WakeAdmission
	if config.LastExecution != nil {
		resp.LastExecution = &HeartbeatExecResultDTO{
			StartedAt:       config.LastExecution.StartedAt,
			EndedAt:         config.LastExecution.EndedAt,
			Status:          config.LastExecution.Status,
			RunID:           config.LastExecution.RunID,
			LogPath:         filepath.Base(config.LastExecution.LogPath),
			Error:           config.LastExecution.Error,
			AdmissionReason: config.LastExecution.AdmissionReason,
			AdmissionOrigin: config.LastExecution.AdmissionOrigin,
		}
	}
	if config.LastSuccessfulExecution != nil {
		resp.LastSuccessfulExecution = &HeartbeatExecResultDTO{
			StartedAt:       config.LastSuccessfulExecution.StartedAt,
			EndedAt:         config.LastSuccessfulExecution.EndedAt,
			Status:          config.LastSuccessfulExecution.Status,
			RunID:           config.LastSuccessfulExecution.RunID,
			LogPath:         filepath.Base(config.LastSuccessfulExecution.LogPath),
			Error:           config.LastSuccessfulExecution.Error,
			AdmissionReason: config.LastSuccessfulExecution.AdmissionReason,
			AdmissionOrigin: config.LastSuccessfulExecution.AdmissionOrigin,
		}
	}

	// Get next execution times from scheduler
	if scheduled && h.scheduler != nil {
		if nextRun := h.scheduler.GetNextRun(config.TeamID, config.AgentID); nextRun != nil {
			resp.NextExecution = nextRun.Format(time.RFC3339)
		}
		if runs := h.scheduler.GetNextRuns(config.TeamID, config.AgentID, 5); len(runs) > 0 {
			resp.NextExecutions = make([]string, len(runs))
			for i, r := range runs {
				resp.NextExecutions[i] = r.Format(time.RFC3339)
			}
		}
	}

	return resp
}

// requireTeamExecution is the common admission gate for every execution path.
// Heartbeat configuration is intentionally retained when a team is turned off,
// but retained configuration must never be mistaken for execution authority.
func (h *Handlers) requireTeamExecution(ctx context.Context, team *store.Team) error {
	if team == nil {
		return errors.New("Team not found")
	}
	if !team.Enabled {
		return errors.New("Team is disabled; enable the team to run heartbeats")
	}
	if team.Archived {
		return errors.New("Team is archived; restore the team before running heartbeats")
	}
	if h.controlStore != nil {
		if paused, err := h.controlStore.AllowStart(ctx, team.ID); err != nil {
			if errors.Is(err, ErrHeartbeatPaused) {
				return errors.New(paused.Message)
			}
			return fmt.Errorf("heartbeat control check failed: %w", err)
		}
	}
	return nil
}

// effectiveExecutionState reports the state an operator or caller can rely on.
// It deliberately distinguishes retained configuration from actual scheduling.
func (h *Handlers) effectiveExecutionState(ctx context.Context, config *store.HeartbeatConfig) (bool, string, string, string, bool) {
	team, err := h.teamStore.Get(ctx, config.TeamID)
	if err != nil {
		return false, "unavailable", "team state unavailable", "unavailable", false
	}
	controlState := "active"
	if h.controlStore != nil {
		status, statusErr := h.controlStore.TeamStatus(ctx, config.TeamID)
		if statusErr != nil {
			return team.Enabled, "unavailable", "heartbeat control state unavailable", "unavailable", false
		}
		controlState = status.Status
		if status.Status == HeartbeatControlStatusPausedAuto || status.Status == HeartbeatControlStatusPausedManual {
			return team.Enabled, "paused", status.PausedReason, controlState, false
		}
	}
	if team.Archived {
		return false, "team-archived", "team is archived", controlState, false
	}
	if !team.Enabled {
		return false, "team-disabled", "team is disabled", controlState, false
	}
	if !config.Enabled {
		return true, "disabled", "heartbeat configuration is disabled", controlState, false
	}
	if h.scheduler == nil {
		return true, "not-scheduled", "heartbeat scheduler unavailable", controlState, false
	}
	lifecycle := h.scheduler.State()
	if !lifecycle.Running {
		if lifecycle.StartError != "" {
			return true, "scheduler-failed", lifecycle.StartError, controlState, false
		}
		return true, "scheduler-stopped", "heartbeat scheduler is stopped", controlState, false
	}
	scheduled := h.scheduler.IsScheduled(config.TeamID, config.AgentID)
	if !scheduled {
		return true, "not-scheduled", "heartbeat is enabled but has no active scheduler entry", controlState, false
	}
	return true, "scheduled", "", controlState, true
}

// --- Handoff handlers ---

// GetLastHandoff handles GET /teams/{id}/members/{agentId}/handoff
func (h *Handlers) GetLastHandoff(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	content, err := h.teamStore.GetLastHandoff(r.Context(), teamID, agentID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if content == "" {
		http.Error(w, "no handoff found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(HandoffResponse{
		TeamID:  teamID,
		AgentID: agentID,
		Content: content,
	})
}

// GetHandoffHistory handles GET /teams/{id}/handoff-history
func (h *Handlers) GetHandoffHistory(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentFilter := r.URL.Query().Get("agent")
	last := 20
	if raw := r.URL.Query().Get("last"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > store.MaxHandoffHistoryEntries {
			http.Error(w, fmt.Sprintf("last must be between 1 and %d", store.MaxHandoffHistoryEntries), http.StatusBadRequest)
			return
		}
		last = n
	}

	entries, err := h.teamStore.GetHandoffHistory(r.Context(), teamID, agentFilter, last)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if entries == nil {
		entries = []store.HandoffEntry{}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(HandoffHistoryResponse{
		TeamID:  teamID,
		Entries: entries,
	})
}

// ClearHandoffHistory handles DELETE /teams/{id}/handoff-history
func (h *Handlers) ClearHandoffHistory(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentFilter := r.URL.Query().Get("agent")

	if err := h.teamStore.ClearHandoffHistory(r.Context(), teamID, agentFilter); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ClearLastHandoff handles DELETE /teams/{id}/members/{agentId}/handoff
func (h *Handlers) ClearLastHandoff(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]

	if err := h.teamStore.ClearLastHandoff(r.Context(), teamID, agentID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Task Board handlers ---

// GetTaskBoard handles GET /teams/{id}/tasks
func (h *Handlers) GetTaskBoard(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]

	// Parse pagination params
	limit := 25
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	offset := 0
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}
	statusFilter := r.URL.Query().Get("status")
	assigneeFilter := r.URL.Query().Get("assignee")

	board, err := h.teamStore.GetTaskBoard(r.Context(), teamID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Apply filters
	tasks := board.Tasks
	if statusFilter != "" || assigneeFilter != "" {
		filtered := make([]store.TeamTask, 0, len(tasks))
		for _, t := range tasks {
			if statusFilter != "" && t.Status != statusFilter {
				continue
			}
			if assigneeFilter != "" && t.Assignee != assigneeFilter {
				continue
			}
			filtered = append(filtered, t)
		}
		tasks = filtered
	}

	total := len(tasks)

	// Apply offset/limit
	if offset >= len(tasks) {
		tasks = nil
	} else {
		end := offset + limit
		if end > len(tasks) {
			end = len(tasks)
		}
		tasks = tasks[offset:end]
	}
	if tasks == nil {
		tasks = []store.TeamTask{}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(TaskBoardResponse{
		TeamID: teamID,
		Tasks:  tasks,
		Total:  total,
		Limit:  limit,
		Offset: offset,
	})
}

// AddTask handles POST /teams/{id}/tasks
func (h *Handlers) AddTask(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]

	var req AddTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		http.Error(w, "title is required", http.StatusBadRequest)
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	task := store.TeamTask{
		ID:        fmt.Sprintf("task-%s", generateID()),
		Title:     req.Title,
		Status:    "todo",
		Assignee:  req.Assignee,
		Priority:  req.Priority,
		CreatedBy: req.From,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if task.Priority == "" {
		task.Priority = "P3"
	}

	board, err := h.teamStore.GetTaskBoard(r.Context(), teamID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	board.Tasks = append(board.Tasks, task)
	if err := h.teamStore.SaveTaskBoard(r.Context(), teamID, board); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(task)
}

// UpdateTaskHandler handles PATCH /teams/{id}/tasks/{taskId}
func (h *Handlers) UpdateTaskHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]
	taskID := vars["taskId"]

	var req UpdateTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	err := h.teamStore.UpdateTask(r.Context(), teamID, taskID, func(task *store.TeamTask) {
		if req.Title != nil && strings.TrimSpace(*req.Title) != "" {
			task.Title = *req.Title
		}
		if req.Status != nil {
			task.Status = *req.Status
		}
		if req.Assignee != nil {
			task.Assignee = *req.Assignee
		}
		if req.Priority != nil {
			task.Priority = *req.Priority
		}
		if req.Note != nil && strings.TrimSpace(*req.Note) != "" {
			task.Notes = append(task.Notes, store.TaskNote{
				At:   now,
				By:   "", // could extract from auth context
				Text: *req.Note,
			})
		}
		task.UpdatedAt = now
	})
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	task, err := h.teamStore.GetTask(r.Context(), teamID, taskID)
	if err != nil || task == nil {
		http.Error(w, "task updated but fetch failed", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(task)
}

// DeleteTaskHandler handles DELETE /teams/{id}/tasks/{taskId}
func (h *Handlers) DeleteTaskHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]
	taskID := vars["taskId"]

	err := h.teamStore.DeleteTask(r.Context(), teamID, taskID)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// --- Knowledge Log handlers ---

// AddKnowledge handles POST /teams/{id}/knowledge.
//
// Validates the X-Vrooli-Attribution header (canon:
// scenarios/prompt-manager/docs/internal/RUNTIME_ATTRIBUTION.md), derives the display
// `Caller`, and persists the structured `Attribution` alongside the
// entry. Mutating writes without the header are rejected with HTTP
// 400; team_id mismatches between header and URL likewise return 400.
func (h *Handlers) AddKnowledge(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]

	info, err := parseAttributionHeader(r.Header.Get(attributionHeaderName))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := validateAttribution(info, teamID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var req AddKnowledgeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Topic) == "" {
		http.Error(w, "topic is required", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		http.Error(w, "content is required", http.StatusBadRequest)
		return
	}
	if len(req.CallerNote) > callerNoteMaxLen {
		http.Error(w, fmt.Sprintf("caller_note exceeds %d-character cap", callerNoteMaxLen), http.StatusBadRequest)
		return
	}

	entry := &store.KnowledgeEntry{
		ID:          fmt.Sprintf("knw-%s", generateID()),
		At:          time.Now().UTC().Format(time.RFC3339),
		Topic:       req.Topic,
		Content:     req.Content,
		Source:      req.Source,
		Supersedes:  req.Supersedes,
		Caller:      deriveCaller(info, teamID),
		CallerNote:  req.CallerNote,
		Attribution: info,
	}

	if err := h.teamStore.AppendTeamCorpus(r.Context(), teamID, entry); err != nil {
		if errors.Is(err, store.ErrRetiredBugKnowledge) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(entry)
}

// ListTeamCorpus handles the internal team-corpus view. Closed entries are
// hidden unless include_closed is true; total counts matches before `last`.
func (h *Handlers) ListTeamCorpus(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]
	topicFilter := r.URL.Query().Get("topic")
	topicPrefix := r.URL.Query().Get("topic_prefix")
	if topicFilter != "" && topicPrefix != "" {
		http.Error(w, "topic and topic_prefix are mutually exclusive", http.StatusBadRequest)
		return
	}
	last := 20
	if v := r.URL.Query().Get("last"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			last = n
		}
	}
	includeClosed := false
	if v := r.URL.Query().Get("include_closed"); v != "" {
		includeClosed, _ = strconv.ParseBool(v)
	}

	result, err := h.teamStore.QueryTeamCorpus(r.Context(), teamID, store.KnowledgeListOptions{Topic: topicFilter, TopicPrefix: topicPrefix, Last: last, IncludeClosed: includeClosed})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	entries := result.Entries
	if entries == nil {
		entries = []store.KnowledgeEntry{}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(KnowledgeListResponse{
		TeamID:  teamID,
		Entries: entries,
		Total:   result.Total,
	})
}

// CloseTeamCorpusHandler records that a team-corpus entry is resolved
// (fixed, stale, duplicate-of <id>, routed-to <destination>). The corpus is
// append-only, so closure is an appended record that hides the entry from
// default listings. Like AddKnowledge it requires the attribution header,
// which supplies the closing actor.
func (h *Handlers) CloseTeamCorpusHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]
	knowledgeID := vars["knowledgeId"]

	info, err := parseAttributionHeader(r.Header.Get(attributionHeaderName))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := validateAttribution(info, teamID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var req CloseTeamCorpusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if len(req.Note) > callerNoteMaxLen*4 {
		http.Error(w, fmt.Sprintf("note exceeds %d-character cap", callerNoteMaxLen*4), http.StatusBadRequest)
		return
	}
	closure := store.KnowledgeClosure{KnowledgeID: knowledgeID, Reason: req.Reason, Ref: req.Ref, Note: req.Note, Actor: deriveCaller(info, teamID)}
	if err := store.ValidateKnowledgeClosure(&closure); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	entry, err := h.teamStore.CloseTeamCorpus(r.Context(), teamID, closure)
	if err != nil {
		if errors.Is(err, store.ErrRetiredBugKnowledge) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(entry)
}

// UpdateTeamCorpusHandler appends a superseding team-corpus entry.
func (h *Handlers) UpdateTeamCorpusHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]
	knowledgeID := vars["knowledgeId"]

	var req UpdateTeamCorpusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	err := h.teamStore.UpdateTeamCorpus(r.Context(), teamID, knowledgeID, func(k *store.KnowledgeEntry) {
		if req.Topic != nil && strings.TrimSpace(*req.Topic) != "" {
			k.Topic = *req.Topic
		}
		if req.Content != nil {
			k.Content = *req.Content
		}
		if req.Source != nil {
			k.Source = *req.Source
		}
		if req.Supersedes != nil {
			k.Supersedes = *req.Supersedes
		}
	})
	if err != nil {
		if errors.Is(err, store.ErrRetiredBugKnowledge) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Fetch updated entry to return (closed entries included: an update to a
	// closed entry must still be returned).
	updated, err := h.teamStore.QueryTeamCorpus(r.Context(), teamID, store.KnowledgeListOptions{IncludeClosed: true})
	entries := updated.Entries
	if err != nil {
		http.Error(w, "knowledge updated but fetch failed", http.StatusInternalServerError)
		return
	}
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.ID == knowledgeID {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(e)
			return
		}
	}
	http.Error(w, "knowledge updated but not found in response", http.StatusInternalServerError)
}

// DeleteTeamCorpusHandler handles fixture-only deletion.
func (h *Handlers) DeleteTeamCorpusHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	teamID := vars["id"]
	knowledgeID := vars["knowledgeId"]

	err := h.teamStore.DeleteTeamCorpus(r.Context(), teamID, knowledgeID)
	if err != nil {
		if errors.Is(err, store.ErrRetiredBugKnowledge) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetRetention returns the effective retention config for a team.
func (h *Handlers) GetRetention(w http.ResponseWriter, r *http.Request) {
	teamID := mux.Vars(r)["id"]

	team, err := h.teamStore.Get(r.Context(), teamID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	retention := team.EffectiveRetention()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(retention)
}

// PruneSharedState triggers pruning of stale shared state for a team.
func (h *Handlers) PruneSharedState(w http.ResponseWriter, r *http.Request) {
	teamID := mux.Vars(r)["id"]

	result, err := h.teamStore.PruneSharedState(r.Context(), teamID)
	if err != nil {
		if strings.Contains(err.Error(), "no such file") {
			http.Error(w, fmt.Sprintf("team not found: %s", teamID), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

// generateID creates a short unique identifier.
func generateID() string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

// ClearTeamQueueRunning handles
// DELETE /teams/{id}/queue/running/{agentId}[?force=true]
// — removes a single running entry from the team's queue. By default refuses
// if the backing agent-manager run is still active; pass ?force=true to
// override (operator escape hatch for runs that agent-manager itself has
// lost track of).
func (h *Handlers) ClearTeamQueueRunning(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	teamID := vars["id"]
	agentID := vars["agentId"]
	if err := h.requireTeamManagement(ctx, teamID); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	if h.teamExecStore == nil {
		http.Error(w, "team execution store not configured", http.StatusServiceUnavailable)
		return
	}

	force := r.URL.Query().Get("force") == "true"
	if err := h.teamExecStore.ClearRunning(ctx, teamID, agentID, force); err != nil {
		switch {
		case err == ErrRunningEntryNotFound:
			http.Error(w, err.Error(), http.StatusNotFound)
		case IsRunningStillActive(err):
			http.Error(w, err.Error(), http.StatusConflict)
		case IsRunningOwnerUnverified(err):
			http.Error(w, err.Error(), http.StatusConflict)
		case IsRunningOwnerLookupFailure(err):
			http.Error(w, err.Error(), http.StatusBadGateway)
		default:
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	status := h.teamExecStore.Status(teamID)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}
