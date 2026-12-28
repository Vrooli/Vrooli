package control

import (
	"context"
	"database/sql"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidartifact"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/audit"
	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/skills"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/usbonboarding"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/browsertarget"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type routedDB interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type Service struct {
	registry    *strategyregistry.Registry
	db          routedDB
	fileRoots   *filerouting.RoutedRoots
	attached    AttachedReader
	fleet       FleetReader
	dispatch    FleetDispatch
	leases      BridgeDeviceLeases
	artifacts   BridgeArtifacts
	mediaStream RemoteMediaStream
	hostNodeID  string
	hostOS      substrate.HostOS
	// usbInspect probes the host USB bus for the adb-server recovery heuristic.
	// It defaults to usbonboarding.Inspect; a test substitutes it so recovery
	// can be exercised without a real device.
	usbInspect func(substrate.HostOS) usbonboarding.Inspection
	mu         sync.Mutex
	// remoteSurface caches a node's read-only device description briefly so
	// repeated workspace inventory polls do not create a Bridge run each time.
	remoteSurfaceMu    sync.Mutex
	remoteSurfaceCache map[string]remoteSurfaceCacheEntry
	// routedMediaSessions owns persistent node-side live-media capture sessions
	// opened by a remote control plane under a Bridge-confirmed observation
	// lease (D-072). The node captures continuously between bounded pulls.
	routedMediaMu       sync.Mutex
	routedMediaSessions map[string]*routedMediaSession
	// routedGuests owns persistent node-side isolated Android guests opened by
	// a remote control plane under a Bridge-confirmed reach (D-073). Each guest
	// adapter is registered as an exact per-device strategy override so the
	// node's normal description, state, flow and media lanes serve it.
	deviceStrategyMu    sync.RWMutex
	deviceStrategies    map[string]strategy.Strategy
	routedGuestMu       sync.Mutex
	routedGuests        map[string]*routedGuestSession
	routedGuestByDevice map[string]string
	routedGuestBoot     func(context.Context, string) (*IsolatedAndroid, error)
	// remoteGuestPollInterval bounds how often the control plane checks that a
	// synthetic remote guest is still alive on its host node (D-074). Zero uses
	// the default; focused tests may shorten it.
	remoteGuestPollInterval time.Duration
	// remoteGuests tracks synthetic control-plane routed-guest sessions that are
	// currently active on this service instance. Persisted metadata rehydrates
	// them after a control-plane restart (D-078).
	remoteGuestMu sync.Mutex
	remoteGuests  map[string]struct{}
	// guestPlacementOverride lets focused tests pin the placement verdict
	// without depending on the host hypervisor or a live fleet.
	guestPlacementOverride func(context.Context) substrate.Verdict
	// Inventory and identity mutations remain ordered while probes run unlocked.
	inventoryGate     chan struct{}
	inventoryGateOnce sync.Once
	targetDiscovery   deviceTargetDiscovery
	locks             lockDebts
	desktopViewer     atomic.Pointer[DesktopViewer]
	// Lease admission and cancellation must not wait for transport inventory.
	sessionMu              sync.Mutex
	sessions               map[string]Session
	targetTokens           map[string]string
	journal                audit.Journal
	agents                 map[string]AgentRun
	devices                *devicedomain.Store
	webViewAttachments     map[string]ownedWebViewAttachment
	webViewAttachLocks     map[string]*sync.Mutex
	webViewBrokerDir       string
	webViews               *engine.AndroidWebViewEngine
	isolatedAndroid        bool
	webViewBrokerDirSync   func(string) error
	activeCancels          map[string]context.CancelFunc
	sessionDrains          map[string]chan struct{}
	deviceTargetTurns      map[string]*deviceTargetTurn
	androidEmulatorBoots   androidEmulatorBootOperations
	workspacePrepareOwners map[string]string
	deviceHistoryJobs      deviceHistoryJobs
	transportStrategies    map[string]strategy.Strategy
	leaseEffectAdapters    map[string]leasedEffectAdapter
	transportStates        map[string]transportState

	anchors                 *internalflows.AnchorStore
	skillCatalog            skills.Catalog
	remoteStepHookBaseURL   func(context.Context) (string, error)
	runs                    map[string]RunResult
	flowRuns                map[string]Flow
	runDevices              map[string]string
	library                 internalflows.Library
	desktopRuns             internalflows.DesktopRuns
	retainedRuns            internalflows.RetainedRuns
	externalRecordings      map[string]externalRecording
	auth                    *authdomain.Store
	stateEvents             *strategy.EventBus
	observedStates          map[string]any
	observerCancels         map[string]*observerJob
	observerAdmissionClosed bool
	actuationCauses         map[string]actuationCause
	auditAliases            map[string]map[string]struct{}
	agentPlanner            internalflows.AgentPlanner
	routeSink               routecapture.Sink
	agentObservationPolicy  internalflows.AgentObservationPolicy
	localCDPDiscovery       func() (string, bool)
	visualInferenceRunner   internalflows.InferenceRunner
	browserTargets          browsertarget.TargetService
	desktopAgentAuthorizer  func(context.Context, DeviceTargetRunBinding) error
	semanticOptions         *internalflows.SemanticOptionController
	apkInspector            androidartifact.APKInspector
	androidArtifactResolver interface {
		Resolve(context.Context, string, string, string) (androidartifact.StagedAPK, error)
	}
	inventoryTimeout   time.Duration
	reconnects         *reconnectGate
	adbServer          *adbServerGate
	wirelessHeal       *reconnectGate
	pendingPairings    map[string]pendingPairing
	bridgeInventoryErr string
	maxVolumePercent   int

	// Interactive agent sessions own goal/context, selected observation
	// modalities, steering notes and an audited action history across calls.
	agentSessionMu sync.Mutex
	agentSessions  map[string]*agentSessionRecord
}

