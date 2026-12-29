// Package nodestate owns the agent's local, machine-readable runtime status.
//
// Bootstrap and operators read this file instead of scraping platform-specific
// journals or service logs. It contains only non-secret metadata (identity,
// control-plane URL, connection state, timestamps, and a bounded diagnostic
// string) so it is safe to inspect and is written atomically under the
// per-user state directory.
package nodestate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	platformgo "github.com/vrooli/platform-go"
)

const (
	// StatusVersion is the local status document schema version.
	StatusVersion = "v1"
	// FileName is the status file inside the agent state directory.
	FileName = "node-status.json"
	// CredentialFileName is the node's Ed25519 private key filename.
	CredentialFileName = "node_credential.key" // #nosec G101 -- filename, not credential material.
	// ControlPlaneKeyFileName is the pinned control-plane public key filename.
	ControlPlaneKeyFileName = "control_plane.pub"
	// NodeIDFileName is the durable assigned node identity filename.
	NodeIDFileName = "node_id"
	// BootstrapDirName holds bootstrap-owned sentinels and snapshots beside the
	// agent's identity files inside the shared state directory.
	BootstrapDirName = ".bootstrap"
	// EncryptionKeyFileName is the node's X25519 encryption private key.
	EncryptionKeyFileName = "encryption.key"
	// CredentialGrantsFileName holds sealed credential-grant records.
	CredentialGrantsFileName = "credential-grants.json"
	// StdoutLogFileName and StderrLogFileName are native-service log files.
	StdoutLogFileName = "agent.stdout.log"
	StderrLogFileName = "agent.stderr.log"
	// ArtifactsDirName stages artifact deliveries under the state directory.
	ArtifactsDirName = "artifacts"

	// BridgeAppID is the Local Network identity of the signed macOS agent.
	BridgeAppID = "com.vrooli.bridge.agent"
	// AgentServiceName and ProvisionerServiceName are the native service
	// identifiers shared by the agent installer, bootstrap/status checks, and
	// local maintenance classification.
	AgentServiceName       = "vrooli-bridge-agent"
	ProvisionerServiceName = "vrooli-bridge-provisioner"

	// ManagedConnectionPrefix begins the first argument of a managed agent.
	// Its value is the executable digest from the reviewed signed release.
	ManagedConnectionPrefix = "--managed-connection="

	StateStarting     = "starting"
	StatePairing      = "pairing"
	StateConnected    = "connected"
	StateDisconnected = "disconnected"
)

// WindowsTaskDefinitionPath is shared by the scheduler owner and the
// installation ledger. The caller resolves the current account's config dir.
func WindowsTaskDefinitionPath(configDir, name string) string {
	return filepath.Join(configDir, "Vrooli", "Bridge", "tasks", name+".xml")
}

// Shared operator runtime-home layout under ~/.vrooli. These helpers are pure
// path composition so callers in different modules (node bootstrap, node
// agent, packaging) resolve identical locations without duplicating literals.
const (
	RuntimeDirName          = ".vrooli"
	RuntimeBinDirName       = "bin"
	RuntimeLogsDirName      = "logs"
	RuntimeArtifactsDirName = "artifacts"
	IdentityDirName         = "identity"
	BreakGlassDirName       = "break-glass"
)

// RuntimeDir returns the operator runtime-home root under home.
func RuntimeDir(home string) string {
	return filepath.Join(home, RuntimeDirName)
}

// RuntimeBinDir returns the canonical per-user CLI/node-bundle install dir.
func RuntimeBinDir(home string) string {
	return filepath.Join(RuntimeDir(home), RuntimeBinDirName)
}

// LocalBinDir returns the conventional per-user executable directory. Node
// bootstrap installs the stable typed-helper launcher there, and the agent's
// service PATH must resolve it consistently.
func LocalBinDir(home string) string {
	return filepath.Join(home, ".local", "bin")
}

// LogsDir returns the runtime log directory under home.
func LogsDir(home string) string {
	return filepath.Join(RuntimeDir(home), RuntimeLogsDirName)
}

