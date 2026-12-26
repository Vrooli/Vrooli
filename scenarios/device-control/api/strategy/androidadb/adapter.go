package androidadb

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidartifact"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type Adapter struct {
	runner                 Runner
	serial                 string
	identitySerial         string
	endpoint               string
	transport              string
	compressedSemanticDump bool
	recordingMu            sync.Mutex
	recordings             map[string]activeRecording
	rendererTarget         func(context.Context, string) (string, string, error)
	signingInspector       androidartifact.APKSigningInspector
	probes                 *probeCache
	semanticChannels       *semanticChannelRegistry
	semanticChannel        *semanticChannelState
	workspaceInputs        *workspaceInputRegistry
	workspaceInput         *workspaceInputState
	captureProfiles        *captureProfileMemory
}

// semanticChannelState belongs to one verified Android identity and is shared
// by every short-lived adapter scope bound to that serial. Device Control asks
// the registry for a scoped adapter on each operation; keeping the stream on a
// scope-local Adapter silently turned a persistent channel into one connection
// per operation.
type semanticChannelState struct {
	forwardMu         sync.Mutex
	forwardPort       string
	forwardRemoveArgs []string
	retryAfter        time.Time
	streamMu          sync.Mutex
	observeMu         sync.Mutex
	stream            *semanticEventStream
	streamUsed        time.Time
}

type semanticChannelRegistry struct {
	mu     sync.Mutex
	states map[string]*semanticChannelState
}

func newSemanticChannelRegistry() *semanticChannelRegistry {
	return &semanticChannelRegistry{states: make(map[string]*semanticChannelState)}
}

