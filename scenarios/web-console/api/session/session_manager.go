package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"web-console/internal/backend"
	"web-console/internal/config"
	"web-console/internal/events"
	"web-console/internal/metrics"
	"web-console/internal/policy"
	"web-console/internal/pty"
	"web-console/internal/sessionstore"
	"web-console/terminal"

	"github.com/google/uuid"
)

// Sentinel errors for session operations. Handlers use these to select the
// correct HTTP status code and user-facing message.
var (
	// ErrSessionLimitReached is returned when MaxSessions is configured and
	// the limit has been reached. Maps to HTTP 429.
	ErrSessionLimitReached = errors.New("session limit reached")

	// ErrPTYSpawnFailed wraps PTY creation failures. Maps to HTTP 500.
	ErrPTYSpawnFailed = errors.New("PTY spawn failed")

	// ErrBackendUnavailable is returned when the requested backend is not available.
	ErrBackendUnavailable = errors.New("backend unavailable")

	// ErrBackendUnknown is returned when the requested backend is not registered.
	ErrBackendUnknown = errors.New("unknown backend")
)

// Manager tracks all active terminal sessions.
// [REQ:P0-002a] PTY Session Backend
type Manager struct {
	mu          sync.RWMutex
	sessions    map[string]*Session
	creatingIDs map[string]bool
	ptyFactory  pty.Factory
	cfgMu       sync.RWMutex // protects cfg from concurrent read/write (session-defaults handler vs Create)
	cfg         config.Config
	registry    *backend.Registry
	// activityFactory builds each session's activity detector (nil: none).
	activityFactory func(*Session) *ActivityDetector
	store           sessionstore.Store
	shuttingDown    bool // set by Shutdown(); prevents auto-remove from deleting persistent session metadata

	// Seams for testability: injectable tmux operations. After Session moves
	// to its own sub-package these break the dependency on tmux helpers that
	// live with the persistent backend.
	tmuxAttachFunc       TmuxAttachFunc
	tmuxDiscoverFunc     TmuxDiscoverFunc
	applyTmuxOptionsFunc func(sessionName string)
	killTmuxSessionFunc  func(sessionName string)
	tmuxSessionPrefix    string

	// uploadDirFunc resolves the per-session upload root. Defaults to
	// resolveUploadDir; injectable so internal/session/ doesn't import the
	// upload handler.
	uploadDirFunc func() string

	// envForSession returns the per-session environment variables to inject
	// into the spawned PTY (CODEX_HOME etc). Set by package main; the
	// session package does not know about backend-specific env keys.
	envForSession func(sessionID string) map[string]string

	// Observability: optional metrics and event logger for session lifecycle.
	metrics *metrics.Metrics
	events  *events.Logger

	// processExitObserver updates derived continuity projections after the
	// session store records an unexpected exit. It observes a runtime fact only;
	// it cannot choose deletion or retention policy.
	processExitObserver func(context.Context, string) error
	// processRecoveryObserver updates derived continuity projections after an
	// automatic reattach restores a provider-backed session to live.
	processRecoveryObserver func(context.Context, string) error

	// agentDaemonStopper ends the agent runtime a session's home leaves running
	// once the session's terminal process is gone. The manager owns terminal
	// processes; the daemon belongs to the agent backend, so the caller that
	// knows both supplies it.
	agentDaemonStopper func(context.Context, string)

	// reattachStopCh signals the periodic re-attach watchdog to stop.
	reattachStopCh chan struct{}

	// lifecycleCtx is owned by the manager rather than an HTTP request. It gives
	// cleanup and watchdog goroutines a bounded lifetime without smuggling a
	// request-scoped context into work that outlives the request.
	lifecycleCtx    context.Context
	lifecycleCancel context.CancelFunc

	// recoveryMu guards recovery, the live progress of startup session
	// recovery. Recovery runs asynchronously (so the HTTP listener comes up
	// without waiting on reattaching N tmux sessions); this snapshot is what
	// the API exposes so the UI can honestly show "sessions still recovering".
	recoveryMu sync.RWMutex
	recovery   RecoveryProgress
}

