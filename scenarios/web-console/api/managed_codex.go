package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/usagemode"
	"web-console/backends/codex"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/backend"
	"web-console/internal/config"
	"web-console/internal/sessionstore"
)

type managedCodexEntry struct {
	session   sessionsH.Session
	owner     *codex.ManagedOwner
	retiring  bool
	reviewKey managedReviewAdmissionKey
}

type managedCodexRegistry struct {
	mu             sync.RWMutex
	lifecycleMu    sync.Mutex
	stopping       atomic.Bool
	stopRecovery   context.CancelFunc
	recoveryDone   chan struct{}
	shutdownDone   chan struct{}
	shutdownErr    error
	launches       sync.WaitGroup
	watchers       sync.WaitGroup
	store          sessionstore.Store
	intents        *codexRecoveryIntents
	entries        map[string]managedCodexEntry
	retired        map[string]bool
	register       func(context.Context, string, *codex.ManagedOwner, string, string, string) error
	eventSink      func(string, codex.NativeEvent)
	captureChanged func(string)
	reviewOwner    managedReviewOwnerClient
	startReview    func(context.Context, string, string, string, string, string, []string, codex.DynamicToolCatalog, ...string) (*codex.ManagedOwner, error)
	resumeReview   func(context.Context, string, string, string, string, string, string, []string, codex.DynamicToolCatalog, ...string) (*codex.ManagedOwner, error)
	start          func(context.Context, string, string, string, string, string, []string, []string) (*codex.ManagedOwner, error)
	resume         func(context.Context, string, string, string, string, string, string, []string, []string) (*codex.ManagedOwner, error)
}

func newManagedCodexRegistry(store sessionstore.Store) *managedCodexRegistry {
	return &managedCodexRegistry{store: store, entries: make(map[string]managedCodexEntry),
		startReview: codex.StartManagedWithToolCatalog, resumeReview: codex.ResumeManagedInDirWithToolCatalog,
		start: func(ctx context.Context, executable, ownerID, clientName, clientVersion, cwd string, env, args []string) (*codex.ManagedOwner, error) {
			return codex.StartManagedWithEnv(ctx, executable, ownerID, clientName, clientVersion, cwd, env, args...)
		}, resume: func(ctx context.Context, executable, ownerID, clientName, clientVersion, threadID, cwd string, env, args []string) (*codex.ManagedOwner, error) {
			return codex.ResumeManagedInDirWithEnv(ctx, executable, cwd, ownerID, clientName, clientVersion, threadID, env, args...)
		}}
}

// codexLaunchArgs are the app-server arguments a descriptor states, and nothing
// more. It never consults the usage mode: Recover uses it, and a recovered
// thread keeps the settings it was created with.
func codexLaunchArgs(d sessionstore.LaunchDescriptor) []string {
	args := []string{"app-server", "--stdio"}
	config := func(key, value string) {
		if strings.TrimSpace(value) != "" {
			encoded, _ := json.Marshal(value) // JSON basic strings are valid TOML basic strings.
			args = append(args, "-c", key+"="+string(encoded))
		}
	}
	config("model", d.Model)
	config("profile", d.Profile)
	config("model_reasoning_effort", d.ReasoningEffort)
	if d.ContextLimitTokens > 0 {
		args = append(args, "-c", fmt.Sprintf("model_auto_compact_token_limit=%d", d.ContextLimitTokens))
	}
	if d.NetworkAccessDisabled {
		args = append(args, "-c", "sandbox_workspace_write.network_access=false", "-c", "sandbox_workspace_write.writable_roots=[]")
	}
	config("approval_policy", d.ApprovalPolicy)
	config("sandbox_mode", d.Sandbox)
	if strings.TrimSpace(d.ApprovalPolicy) == "" {
		args = append(args, "-c", `approval_policy="never"`)
	}
	return args
}

// codexModeSettings are the active mode's Codex settings, if one applies.
func codexModeSettings() (usagemode.RunnerSettings, bool) {
	mode, ok := usagemode.Resolve(usagemode.Query{Runner: "codex", Now: time.Now()})
	if !ok {
		return usagemode.RunnerSettings{}, false
	}
	return mode.SettingsFor("codex")
}

// codexCreateDescriptor is the descriptor a new session launches with. An
// active mode fills missing defaults for a new session; explicit controls and
// choices always win. Create persists this effective descriptor so a later
// Recover replays the same settings even if the active mode changes.
func codexCreateDescriptor(d sessionstore.LaunchDescriptor) sessionstore.LaunchDescriptor {
	if d.ControlsVersion == 1 {
		return d
	}
	if settings, ok := codexModeSettings(); ok {
		if strings.TrimSpace(d.Model) == "" && usagemode.SessionModelAllowed("codex", settings) {
			d.Model = settings.SessionModel
		}
		if d.ContextLimitTokens == 0 && settings.ContextLimitTokens > 0 {
			d.ContextLimitTokens = settings.ContextLimitTokens
		}
	}
	return d
}