type leasedEffectAdapter struct {
	deviceID string
	key      string
	adapter  strategy.Strategy
	timer    *time.Timer
}

// SetHostNodeID supplies the local host identity resolved by the application
// composition root before inventory begins.
func (s *Service) SetHostNodeID(id string) {
	s.mu.Lock()
	s.hostNodeID = strings.TrimSpace(id)
	s.mu.Unlock()
}

// SetHostOS supplies the local host operating system. It is one machine fact
// (substrate.HostOS) resolved once by the composition root; the onboarding USB
// inspector selects its platform command from it. An empty value falls back to
// this machine's OS so a directly constructed Service still behaves.
func (s *Service) SetHostOS(host substrate.HostOS) {
	s.mu.Lock()
	s.hostOS = host
	s.mu.Unlock()
}

// localHostOS is the resolved host operating system, defaulting to this
// machine's OS when the composition root has not supplied one.
func (s *Service) localHostOS() substrate.HostOS {
	if s != nil && s.hostOS != "" {
		return s.hostOS
	}
	return substrate.HostOSFromGOOS(runtime.GOOS)
}

// usbInspection probes the host USB bus, defaulting to the real inspector. A
// test substitutes usbInspect to exercise recovery without a device.
func (s *Service) usbInspection() usbonboarding.Inspection {
	inspect := usbonboarding.Inspect
	if s != nil && s.usbInspect != nil {
		inspect = s.usbInspect
	}
	return inspect(s.localHostOS())
}

// lockInventory serializes inventory mutations while allowing canceled callers
// to leave the queue promptly. A plain Mutex.Lock cannot honor the bounded
// contexts used by state recovery and request handlers.
func (s *Service) lockInventory(ctx context.Context) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.inventoryGateOnce.Do(func() { s.inventoryGate = make(chan struct{}, 1) })
	select {
	case s.inventoryGate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-s.inventoryGate
			return nil, err
		}
		return func() { <-s.inventoryGate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type externalRecording struct {
	DeviceID   string
	LeaseID    string
	Actor      string
	Transport  string
	StrategyID string
	Recorder   strategy.SessionRecorder
	Handle     strategy.RecordingHandle
	State      closeState
	Recovered  *ExternalRecordingResult
}

type pendingPairing struct {
	owner     string
	timer     *time.Timer
	deviceID  string
	session   strategy.PairingSession
	expiresAt time.Time
	close     closeState
}

func New(registry *strategyregistry.Registry) *Service {
	return newService(registry, internalflows.NewAnchorStore())
}

// SetVisualInferenceRunner supplies the owner-approved Gateway route used by
// semantic-target's screenshot fallback. Image inference remains local-only
// inside the resolver unless a separate caller-authorized route is added.
func (s *Service) SetVisualInferenceRunner(runner internalflows.InferenceRunner) {
	s.mu.Lock()
	s.visualInferenceRunner = runner
	s.mu.Unlock()
}

func newService(registry *strategyregistry.Registry, anchors *internalflows.AnchorStore) *Service {
	authStore, _ := authdomain.NewStore(nil, nil)
	return &Service{
		registry:            registry,
		sessions:            map[string]Session{},
		agents:              map[string]AgentRun{},
		devices:             devicedomain.NewStore(),
		webViewAttachments:  map[string]ownedWebViewAttachment{},
		webViewAttachLocks:  map[string]*sync.Mutex{},
		activeCancels:       map[string]context.CancelFunc{},
		observerCancels:     map[string]*observerJob{},
		actuationCauses:     map[string]actuationCause{},
		auditAliases:        map[string]map[string]struct{}{},
		transportStrategies: map[string]strategy.Strategy{},
		deviceStrategies:    map[string]strategy.Strategy{},
		routedGuests:        map[string]*routedGuestSession{},
		routedGuestByDevice: map[string]string{},
		remoteGuests:        map[string]struct{}{},
		leaseEffectAdapters: map[string]leasedEffectAdapter{},
		transportStates:     map[string]transportState{},

		anchors:            anchors,
		skillCatalog:       skills.DefaultCatalog(),
		runs:               map[string]RunResult{},
		flowRuns:           map[string]Flow{},
		runDevices:         map[string]string{},
		externalRecordings: map[string]externalRecording{},
		auth:               authStore,
		stateEvents:        strategy.NewEventBus(),
		observedStates:     map[string]any{},
		inventoryTimeout:   defaultInventoryTimeout,
		reconnects:         &reconnectGate{},
		adbServer:          &adbServerGate{},
		wirelessHeal:       &reconnectGate{},
		pendingPairings:    map[string]pendingPairing{},
		maxVolumePercent:   DefaultMaxVolumePercent,
		hostOS:             substrate.HostOSFromGOOS(runtime.GOOS),
		usbInspect:         usbonboarding.Inspect,
	}
}

func NewWithAttached(registry *strategyregistry.Registry, reader AttachedReader) *Service {
	s := New(registry)
	s.attached = reader
	return s
}

func (s *Service) SetAgentPlanner(planner internalflows.AgentPlanner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.agentPlanner = planner
}

func (s *Service) SetAgentObservationPolicy(policy internalflows.AgentObservationPolicy) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.agentObservationPolicy = policy
}