func (r *semanticChannelRegistry) forIdentity(identity string) *semanticChannelState {
	identity = strings.TrimSpace(identity)
	if identity == "" {
		return &semanticChannelState{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if state := r.states[identity]; state != nil {
		return state
	}
	state := &semanticChannelState{}
	r.states[identity] = state
	return state
}

func (r *semanticChannelRegistry) allStates() []*semanticChannelState {
	r.mu.Lock()
	defer r.mu.Unlock()
	keys := make([]string, 0, len(r.states))
	for key := range r.states {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	states := make([]*semanticChannelState, 0, len(keys))
	for _, key := range keys {
		states = append(states, r.states[key])
	}
	return states
}

func (a *Adapter) semanticIdentityKey() string {
	if identity := strings.TrimSpace(a.identitySerial); identity != "" {
		return "serial:" + identity
	}
	if serial := strings.TrimSpace(a.serial); serial != "" {
		return "serial:" + serial
	}
	if endpoint := strings.TrimSpace(a.endpoint); endpoint != "" {
		return "endpoint:" + endpoint
	}
	return ""
}

func newAdapter(runner Runner, serial string) *Adapter {
	channels := newSemanticChannelRegistry()
	inputs := newWorkspaceInputRegistry()
	identity := ""
	if strings.TrimSpace(serial) != "" {
		identity = "serial:" + strings.TrimSpace(serial)
	}
	return &Adapter{runner: runner, serial: serial, identitySerial: serial, transport: transportForSerial(serial), recordings: map[string]activeRecording{}, rendererTarget: discoverWebViewRenderer, signingInspector: androidartifact.AndroidSDKSigningInspector{ADBPath: "adb"}, probes: newProbeCache(), semanticChannels: channels, semanticChannel: channels.forIdentity(identity), workspaceInputs: inputs, workspaceInput: inputs.forIdentity(identity), captureProfiles: newCaptureProfileMemory()}
}

type Config struct {
	Serial               string
	RequireDefaultServer bool
	// PrivateADBServer starts and uses an app-owned ADB daemon on loopback and
	// a per-process port instead of the operator's ambient ADB server.
	PrivateADBServer bool
	// ADBServerPort optionally pins the private daemon port; empty chooses a
	// free loopback port once for this adapter process.
	ADBServerPort string
	// ADBUserHome is the private ADB state directory (keys and device state).
	// It is exported to adb as ANDROID_USER_HOME when set.
	ADBUserHome string
	// CompressedSemanticDump opts into UIAutomator's compressed hierarchy for
	// measurement. It remains disabled by default because Android may omit
	// non-important nodes that a semantic controller expects.
	CompressedSemanticDump bool
}

// New constructs an unbound ADB strategy. Production configuration is passed
// by registry.DefaultWithEnvironment.
func New() *Adapter { return NewWithConfig(Config{}) }

func NewWithConfig(config Config) *Adapter {
	runner := commandRunner{requireDefaultADBServer: config.RequireDefaultServer, adbUserHome: strings.TrimSpace(config.ADBUserHome)}
	if config.PrivateADBServer && !config.RequireDefaultServer {
		runner.privatePort = strings.TrimSpace(config.ADBServerPort)
		if runner.privatePort == "" {
			runner.privatePort = freeADBServerPort()
		}
	}
	adapter := newAdapter(runner, strings.TrimSpace(config.Serial))
	adapter.compressedSemanticDump = config.CompressedSemanticDump
	return adapter
}

func NewWithRunner(r Runner, serial string) *Adapter {
	return newAdapter(r, serial)
}

func (a *Adapter) ForDevice(serial string) strategy.Strategy {
	serial = strings.TrimSpace(serial)
	adapter := a.newScope()
	if scoped, ok := adapter.runner.(avdRunner); ok {
		adapter.runner = scoped.Runner
	}
	adapter.serial, adapter.identitySerial = serial, serial
	adapter.semanticChannel = adapter.semanticChannels.forIdentity(adapter.semanticIdentityKey())
	adapter.workspaceInput = adapter.workspaceInputs.forIdentity(adapter.semanticIdentityKey())
	adapter.transport = transportForSerial(serial)
	if identity.IsAndroidAVD(serial) {
		adapter.runner = avdRunner{Runner: adapter.runner, identity: serial}
		adapter.transport = "emulator"
	}
	return adapter
}

// NewNetworkTransport returns a fresh, unbound adapter that shares this
// adapter's runner. The control service calls ConnectNetwork on the returned
// adapter to onboard a directly-addressable endpoint without mutating the shared
// registry instance.
func (a *Adapter) NewNetworkTransport() strategy.Strategy {
	return a.newScope()
}

// RestoreWireless rebuilds an endpoint-bound adapter after the control
// service is restarted. The endpoint was previously verified against the
// hardware serial during promotion and is restored only from durable local
// state, never from operator-supplied input.
func (a *Adapter) RestoreWireless(endpoint string) strategy.Strategy {
	identity := a.identitySerial
	if identity == "" {
		identity = a.serial
	}
	adapter := a.newScope()
	adapter.serial, adapter.identitySerial = identity, identity
	adapter.endpoint, adapter.transport = strings.TrimSpace(endpoint), "wireless"
	adapter.semanticChannel = adapter.semanticChannels.forIdentity(adapter.semanticIdentityKey())
	adapter.workspaceInput = adapter.workspaceInputs.forIdentity(adapter.semanticIdentityKey())
	return adapter
}

func (a *Adapter) newScope() *Adapter {
	return &Adapter{
		runner: a.runner, compressedSemanticDump: a.compressedSemanticDump,
		recordings: map[string]activeRecording{}, rendererTarget: a.rendererTarget,
		signingInspector: a.signingInspector, probes: a.probes,
		semanticChannels: a.semanticChannels, semanticChannel: a.semanticChannels.forIdentity(a.semanticIdentityKey()),
		workspaceInputs: a.workspaceInputs, workspaceInput: a.workspaceInputs.forIdentity(a.semanticIdentityKey()),
		captureProfiles: a.captureProfiles,
	}
}

func (a *Adapter) ID() string { return "android-adb" }

// Profile declares the Android phone/tablet topology: the android platform, the
// android discovery scope, and the phone and tablet classes. A television
// reached over ADB keeps its tv class from the target's model, not this adapter.
func (a *Adapter) Profile() strategy.Profile {
	return strategy.Profile{
		Platform:        strategy.PlatformAndroid,
		DeviceClasses:   []string{strategy.ClassPhone, strategy.ClassTablet, strategy.ClassTV},
		DiscoveryScopes: []string{strategy.ScopeAndroid},
		TransportKind:   strategy.TransportKindADB,
		TransportRoles:  []string{strategy.TransportRoleDisplay, strategy.TransportRoleInput, strategy.TransportRoleState, strategy.TransportRoleLifecycle, strategy.TransportRoleRecording, strategy.TransportRoleController},
		Components: []strategy.ComponentRequirement{
			{Name: strategy.ComponentADB, Required: true, Reason: "every ADB command runs through the adb host tool"},
			{Name: strategy.ComponentFFmpeg, Required: false, Reason: "needed for audio recording, muxing and video fallback transcode"},
			{Name: strategy.ComponentFFprobe, Required: false, Reason: "needed to measure recorded media evidence"},
		},
		Guidance: []strategy.GuidanceRef{
			{Title: "Connect and authorize an Android device", Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceGuide},
			{Title: "Device Control CLI reference", Path: "docs/reference/cli-commands.md", Kind: strategy.GuidanceReference},
		},
	}
}

func (a *Adapter) adbSelector() string {
	if a.endpoint != "" {
		return a.endpoint
	}
	return a.serial
}

func (a *Adapter) args(args ...string) []string {
	if selector := a.adbSelector(); selector != "" {
		return append([]string{"-s", selector}, args...)
	}
	return args
}

// shellQuote preserves spaces and shell metacharacters when adb serializes
// arguments after the `shell` boundary. Intent string extras are user content
// and must remain one remote argument rather than becoming an accidental
// package or component token.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func (a *Adapter) connected(ctx context.Context) (bool, string) {
	if scoped, ok := a.runner.(avdRunner); ok {
		_, err := scoped.transport(ctx)
		if err != nil {
			return false, "Start the matching Android emulator and wait for Device Control to verify its identity."
		}
		return true, ""
	}
	if a.endpoint != "" || a.serial != "" {
		out, err := a.runner.Run(ctx, "adb", "devices", "-l")
		if err == nil {
			selector := a.serial
			if a.endpoint != "" {
				selector = a.endpoint
			}
			for _, line := range strings.Split(string(out), "\n") {
				fields := strings.Fields(strings.TrimSpace(line))
				if len(fields) >= 2 && fields[0] == selector && fields[1] == "device" {
					return true, ""
				}
			}
		}
		if a.endpoint != "" {
			return false, "Enable Android wireless debugging, authorize this host, and verify the saved wireless endpoint is reachable."
		}
		return false, "Enable USB debugging, authorize this computer, and verify the Android device is reachable."
	}
	out, err := a.runner.Run(ctx, "adb", a.args("devices")...)
	if err != nil {
		if resolution := hosttools.Resolve("adb"); !resolution.Available {
			return false, resolution.NextAction
		}
		return false, "adb could not reach the device; verify it is installed, authorized, and reachable."
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == "device" {
			return true, ""
		}
	}
	return false, "Enable USB debugging, authorize this computer, and attach an Android device or boot the emulator."
}
