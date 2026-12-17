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
)

const (
	// StatusVersion is the local status document schema version.
	StatusVersion = "v1"
	// FileName is the status file inside the agent state directory.
	FileName = "node-status.json"

	StateStarting     = "starting"
	StatePairing      = "pairing"
	StateConnected    = "connected"
	StateDisconnected = "disconnected"
)

const maxDetailLength = 240

// Status is the durable local connection record. Timestamps are both ISO text
// (for humans) and Unix seconds (for shell/PowerShell freshness checks).
type Status struct {
	Version         string `json:"version"`
	State           string `json:"state"`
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
	if err := os.Rename(tempPath, FilePath(stateDir)); err != nil {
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
		NodeID:          w.nodeID,
		ControlPlaneURL: w.controlPlaneURL,
		LastConnectedAt: w.lastConnectedAt,
		Detail:          detail,
	}
	return Write(w.stateDir, status, now)
}
