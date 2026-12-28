package browsertargets

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/vrooli/api-core/surfaceactivity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

const (
	claimTTL           = time.Minute
	checkpointInterval = 15 * time.Second
	// An operator may leave a tab paused at a handoff overnight. The browser
	// is retained independently of the driver's one-minute input lease.
	defaultWorkspaceIdle   = 12 * time.Hour
	incompleteTargetIdle   = 5 * time.Minute
	abandonedProfileGrace  = 5 * time.Minute
	idleCheckpointInterval = 90 * time.Second
	maintenanceTimeout     = 5 * time.Second
)

var (
	ErrNotFound         = errors.New("browser target not found")
	ErrOffline          = errors.New("browser target is offline")
	ErrClaimed          = errors.New("browser target already has a driver")
	ErrLease            = errors.New("browser target control lease is missing, expired or no longer current")
	ErrViewportChanged  = errors.New("browser target viewport changed before input could be applied")
	ErrHistoryExtension = errors.New("history_extension_outdated")
	ErrInputRejected    = errors.New("browser target refused this input")
	ErrPrivateContent   = errors.New("browser target requires a private step in Chrome")
	ErrInvalid          = errors.New("invalid browser target request")
	ErrCreateConflict   = errors.New("browser target request already used with a different session profile")
	ErrUnavailable      = errors.New("browser target provider is unavailable")
	targetWorkflow      = uuid.NewSHA1(uuid.NameSpaceURL, []byte("bas:browser-targets"))
)

type Target struct {
	ManagedExtensions  map[string]string `json:"managed_extensions,omitzero"`
	HostedUntil        *time.Time        `json:"-"`
	RestoreFailed      bool              `json:"restore_failed,omitempty"`
	Provider           string            `json:"provider"`
	ID                 uuid.UUID         `json:"id"`
	Name               string            `json:"name"`
	IsDefault          bool              `json:"is_default"`
	Availability       string            `json:"availability"`
	Driver             string            `json:"driver"`
	ControlID          string            `json:"control_id,omitempty"`
	AgentRunID         string            `json:"agent_run_id,omitempty"`
	ReturnToRunID      string            `json:"return_to_run_id,omitempty"`
	LeaseID            string            `json:"lease_id,omitempty"`
	LeaseExpires       *time.Time        `json:"lease_expires_at,omitempty"`
	URL                string            `json:"url,omitempty"`
	SessionProfileName string            `json:"session_profile_name,omitempty"`
}

type browser interface {
	ID() string
	OwnerIdentity() (string, string)
	InitialDriverPageID() string
	FirstPartyExtensions() map[string]string
	WorkspaceExtensionAction(context.Context, string, string, map[string]any) (json.RawMessage, error)
	ReusedOnAdmission() bool
	GetFrame(context.Context, string) (*driver.GetFrameResponse, error)
	GetNavigationState(context.Context, string) (*driver.NavigationStateResponse, error)
	GetStorageState(context.Context) (json.RawMessage, error)
	Navigate(context.Context, string, ...session.NavigateOption) (*driver.NavigateResponse, error)
	UpdateViewport(context.Context, int, int, string) (*driver.UpdateViewportResponse, error)
	ForwardInput(context.Context, []byte) (*driver.ForwardInputResponse, error)
	ReleaseInput(context.Context) error
	Close(context.Context) error
}

type lease struct {
	// Only agent commands wait here. A delayed reply can never block a frame,
	// human takeover, or a later assignment on the same browser.
	commands  chan struct{}
	activity  surfaceactivity.Feed
	token     string
	expires   time.Time
	releasing bool
	run       *RunBinding
}

type runtimeTarget struct {
	allocation     *allocation
	mu             sync.Mutex
	owner          string
	id             uuid.UUID
	browser        browser
	claim          *lease
	controlID      string
	returnTo       *RunBinding
	lastUse        time.Time
	lastCheckpoint time.Time
	currentURL     string
	urlObservedAt  time.Time
	restoreURL     string
	restoreFailed  bool
	inputUnready   bool
	agentTurn      *agentTurn
	ownerScope     *driver.WorkspaceScope
	scopeSequence  uint64
	historyCapture checkpointCaptureState
}

