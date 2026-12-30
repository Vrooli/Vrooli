// Package config parses the node-agent's runtime configuration from flags and
// environment, layered over per-OS defaults. Flags win over env; env wins over
// defaults. The agent is intentionally configuration-light: a control-plane
// URL, the node's durable id, and where its credential material lives — the
// pairing bootstrap (Phase 2) writes the rest.
package config

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	nodestate "github.com/vrooli/platform-go/nodestate"

	"vrooli-bridge/agent/internal/platform"
)

// Defaults that are not derived from the OS state directory.
const defaultHeartbeatInterval = 15 * time.Second

// Config is the fully-resolved agent configuration.
type Config struct {
	// ManagedConnection carries the signed installation's look-only limit
	// through service rendering, restart and channel admission.
	ManagedConnection   bool
	ApprovedAgentSHA256 string

	// ControlPlaneURL is the base URL the agent dials out to. Required before
	// the agent can hold a channel; empty is valid for the Phase 0 skeleton
	// (the agent reports "no control plane configured" and exits).
	ControlPlaneURL string

	// NodeID is the durable identity assigned at registration. Empty until the
	// node is paired.
	NodeID string

	// StateDir is the resolved per-OS directory holding credential material.
	StateDir string

	// CredentialPath is where the node's Ed25519 private key lives.
	CredentialPath string

	// ControlPlaneKeyPath is where the pinned control-plane public key lives
	// (written out-of-band at bootstrap; the node verifies every push against
	// it, SECURITY.md boundary 2).
	ControlPlaneKeyPath string

	// HeartbeatInterval is how often the agent sends a Heartbeat once
	// connected.
	HeartbeatInterval time.Duration

	// Capabilities is the verb-namespace allowlist the node advertises (the
	// authoritative scopes live on the node record server-side).
	Capabilities []string

	// WorkDir is the directory the runner executes `vrooli` jobs in (typically
	// the node's Vrooli checkout). Empty means the agent's current working
	// directory.
	WorkDir string

	// VrooliBin is the path/name of the local vrooli CLI the runner shells to as
	// an argv (never via a shell). Defaults to "vrooli" (resolved on PATH).
	VrooliBin string

	// PrintPublicKey, when true, makes the agent load-or-generate its Ed25519
	// keypair, print the base64 public key (for the `pair redeem --public-key`
	// bootstrap step), and exit without dialing.
	PrintPublicKey bool
	// FindControlPlane prints the address of a Bridge found on the local
	// network, for `vrooli node join`, and exits.
	FindControlPlane bool

	// PrintServiceUnit, when true, makes the agent render the platform-native
	// background-service unit (systemd unit / launchd plist / Windows Task
	// Scheduler XML) for THIS binary + config and exit. The bootstrap installer
	// validates it before installing (OT-P0-007). It dials nothing.
	PrintServiceUnit bool

	// ServiceUser is the OS principal the rendered service runs as (the
	// dedicated unprivileged service user). Empty installs under the installing
	// user. Used only with PrintServiceUnit.
	ServiceUser string

	// Discover, when true and no ControlPlaneURL is configured, lets the agent
	// try mDNS LAN auto-discovery (internal/discovery, OT-P1-006) to locate the
	// control plane on a trusted LAN. The manual URL+code path remains the
	// cross-network default and the fallback when discovery finds nothing; an
	// explicit ControlPlaneURL always wins over discovery.
	Discover bool

	// PairRequest runs only the no-code request/approve enrollment flow: it
	// loads the node key, submits a pairing request, prints the request id and
	// confirmation words, waits for owner approval, persists the node identity
	// and pinned control-plane key, and exits without dialing.
	PairRequest bool
	// PairRequestEvents writes typed JSON lines for one receiving app instead
	// of human text. It carries no secrets and changes no other behavior.
	PairRequestEvents bool
	// ExpectedControllerKey pins the controller identity from an explicit
	// invitation before a request is displayed. Public key only.
	ExpectedControllerKey string
	// LANTLS uses only the controller key from a verified invitation or saved pairing.
	LANTLS bool

	// NodeName is the fleet label submitted with a pairing request. Empty falls
	// back to the OS hostname.
	NodeName string

	// NodeEndpoint is an explicit reachable address hint reported in pairing
	// requests. Empty infers the route-selected local IP toward the control plane.
	NodeEndpoint string

	// ProvisionHelper makes the binary run only the privileged provisioning IPC
	// server. It never dials the control plane and is installed as a distinct
	// service under the provisioning principal.
	ProvisionHelper bool

	// ProvisionSocket is the local IPC endpoint shared by the runner and the
	// provisioning helper. Unix uses a socket path; Windows accepts a named-pipe
	// path (or derives one from the supplied absolute value).
	ProvisionSocket string

	// ProvisionClientUID restricts the Unix IPC server to the runner's OS uid.
	// A negative value disables the optional peer check on platforms without a
	// portable peer-credential API.
	ProvisionClientUID int

	// ProvisionClientPrincipal restricts the Windows named-pipe IPC server to
	// the runner's account. Windows uses the pipe ACL rather than a Unix uid.
	ProvisionClientPrincipal string

	// ProvisionHelperUID lets the runner verify that it connected to the
	// provisioner principal rather than an arbitrary process that replaced the
	// socket. A negative value leaves that check to the socket's native ACL.
	ProvisionHelperUID int

	// ProvisionClientHome is the runner principal's home directory. The
	// privileged helper runs as a separate OS user, so it must carry this
	// identity explicitly when invoking user-scoped Vrooli commands.
	ProvisionClientHome string

	// SystemService asks the native manager for a machine-wide service unit. It
	// is reserved for the privileged helper; ordinary agents remain user-scoped.
	SystemService bool

	// CleanupStdin runs one typed cleanup command received as protobuf JSON on
	// stdin and exits. It is the fixed SSH transport entrypoint; it never opens
	// a shell and never accepts caller-supplied argv.
	CleanupStdin bool

	// DesktopOwnerSocket is the explicit local Device Control owner IPC path
	// used by the optional remote-desktop adapter.
	DesktopOwnerSocket string
	DesktopCompanion   bool

	// DeviceSyncURL is the device-sync-hub API base used by the target node to
	// pull directed artifact items. It is optional until artifact placement is
	// enabled on a node.
	DeviceSyncURL string

	// DeviceSyncToken is the target node's own device-sync-hub token. It is
	// never logged or sent to the control plane; it authenticates only the
	// node-local artifact download.
	DeviceSyncToken string
}