// RuntimeArtifactsDir returns the downloaded resource-artifact directory.
func RuntimeArtifactsDir(home string) string {
	return filepath.Join(RuntimeDir(home), RuntimeArtifactsDirName)
}

// IdentityDir returns the break-glass/operator identity tree under home.
func IdentityDir(home string) string {
	return filepath.Join(RuntimeDir(home), IdentityDirName)
}

// BreakGlassDir returns the target-bound break-glass identity directory.
func BreakGlassDir(home string) string {
	return filepath.Join(IdentityDir(home), BreakGlassDirName)
}

const maxDetailLength = 240

// Status is the durable local connection record. Timestamps are both ISO text
// (for humans) and Unix seconds (for shell/PowerShell freshness checks).
type Status struct {
	Version         string `json:"version"`
	State           string `json:"state"`
	PID             int    `json:"pid,omitempty"`
	AgentSHA256     string `json:"agent_sha256,omitempty"`
	NodeID          string `json:"node_id,omitempty"`
	ControlPlaneURL string `json:"control_plane_url,omitempty"`
	UpdatedAt       string `json:"updated_at"`
	UpdatedUnix     int64  `json:"updated_unix"`
	LastConnectedAt string `json:"last_connected_at,omitempty"`
	Detail          string `json:"detail,omitempty"`
}

// FilePath returns the status file location for an agent state directory.
func FilePath(stateDir string) string {
	return filepath.Join(stateDir, FileName)
}

// CredentialPath returns the node private-key path inside stateDir.
func CredentialPath(stateDir string) string {
	return filepath.Join(stateDir, CredentialFileName)
}

// ControlPlaneKeyPath returns the pinned control-plane public-key path.
func ControlPlaneKeyPath(stateDir string) string {
	return filepath.Join(stateDir, ControlPlaneKeyFileName)
}

// NodeIDPath returns the durable node-id path inside stateDir.
func NodeIDPath(stateDir string) string {
	return filepath.Join(stateDir, NodeIDFileName)
}

// BootstrapDir returns the bootstrap-owned state directory beside the identity
// files in stateDir.
func BootstrapDir(stateDir string) string {
	return filepath.Join(stateDir, BootstrapDirName)
}

// EncryptionKeyPath returns the node X25519 private-key path.
func EncryptionKeyPath(stateDir string) string {
	return filepath.Join(stateDir, EncryptionKeyFileName)
}

// CredentialGrantsPath returns the sealed credential-grants file path.
func CredentialGrantsPath(stateDir string) string {
	return filepath.Join(stateDir, CredentialGrantsFileName)
}

// StdoutLogPath returns the native-service stdout log path.
func StdoutLogPath(stateDir string) string {
	return filepath.Join(stateDir, StdoutLogFileName)
}

// StderrLogPath returns the native-service stderr log path.
func StderrLogPath(stateDir string) string {
	return filepath.Join(stateDir, StderrLogFileName)
}

// ArtifactsDir returns the artifact-delivery staging directory.
func ArtifactsDir(stateDir string) string {
	return filepath.Join(stateDir, ArtifactsDirName)
}

// DefaultStateDir returns the canonical per-user node-agent state directory
// shared by the agent, node bootstrap, and status inspection. The agent stores
// its key material here, so every surface must resolve exactly the same path.
func DefaultStateDir(goos, home string, lookup func(string) string) string {
	segments := []string{"vrooli-bridge-agent"}
	if strings.EqualFold(strings.TrimSpace(goos), "windows") {
		segments = []string{"Vrooli", "Bridge", "agent"}
	}
	return platformgo.ResolveUserStateDir(goos, home, lookup, segments...)
}