type Service struct {
	workspaceExtensions session.WorkspaceExtensions
	workspaceIdle       time.Duration
	repository          func(string) profiles.Repository
	start               func(context.Context, session.Spec) (browser, error)
	now                 func() time.Time
	log                 *logrus.Logger

	mu                     sync.Mutex
	targets                map[uuid.UUID]*runtimeTarget
	nativeAssignmentActive func(context.Context, RunBinding) (bool, error)

	agentBudgetPath string
	history         historyRepository

	historyCtx     context.Context
	cancelHistory  context.CancelFunc
	historyWorkers sync.WaitGroup
}

func workspaceIdleTimeout(raw string, log *logrus.Logger) time.Duration {
	if raw == "" {
		return defaultWorkspaceIdle
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < time.Minute || d > 24*time.Hour {
		if log != nil {
			log.Warn("DEVICE_CONTROL_BROWSER_IDLE_TIMEOUT must be between 1m and 24h. Using the default.")
		}
		return defaultWorkspaceIdle
	}
	return d
}

func New(root string, manager *session.Manager, log *logrus.Logger) *Service {
	return NewWithProfileRepositoryConfig(root, manager, log, profiles.FileRepositoryConfig{})
}

func NewWithProfileRepositoryConfig(root string, manager *session.Manager, log *logrus.Logger, config profiles.FileRepositoryConfig) *Service {
	index := manager.PrivateIndex()
	targetsRoot := filepath.Join(root, "managed-targets")
	repository := func(owner string) *profiles.FileRepository {
		return profiles.NewFileRepositoryWithConfig(filepath.Join(targetsRoot, owner), log, config)
	}
	historyCtx, cancelHistory := context.WithCancel(context.Background())
	return &Service{
		historyCtx: historyCtx, cancelHistory: cancelHistory,
		workspaceIdle: workspaceIdleTimeout(os.Getenv("DEVICE_CONTROL_BROWSER_IDLE_TIMEOUT"), log),
		repository: func(owner string) profiles.Repository {
			return repository(owner)
		},
		start: func(ctx context.Context, spec session.Spec) (browser, error) {
			return index.Create(ctx, spec)
		},
		now: time.Now, log: log, targets: make(map[uuid.UUID]*runtimeTarget),
		agentBudgetPath: filepath.Join(targetsRoot, "agent-grants.json"),
		history:         historyRepository{root: targetsRoot, profile: repository},
	}
}

// defaultID remains independent of most-recently used recording profiles.
func defaultID(owner string) uuid.UUID {
	return uuid.NewSHA1(targetWorkflow, []byte("default:"+owner))
}

func (s *Service) targetRuntime(owner string, id uuid.UUID) *runtimeTarget {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.targets[id]; current != nil {
		return current
	}
	state := &runtimeTarget{owner: owner, id: id, controlID: uuid.NewString()}
	s.targets[id] = state
	return state
}

func (s *Service) lookup(owner string, id uuid.UUID) *runtimeTarget {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.targets[id]
	if state != nil && state.owner == owner {
		return state
	}
	return nil
}

func (s *Service) describe(profile *profiles.SessionProfile, owner string) Target {
	id, _ := uuid.Parse(string(profile.ID))
	view := profileTarget(owner, id, profile)
	if state := s.lookup(owner, id); state != nil {
		state.mu.Lock()
		defer state.mu.Unlock()
		s.hostedCurrent(context.Background(), state)
		view = state.describe(view, s.now())
	}
	return view
}

func profileTarget(owner string, id uuid.UUID, profile *profiles.SessionProfile) Target {
	target := Target{Provider: providerOf(profile), ID: id, Name: profile.Name, IsDefault: id == defaultID(owner), Availability: "offline", Driver: "idle"}
	if profile.Source != nil {
		target.SessionProfileName = profile.Source.Name
	}
	return target
}

func (t *runtimeTarget) describe(view Target, now time.Time) Target {
	view.ManagedExtensions = nil
	view.Availability, view.Driver = "offline", "idle"
	if t.allocation != nil {
		until := t.allocation.until
		view.HostedUntil = &until
	}
	if t.browser != nil && t.restoreURL == "" && !t.inputUnready {
		view.Availability = "ready"
		view.URL = t.currentURL
		view.RestoreFailed = t.restoreFailed
		view.ControlID = t.controlID
		view.ManagedExtensions = t.browser.FirstPartyExtensions()
	}
	if t.claim != nil {
		if t.claim.run != nil {
			view.AgentRunID = t.claim.run.RunID.String()
		}
		switch {
		case !t.claim.active(now):
			view.Driver = "releasing"
		case t.claim.run != nil:
			view.Driver = "agent"
		default:
			view.Driver = "human"
			if t.returnTo != nil && now.Before(t.returnTo.ExpiresAt) {
				view.ReturnToRunID = t.returnTo.RunID.String()
			}
		}
	}
	return view
}

func (s *Service) List(owner string) ([]Target, error) {
	repo := s.repository(owner)
	list, err := repo.List()
	if err != nil {
		return nil, fmt.Errorf("list browser target profiles: %w", err)
	}
	result := make([]Target, 0, len(list))
	for i := range list {
		profile := &list[i]
		id, parseErr := uuid.Parse(string(profile.ID))
		if parseErr != nil {
			continue
		}
		view := s.describe(profile, owner)
		if s.disposableTarget(owner, id, view, profile) {
			if err := repo.Delete(profile.ID); err == nil {
				if s.history.root != "" {
					_ = os.RemoveAll(s.history.directory(owner, id))
				}
				if s.log != nil {
					s.log.WithField("target_id", id).Info("Removed abandoned untitled browser target")
				}
				continue
			}
		}
		result = append(result, view)
	}
	return result, nil
}

// Untitled browser targets are created by quick "new/fresh browser" actions.
// Once their browser has closed there is nothing worth showing in inventory or
// keeping on disk. Named profiles and the durable default profile are kept.
func untitledBrowserName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "browser", "new browser", "untitled browser":
		return true
	default:
		return false
	}
}