func (s *Service) SetSemanticOptionController(controller *internalflows.SemanticOptionController) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.semanticOptions = controller
}

// SetAndroidArtifactResolver wires the producer-owned immutable artifact
// boundary before device installation requests are admitted.
func (s *Service) SetAndroidArtifactResolver(resolver interface {
	Resolve(context.Context, string, string, string) (androidartifact.StagedAPK, error)
}) {
	s.mu.Lock()
	s.androidArtifactResolver = resolver
	s.mu.Unlock()
}

// NewWithDB keeps the in-memory registry fast while making operator state
// durable. The API already owns the SQLite connection; passing it here avoids
// a second connection and keeps test-mode routing under api-core's control.
func NewWithDB(registry *strategyregistry.Registry, db routedDB, roots ...*filerouting.RoutedRoots) (*Service, error) {
	s := newService(registry, nil)
	s.db = db
	s.journal = audit.New(db)
	if len(roots) > 0 {
		s.fileRoots = roots[0]
	}
	if db == nil {
		s.anchors = internalflows.NewAnchorStore()
		return s, nil
	}
	if err := PrepareDatabase(context.Background(), db); err != nil {
		return nil, err
	}
	var err error
	s.anchors, err = internalflows.NewAnchorStoreWithDB(db)
	if err != nil {
		return nil, err
	}
	s.library = internalflows.NewSQLiteLibrary(db)
	s.desktopRuns = internalflows.NewSQLiteDesktopRuns(db)
	s.retainedRuns = internalflows.NewSQLiteRetainedRuns(db)
	authStore, err := authdomain.NewStore(db, nil)
	if err != nil {
		return nil, err
	}
	s.auth = authStore
	for _, adapter := range s.registry.Strategies() {
		if configurable, ok := adapter.(interface {
			SetPairingCredentialStore(strategy.PairingCertificateStore)
		}); ok {
			configurable.SetPairingCredentialStore(authStore)
		}
	}
	if err := s.loadSessions(); err != nil {
		return nil, err
	}
	if err := s.loadTransportStates(); err != nil {
		return nil, err
	}
	if err := s.loadIdentityClaims(); err != nil {
		return nil, err
	}
	if err := s.loadIdentityMerges(); err != nil {
		return nil, err
	}
	s.restoreTransportStrategies()
	if err := s.loadWebViewAttachments(); err != nil {
		return nil, err
	}
	if err := s.restoreAgentSessions(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) Anchors() *internalflows.AnchorStore { return s.anchors }

func NewWithDBAndAttached(registry *strategyregistry.Registry, db routedDB, reader AttachedReader, roots ...*filerouting.RoutedRoots) (*Service, error) {
	return NewWithDBAndAttachedAndFleet(registry, db, reader, nil, roots...)
}

// NewWithDBAndAttachedAndFleet assembles the service with both the Bridge
// attached-device reader (device reach) and the fleet reader (placement
// inventory across trusted nodes).
func NewWithDBAndAttachedAndFleet(registry *strategyregistry.Registry, db routedDB, reader AttachedReader, fleet FleetReader, roots ...*filerouting.RoutedRoots) (*Service, error) {
	s, err := NewWithDB(registry, db, roots...)
	if err != nil {
		return nil, err
	}
	s.attached = reader
	s.fleet = fleet
	return s, nil
}

// SetFleetDispatch wires the Bridge dispatch client used to run a typed device
// verb on a trusted node. It is optional: without it, only local execution
// exists and a remote request is refused rather than silently run locally.
func (s *Service) SetFleetDispatch(dispatch FleetDispatch) { s.dispatch = dispatch }

// SetBridgeDeviceLeases wires the Bridge client that records the short-lived
// reach record a device-scoped dispatch is checked against.
func (s *Service) SetBridgeDeviceLeases(leases BridgeDeviceLeases) { s.leases = leases }

// SetBridgeArtifacts wires the Bridge client that fetches a dispatched run's
// produced artifact bytes.
func (s *Service) SetBridgeArtifacts(artifacts BridgeArtifacts) { s.artifacts = artifacts }

// SetRemoteMediaStream wires the persistent Bridge media byte-stream client.
// When absent, remote viewers retain the bounded node-side media session
// fallback from D-072.
func (s *Service) SetRemoteMediaStream(media RemoteMediaStream) { s.mediaStream = media }
