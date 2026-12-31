package registry

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/vrooli/platform-go/substrate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	identitydomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/packs"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidtvremote"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/googlecast"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/homeassistant"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/iosmirror"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/iossimctl"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/iosxcuitest"
	packstrategy "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/pack"
)

type Registry struct {
	items map[string]strategy.Strategy
	// profiles is the declared topology index, built once at construction from
	// each adapter's Profiler. It lets discovery scope and device class be read
	// without describing a device.
	profiles map[string]strategy.Profile
}

type DeviceDeclaration struct {
	Device      strategy.Device      `json:"device"`
	Declaration strategy.Declaration `json:"declaration"`
}

func New(items ...strategy.Strategy) *Registry {
	r := &Registry{items: map[string]strategy.Strategy{}, profiles: map[string]strategy.Profile{}}
	return r.Register(items...)
}

// Register adds adapters to the registry, replacing an adapter with the same
// id (for example a store-backed pack strategy after startup resolves the data
// directory). The profile index is rebuilt from the adapter's declaration.
func (r *Registry) Register(items ...strategy.Strategy) *Registry {
	for _, item := range items {
		if item == nil {
			continue
		}
		id := item.ID()
		r.items[id] = item
		if profiler, ok := item.(strategy.Profiler); ok {
			r.profiles[id] = profiler.Profile()
		} else {
			delete(r.profiles, id)
		}
	}
	return r
}

// Profile returns the declared topology for an adapter id.
func (r *Registry) Profile(id string) (strategy.Profile, bool) {
	if r == nil {
		return strategy.Profile{}, false
	}
	p, ok := r.profiles[id]
	return p, ok
}

// DeclaresScope reports whether the adapter with this id declares a discovery
// scope. A scan for a scope probes exactly the adapters that declare it.
func (r *Registry) DeclaresScope(id, scope string) bool {
	p, ok := r.Profile(id)
	return ok && p.DeclaresScope(scope)
}

// ScopeOf returns an adapter's primary declared discovery scope, or "" when the
// adapter declares none. It is the declared replacement for mapping a strategy
// id to a scan scope by hand.
func (r *Registry) ScopeOf(id string) string {
	if p, ok := r.Profile(id); ok && len(p.DiscoveryScopes) > 0 {
		return p.DiscoveryScopes[0]
	}
	return ""
}

// Profiles returns every declared profile keyed by strategy id, in stable id
// order for a deterministic audit.
func (r *Registry) Profiles() []DeviceProfile {
	ids := make([]string, 0, len(r.profiles))
	for id := range r.profiles {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]DeviceProfile, 0, len(ids))
	for _, id := range ids {
		out = append(out, DeviceProfile{StrategyID: id, Profile: r.profiles[id]})
	}
	return out
}

// DeviceProfile pairs a strategy id with its declared topology.
type DeviceProfile struct {
	StrategyID string           `json:"strategy_id"`
	Profile    strategy.Profile `json:"profile"`
}

func Default() *Registry { return DefaultWithEnvironment(environment.OSReader{}) }