// SessionAttachment names one session a device is currently viewing.
type SessionAttachment struct {
	SessionID   string
	SessionName string
	HoldsLease  bool
}

// FleetDevice is the cross-session projection of one browser-local device.
type FleetDevice struct {
	DeviceID     string
	DeviceLabel  string
	DeviceClass  string
	ConnCount    int
	FirstSeenAt  time.Time
	Sessions     []SessionAttachment
	Reconnecting bool
}

// ConnectedDevices projects live connections from every session. Empty device
// identities are keyed privately by session and connection so they never merge.
func (sm *Manager) ConnectedDevices() []FleetDevice {
	sm.mu.RLock()
	sessions := make([]*Session, 0, len(sm.sessions))
	for _, sess := range sm.sessions {
		sessions = append(sessions, sess)
	}
	sm.mu.RUnlock()
	devices := make(map[string]*FleetDevice)
	for _, sess := range sessions {
		for _, view := range sess.ConnectedDevices() {
			key := view.DeviceID
			if key == "" && len(view.Connections) > 0 {
				key = "\x00" + sess.ID + ":" + view.Connections[0].ConnID
			}
			device := devices[key]
			if device == nil {
				first := time.Time{}
				if len(view.Connections) > 0 {
					first = view.Connections[0].SubscribedAt
				}
				device = &FleetDevice{DeviceID: view.DeviceID, DeviceLabel: view.DeviceLabel, DeviceClass: view.DeviceClass, FirstSeenAt: first}
				devices[key] = device
			}
			device.ConnCount += len(view.Connections)
			if len(view.Connections) > 1 {
				device.Reconnecting = true
			}
			if len(view.Connections) > 0 && (device.FirstSeenAt.IsZero() || view.Connections[0].SubscribedAt.Before(device.FirstSeenAt)) {
				device.FirstSeenAt = view.Connections[0].SubscribedAt
			}
			for _, conn := range view.Connections {
				if conn.HoldsLease {
					device.Sessions = append(device.Sessions, SessionAttachment{SessionID: sess.ID, SessionName: sess.ID, HoldsLease: true})
					break
				}
			}
			if len(device.Sessions) == 0 || device.Sessions[len(device.Sessions)-1].SessionID != sess.ID {
				device.Sessions = append(device.Sessions, SessionAttachment{SessionID: sess.ID, SessionName: sess.ID, HoldsLease: view.HoldsLease})
			}
		}
	}
	result := make([]FleetDevice, 0, len(devices))
	for _, device := range devices {
		sort.Slice(device.Sessions, func(i, j int) bool { return device.Sessions[i].SessionID < device.Sessions[j].SessionID })
		result = append(result, *device)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].FirstSeenAt.Before(result[j].FirstSeenAt) })
	return result
}

// RecoveryProgress is a snapshot of startup session-recovery progress, surfaced
// through the API so clients opening the app mid-recovery see an honest state
// rather than an apparently-empty session list.
type RecoveryProgress struct {
	// InProgress is true from the moment recovery is scheduled until it finishes.
	InProgress bool
	// StartedAt / CompletedAt bound the recovery window (CompletedAt is zero
	// while InProgress).
	StartedAt   time.Time
	CompletedAt time.Time
	// Total is the number of persisted (detached) metadata rows recovery will
	// attempt to reattach. Adopted orphan sessions are extra and not counted here.
	Total int
	// Recovered / AwaitingRecovery / Adopted accumulate as recovery proceeds.
	Recovered        int
	AwaitingRecovery int
	Adopted          int
}