// OnboardingArtifactsDir returns the canonical directory where a node stages
// prebuilt onboarding artifacts (one subdirectory per onboarding run).
func OnboardingArtifactsDir(goos, home, localAppData string) string {
	if strings.EqualFold(strings.TrimSpace(goos), "windows") {
		if strings.TrimSpace(localAppData) == "" {
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(localAppData, "Vrooli", "Bridge", "bootstrap")
	}
	return filepath.Join(home, ".local", "lib", "vrooli-bridge", "bootstrap")
}

// Read loads the last status document. A missing file is returned as an error
// wrapping os.ErrNotExist.
func Read(stateDir string) (Status, error) {
	payload, err := os.ReadFile(FilePath(stateDir))
	if err != nil {
		return Status{}, err
	}
	var status Status
	if err := json.Unmarshal(payload, &status); err != nil {
		return Status{}, fmt.Errorf("decode node status: %w", err)
	}
	return status, nil
}

// Write publishes status atomically with owner-only permissions.
func Write(stateDir string, status Status, now time.Time) error {
	if strings.TrimSpace(stateDir) == "" {
		return fmt.Errorf("node status state dir is required")
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return fmt.Errorf("create node status dir: %w", err)
	}
	status.Version = StatusVersion
	status.UpdatedAt = now.UTC().Format(time.RFC3339)
	status.UpdatedUnix = now.UTC().Unix()
	status.Detail = boundedDetail(status.Detail)
	payload, err := json.Marshal(status)
	if err != nil {
		return fmt.Errorf("marshal node status: %w", err)
	}
	file, err := os.CreateTemp(stateDir, ".node-status-*.tmp")
	if err != nil {
		return fmt.Errorf("create node status temp file: %w", err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return fmt.Errorf("set node status permissions: %w", err)
	}
	if _, err := file.Write(append(payload, '\n')); err != nil {
		_ = file.Close()
		return fmt.Errorf("write node status: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close node status: %w", err)
	}
	if err := platformgo.AtomicReplace(tempPath, FilePath(stateDir)); err != nil {
		return fmt.Errorf("publish node status: %w", err)
	}
	return nil
}

func boundedDetail(detail string) string {
	detail = strings.Join(strings.Fields(detail), " ")
	if len(detail) > maxDetailLength {
		return detail[:maxDetailLength]
	}
	return detail
}

// Writer serializes updates from the agent's session and heartbeat goroutines
// and remembers the last successful connection time across disconnects.
type Writer struct {
	stateDir        string
	nodeID          string
	controlPlaneURL string
	agentSHA256     string
	now             func() time.Time

	mu              sync.Mutex
	lastConnectedAt string
}

// NewWriter constructs a status writer for one node agent.
func NewWriter(stateDir, nodeID, controlPlaneURL string) *Writer {
	return &Writer{
		stateDir:        stateDir,
		nodeID:          nodeID,
		controlPlaneURL: controlPlaneURL,
		now:             time.Now,
	}
}

// SetIdentity updates the durable node id after pairing completes.
func (w *Writer) SetIdentity(nodeID string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.nodeID = nodeID
}

// WithClock overrides the time source for tests.
func (w *Writer) WithClock(now func() time.Time) *Writer {
	if w != nil && now != nil {
		w.now = now
	}
	return w
}

// Set records a non-connected lifecycle state (starting, pairing, etc.).
func (w *Writer) Set(state, detail string) error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writeLocked(state, detail, false)
}

// Connected records a live dial-out channel and refreshes the timestamp.
func (w *Writer) Connected() error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writeLocked(StateConnected, "", true)
}

// Disconnected records a lost channel while preserving the last connected time.
func (w *Writer) Disconnected(detail string) error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writeLocked(StateDisconnected, detail, false)
}

func (w *Writer) writeLocked(state, detail string, markConnected bool) error {
	now := w.now().UTC()
	if markConnected {
		w.lastConnectedAt = now.Format(time.RFC3339)
	}
	status := Status{
		State:           state,
		PID:             os.Getpid(),
		AgentSHA256:     w.agentSHA256,
		NodeID:          w.nodeID,
		ControlPlaneURL: w.controlPlaneURL,
		LastConnectedAt: w.lastConnectedAt,
		Detail:          detail,
	}
	return Write(w.stateDir, status, now)
}