// Paired reports whether the agent has the minimum configuration to hold a
// channel: a control-plane URL and a node id. The Phase 0 skeleton uses this
// to decide between attempting a (stubbed) dial and exiting cleanly.
func (c Config) Paired() bool {
	return c.ControlPlaneURL != "" && c.NodeID != ""
}

// Load resolves configuration from the given args (typically os.Args[1:]) and
// the process environment. It is pure with respect to its inputs except for
// resolving the OS state directory, which it creates if missing.
func Load(args []string) (Config, error) {
	// Decide the source of defaults before looking up any variable. A
	// registered managed task uses only the reviewed arguments.
	lookup := environment(os.LookupEnv)
	digest, managed := "", false
	if len(args) > 0 {
		if value, ok := strings.CutPrefix(args[0], nodestate.ManagedConnectionPrefix); ok {
			managed, digest = true, value
			args = args[1:]
			lookup = func(string) (string, bool) { return "", false }
		}
	}
	fs := flag.NewFlagSet(nodestate.AgentServiceName, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	var (
		controlPlaneURL       = fs.String("control-plane-url", lookup.envOr("BRIDGE_CONTROL_PLANE_URL", ""), "Base URL of the control plane to dial out to")
		nodeID                = fs.String("node-id", lookup.envOr("BRIDGE_NODE_ID", ""), "Durable node identity assigned at registration")
		stateDirFlag          = fs.String("state-dir", lookup.envOr("BRIDGE_AGENT_STATE_DIR", ""), "Directory for agent credential/state material")
		heartbeat             = fs.Duration("heartbeat-interval", lookup.envDurationOr("BRIDGE_HEARTBEAT_INTERVAL", defaultHeartbeatInterval), "Interval between heartbeats once connected")
		capabilities          = fs.String("capabilities", lookup.envOr("BRIDGE_CAPABILITIES", ""), "Comma-separated verb-namespace allowlist the node advertises")
		workDir               = fs.String("work-dir", lookup.envOr("BRIDGE_WORK_DIR", ""), "Directory the runner executes jobs in (default: current working directory)")
		vrooliBin             = fs.String("vrooli-bin", lookup.envOr("BRIDGE_VROOLI_BIN", "vrooli"), "Path/name of the local vrooli CLI the runner shells to as an argv")
		findControlPlane      = fs.Bool("find-control-plane", false, "Print the address of a Bridge found on the local network and exit")
		printPublicKey        = fs.Bool("print-public-key", false, "Load-or-generate the node keypair, print its base64 public key, and exit (bootstrap helper)")
		pairRequest           = fs.Bool("pair-request", lookup.envBoolOr("BRIDGE_PAIR_REQUEST", false), "Submit a no-code pairing request, print its approval details, persist identity on approval, and exit")
		pairRequestEvents     = fs.Bool("pair-request-events", false, "Emit pair-request progress as typed JSON lines")
		lanTLS                = fs.Bool("lan-tls", false, "require private HTTPS authenticated by the pinned Bridge controller")
		expectedControllerKey = fs.String("expected-controller-key", "", "Controller Ed25519 public key delivered by an explicit invitation")
		nodeName              = fs.String("node-name", lookup.envOr("BRIDGE_NODE_NAME", ""), "Fleet label for pairing requests (default: OS hostname)")
		nodeEndpoint          = fs.String("node-endpoint", lookup.envOr("BRIDGE_NODE_ENDPOINT", ""), "Reachable address hint reported in pairing requests (default: inferred local IP toward the control plane)")
		printServiceUnit      = fs.Bool("print-service-unit", false, "Render this binary's platform-native background-service unit and exit (bootstrap helper)")
		serviceUser           = fs.String("service-user", lookup.envOr("BRIDGE_SERVICE_USER", ""), "OS principal the rendered service runs as (with --print-service-unit)")
		discover              = fs.Bool("discover", lookup.envBoolOr("BRIDGE_DISCOVER", !managed), "Try mDNS LAN auto-discovery of the control plane when no --control-plane-url is set (manual URL stays the cross-network default)")
		provisionHelper       = fs.Bool("provision-helper", lookup.envBoolOr("BRIDGE_PROVISION_HELPER", false), "Run the privileged provisioning IPC helper instead of the node agent")
		provisionSocket       = fs.String("provision-socket", lookup.envOr("BRIDGE_PROVISION_SOCKET", ""), "Local IPC socket shared by the runner and provisioning helper")
		clientUID             = fs.Int("provision-client-uid", lookup.envIntOr("BRIDGE_PROVISION_CLIENT_UID", -1), "Unix uid permitted to call the provisioning helper")
		clientPrincipal       = fs.String("provision-client-user", lookup.envOr("BRIDGE_PROVISION_CLIENT_USER", ""), "Windows account permitted to call the provisioning helper named pipe")
		helperUID             = fs.Int("provision-helper-uid", lookup.envIntOr("BRIDGE_PROVISION_HELPER_UID", -1), "Unix uid expected for the provisioning helper")
		clientHome            = fs.String("provision-client-home", lookup.envOr("BRIDGE_PROVISION_CLIENT_HOME", ""), "Home directory of the runner principal for privileged child commands")
		systemService         = fs.Bool("system-service", lookup.envBoolOr("BRIDGE_SYSTEM_SERVICE", false), "Install a machine-wide native service (privileged helper only)")
		cleanupStdin          = fs.Bool("cleanup-stdin", false, "Run one typed cleanup command from protobuf JSON on stdin")
		desktopCompanion      = fs.Bool("desktop-companion", false, "allow signed desktop requests on the private local companion only")
		desktopSocket         = fs.String("desktop-owner-socket", lookup.envOr("BRIDGE_DESKTOP_OWNER_SOCKET", ""), "Explicit local device-control desktop owner Unix socket")
		deviceSyncURL         = fs.String("device-sync-url", lookup.envOr("BRIDGE_DEVICE_SYNC_URL", ""), "Device Sync Hub API base used for target artifact placement")
		deviceSyncToken       = fs.String("device-sync-token", lookup.envOr("BRIDGE_DEVICE_SYNC_DEVICE_TOKEN", ""), "Target node's Device Sync Hub device token")
	)

	// Older service files carry this flag. It means nothing any more: a
	// limit is a record that a person sets, see nodestate.LimitAccess.
	fs.Bool("presence-only", false, "Ignored")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	stateDir := strings.TrimSpace(*stateDirFlag)
	if managed {
		if err := checkManagedArguments(fs, digest, stateDir); err != nil {
			return Config{}, err
		}
	} else if stateDir == "" {
		resolved, err := platform.StateDir()
		if err != nil {
			return Config{}, fmt.Errorf("resolve agent state dir: %w", err)
		}
		stateDir = resolved
	} else if !*provisionHelper {
		if err := os.MkdirAll(stateDir, 0o700); err != nil {
			return Config{}, fmt.Errorf("create agent state dir %q: %w", stateDir, err)
		}
	}
	resolvedNodeID := strings.TrimSpace(*nodeID)
	if resolvedNodeID == "" && !*provisionHelper {
		if raw, readErr := os.ReadFile(nodestate.NodeIDPath(stateDir)); readErr == nil {
			resolvedNodeID = strings.TrimSpace(string(raw))
		}
	}

	if *heartbeat <= 0 {
		return Config{}, errors.New("heartbeat-interval must be positive")
	}
	if *provisionHelper {
		if runtime.GOOS == "windows" {
			if strings.TrimSpace(*clientPrincipal) == "" {
				return Config{}, errors.New("provision helper requires --provision-client-user on Windows")
			}
		} else if *clientUID < 0 {
			return Config{}, errors.New("provision helper requires --provision-client-uid")
		}
	}
	if *systemService && !*provisionHelper {
		return Config{}, errors.New("--system-service is reserved for --provision-helper")
	}

	resolved := Config{
		ManagedConnection: managed, ApprovedAgentSHA256: digest,
		ControlPlaneURL:          strings.TrimSpace(*controlPlaneURL),
		NodeID:                   resolvedNodeID,
		StateDir:                 stateDir,
		CredentialPath:           nodestate.CredentialPath(stateDir),
		ControlPlaneKeyPath:      nodestate.ControlPlaneKeyPath(stateDir),
		HeartbeatInterval:        *heartbeat,
		Capabilities:             splitCapabilities(*capabilities),
		WorkDir:                  strings.TrimSpace(*workDir),
		VrooliBin:                strings.TrimSpace(*vrooliBin),
		FindControlPlane:         *findControlPlane,
		PrintPublicKey:           *printPublicKey,
		PairRequest:              *pairRequest,
		PairRequestEvents:        *pairRequestEvents,
		ExpectedControllerKey:    *expectedControllerKey,
		LANTLS:                   *lanTLS,
		NodeName:                 strings.TrimSpace(*nodeName),
		NodeEndpoint:             strings.TrimSpace(*nodeEndpoint),
		PrintServiceUnit:         *printServiceUnit,
		ServiceUser:              strings.TrimSpace(*serviceUser),
		Discover:                 *discover,
		ProvisionHelper:          *provisionHelper,
		ProvisionSocket:          strings.TrimSpace(*provisionSocket),
		ProvisionClientUID:       *clientUID,
		ProvisionClientPrincipal: strings.TrimSpace(*clientPrincipal),
		ProvisionHelperUID:       *helperUID,
		ProvisionClientHome:      strings.TrimSpace(*clientHome),
		SystemService:            *systemService,
		CleanupStdin:             *cleanupStdin,
		DesktopOwnerSocket:       strings.TrimSpace(*desktopSocket),
		DesktopCompanion:         *desktopCompanion,
		DeviceSyncURL:            strings.TrimRight(strings.TrimSpace(*deviceSyncURL), "/"),
		DeviceSyncToken:          strings.TrimSpace(*deviceSyncToken),
	}
	if managed {
		if err := resolved.checkManagedInstallation(); err != nil {
			return Config{}, err
		}
	}
	return resolved, nil
}

func splitCapabilities(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

type environment func(string) (string, bool)

func (lookup environment) envOr(key, fallback string) string {
	if v, ok := lookup(key); ok {
		return v
	}
	return fallback
}

// envBoolOr reads a boolean env var (1/t/T/TRUE/true/0/f/false/…) falling back
// to fallback when unset, empty, or unparseable. It mirrors flag's own bool
// parsing so --discover and BRIDGE_DISCOVER accept the same spellings.
func (lookup environment) envBoolOr(key string, fallback bool) bool {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return b
}

func (lookup environment) envDurationOr(key string, fallback time.Duration) time.Duration {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func (lookup environment) envIntOr(key string, fallback int) int {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return n
}