// NewManager returns a Manager with the configured PTY factory and
// configuration wired in plus nil-safe no-op defaults for the optional
// integration hooks (tmux, upload-dir, per-session env). Production callers
// (package main) overwrite the defaults via the Set* methods; tests can use
// the bare manager directly because the defaults won't panic.
func NewManager(factory pty.Factory, cfg config.Config) *Manager {
	lifecycleCtx, lifecycleCancel := context.WithCancel(context.Background())
	return &Manager{
		sessions:             make(map[string]*Session),
		ptyFactory:           factory,
		cfg:                  cfg,
		lifecycleCtx:         lifecycleCtx,
		lifecycleCancel:      lifecycleCancel,
		uploadDirFunc:        func() string { return "" },
		envForSession:        func(string) map[string]string { return nil },
		tmuxDiscoverFunc:     func() ([]string, error) { return nil, nil },
		applyTmuxOptionsFunc: func(string) {},
		killTmuxSessionFunc:  func(string) {},
	}
}

// NewManagerWithFactory is a convenience for tests: returns a bare Manager
// with the given factory and config.Default() applied. Tmux hooks remain nil;
// callers that exercise tmux paths must call SetTmuxHooks.
func NewManagerWithFactory(factory pty.Factory) *Manager {
	return NewManager(factory, config.Default())
}

// SetTmuxHooks installs the tmux integration callbacks. Called by package
// main during server startup; tests substitute fakes here when exercising
// recovery or re-attach paths.
func (sm *Manager) SetTmuxHooks(
	attach TmuxAttachFunc,
	discover TmuxDiscoverFunc,
	applyOptions func(sessionName string),
	killSession func(sessionName string),
	prefix string,
) {
	sm.tmuxAttachFunc = attach
	sm.tmuxDiscoverFunc = discover
	sm.applyTmuxOptionsFunc = applyOptions
	sm.killTmuxSessionFunc = killSession
	sm.tmuxSessionPrefix = prefix
}

// SetUploadDirFunc registers the per-session upload-root resolver. Required
// before Create or Recover; nil defeats upload cleanup on session exit.
func (sm *Manager) SetUploadDirFunc(fn func() string) { sm.uploadDirFunc = fn }

// SetEnvForSessionFunc registers the per-session environment-variable builder
// (CODEX_HOME, etc.). Called once at startup by package main.
func (sm *Manager) SetEnvForSessionFunc(fn func(sessionID string) map[string]string) {
	sm.envForSession = fn
}

// RecoveryBackend keeps standard sessions local to the new process. If a
// persisted tmux pane cannot be recreated here, the agent can still resume
// from its native transcript in a standard PTY.
func (sm *Manager) RecoveryBackend(previous backend.ID) backend.ID {
	if previous == backend.Standard {
		return backend.Standard
	}
	if sm.registry != nil {
		return sm.registry.ResolveAuto()
	}
	return backend.Persistent
}

// SetRegistry sets the backend registry for backend-aware session creation.
func (sm *Manager) SetRegistry(reg *backend.Registry) {
	sm.registry = reg
}

// SetStore sets the session metadata store for persistence.
func (sm *Manager) SetStore(store sessionstore.Store) {
	sm.store = store
}

// SetMetrics sets the metrics collector for session lifecycle counters.
func (sm *Manager) SetMetrics(m *metrics.Metrics) {
	sm.metrics = m
}

// SetEvents sets the event logger for structured session lifecycle events.
func (sm *Manager) SetEvents(el *events.Logger) {
	sm.events = el
}

// SetProcessExitObserver installs the projection callback used after an
// unexpected process exit is recorded as recoverable.
func (sm *Manager) SetProcessExitObserver(observer func(context.Context, string) error) {
	sm.processExitObserver = observer
}

// SetProcessRecoveryObserver installs the projection callback used after an
// automatic startup or watchdog reattach. It observes a runtime fact only;
// explicit operator recovery remains owned by the continuity service.
func (sm *Manager) SetProcessRecoveryObserver(observer func(context.Context, string) error) {
	sm.processRecoveryObserver = observer
}

// SetAgentDaemonStopper installs the hook that ends the agent runtime behind a
// session whose terminal process has exited. Nothing can be typed into such a
// session any more, so a daemon left behind is an orphan that holds memory and
// CPU until the process table is cleaned by hand.
func (sm *Manager) SetAgentDaemonStopper(stop func(context.Context, string)) {
	sm.mu.Lock()
	sm.agentDaemonStopper = stop
	sm.mu.Unlock()
}

