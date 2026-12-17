package nodebootstrap

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	nodestate "github.com/vrooli/platform-go/nodestate"
)

const nodeStatusFreshSeconds = 120

// NodeStatus is the read-only local node state returned by `vrooli node
// status`. It combines the agent-owned node-status record with the pairing
// state files without contacting the control plane or interpreting service
// liveness as ONLINE.
type NodeStatus struct {
	StateDir        string `json:"state_dir"`
	StatusFile      string `json:"status_file"`
	State           string `json:"state"`
	NodeID          string `json:"node_id,omitempty"`
	ControlPlaneURL string `json:"control_plane_url,omitempty"`
	UpdatedAt       string `json:"updated_at,omitempty"`
	UpdatedUnix     int64  `json:"updated_unix,omitempty"`
	LastConnectedAt string `json:"last_connected_at,omitempty"`
	Detail          string `json:"detail,omitempty"`
	Fresh           bool   `json:"fresh"`
	PairingComplete bool   `json:"pairing_complete"`
	PinPresent      bool   `json:"pin_present"`
}

// StateDirFromRuntime resolves the canonical default state directory using a
// Runtime's captured environment and home.
func StateDirFromRuntime(rt Runtime) string {
	rt = rt.withDefaults()
	if override := strings.TrimSpace(rt.getenv("BRIDGE_AGENT_STATE_DIR")); override != "" {
		return expandHome(override, rt.Home)
	}
	return DefaultStateDir(rt.GOOS, rt.Home, rt.getenv)
}

// ReadNodeStatus reads local node state from stateDir. A missing status file
// is not an error: it reports an unknown state while still exposing pairing
// file presence. Corrupt status JSON is an error so operators see the fault.
func ReadNodeStatus(stateDir string, now time.Time) (NodeStatus, error) {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return NodeStatus{}, fmt.Errorf("node state directory is required")
	}
	statusFile := filepath.Join(stateDir, "node-status.json")
	result := NodeStatus{
		StateDir:   stateDir,
		StatusFile: statusFile,
	}
	raw, err := nodestate.Read(stateDir)
	switch {
	case err == nil:
		result.State = raw.State
		result.NodeID = strings.TrimSpace(raw.NodeID)
		result.ControlPlaneURL = raw.ControlPlaneURL
		result.UpdatedAt = raw.UpdatedAt
		result.UpdatedUnix = raw.UpdatedUnix
		result.LastConnectedAt = raw.LastConnectedAt
		result.Detail = raw.Detail
	case !errors.Is(err, os.ErrNotExist):
		return NodeStatus{}, fmt.Errorf("read %s: %w", statusFile, err)
	}
	if result.NodeID == "" {
		result.NodeID = readTrim(filepath.Join(stateDir, "node_id"))
	}
	pinPath := filepath.Join(stateDir, "control_plane.pub")
	result.PinPresent = fileNonEmpty(pinPath)
	result.PairingComplete = result.NodeID != "" && result.PinPresent
	result.Fresh = result.State == nodestate.StateConnected && result.UpdatedUnix >= now.Unix()-nodeStatusFreshSeconds
	return result, nil
}