// codexCreateArgs are the arguments for a brand-new session after filling its
// descriptor from the active mode.
func codexCreateArgs(d sessionstore.LaunchDescriptor) []string {
	return codexLaunchArgs(codexCreateDescriptor(d))
}

func codexLaunchEnv(d sessionstore.LaunchDescriptor) []string {
	keys := make([]string, 0, len(d.Environment))
	for key := range d.Environment {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	env := make([]string, 0, len(keys))
	for _, key := range keys {
		if key == "VROOLI_AGENT_IDENTITY_TOKEN" {
			continue
		}
		env = append(env, key+"="+d.Environment[key])
	}
	return env
}

func (r *managedCodexRegistry) setRegistrar(fn func(context.Context, string, *codex.ManagedOwner, string, string, string) error) {
	r.register = fn
}

func (r *managedCodexRegistry) setEventSink(fn func(string, codex.NativeEvent)) {
	r.eventSink = fn
}

func (r *managedCodexRegistry) watch(id string, owner *codex.ManagedOwner) {
	if owner == nil || r.eventSink == nil {
		return
	}
	r.watchers.Add(1)
	go func() {
		defer r.watchers.Done()
		defer r.markUnavailable(id, owner)
		notifications := owner.Notifications()
		requests := owner.Requests()
		for notifications != nil || requests != nil {
			select {
			case message, ok := <-notifications:
				if !ok {
					notifications = nil
					continue
				}
				event, mapped := codex.MapNotification(message)
				if mapped {
					switch {
					case event.Kind == "turn/started" && owner.MarkTurnStarted(event.ThreadID, event.TurnID):
						r.recordTurnActivity(id, owner, sessionstore.NativeTurnActive, "")
					case event.Kind == "turn/completed" && owner.MarkTurnCompleted(event.ThreadID, event.TurnID):
						r.recordTurnActivity(id, owner, sessionstore.NativeTurnIdle, owner.LastVerifiedTurnID())
					}
					r.eventSink(id, event)
				}
			case request, ok := <-requests:
				if !ok {
					requests = nil
					continue
				}
				r.handleProviderRequest(id, owner, request)
			}
		}
	}()
}

func (r *managedCodexRegistry) handleProviderRequest(sessionID string, owner *codex.ManagedOwner, request codex.Message) {
	if request.Method != "item/tool/call" {
		_ = owner.RejectRequest(request.ID, "interactive provider requests are not supported")
		return
	}
	call, err := owner.DecodeDynamicToolCall(request.Params)
	if err != nil {
		_ = owner.RejectRequest(request.ID, "provider tool call failed owner validation")
		return
	}
	r.mu.RLock()
	entry, exists := r.entries[sessionID]
	isCurrent := exists && entry.owner == owner && !entry.retiring &&
		entry.session.ID == sessionID && entry.session.NativeThreadID == call.ThreadID &&
		entry.session.NativeOwner == owner.OwnerID()
	r.mu.RUnlock()
	if !isCurrent {
		_ = owner.RejectRequest(request.ID, "provider tool call has no current authorized owner")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	r.mu.RLock()
	current, stillCurrent := r.entries[sessionID]
	stillCurrent = stillCurrent && current.owner == owner && !current.retiring && current.session.NativeOwner == owner.OwnerID() &&
		current.session.NativeThreadID == call.ThreadID && current.session.CreateFingerprint == entry.session.CreateFingerprint
	if !stillCurrent {
		r.mu.RUnlock()
		_ = owner.RejectRequest(request.ID, "provider tool call owner changed before its timer action")
		return
	}
	ownerGeneration := owner.OwnerID()
	var outcome managedReviewTimerOutcome
	err = owner.WithActiveTurnAction(ctx, ownerGeneration, call, func(objective string) error {
		var actionErr error
		outcome, actionErr = armManagedReviewTimer(ctx, r.reviewOwner, entry, ownerGeneration, call, objective)
		return actionErr
	})
	r.mu.RUnlock()
	if err != nil {
		_ = owner.RejectRequest(request.ID, "provider tool call owner changed during registration")
		return
	}
	_ = owner.Respond(request.ID, map[string]any{
		"success":      true,
		"contentItems": []map[string]string{{"type": "inputText", "text": formatManagedReviewTimerOutcome(outcome)}},
	})
}

func (r *managedCodexRegistry) markUnavailable(id string, owner *codex.ManagedOwner) {
	r.mu.Lock()
	entry, ok := r.entries[id]
	changed := ok && entry.owner == owner && !entry.retiring && !r.stopping.Load()
	if changed {
		// Stream EOF is not process-exit proof. Keep its exact runtime owner for
		// retirement while removing its ability to receive work or auto-recover.
		entry.retiring = true
		owner.BeginRetirement()
		entry.session.ControlMode = string(sessionstore.ControlModeRecoveryOnly)
		r.entries[id] = entry
	}
	r.mu.Unlock()
	if changed && r.store != nil {
		if err := r.store.UpdateAgentInfo(context.Background(), id, sessionstore.AgentInfo{ControlMode: sessionstore.ControlModeRecoveryOnly, ClearNativeOwner: true}); err != nil {
			log.Printf("persist unavailable managed Codex session %s: %v", id, err)
		}
	}
	if changed && r.captureChanged != nil {
		r.captureChanged(id)
	}
}

func (r *managedCodexRegistry) recordTurnActivity(id string, owner *codex.ManagedOwner, activity sessionstore.NativeTurnActivity, completedTurnID string) {
	r.mu.Lock()
	entry, current := r.entries[id]
	if !current || entry.owner != owner {
		r.mu.Unlock()
		return
	}
	if completedTurnID != "" {
		entry.session.LastVerifiedTurnID = completedTurnID
		r.entries[id] = entry
	}
	r.mu.Unlock()
	if r.store == nil {
		return
	}
	if err := r.store.UpdateAgentInfo(context.Background(), id, sessionstore.AgentInfo{
		NativeTurnActivity: activity, LastVerifiedTurnID: completedTurnID,
	}); err != nil {
		log.Printf("persist managed Codex turn activity for %s: %v", id, err)
	}
}

func (r *managedCodexRegistry) admitLaunch() bool {
	r.lifecycleMu.Lock()
	defer r.lifecycleMu.Unlock()
	if r.stopping.Load() {
		return false
	}
	r.launches.Add(1)
	return true
}

func (r *managedCodexRegistry) startRecovery() {
	r.lifecycleMu.Lock()
	defer r.lifecycleMu.Unlock()
	if r.stopping.Load() || r.stopRecovery != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.stopRecovery = cancel
	done := make(chan struct{})
	r.recoveryDone = done
	go func() {
		defer close(done)
		defer cancel()
		if err := r.Recover(ctx); err != nil && ctx.Err() == nil {
			log.Printf("managed Codex recovery: %v", err)
		}
	}()
}

// Shutdown fences launch admission and drains managed transports before their
// event sinks and session store are closed. Planned EOF preserves boot eligibility.
func (r *managedCodexRegistry) Shutdown(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.lifecycleMu.Lock()
	if r.shutdownDone == nil {
		r.stopping.Store(true)
		if r.stopRecovery != nil {
			r.stopRecovery()
		}
		r.shutdownDone = make(chan struct{})
		go r.closeOwners()
	}
	done := r.shutdownDone
	r.lifecycleMu.Unlock()
	select {
	case <-done:
		return r.shutdownErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *managedCodexRegistry) closeOwners() {
	defer close(r.shutdownDone)
	r.launches.Wait()
	r.mu.Lock()
	owners := make(map[string]*codex.ManagedOwner, len(r.entries))
	for id, entry := range r.entries {
		entry.retiring = true
		r.entries[id] = entry
		if entry.owner != nil {
			owners[id] = entry.owner
			entry.owner.BeginRetirement()
		}
	}
	r.mu.Unlock()
	for id, owner := range owners {
		if err := owner.Close(); err != nil {
			r.shutdownErr = errors.Join(r.shutdownErr, fmt.Errorf("close managed Codex %s: %w", id, err))
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := r.intents.release(ctx, id, owner.OwnerID()); err != nil {
			r.shutdownErr = errors.Join(r.shutdownErr, fmt.Errorf("release managed Codex %s recovery intent: %w", id, err))
		}
		cancel()
	}
	r.watchers.Wait()
}

func (r *managedCodexRegistry) Create(ctx context.Context, in sessionsH.CreateInput) (sessionsH.Session, error) {
	if !r.admitLaunch() {
		return sessionsH.Session{}, codex.ErrClosed
	}
	defer r.launches.Done()
	if !strings.EqualFold(strings.TrimSpace(in.AgentType), string(sessionstore.AgentCodex)) {
		return sessionsH.Session{}, fmt.Errorf("managed Codex launch requires agent_type codex")
	}
	raw := strings.TrimSpace(in.LaunchDescriptorJSON)
	if raw == "" {
		raw = fmt.Sprintf(`{"agent":"codex","launchMode":"codex_app_server"}`)
	}
	d, err := sessionstore.ParseLaunchDescriptor(raw)
	if err != nil {
		return sessionsH.Session{}, fmt.Errorf("invalid managed Codex launch descriptor: %w", err)
	}
	if d.LaunchMode != string(sessionstore.LaunchModeCodexAppServer) {
		return sessionsH.Session{}, fmt.Errorf("invalid managed Codex launch mode %q", d.LaunchMode)
	}
	if _, exists := d.Environment["VROOLI_AGENT_IDENTITY_TOKEN"]; exists {
		return sessionsH.Session{}, fmt.Errorf("managed Codex identity must use the reserved one-use credential handoff")
	}
	cwd := strings.TrimSpace(in.WorkingDir)
	if cwd == "" {
		cwd = config.ResolveWorkingDir()
	}
	if len(d.WorkspaceRoots) > 0 && (len(d.WorkspaceRoots) != 1 || strings.TrimSpace(d.WorkspaceRoots[0]) != cwd) {
		return sessionsH.Session{}, fmt.Errorf("managed Codex supports one workspace root matching working_dir")
	}
	id := strings.TrimSpace(in.RequestedSessionID)
	if id == "" {
		id = uuid.NewString()
	}
	ownerID := "web-console:" + id + ":" + uuid.NewString()
	executable := strings.TrimSpace(os.Getenv("CODEX_EXECUTABLE"))
	if executable == "" {
		executable = "codex"
	}
	start := r.start
	if start == nil {
		return sessionsH.Session{}, fmt.Errorf("managed Codex owner starter is not configured")
	}
	// Snapshot the current mode once. The serialized descriptor and process
	// arguments must describe the same launch even if the mode changes mid-create.
	effectiveDescriptor := codexCreateDescriptor(d)
	if stored, marshalErr := json.Marshal(effectiveDescriptor); marshalErr == nil {
		raw = string(stored)
	} else {
		return sessionsH.Session{}, fmt.Errorf("persist effective Codex launch descriptor: %w", marshalErr)
	}
	launchEnv := codexLaunchEnv(d)
	if in.AgentRunIdentityToken != "" {
		token, ok := sessionsH.TakeSessionRunIdentity(id)
		if !ok || token == "" || token != in.AgentRunIdentityToken {
			return sessionsH.Session{}, fmt.Errorf("reserved Codex child identity handoff missing or mismatched")
		}
		launchEnv = append(launchEnv, "VROOLI_AGENT_IDENTITY_TOKEN="+token)
	}
	review, err := r.reviewAdmission(ctx, managedReviewLaunchKey(ctx, in), effectiveDescriptor)
	if err != nil {
		return sessionsH.Session{}, err
	}
	if in.ManagedToolProfile != "" && review == nil {
		return sessionsH.Session{}, errors.New("managed review tool profile has no exact owner admission")
	}
	var owner *codex.ManagedOwner
	var reviewKey managedReviewAdmissionKey
	if review == nil {
		owner, err = start(ctx, executable, ownerID, "web-console", "1.0.0", cwd, launchEnv, codexLaunchArgs(effectiveDescriptor))
	} else {
		catalog, catalogErr := managedReviewToolCatalog()
		if catalogErr != nil || r.startReview == nil || r.store == nil {
			return sessionsH.Session{}, errors.New("managed review catalog starter is unavailable")
		}
		reviewKey = review.Key
		owner, err = r.startReview(ctx, executable, ownerID, "web-console", "1.0.0", cwd, launchEnv, catalog, codexLaunchArgs(effectiveDescriptor)...)
	}
	if err != nil {
		return sessionsH.Session{}, fmt.Errorf("start managed Codex: %w", err)
	}
	version := strings.TrimSpace(os.Getenv("CODEX_APP_SERVER_VERSION"))
	if ownerVersion := strings.TrimSpace(owner.ProviderVersion()); ownerVersion != "" {
		version = ownerVersion
	}
	if version == "" {
		version = "unknown"
	}
	createdAt := time.Now().UTC()
	if r.store != nil {
		if err := r.store.Save(ctx, sessionstore.Metadata{ID: id, Backend: backend.Persistent, Cols: uint16(in.Cols), Rows: uint16(in.Rows), Created: createdAt, Detached: true, AgentType: sessionstore.AgentCodex, LaunchMode: sessionstore.LaunchModeCodexAppServer, ControlMode: sessionstore.ControlModeUnknown, LaunchDescriptorJSON: raw, CWD: cwd, NativeTurnActivity: sessionstore.NativeTurnIdle, CreateFingerprint: in.RequestFingerprint, ManagedToolProfile: in.ManagedToolProfile}); err != nil {
			_ = owner.Close()
			return sessionsH.Session{}, err
		}
	}
	if r.register != nil {
		if err := r.register(ctx, id, owner, version, "stdio", raw); err != nil {
			_ = owner.Close()
			return sessionsH.Session{}, err
		}
	} else if r.store != nil {
		if err := r.store.UpdateAgentInfo(ctx, id, sessionstore.AgentInfo{NativeOwner: owner.OwnerID(), NativeTransport: "stdio", ProviderVersion: version, NativeThreadID: owner.ThreadID(), ControlMode: sessionstore.ControlModeNativeCapable}); err != nil {
			_ = owner.Close()
			return sessionsH.Session{}, err
		}
	}
	if r.store != nil {
		origin := sessionstore.Origin(in.Origin)
		if origin == "" {
			origin = sessionstore.OriginProgrammatic
		}
		if err := r.store.SetProvenance(ctx, id, origin, in.Owner, in.DisplayLabel); err != nil {
			_ = owner.Close()
			_ = r.store.Delete(ctx, id)
			return sessionsH.Session{}, err
		}
	}
	s := sessionsH.Session{ID: id, CreateFingerprint: in.RequestFingerprint, CreatedAt: createdAt.Format(time.RFC3339), Cols: in.Cols, Rows: in.Rows, Backend: string(backend.Persistent), SurvivesRestart: true, Origin: in.Origin, Owner: in.Owner, DisplayLabel: in.DisplayLabel, LaunchMode: string(sessionstore.LaunchModeCodexAppServer), ControlMode: string(sessionstore.ControlModeNativeCapable), NativeOwner: owner.OwnerID(), NativeTransport: "stdio", ProviderVersion: version, NativeThreadID: owner.ThreadID()}
	r.mu.Lock()
	r.entries[id] = managedCodexEntry{session: s, owner: owner, reviewKey: reviewKey}
	r.mu.Unlock()
	r.watch(id, owner)
	return s, nil
}

func (r *managedCodexRegistry) List(ctx context.Context) ([]sessionsH.Session, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]sessionsH.Session, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, e.session)
	}
	return out, nil
}

func (r *managedCodexRegistry) Get(ctx context.Context, id string) (sessionsH.Session, error) {
	r.mu.RLock()
	e, ok := r.entries[id]
	r.mu.RUnlock()
	if !ok {
		return sessionsH.Session{}, fmt.Errorf("managed Codex session %q not found", id)
	}
	return e.session, nil
}

func (r *managedCodexRegistry) owner(id string) (*codex.ManagedOwner, bool) {
	r.mu.RLock()
	entry, ok := r.entries[id]
	r.mu.RUnlock()
	return entry.owner, ok && entry.owner != nil && !entry.retiring
}

// ReadThreadStates uses only the captured managed transport. Persisted generation
// and active thread must still match before any provider request is admitted.
func (r *managedCodexRegistry) ReadThreadStates(ctx context.Context, meta sessionstore.Metadata, ids []string) ([]codex.NativeThreadState, error) {
	if r == nil {
		return nil, errors.New("managed native registry unavailable")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	owner, err := r.currentNativeOwnerLocked(meta)
	if err != nil {
		return nil, err
	}
	return owner.ReadNativeThreadStates(ctx, ids)
}

func (r *managedCodexRegistry) capturesThread(meta sessionstore.Metadata) bool {
	if r == nil || r.stopping.Load() || r.eventSink == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, err := r.currentNativeOwnerLocked(meta)
	return err == nil
}

func (r *managedCodexRegistry) currentNativeOwnerLocked(meta sessionstore.Metadata) (*codex.ManagedOwner, error) {
	entry, ok := r.entries[meta.ID]
	if !ok || entry.owner == nil || entry.retiring || meta.ControlMode != sessionstore.ControlModeNativeCapable || meta.NativeOwner == "" || meta.NativeOwner != entry.session.NativeOwner || meta.NativeThreadID == "" || meta.NativeThreadID != entry.session.NativeThreadID || entry.session.ID != meta.ID || entry.session.LaunchMode != string(sessionstore.LaunchModeCodexAppServer) || entry.session.ControlMode != string(sessionstore.ControlModeNativeCapable) {
		return nil, codex.ErrGenerationChanged
	}
	return entry.owner, nil
}

func (r *managedCodexRegistry) readWorkspaceInvocation(ctx context.Context, meta sessionstore.Metadata) (codex.WorkspaceInvocation, error) {
	if r == nil {
		return codex.WorkspaceInvocation{}, codex.ErrClosed
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	// The persisted live session can outlast an unavailable in-memory
	// registry entry during recovery. A missing or retiring owner supplies no
	// proof yet. A different generation in the registry confirms replacement.
	entry, ok := r.entries[meta.ID]
	if !ok || entry.owner == nil || entry.retiring {
		return codex.WorkspaceInvocation{}, codex.ErrClosed
	}
	owner, err := r.currentNativeOwnerLocked(meta)
	if err != nil {
		return codex.WorkspaceInvocation{}, err
	}
	return owner.ReadWorkspaceInvocation(ctx, meta.NativeThreadID)
}

// DeliverPrompt pins the current session registry generation while dispatching
// directly through its managed native owner. This path has no PTY fallback.
func (r *managedCodexRegistry) DeliverPrompt(ctx context.Context, sessionID, expectedOwnerID, expectedThreadID, expectedTurnID, text string) (string, string, error) {
	if r == nil {
		return "", "", errors.New("managed Codex registry unavailable")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.entries[sessionID]
	if !ok || entry.owner == nil || entry.retiring {
		return "", "", errors.New("live native owner unavailable")
	}
	if entry.session.ID != sessionID || entry.session.NativeThreadID == "" || entry.session.NativeThreadID != expectedThreadID || entry.session.ControlMode != string(sessionstore.ControlModeNativeCapable) || entry.session.LaunchMode != string(sessionstore.LaunchModeCodexAppServer) {
		return "", "", codex.ErrGenerationChanged
	}
	if expectedOwnerID == "" || entry.session.NativeOwner != expectedOwnerID {
		return "", "", codex.ErrGenerationChanged
	}
	return entry.owner.DeliverPrompt(ctx, expectedThreadID, expectedTurnID, text)
}

func (r *managedCodexRegistry) SetGoal(ctx context.Context, sessionID, expectedOwnerID, expectedThreadID, objective, status string, origin codex.GoalMutationOrigin, tokenBudget *int64) (codex.GoalResult, error) {
	if r == nil {
		return codex.GoalResult{}, errors.New("managed Codex registry unavailable")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.entries[sessionID]
	if !ok || entry.owner == nil || entry.retiring {
		return codex.GoalResult{}, errors.New("live native owner unavailable")
	}
	if entry.session.ID != sessionID || entry.session.NativeThreadID == "" || entry.session.NativeThreadID != expectedThreadID || entry.session.ControlMode != string(sessionstore.ControlModeNativeCapable) || entry.session.LaunchMode != string(sessionstore.LaunchModeCodexAppServer) || expectedOwnerID == "" || entry.session.NativeOwner != expectedOwnerID {
		return codex.GoalResult{}, codex.ErrGenerationChanged
	}
	return entry.owner.SetGoal(ctx, expectedThreadID, objective, status, origin, tokenBudget)
}

func (r *managedCodexRegistry) recordFork(ctx context.Context, id, originalThreadID, activeThreadID, turnID string) error {
	if r.store != nil {
		if err := r.store.UpdateAgentInfo(ctx, id, sessionstore.AgentInfo{NativeThreadID: activeThreadID, NativeTurnActivity: sessionstore.NativeTurnUnknown, LastVerifiedTurnID: turnID, ForkedFromNativeSession: originalThreadID}); err != nil {
			return err
		}
	}
	r.mu.Lock()
	if entry, ok := r.entries[id]; ok {
		entry.session.NativeThreadID = activeThreadID
		entry.session.LastVerifiedTurnID = turnID
		entry.session.ForkedFromNativeSession = originalThreadID
		r.entries[id] = entry
	}
	r.mu.Unlock()
	return nil
}

// Archive retires only the runtime. Metadata, conversation and transcript
// artifacts remain owned by the archive lifecycle. Failed/unknown retirement
// retains the exact entry so an archive retry can observe its original owner.
func (r *managedCodexRegistry) Archive(ctx context.Context, id string) error {
	r.mu.Lock()
	entry, ok := r.entries[id]
	if !ok {
		retired := r.retired[id]
		r.mu.Unlock()
		if retired {
			return nil
		}
		return fmt.Errorf("managed Codex runtime retirement is unverified for %q", id)
	}
	entry.retiring = true
	if entry.owner != nil {
		entry.owner.BeginRetirement()
	}
	r.entries[id] = entry
	r.mu.Unlock()
	if entry.owner == nil {
		return fmt.Errorf("managed Codex runtime owner unavailable for %q", id)
	}
	if err := entry.owner.CloseContext(ctx); err != nil {
		return fmt.Errorf("retire managed Codex session %q: %w", id, err)
	}
	r.mu.Lock()
	if current, ok := r.entries[id]; ok && current.owner == entry.owner {
		delete(r.entries, id)
		if r.retired == nil {
			r.retired = make(map[string]bool)
		}
		r.retired[id] = true
	}
	r.mu.Unlock()
	return nil
}

func (r *managedCodexRegistry) Delete(ctx context.Context, id string) error {
	if err := r.Archive(ctx, id); err != nil {
		return err
	}
	if r.store != nil {
		if err := r.store.Delete(ctx, id); err != nil {
			return fmt.Errorf("delete retired managed Codex metadata: %w", err)
		}
	}
	return nil
}

func (s *Server) captureManagedCodexEvent(sessionID string, native codex.NativeEvent) {
	if s == nil || s.conversations == nil || native.Partial || strings.TrimSpace(native.Text) == "" {
		return
	}
	s.managedCodex.mu.RLock()
	entry, ok := s.managedCodex.entries[sessionID]
	s.managedCodex.mu.RUnlock()
	if !ok || entry.owner == nil || entry.retiring {
		return
	}
	threadID := native.ThreadID
	if threadID == "" {
		threadID = entry.owner.ThreadID()
	}
	if threadID != entry.owner.ThreadID() && threadID != entry.owner.OriginalThreadID() {
		return
	}
	role := native.Role
	if role != "user" {
		role = "assistant"
	}
	source := "codex_app_server"
	if role == "user" && native.VoiceHandoff {
		source = codexVoiceHandoffSource
	}
	event, result := s.conversations.AppendNativeEvent(context.Background(), sessionID, source, role, native.Text, &NativeProvenance{
		Provider: "codex", SessionID: threadID, TurnID: native.TurnID, MessageID: native.MessageID, BoundaryID: native.BoundaryID, CompactionLineage: native.CompactionLineage,
	})
	if result.Appended && !result.Duplicate {
		s.publishConversationEvent(event)
	}
}

func managedCodexNeedsIdentityHandoff(owner string, descriptor sessionstore.LaunchDescriptor) bool {
	return owner == "agent-manager" || strings.TrimSpace(descriptor.Environment["VROOLI_AGENT_MANAGER_STORE_ID"]) != ""
}

// Recover resumes only rows that contain an explicit managed mode and native
// thread id. A failed resume is downgraded to recovery_only; no rollout scan
// or newest-file heuristic is allowed to select a replacement thread.
func (r *managedCodexRegistry) Recover(ctx context.Context) error {
	if r.store == nil || r.resume == nil || !r.admitLaunch() {
		return nil
	}
	defer r.launches.Done()
	rows, err := r.store.List(ctx)
	if err != nil {
		return err
	}
	executable := strings.TrimSpace(os.Getenv("CODEX_EXECUTABLE"))
	if executable == "" {
		executable = "codex"
	}
	invalidate := func(id string, recoveryErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		log.Printf("managed Codex recovery: session %s unavailable: %v", id, recoveryErr)
		if err := r.store.UpdateAgentInfo(ctx, id, sessionstore.AgentInfo{ControlMode: sessionstore.ControlModeRecoveryOnly, ClearNativeOwner: true}); err != nil {
			return fmt.Errorf("persist failed native recovery for %s: %w", id, errors.Join(recoveryErr, err))
		}
		return nil
	}
	for _, meta := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Runtime exits awaiting explicit recovery and deliberate retirement must
		// never be undone by a service restart. Canonical stores normalize legacy
		// blank statuses on read; an unclassified raw row is not authority.
		if meta.LaunchMode != sessionstore.LaunchModeCodexAppServer || meta.NativeThreadID == "" ||
			meta.Status != sessionstore.StatusLive ||
			!meta.ArchivedAt.IsZero() || meta.RecoveredInto != "" {
			continue
		}
		descriptor, descriptorErr := sessionstore.ParseLaunchDescriptor(meta.LaunchDescriptorJSON)
		if descriptorErr != nil {
			if err := invalidate(meta.ID, descriptorErr); err != nil {
				return err
			}
			continue
		}
		// A child credential is never persisted. Only a fresh owner admission
		// bound to the prior generation and thread can restore its review catalog.
		var review *managedReviewAdmission
		if managedCodexNeedsIdentityHandoff(meta.Owner, descriptor) {
			var admissionErr error
			if meta.Owner == "agent-manager" && meta.NativeOwner != "" && meta.ManagedToolProfile == sessionstore.ManagedToolProfileResearchReview {
				review, admissionErr = r.reviewAdmission(ctx, managedReviewAdmissionKey{
					SessionID: meta.ID, Fingerprint: meta.CreateFingerprint, PriorOwner: meta.NativeOwner, ThreadID: meta.NativeThreadID,
				}, descriptor)
			}
			if admissionErr != nil || review == nil || r.resumeReview == nil {
				if err := invalidate(meta.ID, errors.New("managed child identity has no authorized recovery handshake")); err != nil {
					return err
				}
				continue
			}
		}
		ownerID := "web-console:" + meta.ID + ":" + uuid.NewString()
		if err := r.intents.claim(ctx, meta.ID, meta.NativeThreadID, ownerID); err != nil {
			if !errors.Is(err, errCodexReopenUnconfirmed) {
				return fmt.Errorf("persist native reopen claim for %s: %w", meta.ID, err)
			}
			// Another in-process recovery may already own this exact row.
			// Leave its metadata alone and withhold any second provider call.
			log.Printf("managed Codex recovery: session %s: %v", meta.ID, err)
			continue
		}
		launchEnv := codexLaunchEnv(descriptor)
		var owner *codex.ManagedOwner
		var resumeErr error
		var reviewKey managedReviewAdmissionKey
		if review == nil {
			owner, resumeErr = r.resume(ctx, executable, ownerID, "web-console", meta.ProviderVersion, meta.NativeThreadID, meta.CWD, launchEnv, codexLaunchArgs(descriptor))
		} else {
			catalog, catalogErr := managedReviewToolCatalog()
			if catalogErr != nil {
				resumeErr = catalogErr
			} else {
				reviewKey = review.Key
				launchEnv = append(launchEnv, "VROOLI_AGENT_IDENTITY_TOKEN="+review.RecoveryIdentity)
				owner, resumeErr = r.resumeReview(ctx, executable, ownerID, "web-console", meta.ProviderVersion, meta.NativeThreadID, meta.CWD, launchEnv, catalog, codexLaunchArgs(descriptor)...)
			}
		}
		if resumeErr != nil {
			if err := invalidate(meta.ID, resumeErr); err != nil {
				return err
			}
			continue
		}
		if err := owner.RestoreLineage(meta.ForkedFromNativeSession, meta.LastVerifiedTurnID); err != nil {
			_ = owner.Close()
			if invalidationErr := invalidate(meta.ID, err); invalidationErr != nil {
				return invalidationErr
			}
			continue
		}
		version := meta.ProviderVersion
		if ownerVersion := strings.TrimSpace(owner.ProviderVersion()); ownerVersion != "" {
			version = ownerVersion
		}
		// Confirm storage eligibility before publishing the candidate owner.
		if err := r.store.MarkLive(ctx, meta.ID); err != nil {
			_ = owner.Close()
			if invalidationErr := invalidate(meta.ID, err); invalidationErr != nil {
				return invalidationErr
			}
			continue
		}
		if r.register != nil {
			if err := r.register(ctx, meta.ID, owner, version, meta.NativeTransport, meta.LaunchDescriptorJSON); err != nil {
				_ = owner.Close()
				if invalidationErr := invalidate(meta.ID, err); invalidationErr != nil {
					return invalidationErr
				}
				continue
			}
		}
		if err := r.intents.confirm(ctx, meta.ID, meta.NativeThreadID, ownerID); err != nil {
			_ = owner.Close()
			if invalidationErr := invalidate(meta.ID, err); invalidationErr != nil {
				return invalidationErr
			}
			continue
		}
		s := sessionsH.Session{
			ID: meta.ID, CreateFingerprint: meta.CreateFingerprint, CreatedAt: meta.Created.UTC().Format(time.RFC3339),
			Cols: int(meta.Cols), Rows: int(meta.Rows), Backend: string(backend.Persistent), SurvivesRestart: true,
			Origin: string(meta.Origin), Owner: meta.Owner, DisplayLabel: meta.DisplayLabel,
			LaunchMode: string(meta.LaunchMode), ControlMode: string(sessionstore.ControlModeNativeCapable),
			NativeOwner: owner.OwnerID(), NativeTransport: meta.NativeTransport, ProviderVersion: version,
			NativeThreadID: owner.ThreadID(), LastVerifiedTurnID: owner.LastVerifiedTurnID(),
			ForkedFromNativeSession: meta.ForkedFromNativeSession,
		}
		r.mu.Lock()
		r.entries[meta.ID] = managedCodexEntry{session: s, owner: owner, reviewKey: reviewKey}
		r.mu.Unlock()
		r.watch(meta.ID, owner)
		if meta.NativeTurnActivity == sessionstore.NativeTurnActive {
			log.Printf("managed Codex recovery: native thread reloaded for %s after an active observation; provider goals may continue, interrupted ordinary turns require explicit continuation", meta.ID)
		}
	}
	return nil
}

var _ sessionsH.ManagedCodexService = (*managedCodexRegistry)(nil)