// A persistent PTY represents a tmux client. Losing that client is
// inconclusive until the server confirms the pane disappeared. Leave a
// detached live row for the watchdog when the inventory is unavailable.
func (sm *Manager) recordProcessExit(sessionID string, bid backend.ID) bool {
	sm.mu.RLock()
	shutting := sm.shuttingDown
	sm.mu.RUnlock()
	if bid == backend.Persistent {
		if shutting {
			return false
		}
		ids, err := sm.tmuxDiscoverFunc()
		if err != nil {
			log.Printf("session %s: cannot confirm tmux exit, preserving for retry: %v", sessionID, err)
			return false
		}
		for _, id := range ids {
			if id == sessionID {
				return false
			}
		}
		sm.mu.RLock()
		replaced := sm.sessions[sessionID] != nil || sm.shuttingDown
		sm.mu.RUnlock()
		if replaced {
			return false
		}
	}
	if sm.store != nil {
		if err := sm.store.MarkOrphaned(sm.lifecycleCtx, sessionID, time.Now().UTC()); err != nil {
			log.Printf("session %s: failed to preserve exited metadata: %v", sessionID, err)
		}
	}
	sm.observeProcessExit(sessionID)
	// A shutdown is not an exit: a persistent session's tmux pane and agent
	// outlive the restart on purpose, so their daemon must outlive it too.
	if !shutting {
		sm.stopAgentDaemon(sessionID)
	}
	return true
}

// stopAgentDaemon ends the agent runtime behind a session whose terminal
// exited. It runs on the manager's lifecycle context because the exit is
// observed from a goroutine that outlives the request that created it.
func (sm *Manager) stopAgentDaemon(sessionID string) {
	sm.mu.RLock()
	stop := sm.agentDaemonStopper
	sm.mu.RUnlock()
	if stop != nil {
		stop(sm.lifecycleCtx, sessionID)
	}
}

func (sm *Manager) observeProcessExit(sessionID string) {
	if sm.processExitObserver == nil {
		return
	}
	if err := sm.processExitObserver(sm.lifecycleCtx, sessionID); err != nil {
		log.Printf("session %s: failed to update continuity projection after exit: %v", sessionID, err)
	}
}

func (sm *Manager) observeProcessRecovery(sessionID string) {
	if sm.processRecoveryObserver == nil {
		return
	}
	if err := sm.processRecoveryObserver(sm.lifecycleCtx, sessionID); err != nil {
		log.Printf("session %s: failed to update continuity projection after reattach: %v", sessionID, err)
	}
}

// GetConfig returns a snapshot of the current configuration. Thread-safe.
func (sm *Manager) GetConfig() config.Config {
	sm.cfgMu.RLock()
	defer sm.cfgMu.RUnlock()
	return sm.cfg
}

// SetConfigField updates a mutable config field under the write lock.
// Only use for fields that can change at runtime (default backend/policy).
func (sm *Manager) SetConfigField(fn func(cfg *config.Config)) {
	sm.cfgMu.Lock()
	defer sm.cfgMu.Unlock()
	fn(&sm.cfg)
}

// applySessionDefaults fills in zero-valued parameters with configured defaults.
// The convention is: zero/empty from the caller means "use server default".
func (sm *Manager) applySessionDefaults(shell string, cols, rows uint16) (string, uint16, uint16) {
	sm.cfgMu.RLock()
	defer sm.cfgMu.RUnlock()
	if shell == "" {
		shell = sm.cfg.DefaultShell
	}
	if cols == 0 {
		cols = sm.cfg.DefaultCols
	}
	if rows == 0 {
		rows = sm.cfg.DefaultRows
	}
	return shell, cols, rows
}

// isSessionLimitReached decides whether a new session should be rejected based
// on the configured MaxSessions cap. A cap of 0 means unlimited.
func (sm *Manager) isSessionLimitReached() bool {
	if sm.cfg.MaxSessions <= 0 {
		return false
	}
	sm.mu.RLock()
	count := len(sm.sessions)
	sm.mu.RUnlock()
	return count >= sm.cfg.MaxSessions
}