func (s *Service) disposableTarget(owner string, id uuid.UUID, view Target, profile *profiles.SessionProfile) bool {
	if id == defaultID(owner) || providerOf(profile) != managedProvider || view.Availability == "ready" {
		return false
	}
	if !untitledBrowserName(profile.Name) {
		return false
	}
	last := profile.CreatedAt
	if profile.UpdatedAt.After(last) {
		last = profile.UpdatedAt
	}
	if profile.LastUsedAt.After(last) {
		last = profile.LastUsedAt
	}
	if !last.IsZero() && s.now().Sub(last) < abandonedProfileGrace {
		return false
	}
	state := s.lookup(owner, id)
	if state == nil {
		return true
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.browser == nil && state.allocation == nil
}

func (s *Service) newProfile(repo profiles.Repository, id uuid.UUID, name, provider string, source *profiles.SessionProfile) (*profiles.SessionProfile, error) {
	now := s.now().UTC()
	profile := &profiles.SessionProfile{
		ID: profiles.ProfileID(id.String()), Name: name, Provider: provider, CreatedAt: now, UpdatedAt: now, LastUsedAt: now,
	}
	if source != nil {
		profile.Source = &profiles.ProfileSource{ID: source.ID, Name: source.Name}
		profile.StorageState = source.StorageState
		profile.BrowserProfile = source.BrowserProfile
		profile.OpenTabs = source.OpenTabs
	}
	if err := repo.Create(profile); err != nil {
		// The file repository serializes writers across instances. Only a
		// confirmed existing profile converts a concurrent create into success.
		if current, readErr := repo.Get(profile.ID); current != nil && readErr == nil {
			return current, nil
		}
		return nil, err
	}
	return profile, nil
}

func (s *Service) OpenDefault(ctx context.Context, owner string) (Target, error) {
	id := defaultID(owner)
	repo := s.repository(owner)
	profile, err := repo.Get(profiles.ProfileID(id.String()))
	if err != nil {
		return Target{}, err
	}
	if profile == nil {
		profile, err = s.newProfile(repo, id, "Default browser", managedProvider, nil)
		if err != nil {
			return Target{}, err
		}
	}
	return s.open(ctx, owner, profile)
}

func (s *Service) Open(ctx context.Context, owner string, id uuid.UUID) (Target, error) {
	profile, err := s.repository(owner).Get(profiles.ProfileID(id.String()))
	if err != nil {
		return Target{}, err
	}
	if profile == nil {
		return Target{}, ErrNotFound
	}
	return s.open(ctx, owner, profile)
}

// SetWorkspaceExtensions binds the artifact owner once at runtime assembly.
func (s *Service) SetWorkspaceExtensions(owner session.WorkspaceExtensions) {
	s.workspaceExtensions = owner
}

func (s *Service) open(ctx context.Context, owner string, profile *profiles.SessionProfile) (Target, error) {
	id, err := uuid.Parse(string(profile.ID))
	if err != nil {
		return Target{}, ErrNotFound
	}
	state := s.targetRuntime(owner, id)
	if state.owner != owner {
		return Target{}, ErrNotFound
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if !s.hostedCurrent(ctx, state) {
		return Target{}, ErrOffline
	}
	if state.browser != nil && state.restoreURL == "" && !state.inputUnready {
		if _, err := state.readNavigation(ctx); err == nil {
			state.lastUse = s.now()
			return state.describe(profileTarget(owner, id, profile), s.now()), nil
		} else if !errors.Is(err, ErrOffline) {
			return Target{}, err
		}
	}
	if state.browser == nil {
		// Reload after taking the target lock. A successful checkpoint may have
		// advanced the saved state while this Open waited.
		profile, err = s.repository(owner).Get(profile.ID)
		if err != nil {
			return Target{}, err
		}
		if profile == nil {
			return Target{}, ErrNotFound
		}
		// A hosted target is one bounded allocation. Reopening an existing
		// target must never purchase a second session or change its provider.
		if providerOf(profile) != managedProvider {
			return Target{}, ErrOffline
		}
		runtime, err := s.start(ctx, session.Spec{
			WorkspaceExtensions: s.workspaceExtensions,
			ExecutionID:         uuid.NewSHA1(id, []byte("managed-browser-runtime")),
			WorkflowID:          targetWorkflow, Mode: session.ModeHybrid,
			ReuseMode: "fresh", BrowserBackend: managedProvider,
			StorageState: profile.StorageState, BrowserProfile: profile.BrowserProfile,
			Labels: map[string]string{"purpose": "managed-browser-target"},
		})
		if err != nil {
			return Target{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		state.browser = runtime
		if runtime.ReusedOnAdmission() {
			// The driver survived an API restart. Clear state held by the previous
			// control lease before making the surviving context available again.
			state.inputUnready = true
		} else if tabs := profile.OpenTabs; len(tabs) > 0 && validWebURL(tabs[0].URL) {
			state.restoreURL = tabs[0].URL
		}
	}
	state.lastUse = s.now()
	if state.inputUnready {
		if scoped, ok := state.browser.(scopedBrowser); ok {
			if err := state.updateAgentScope(ctx, scoped, nil); err != nil {
				return Target{}, err
			}
			state.ownerScope = nil
		}
		if err := state.browser.ReleaseInput(ctx); err != nil {
			return Target{}, state.providerError(ctx, err)
		}
		state.inputUnready = false
	}
	// A saved page can disappear while its browser is offline. Bound the
	// restore attempt and verify the live page independently. A failed
	// restore never makes a missing driver or unbound page available.
	if state.restoreURL != "" {
		if err := state.clearOwnerScope(ctx); err != nil {
			return Target{}, err
		}
		err := state.navigate(ctx, state.restoreURL, session.WithNavigateTimeout(5000))
		if err != nil && (state.browser == nil || state.browser.InitialDriverPageID() == "" || ctx.Err() != nil) {
			return Target{}, err
		}
		state.restoreFailed = err != nil
	}
	if _, err := state.readNavigation(ctx); err != nil {
		return Target{}, err
	}
	state.restoreURL = ""
	return state.describe(profileTarget(owner, id, profile), s.now()), nil
}

func (t *runtimeTarget) readNavigation(ctx context.Context) (*driver.NavigationStateResponse, error) {
	result, err := t.browser.GetNavigationState(ctx, t.browser.InitialDriverPageID())
	if err != nil {
		return nil, t.providerError(ctx, err)
	}
	if result == nil || result.SessionID != t.browser.ID() {
		return nil, ErrUnavailable
	}
	t.observeURL(result.URL, time.Now())
	return result, nil
}

func (t *runtimeTarget) providerError(ctx context.Context, err error) error {
	var failure *driver.Error
	if errors.As(err, &failure) && failure.Status == http.StatusNotFound {
		// This exact driver lease is gone. Its terminal path also clears the
		// private session index and cannot close a replacement lease.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), maintenanceTimeout)
		defer cancel()
		if closeErr := t.closeBrowser(cleanupCtx); closeErr != nil {
			return fmt.Errorf("%w: %w", ErrUnavailable, errors.Join(err, closeErr))
		}
		return ErrOffline
	}
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}

func (t *runtimeTarget) clearBrowser() {
	if t.claim != nil {
		t.claim.activity.Reset()
	}
	t.browser = nil
	t.lastCheckpoint = time.Time{}
	t.agentTurn = nil
	t.ownerScope = nil
	t.claim = nil
	t.controlID = uuid.NewString()
	t.returnTo = nil
	t.currentURL = ""
	t.urlObservedAt = time.Time{}
	t.restoreURL = ""
	t.restoreFailed = false
	t.inputUnready = false
}

func (s *Service) withReady(ctx context.Context, owner string, id uuid.UUID, operation func(*runtimeTarget) error) error {
	state := s.lookup(owner, id)
	if state == nil {
		return ErrOffline
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if state.browser == nil || state.restoreURL != "" || state.inputUnready || !s.hostedCurrent(ctx, state) {
		return ErrOffline
	}
	return operation(state)
}

func (s *Service) Claim(ctx context.Context, owner string, id uuid.UUID, token string) (Target, error) {
	return s.changeControl(ctx, owner, id, true, func(state *runtimeTarget) error {
		now := s.now()
		if state.claim != nil {
			if !state.claim.active(now) {
				if err := state.release(ctx); err != nil {
					return err
				}
			} else if !state.claim.matches(token) {
				return ErrClaimed
			}
		}
		if state.claim == nil {
			if token != "" {
				return ErrLease
			}
			state.assignHuman(now, nil)
		}
		state.claim.expires = now.Add(claimTTL)
		state.lastUse = now
		return nil
	})
}

func (l *lease) matches(token string) bool {
	return l != nil && l.run == nil && token != "" && subtle.ConstantTimeCompare([]byte(l.token), []byte(token)) == 1
}

func (l *lease) active(now time.Time) bool {
	return l != nil && !l.releasing && now.Before(l.expires)
}

func (s *Service) Release(ctx context.Context, owner string, id uuid.UUID, token string) error {
	return s.withReady(ctx, owner, id, func(state *runtimeTarget) error {
		if !state.claim.matches(token) {
			return ErrLease
		}
		if err := state.release(ctx); err != nil {
			return err
		}
		// A profile copied immediately after release should start from the
		// last human turn. The periodic owner checkpoint retries failed saves.
		saveCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer cancel()
		if err := s.checkpoint(saveCtx, state); err != nil {
			s.log.WithField("target_id", id).Warn("Browser profile checkpoint on release failed")
		}
		return nil
	})
}

func (t *runtimeTarget) release(ctx context.Context) error {
	// Fence input immediately even if clearing held buttons fails or the
	// requester disconnects. A subsequent release or maintainer retries cleanup.
	t.claim.releasing = true
	t.claim.activity.Reset()
	if t.agentTurn != nil {
		browser, ok := t.browser.(scopedBrowser)
		if !ok {
			return ErrUnavailable
		}
		// The provider fences further input and confirms settlement of any
		// dispatched action before the human can receive a lease.
		if err := t.updateAgentScope(ctx, browser, nil); err != nil {
			return err
		}
		t.ownerScope = nil
		t.agentTurn = nil
	}
	if err := t.browser.ReleaseInput(ctx); err != nil {
		return t.providerError(ctx, err)
	}
	t.claim = nil
	t.controlID = uuid.NewString()
	t.returnTo = nil
	return nil
}

// Remove retires an idle managed browser target: it closes the live browser,
// deletes the persisted profile and drops retained history. A claimed target is
// refused so an ephemeral benchmark session can never steal an operator's
// browser. It is an internal lifecycle hook; the HTTP workspace contract keeps
// target deletion out of the owner-facing surface.
func (s *Service) Remove(ctx context.Context, owner string, id uuid.UUID) error {
	if id == uuid.Nil || strings.TrimSpace(owner) == "" {
		return ErrInvalid
	}
	state := s.lookup(owner, id)
	if state != nil {
		state.mu.Lock()
		defer state.mu.Unlock()
		if state.claim != nil {
			return ErrClaimed
		}
		if err := state.closeBrowser(ctx); err != nil {
			return err
		}
	}
	repo := s.repository(owner)
	profile, err := repo.Get(profiles.ProfileID(id.String()))
	if err != nil {
		return err
	}
	if profile == nil && state == nil {
		return ErrNotFound
	}
	if profile != nil {
		if err := repo.Delete(profile.ID); err != nil {
			return err
		}
	}
	s.mu.Lock()
	if current := s.targets[id]; current == state {
		delete(s.targets, id)
	}
	s.mu.Unlock()
	if s.history.root != "" {
		_ = os.RemoveAll(s.history.directory(owner, id))
	}
	return nil
}

func (s *Service) withControl(ctx context.Context, owner string, id uuid.UUID, token string, operation func(*runtimeTarget) error) error {
	return s.withReady(ctx, owner, id, func(state *runtimeTarget) error {
		now := s.now()
		if !state.claim.matches(token) || !state.claim.active(now) {
			return ErrLease
		}
		state.lastUse = now
		return operation(state)
	})
}

// HumanTurn validates a recording boundary without extending or admitting a lease.
func (s *Service) HumanTurn(ctx context.Context, owner string, id uuid.UUID, token string) (string, time.Time, error) {
	var epoch string
	var expires time.Time
	err := s.withControl(ctx, owner, id, token, func(state *runtimeTarget) error {
		epoch, expires = state.controlID, state.claim.expires
		return nil
	})
	return epoch, expires, err
}

func (s *Service) Input(ctx context.Context, owner string, id uuid.UUID, token string, event InputEvent) (*driver.ForwardInputResponse, error) {
	if !event.valid() {
		return nil, ErrInvalid
	}
	body, marshalErr := json.Marshal(event)
	if marshalErr != nil {
		return nil, ErrInvalid
	}
	var receipt *driver.ForwardInputResponse
	err := s.withControl(ctx, owner, id, token, func(state *runtimeTarget) error {
		var err error
		receipt, err = state.browser.ForwardInput(ctx, body)
		if receipt != nil && !event.RecordingHint {
			receipt = receipt.Public()
		}
		if driver.IsInputViewportChanged(err) {
			return ErrViewportChanged
		}
		if err != nil {
			return state.providerError(ctx, err)
		}
		return nil
	})
	return receipt, err
}

func (s *Service) Navigate(ctx context.Context, owner string, id uuid.UUID, token, address string) (string, error) {
	address = strings.TrimSpace(address)
	if !validWebURL(address) {
		return "", ErrInvalid
	}
	var current string
	err := s.withControl(ctx, owner, id, token, func(state *runtimeTarget) error {
		if err := state.clearOwnerScope(ctx); err != nil {
			return err
		}
		if err := state.navigate(ctx, address); err != nil {
			return err
		}
		current = state.currentURL
		return nil
	})
	return current, err
}

func (t *runtimeTarget) navigate(ctx context.Context, address string, options ...session.NavigateOption) error {
	page := t.browser.InitialDriverPageID()
	if page == "" {
		return ErrUnavailable
	}
	options = append(options, session.WithExpectedPage(page), session.WithWaitUntil(interactiveDocument))
	result, err := t.browser.Navigate(ctx, address, options...)
	if err != nil {
		return t.providerError(ctx, err)
	}
	if result == nil || result.SessionID != t.browser.ID() || result.DriverPageID != page {
		return ErrUnavailable
	}
	t.restoreFailed = false
	t.observeURL(result.URL, time.Now())
	return nil
}

type ViewportSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

const viewportMaxSide = 4096

func (size ViewportSize) valid() bool {
	const maxPixels = 4096 * 2160
	return size.Width > 0 && size.Width <= viewportMaxSide && size.Height > 0 && size.Height <= viewportMaxSide &&
		size.Width*size.Height <= maxPixels
}

func (s *Service) UpdateViewport(ctx context.Context, owner string, id uuid.UUID, token string, requested ViewportSize) (ViewportSize, error) {
	if !requested.valid() {
		return ViewportSize{}, ErrInvalid
	}
	var actual ViewportSize
	err := s.withControl(ctx, owner, id, token, func(state *runtimeTarget) error {
		var err error
		actual, err = state.updateViewport(ctx, requested)
		return err
	})
	return actual, err
}

func (t *runtimeTarget) updateViewport(ctx context.Context, requested ViewportSize) (ViewportSize, error) {
	// Drain held input before changing coordinates on the bound page.
	pageID := t.browser.InitialDriverPageID()
	if pageID == "" {
		return ViewportSize{}, ErrUnavailable
	}
	if err := t.browser.ReleaseInput(ctx); err != nil {
		return ViewportSize{}, t.providerError(ctx, err)
	}
	receipt, err := t.browser.UpdateViewport(ctx, requested.Width, requested.Height, pageID)
	if err != nil {
		return ViewportSize{}, t.providerError(ctx, err)
	}
	if receipt == nil || receipt.SessionID != t.browser.ID() || receipt.DriverPageID != pageID {
		return ViewportSize{}, ErrUnavailable
	}
	applied := ViewportSize{Width: receipt.Width, Height: receipt.Height}
	if !applied.valid() {
		return ViewportSize{}, ErrUnavailable
	}
	return applied, nil
}

func validWebURL(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && parsed.Hostname() != "" && parsed.User == nil && (parsed.Scheme == "https" || parsed.Scheme == "http")
}

func (s *Service) Frame(ctx context.Context, owner string, id uuid.UUID) (*driver.GetFrameResponse, error) {
	var observed browser
	var observedURL string
	if err := s.withReady(ctx, owner, id, func(state *runtimeTarget) error {
		observed = state.browser
		observedURL = state.currentURL
		return nil
	}); err != nil {
		return nil, err
	}
	// Screenshot capture can take several compositor ticks. Input and claim
	// transitions should wait only for the provider's own command ordering.
	result, captureErr := observed.GetFrame(ctx, "")
	err := s.withReady(ctx, owner, id, func(state *runtimeTarget) error {
		if state.browser != observed {
			return ErrOffline
		}
		if captureErr != nil {
			return state.providerError(ctx, captureErr)
		}
		execution, leaseID := observed.OwnerIdentity()
		if result == nil || result.Source == nil || result.Source.SessionID != observed.ID() ||
			result.Source.ExecutionID != execution || result.Source.LeaseID != leaseID ||
			result.Source.PageID != observed.InitialDriverPageID() || result.Mime != "image/jpeg" {
			return fmt.Errorf("%w: frame source did not match the target", ErrUnavailable)
		}
		if state.currentURL != observedURL && state.currentURL != result.PageURL {
			return ErrUnavailable
		}
		state.lastUse = s.now()
		state.observeURL(result.PageURL, time.Now())
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (t *runtimeTarget) observeURL(address string, observedAt time.Time) {
	if observedAt.Before(t.urlObservedAt) {
		return
	}
	t.currentURL = address
	t.urlObservedAt = observedAt
}

func (s *Service) checkpoint(ctx context.Context, state *runtimeTarget) error {
	if state.allocation != nil {
		return nil
	}
	nav, err := state.readNavigation(ctx)
	if err != nil {
		return err
	}
	storage, err := state.browser.GetStorageState(ctx)
	if err != nil {
		return state.providerError(ctx, err)
	}
	if !json.Valid(storage) {
		return errors.New("invalid browser storage snapshot")
	}
	repo := s.repository(state.owner)
	_, err = repo.Update(profiles.ProfileID(state.id.String()), func(profile *profiles.SessionProfile) error {
		tabs := []profiles.TabState{{URL: nav.URL, Title: nav.Title, IsActive: true}}
		// Preserve the last real tab instead of checkpointing Chromium's
		// internal error page. A later successful navigation replaces it.
		if state.restoreFailed {
			tabs = profile.OpenTabs
		}
		if (state.restoreFailed || len(profile.OpenTabs) == 1 && profile.OpenTabs[0] == tabs[0]) && bytes.Equal(profile.StorageState, storage) {
			return errUnchanged
		}
		profile.StorageState = storage
		profile.OpenTabs = tabs
		profile.UpdatedAt = s.now().UTC()
		profile.LastUsedAt = profile.UpdatedAt
		return nil
	})
	if errors.Is(err, errUnchanged) {
		return nil
	}
	return err
}

var errUnchanged = errors.New("browser target checkpoint unchanged")

func (s *Service) Run(ctx context.Context) {
	defer s.stopHistory()
	ticker := time.NewTicker(checkpointInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.maintain(ctx, false)
		}
	}
}

// Flush runs after ingress and periodic maintenance stop. Private targets
// are absent from the workflow session manager, so this owner must retire
// their browser resources after the last successful checkpoint.
func (s *Service) Flush(ctx context.Context) {
	s.stopHistory()
	s.maintain(ctx, true)
}

func (s *Service) maintain(ctx context.Context, flush bool) {
	s.mu.Lock()
	targets := make([]*runtimeTarget, 0, len(s.targets))
	for _, state := range s.targets {
		targets = append(targets, state)
	}
	s.mu.Unlock()
	for _, state := range targets {
		if ctx.Err() != nil {
			return
		}
		if !flush {
			s.checkAgentTurn(ctx, state, "")
		}
		if !state.mu.TryLock() {
			continue
		}
		operation, cancel := context.WithTimeout(ctx, maintenanceTimeout)
		err := s.maintainTarget(operation, state, flush)
		cancel()
		state.mu.Unlock()
		if err != nil && !errors.Is(err, ErrOffline) {
			s.log.WithField("target_id", state.id).Warn("Browser target checkpoint or input cleanup failed")
		}
	}
}

func (s *Service) maintainTarget(ctx context.Context, state *runtimeTarget, flush bool) error {
	if state.allocation != nil {
		if flush {
			return state.closeBrowser(ctx)
		}
		if !s.hostedCurrent(ctx, state) {
			return nil
		}
	}
	if state.browser == nil {
		return nil
	}
	if state.restoreURL != "" || state.inputUnready {
		if flush || s.now().Sub(state.lastUse) >= incompleteTargetIdle {
			return state.closeBrowser(ctx)
		}
		return nil
	}
	now := s.now()
	if state.claim != nil && (flush || !state.claim.active(now) || (state.agentTurn == nil && s.nativeAssignmentRevoked(ctx, state.claim.run))) {
		if err := state.release(ctx); err != nil {
			return err
		}
	}
	if state.returnTo != nil && (!now.Before(state.returnTo.ExpiresAt) || s.nativeAssignmentRevoked(ctx, state.returnTo)) {
		state.returnTo = nil
	}
	ttl := s.workspaceIdle
	if ttl == 0 {
		ttl = defaultWorkspaceIdle
	}
	expired := state.claim == nil && now.Sub(state.lastUse) >= ttl
	// Periodic snapshots touch the authenticated driver lease, preserving the
	// live page without manufacturing human input or extending its idle budget.
	// Avoid repeatedly copying IndexedDB for an unattended, unchanged page.
	if !flush && !expired && state.claim == nil && now.Sub(state.lastCheckpoint) < idleCheckpointInterval {
		return nil
	}
	if err := s.checkpoint(ctx, state); err != nil {
		return err
	}
	state.lastCheckpoint = now
	if state.claim == nil && (flush || expired) {
		return state.closeBrowser(ctx)
	}
	return nil
}