// DefaultWithEnvironment resolves operator settings once and passes explicit
// values into strategy adapters. Tests can supply a MapReader without mutating
// the process environment.
func DefaultWithEnvironment(env environment.Reader) *Registry {
	if env == nil {
		env = environment.MapReader{}
	}
	// The host operating system is one machine fact, resolved once here from
	// the shared substrate model and injected into the adapters that branch on
	// it. Adapters never read a package global, so a non-macOS control plane can
	// still construct a macOS adapter without lying about the current host.
	hostOS := substrate.HostOSFromGOOS(runtime.GOOS)
	adbConfig := androidADBConfig(env)
	return New(
		androidadb.NewWithConfig(adbConfig),
		configuredAndroidTVRemote(env), configuredGoogleCast(env),
		homeassistant.NewWithEnvironment(env),
		hostdesktop.NewWithConfig(hostdesktop.Config{
			Display:          strings.TrimSpace(environment.Value(env, "DISPLAY")),
			HelperConfigPath: strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_DESKTOP_HELPER_CONFIG")),
			HostNodeID:       hostNodeID(env),
			SessionID:        strings.TrimSpace(environment.Value(env, "XDG_SESSION_ID")),
			SessionType:      strings.TrimSpace(environment.Value(env, "XDG_SESSION_TYPE")),
			WaylandDisplay:   strings.TrimSpace(environment.Value(env, "WAYLAND_DISPLAY")),
			HostOS:           hostOS,
		}),
		iossimctl.NewWithConfig(iossimctl.Config{UDID: strings.TrimSpace(environment.Value(env, "IOS_SIMULATOR_UDID")), HostOS: hostOS}),
		iosxcuitest.New(), iosmirror.New(),
		packstrategy.New(packs.New(strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_PACKS_DIR")))),
	)
}

func hostNodeID(env environment.Reader) string {
	if id := strings.TrimSpace(environment.Value(env, "VROOLI_NODE_ID")); id != "" {
		return id
	}
	if id, err := os.Hostname(); err == nil && strings.TrimSpace(id) != "" {
		return strings.TrimSpace(id)
	}
	return "local"
}

// androidADBConfig resolves the ADB server ownership policy once. An explicit
// ADB server environment override or DEVICE_CONTROL_ADB_SERVER_MODE=shared
// keeps the operator's daemon; otherwise the app owns a private loopback daemon
// and its own ANDROID_USER_HOME so ports/keys do not collide with Android Studio.
func androidADBConfig(env environment.Reader) androidadb.Config {
	config := androidadb.Config{
		Serial:                 strings.TrimSpace(environment.Value(env, "ANDROID_SERIAL")),
		RequireDefaultServer:   hasADBServerOverride(env),
		CompressedSemanticDump: strings.EqualFold(strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_ANDROID_UIAUTOMATOR_COMPRESSED")), "true"),
	}
	mode := strings.ToLower(strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_ADB_SERVER_MODE")))
	if mode == "shared" {
		config.PrivateADBServer = false
		return config
	}
	if config.RequireDefaultServer {
		return config
	}
	// private is the default for the product; an operator override of the
	// ambient daemon keeps shared mode until explicitly cleared.
	config.PrivateADBServer = true
	config.ADBServerPort = strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_ADB_SERVER_PORT"))
	config.ADBUserHome = strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_ADB_HOME"))
	if config.ADBUserHome == "" {
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			if root, err := repocontract.VrooliUserRoot(home); err == nil {
				config.ADBUserHome = filepath.Join(root, "device-control", "adb")
			}
		}
	}
	return config
}

func hasADBServerOverride(env environment.Reader) bool {
	for _, key := range []string{"ADB_SERVER_SOCKET", "ANDROID_ADB_SERVER_ADDRESS", "ANDROID_ADB_SERVER_PORT"} {
		if strings.TrimSpace(environment.Value(env, key)) != "" {
			return true
		}
	}
	return false
}

// Static endpoints are an owner-controlled escape hatch for networks where
// multicast is filtered. They are intentionally opt-in and carry no pairing
// material; normal operation remains DNS-SD discovery.
func configuredAndroidTVRemote(env environment.Reader) strategy.Strategy {
	endpoint := strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_ANDROID_TV_REMOTE_ENDPOINT"))
	if endpoint == "" {
		return androidtvremote.New()
	}
	configuredIdentity := strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_ANDROID_TV_REMOTE_IDENTITY"))
	device := androidtvremote.Device{Serial: configuredIdentity, IdentityKey: configuredIdentity, Endpoint: endpoint, Name: strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_ANDROID_TV_REMOTE_NAME"))}
	if device.Serial == "" {
		device.Serial = "configured:" + endpoint
	}
	if claim, err := identitydomain.NewClaim(string(identitydomain.BluetoothMAC), configuredIdentity, "android-tv-remote", "owner-configured"); err == nil {
		device.IdentityKey = claim.Value
		device.IdentityKind = string(claim.Kind)
	}
	return androidtvremote.New(androidtvremote.WithDevices(device))
}

func configuredGoogleCast(env environment.Reader) strategy.Strategy {
	endpoint := strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_GOOGLE_CAST_ENDPOINT"))
	if endpoint == "" {
		return googlecast.New()
	}
	configuredIdentity := strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_GOOGLE_CAST_IDENTITY"))
	device := googlecast.Device{ID: configuredIdentity, IdentityKey: configuredIdentity, Endpoint: endpoint, Name: strings.TrimSpace(environment.Value(env, "DEVICE_CONTROL_GOOGLE_CAST_NAME"))}
	if claim, err := identitydomain.NewClaim(string(identitydomain.CastID), configuredIdentity, "google-cast", "owner-configured"); err == nil {
		device.IdentityKey = claim.Value
		device.IdentityKind = string(claim.Kind)
	}
	if device.ID == "" {
		device.ID = endpoint
	}
	return googlecast.New(googlecast.WithDevices(device))
}
func (r *Registry) Get(id string) (strategy.Strategy, bool) { s, ok := r.items[id]; return s, ok }

// Strategies returns the registered strategy instances in deterministic ID
// order. Lifecycle owners use it to close optional resources held by base
// strategy instances as well as by per-device transport scopes.
func (r *Registry) Strategies() []strategy.Strategy {
	ids := make([]string, 0, len(r.items))
	for id := range r.items {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]strategy.Strategy, 0, len(ids))
	for _, id := range ids {
		out = append(out, r.items[id])
	}
	return out
}

func (r *Registry) List(ctx context.Context) []strategy.Declaration {
	ids := make([]string, 0, len(r.items))
	for id := range r.items {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]strategy.Declaration, len(ids))
	// Independent transports must not consume each other's probe budget.
	// Keep the work bounded and publish results in deterministic ID order.
	const maxConcurrentProbes = 8
	limit := make(chan struct{}, maxConcurrentProbes)
	var wait sync.WaitGroup
	for index, id := range ids {
		wait.Add(1)
		go func(index int, id string) {
			defer wait.Done()
			defer func() {
				if recover() != nil {
					out[index] = strategy.UnavailableDeclaration(id, "strategy probe failed", []strategy.Capability{{Name: strategy.CapInput}, {Name: strategy.CapScreenshot}}, "strategy probe panicked")
				}
			}()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-ctx.Done():
				out[index] = strategy.UnavailableDeclaration(id, "strategy probe failed", []strategy.Capability{{Name: strategy.CapInput}, {Name: strategy.CapScreenshot}}, ctx.Err().Error())
				return
			}
			if err := ctx.Err(); err != nil {
				out[index] = strategy.UnavailableDeclaration(id, "strategy probe failed", []strategy.Capability{{Name: strategy.CapInput}, {Name: strategy.CapScreenshot}}, err.Error())
				return
			}
			d, err := strategy.DescribeInventory(ctx, r.items[id])
			if err != nil {
				d = strategy.UnavailableDeclaration(id, "strategy probe failed", []strategy.Capability{{Name: strategy.CapInput}, {Name: strategy.CapScreenshot}}, err.Error())
			}
			out[index] = d
		}(index, id)
	}
	wait.Wait()
	return out
}

// ListDevices is the device-oriented view. Strategies remain the transport
// diagnostic view exposed by List; this method fans out enumerators and binds
// each discovered target before describing it. Independent transports are
// enumerated concurrently, like List, so discovery latency is bounded by the
// slowest transport rather than the sum of all of them. Results are published
// in deterministic ID order, so the wire shape does not depend on scheduling.
func (r *Registry) ListDevices(ctx context.Context) []DeviceDeclaration {
	ids := make([]string, 0, len(r.items))
	for id := range r.items {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	const maxConcurrentEnumerators = 8
	perStrategy := make([][]DeviceDeclaration, len(ids))
	limit := make(chan struct{}, maxConcurrentEnumerators)
	var wait sync.WaitGroup
	for index, id := range ids {
		wait.Add(1)
		go func(index int, id string) {
			defer wait.Done()
			defer func() {
				if recover() != nil {
					perStrategy[index] = nil
				}
			}()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-ctx.Done():
				return
			}
			if ctx.Err() != nil {
				return
			}
			perStrategy[index] = r.devicesForStrategy(ctx, id, r.items[id])
		}(index, id)
	}
	wait.Wait()
	out := make([]DeviceDeclaration, 0)
	for _, declarations := range perStrategy {
		out = append(out, declarations...)
	}
	return out
}

// devicesForStrategy enumerates one transport and binds each discovered target
// before describing it. It is the unit of work ListDevices fans out, kept
// serial per strategy so one transport's operations never race each other.
func (r *Registry) devicesForStrategy(ctx context.Context, id string, base strategy.Strategy) []DeviceDeclaration {
	enumerator, ok := base.(strategy.Enumerator)
	if !ok {
		return nil
	}
	devices, err := enumerator.Enumerate(ctx)
	if err != nil {
		return nil
	}
	out := make([]DeviceDeclaration, 0, len(devices))
	for _, device := range devices {
		driver := base
		if scoped, ok := base.(strategy.DeviceScoped); ok && device.Serial != "" {
			driver = scoped.ForDevice(device.Serial)
		}
		if endpointScoped, ok := driver.(interface {
			ForEndpoint(string) strategy.Strategy
		}); ok && device.Endpoint != "" {
			driver = endpointScoped.ForEndpoint(device.Endpoint)
		}
		declaration, err := strategy.DescribeInventory(ctx, driver)
		if err != nil {
			declaration = strategy.UnavailableDeclaration(id, "device description failed", nil, err.Error())
		}
		declaration.DeviceID = device.ID
		declaration.Transport = device.Transport
		declaration.StrategyID = id
		out = append(out, DeviceDeclaration{Device: device, Declaration: declaration})
	}
	return out
}

func (r *Registry) Verify(ctx context.Context, id string) (strategy.ConformanceReport, error) {
	s, ok := r.Get(id)
	if !ok {
		return strategy.ConformanceReport{}, fmt.Errorf("unknown strategy %q", id)
	}
	return strategy.Verify(ctx, s), nil
}