// Create starts a new shell session with a PTY.
// [REQ:P0-002a] PTY Session Backend
func (sm *Manager) Create(ctx context.Context, shell string, cols, rows uint16, bid backend.ID, pol *policy.Policy) (*Session, error) {
	return sm.createWithOptions(ctx, shell, cols, rows, bid, pol, "", false)
}

// CreateWithWorkingDir starts a session in workingDir when non-empty. It is
// intentionally separate from Create so existing create paths retain their
// configured-default behavior.
func (sm *Manager) CreateWithWorkingDir(ctx context.Context, shell string, cols, rows uint16, bid backend.ID, pol *policy.Policy, workingDir string) (*Session, error) {
	return sm.createWithOptions(ctx, shell, cols, rows, bid, pol, workingDir, false)
}

// CreateWithOptions starts a session with creation-time backend options. The
// tmux mouse choice is carried in the typed launch spec so it cannot leak
// through an untyped environment variable or a global setting.
func (sm *Manager) CreateWithOptions(ctx context.Context, shell string, cols, rows uint16, bid backend.ID, pol *policy.Policy, workingDir string, tmuxMouseMode bool) (*Session, error) {
	return sm.createWithOptions(ctx, shell, cols, rows, bid, pol, workingDir, tmuxMouseMode)
}

// CreateWithIdentity honors an owner-reserved session UUID. The initial
// metadata already carries its request fingerprint before it is observable.
func (sm *Manager) CreateWithIdentity(ctx context.Context, shell string, cols, rows uint16, bid backend.ID, pol *policy.Policy, workingDir string, mouse bool, identity sessionstore.Metadata) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return sm.createWithRemote(ctx, shell, cols, rows, bid, pol, workingDir, mouse, nil, identity)
}

// RemoteLaunch carries server-side Bridge credentials into the typed backend
// factory. It is never serialized into a browser response.
type RemoteLaunch struct {
	BaseURL              string
	NodeID               string
	OwnerToken           string
	ReauthToken          string
	Shell                string
	WorkingDir           string
	Cols                 uint16
	Rows                 uint16
	LaunchCommand        string
	ExecuteLaunchCommand bool
}

// CreateRemote creates a node-agent session through the same Session object
// and websocket handler used by local PTYs.
func (sm *Manager) CreateRemote(ctx context.Context, launch RemoteLaunch, pol *policy.Policy) (*Session, error) {
	return sm.createWithRemote(ctx, launch.Shell, launch.Cols, launch.Rows, backend.Remote, pol, launch.WorkingDir, false, &launch)
}

func (sm *Manager) createWithOptions(ctx context.Context, shell string, cols, rows uint16, bid backend.ID, pol *policy.Policy, workingDir string, tmuxMouseMode bool) (*Session, error) {
	return sm.createWithRemote(ctx, shell, cols, rows, bid, pol, workingDir, tmuxMouseMode, nil)
}

func (sm *Manager) createWithRemote(ctx context.Context, shell string, cols, rows uint16, bid backend.ID, pol *policy.Policy, workingDir string, tmuxMouseMode bool, remote *RemoteLaunch, creation ...sessionstore.Metadata) (*Session, error) {
	shell, cols, rows = sm.applySessionDefaults(shell, cols, rows)
	if remote != nil {
		// The local host's shell and working directory are not portable launch
		// parameters. The node agent owns both defaults for a remote session.
		shell = ""
		workingDir = ""
	}

	// Resolve backend (read default under lock to avoid data race with settings handler)
	if bid == "" || bid == "auto" {
		sm.cfgMu.RLock()
		bid = backend.ID(sm.cfg.DefaultBackend)
		sm.cfgMu.RUnlock()
	}

	// Look up factory from registry if available, otherwise use injected factory
	var factory pty.Factory
	if sm.registry != nil {
		// Resolve "auto" via registry when it wasn't resolved at startup (e.g. tests)
		if bid == "auto" {
			bid = sm.registry.ResolveAuto()
		}
		desc, ok := sm.registry.Get(bid)
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrBackendUnknown, bid)
		}
		if !desc.Available {
			return nil, fmt.Errorf("%w: %s — %s", ErrBackendUnavailable, bid, desc.Reason)
		}
		factory, _ = sm.registry.Factory(bid)
	} else {
		// No registry (test path) — use injected factory, clear backend ID
		if bid == "auto" {
			bid = ""
		}
		factory = sm.ptyFactory
	}

	if sm.isSessionLimitReached() {
		return nil, fmt.Errorf("%w (%d)", ErrSessionLimitReached, sm.cfg.MaxSessions)
	}

	sessionID := uuid.New().String()
	var ownerIdentity sessionstore.Metadata
	if len(creation) > 0 {
		ownerIdentity = creation[0]
		sessionID = ownerIdentity.ID
		if _, err := uuid.Parse(sessionID); err != nil {
			return nil, fmt.Errorf("invalid reserved session id: %w", err)
		}
		sm.mu.Lock()
		if sm.creatingIDs == nil {
			sm.creatingIDs = map[string]bool{}
		}
		if sm.creatingIDs[sessionID] || sm.sessions[sessionID] != nil {
			sm.mu.Unlock()
			return nil, fmt.Errorf("session identity already live or being created")
		}
		sm.creatingIDs[sessionID] = true
		sm.mu.Unlock()
		defer func() { sm.mu.Lock(); delete(sm.creatingIDs, sessionID); sm.mu.Unlock() }()
		if sm.store == nil {
			return nil, fmt.Errorf("durable session owner store required for reserved creation")
		}
		if _, err := sm.store.Get(ctx, sessionID); err == nil {
			return nil, fmt.Errorf("reserved session identity already persisted")
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("read reserved session owner: %w", err)
		}
	}
	// Resolve the launch directory here rather than leaving it empty for the
	// PTY layer to default. The directory is not just a spawn argument: it is
	// half of the key that locates an agent's transcript on disk, and a session
	// that never records it can never have its messages captured. Resolving
	// once means the spawned process and the persisted row cannot disagree.
	launchDir := strings.TrimSpace(workingDir)
	if launchDir == "" && remote == nil {
		launchDir = config.ResolveWorkingDir()
	}
	// A create-scoped pre-spawn hook runs here, with the session id now known
	// and BEFORE the PTY environment is assembled below, so a side effect it
	// records by session id (e.g. a minted human-owner delegation) is visible to
	// envForSession on the very next line. Local PTYs only: a remote session's
	// environment is owned by the node agent, not this builder. Best-effort — it
	// never fails or blocks the launch.
	if remote == nil {
		if hook, ok := preSpawnHookFromContext(ctx); ok {
			hook(sessionID)
		}
	}
	spec := pty.LaunchSpec{
		SessionID:     sessionID,
		Shell:         shell,
		Cols:          cols,
		Rows:          rows,
		WorkingDir:    launchDir,
		Env:           sm.envForSession(sessionID),
		TmuxMouseMode: tmuxMouseMode,
	}
	if build, _ := ctx.Value(localLaunchEnvironmentKey{}).(LocalLaunchEnvironment); remote == nil && build != nil {
		env := make(map[string]string, len(spec.Env)+1)
		maps.Copy(env, spec.Env)
		maps.Copy(env, build(sessionID))
		spec.Env = env
	}
	if remote != nil {
		spec.RemoteURL = remote.BaseURL
		spec.RemoteNodeID = remote.NodeID
		spec.RemoteOwnerToken = remote.OwnerToken
		spec.RemoteReauthToken = remote.ReauthToken
		spec.LaunchCommand = remote.LaunchCommand
		spec.ExecuteLaunchCommand = remote.ExecuteLaunchCommand
	}

	p, err := factory(spec)
	if err != nil {
		// Preserve the typed nodereach error through the session sentinel so
		// the Connect handler can distinguish a denied grant, an offline node,
		// and an actual local PTY failure.
		return nil, fmt.Errorf("%w: %w", ErrPTYSpawnFailed, err)
	}
	uploadRoot := sm.uploadDirFunc()

	// Resolve policy (read defaults under lock to avoid data race with settings handler)
	var sessionPolicy policy.Policy
	if pol != nil {
		sessionPolicy = *pol
	} else {
		sm.cfgMu.RLock()
		mode := sm.cfg.DefaultPolicyMode
		dur := sm.cfg.DefaultPolicyDuration
		sm.cfgMu.RUnlock()
		if mode != "" {
			sessionPolicy = policy.Policy{
				Mode:     policy.Mode(mode),
				Duration: dur,
			}
		} else {
			sessionPolicy = policy.Default()
		}
	}

	sess := &Session{
		ID:                      sessionID,
		Shell:                   shell,
		CreatedAt:               time.Now(),
		Cols:                    cols,
		Rows:                    rows,
		Backend:                 bid,
		pty:                     p,
		policy:                  sessionPolicy,
		uploadRoot:              uploadRoot,
		clients:                 make(map[chan []byte]*ClientInfo),
		inputQueue:              make(chan queuedInput, sm.cfg.InputQueueSize),
		inputStopCh:             make(chan struct{}),
		exitCh:                  make(chan struct{}),
		cleanupDone:             make(chan struct{}),
		emu:                     terminal.New(terminal.Options{Cols: int(cols), Rows: int(rows), ScrollbackLines: sm.cfg.TerminalScrollbackLines}),
		ptyReadBuffer:           sm.cfg.PTYReadBuffer,
		clientChannelBuffer:     sm.cfg.ClientChannelBuffer,
		coalesceNotifyThreshold: sm.cfg.CoalesceNotifyThreshold,
		reattachFunc:            sm.tmuxAttachFunc,
		sessionPrefix:           sm.tmuxSessionPrefix,
		metrics:                 sm.metrics,
	}
	sess.RefreshEchoState(true)
	sess.startInputWriter()

	sm.mu.Lock()
	sm.sessions[sess.ID] = sess
	sm.mu.Unlock()
	sm.attachActivity(sess)

	// Persist metadata if store is configured
	if sm.store != nil {
		detached := bid == backend.Persistent
		if err := sm.store.Save(ctx, sessionstore.Metadata{
			ID:                sess.ID,
			Backend:           bid,
			Shell:             shell,
			Cols:              cols,
			Rows:              rows,
			Policy:            sessionPolicy,
			Created:           sess.CreatedAt,
			Detached:          detached,
			CWD:               launchDir,
			CreateFingerprint: ownerIdentity.CreateFingerprint,
			Origin:            ownerIdentity.Origin, Owner: ownerIdentity.Owner, DisplayLabel: ownerIdentity.DisplayLabel,
		}); err != nil {
			// A live process without durable metadata cannot participate in
			// restart recovery and is not a successful session creation. Tear
			// down the process before returning the persistence failure so the
			// caller never receives an untracked pane.
			cleanupErr := sm.terminate(ctx, sess.ID, false)
			if cleanupErr != nil {
				return nil, fmt.Errorf("persist session metadata: %w (cleanup failed: %v)", err, cleanupErr)
			}
			return nil, fmt.Errorf("persist session metadata: %w", err)
		}
	}

	// Wire server-side ANSI responder before readLoop starts so the
	// ControlEvent channel is in place when the first query arrives.
	sess.startAnsiResponder()

	// Start the PTY output reader; it will close exitCh when the process exits.
	go sess.readLoop()

	if remote != nil && remote.ExecuteLaunchCommand && strings.TrimSpace(remote.LaunchCommand) != "" {
		if err := sess.SendInput(InputText(remote.LaunchCommand + "\n").WithSource("launch")); err != nil {
			log.Printf("remote session %s: execute launch command: %v", sess.ID, err)
		}
	}

	go sm.awaitProcessExit(sess)
	return sess, nil
}

func (sm *Manager) awaitProcessExit(sess *Session) {
	defer close(sess.cleanupDone)
	<-sess.Done()
	sm.mu.Lock()
	if current := sm.sessions[sess.ID]; current != nil && current != sess {
		sm.mu.Unlock()
		return
	}
	delete(sm.sessions, sess.ID)
	sm.mu.Unlock()
	if sm.recordProcessExit(sess.ID, sess.Backend) {
		cleanupSessionUploads(sess.uploadRoot, sess.ID)
	}
}

func cleanupSessionUploads(root, id string) {
	if root == "" || id == "." || !filepath.IsLocal(id) || filepath.Base(id) != id {
		return
	}
	if err := os.RemoveAll(filepath.Join(root, id)); err != nil {
		log.Printf("session %s: failed to clean up upload dir: %v", id, err)
	}
}

// Get returns a session by ID.
func (sm *Manager) Get(id string) (*Session, bool) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	sess, ok := sm.sessions[id]
	return sess, ok
}

// List returns all active sessions.
// [REQ:P0-003a] Session Persistence Store
func (sm *Manager) List() []*Session {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	result := make([]*Session, 0, len(sm.sessions))
	for _, s := range sm.sessions {
		result = append(result, s)
	}
	return result
}

// Delete terminates a session and cleans up resources.
func (sm *Manager) Delete(ctx context.Context, id string) error {
	return sm.terminate(ctx, id, false)
}

// Archive terminates a session while preserving its persisted metadata. The
// archive service owns the archived_at transition and all transcript state.
func (sm *Manager) Archive(ctx context.Context, id string) error {
	return sm.terminate(ctx, id, true)
}

func (sm *Manager) terminate(ctx context.Context, id string, preserveMetadata bool) error {
	_ = ctx
	_ = preserveMetadata
	sm.mu.Lock()
	sess, ok := sm.sessions[id]
	if !ok {
		sm.mu.Unlock()
		return fmt.Errorf("session %s not found", id)
	}
	delete(sm.sessions, id)
	sm.mu.Unlock()

	// Serialize intentional termination with the reader's attach handoff.
	// The old client may have exited while a replacement was being opened.
	sess.emuMu.Lock()
	sess.closing = true
	p := sess.currentPTY()
	sess.emuMu.Unlock()
	var cleanupErrs []error
	if err := p.Kill(); err != nil {
		cleanupErrs = append(cleanupErrs, fmt.Errorf("kill session process: %w", err))
	}
	sess.stopInputWriter()
	if err := p.Close(); err != nil {
		cleanupErrs = append(cleanupErrs, fmt.Errorf("close session process: %w", err))
	}
	// Persisted metadata is owned by the continuity/session service. Process
	// management reports termination facts but never infers permission to
	// destroy the conversation projection.
	// Clean up session upload directory
	uploadRoot := sess.uploadRoot
	if uploadRoot == "" {
		uploadRoot = sm.uploadDirFunc()
	}
	cleanupSessionUploads(uploadRoot, id)
	return errors.Join(cleanupErrs...)
}

// SetActivityFactory installs the builder for each session's activity
// detector and attaches one to every session already registered (sessions
// recovered at startup exist before the server that owns the factory).
func (sm *Manager) SetActivityFactory(factory func(*Session) *ActivityDetector) {
	sm.mu.Lock()
	sm.activityFactory = factory
	existing := make([]*Session, 0, len(sm.sessions))
	for _, sess := range sm.sessions {
		existing = append(existing, sess)
	}
	sm.mu.Unlock()
	for _, sess := range existing {
		sm.attachActivity(sess)
	}
}

// attachActivity gives a registered session its activity detector, once, and
// closes the detector when the session ends.
func (sm *Manager) attachActivity(sess *Session) {
	sm.mu.RLock()
	factory := sm.activityFactory
	sm.mu.RUnlock()
	if factory == nil || sess.activity.Load() != nil {
		return
	}
	d := factory(sess)
	if d == nil || !sess.activity.CompareAndSwap(nil, d) {
		return
	}
	go func() {
		<-sess.Done()
		d.Close()
	}()
}
