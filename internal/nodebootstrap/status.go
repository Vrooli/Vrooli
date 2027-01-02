package nodebootstrap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/api-core/storage"
	platformgo "github.com/vrooli/platform-go"
	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

const nodeStatusFreshSeconds = 120

// Node check statuses form the local health vocabulary rendered by `vrooli
// node status`. A fail makes the node unhealthy; warn/unknown are surfaced but
// do not fail `--check`.
const (
	NodeCheckOK      = "ok"
	NodeCheckWarn    = "warn"
	NodeCheckFail    = "fail"
	NodeCheckUnknown = "unknown"
)

// NodeCheck is one operational check over durable node state and native host
// evidence. Remediation is an exact next command when one applies.
type NodeCheck struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Detail      string `json:"detail"`
	Remediation string `json:"remediation,omitempty"`
}

// ServiceQuery describes the installed node-agent service entry for probing.
type ServiceQuery struct {
	Manager string
	Name    string
	Path    string
}

// ServiceObservation is the read-only service-manager result.
type ServiceObservation struct {
	Running bool
	Enabled bool
	State   string
	Detail  string
}

// NodeInspectOptions supplies the host context and optional service probe used
// by InspectNodeStatus. Empty fields degrade to runtime defaults; a nil probe
// uses the shared platform-go native service status implementation.
type NodeInspectOptions struct {
	Home         string
	GOOS         string
	ServiceProbe func(ServiceQuery) (ServiceObservation, error)
}

// NodeStatus is the read-only local node state returned by `vrooli node
// status`. It combines the agent-owned node-status record with the pairing
// state files without contacting the control plane or interpreting service
// liveness as ONLINE.
type NodeStatus struct {
	AgentSHA256     string `json:"agent_sha256,omitempty"`
	reportedNodeID  string
	StateDir        string       `json:"state_dir"`
	StatusFile      string       `json:"status_file"`
	State           string       `json:"state"`
	NodeID          string       `json:"node_id,omitempty"`
	NodeName        string       `json:"node_name,omitempty"`
	SetupProfile    string       `json:"setup_profile,omitempty"`
	ControlPlaneURL string       `json:"control_plane_url,omitempty"`
	UpdatedAt       string       `json:"updated_at,omitempty"`
	UpdatedUnix     int64        `json:"updated_unix,omitempty"`
	LastConnectedAt string       `json:"last_connected_at,omitempty"`
	SourceRoot      string       `json:"source_root,omitempty"`
	Release         *NodeRelease `json:"release,omitempty"`
	Detail          string       `json:"detail,omitempty"`
	LastJoinOutcome string       `json:"last_join_outcome,omitempty"`
	LastJoinAt      string       `json:"last_join_at,omitempty"`
	LastJoinStep    string       `json:"last_join_step,omitempty"`
	LastJoinDetail  string       `json:"last_join_detail,omitempty"`
	Fresh           bool         `json:"fresh"`
	PairingComplete bool         `json:"pairing_complete"`
	PinPresent      bool         `json:"pin_present"`
	Healthy         bool         `json:"healthy"`
	Checks          []NodeCheck  `json:"checks,omitempty"`
	NextSteps       []string     `json:"next_steps,omitempty"`
}

// NodeRelease is the installed release identity recorded by the authenticated
// release installer. It is distinct from the agent status record: the receipt
// describes what was installed, while node status describes whether it runs.
type NodeRelease struct {
	RuntimeSHA256   string `json:"manifest_sha256,omitempty"`
	PreviousSHA256  string `json:"previous_manifest_sha256,omitempty"`
	runtimeIdentity releaseinstall.RuntimeIdentity
	Version         string `json:"version"`
	Channel         string `json:"channel,omitempty"`
	Revision        string `json:"revision,omitempty"`
	Dirty           bool   `json:"dirty,omitempty"`
	InstalledAt     string `json:"installed_at,omitempty"`
	SourceRoot      string `json:"source_root,omitempty"`
	SourceDigest    string `json:"source_digest,omitempty"`
	SetupProfile    string `json:"setup_profile,omitempty"`
}

// StateDirFromRuntime resolves the canonical default state directory using a
// Runtime's captured environment and home.
func StateDirFromRuntime(rt Runtime) string {
	rt = rt.withDefaults()
	if override := strings.TrimSpace(rt.getenv("BRIDGE_AGENT_STATE_DIR")); override != "" {
		return expandHome(override, rt.Home)
	}
	return nodestate.DefaultStateDir(rt.GOOS, rt.Home, rt.getenv)
}

// ReadNodeStatus reads local node state from stateDir. A missing status file
// is not an error: it reports an unknown state while still exposing pairing
// file presence. Corrupt status JSON is an error so operators see the fault.
// Saved join intent, when readable, supplies node name/profile and a fallback
// control-plane URL; join intent faults are surfaced by InspectNodeStatus.
func ReadNodeStatus(stateDir string, now time.Time) (NodeStatus, error) {
	status, err := readBaseNodeStatus(stateDir, now)
	if err != nil {
		return NodeStatus{}, err
	}
	if cfg, ok, cfgErr := LoadJoinConfig(stateDir); cfgErr == nil && ok {
		applyConfigToNodeStatus(&status, cfg)
	}
	return status, nil
}

// InspectNodeStatus adds operational checks, a health verdict, and exact
// remediation steps to the local node state. It never contacts the control
// plane; online evidence is the agent-owned fresh connected record.
func InspectNodeStatus(stateDir string, now time.Time, opts NodeInspectOptions) (NodeStatus, error) {
	status, err := readBaseNodeStatus(stateDir, now)
	if err != nil {
		return NodeStatus{}, err
	}
	var checks []NodeCheck
	configErr := ""
	if cfg, ok, cfgErr := LoadJoinConfig(stateDir); cfgErr != nil {
		configErr = cfgErr.Error()
	} else if ok {
		applyConfigToNodeStatus(&status, cfg)
		addNodeCheck(&checks, checkControlPlaneTarget(status, cfg))
		if cfg.SetupProfile != "" {
			if _, profileErr := setupcontract.Resolve(cfg.SetupProfile); profileErr != nil {
				addNodeCheck(&checks, NodeCheck{
					ID:          "config",
					Status:      NodeCheckFail,
					Detail:      fmt.Sprintf("saved join profile is invalid: %v", profileErr),
					Remediation: "fix or remove " + JoinConfigPath(stateDir),
				})
			}
		}
	}
	if configErr != "" {
		addNodeCheck(&checks, NodeCheck{ID: "config", Status: NodeCheckFail, Detail: configErr, Remediation: "fix or remove " + JoinConfigPath(stateDir)})
	}
	report, reportOK, reportErr := ReadBootstrapReport(stateDir)
	if reportErr == nil && reportOK {
		status.LastJoinOutcome = report.Outcome
		status.LastJoinAt = report.FinishedAt
		if status.LastJoinAt == "" {
			status.LastJoinAt = report.StartedAt
		}
		if report.Outcome == BootstrapOutcomeFailed {
			status.LastJoinStep = report.FailureStep
			status.LastJoinDetail = report.FailureDetail
			if details := strings.TrimSpace(report.FailureDetail); details != "" && report.FailureStep != "" {
				status.LastJoinDetail = report.FailureStep + ": " + details
			}
		} else if report.Outcome == BootstrapOutcomeRunning {
			status.LastJoinStep = report.FailureStep
			if status.LastJoinStep == "" && len(report.Steps) > 0 {
				status.LastJoinStep = report.Steps[len(report.Steps)-1].ID
			}
			status.LastJoinDetail = "last join did not record completion"
		}
		if status.ControlPlaneURL == "" {
			status.ControlPlaneURL = report.ControlPlaneURL
		}
	}
	addNodeCheck(&checks, checkPairing(status))
	addNodeCheck(&checks, checkNodeIdentity(status))
	addNodeCheck(&checks, checkStatusRecord(status, stateDir))
	addNodeCheck(&checks, checkBootstrapReport(stateDir, status, report, reportOK, reportErr))
	addNodeCheck(&checks, checkStateDirPermissions(stateDir, opts))
	releaseCheck := checkReleaseReceipt(&status, opts)
	sourceCheck := checkSourceRoot(&status, opts)
	addNodeCheck(&checks, sourceCheck)
	for _, item := range checkService(status, opts) {
		addNodeCheck(&checks, item)
	}
	if status.Release != nil && status.Release.RuntimeSHA256 != "" {
		addNodeCheck(&checks, NodeCheck{ID: "setup", Status: NodeCheckOK, Detail: "Minimal connection installed. No separate workstation setup selected."})
	} else {
		addNodeCheck(&checks, checkSetupSentinel(stateDir))
	}
	addNodeCheck(&checks, checkRuntimeArtifacts(status, opts))
	addNodeCheck(&checks, checkAgentBinary(status, opts))
	addNodeCheck(&checks, releaseCheck)
	status.Checks = checks
	status.Healthy = true
	for _, item := range checks {
		if item.Status == NodeCheckFail {
			status.Healthy = false
		}
		if remediation := strings.TrimSpace(item.Remediation); remediation != "" && item.Status != NodeCheckOK {
			status.NextSteps = appendUnique(status.NextSteps, remediation)
		}
	}
	return status, nil
}

func readBaseNodeStatus(stateDir string, now time.Time) (NodeStatus, error) {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return NodeStatus{}, fmt.Errorf("node state directory is required")
	}
	statusFile := nodestate.FilePath(stateDir)
	result := NodeStatus{
		StateDir:   stateDir,
		StatusFile: statusFile,
	}
	raw, err := nodestate.Read(stateDir)
	switch {
	case err == nil:
		result.State = raw.State
		result.NodeID = strings.TrimSpace(raw.NodeID)
		result.reportedNodeID = result.NodeID
		result.AgentSHA256 = raw.AgentSHA256
		result.ControlPlaneURL = raw.ControlPlaneURL
		result.UpdatedAt = raw.UpdatedAt
		result.UpdatedUnix = raw.UpdatedUnix
		result.LastConnectedAt = raw.LastConnectedAt
		result.Detail = raw.Detail
	case !errors.Is(err, os.ErrNotExist):
		return NodeStatus{}, fmt.Errorf("read %s: %w", statusFile, err)
	}
	if result.NodeID == "" {
		result.NodeID = readTrim(nodestate.NodeIDPath(stateDir))
	}
	pinPath := nodestate.ControlPlaneKeyPath(stateDir)
	result.PinPresent = fileNonEmpty(pinPath)
	result.PairingComplete = result.NodeID != "" && result.PinPresent
	result.Fresh = result.State == nodestate.StateConnected && result.UpdatedUnix >= now.Unix()-nodeStatusFreshSeconds && result.UpdatedUnix <= now.Unix()
	return result, nil
}

func applyConfigToNodeStatus(status *NodeStatus, cfg JoinConfig) {
	if cfg.NodeName != "" {
		status.NodeName = cfg.NodeName
	}
	if cfg.SetupProfile != "" {
		status.SetupProfile = cfg.SetupProfile
	}
	if status.ControlPlaneURL == "" {
		status.ControlPlaneURL = cfg.ControlPlaneURL
	}
}

func addNodeCheck(checks *[]NodeCheck, item NodeCheck) {
	for _, existing := range *checks {
		if existing.ID == item.ID {
			return
		}
	}
	*checks = append(*checks, item)
}

func appendUnique(items []string, value string) []string {
	for _, existing := range items {
		if existing == value {
			return items
		}
	}
	return append(items, value)
}

func joinRemediation(controlPlaneURL string) string {
	url := strings.TrimSpace(controlPlaneURL)
	if url == "" {
		url = "<CONTROL_PLANE_URL>"
	}
	return "vrooli node join --control-plane-url " + url
}

func checkPairing(status NodeStatus) NodeCheck {
	if status.PairingComplete {
		return NodeCheck{ID: "pairing", Status: NodeCheckOK, Detail: "paired as " + status.NodeID + " with pinned control-plane key"}
	}
	var missing []string
	if status.NodeID == "" {
		missing = append(missing, "node_id missing")
	}
	if !status.PinPresent {
		missing = append(missing, nodestate.ControlPlaneKeyFileName+" missing")
	}
	return NodeCheck{
		ID:          "pairing",
		Status:      NodeCheckFail,
		Detail:      "incomplete pairing: " + strings.Join(missing, ", "),
		Remediation: joinRemediation(status.ControlPlaneURL),
	}
}

func checkControlPlaneTarget(status NodeStatus, cfg JoinConfig) NodeCheck {
	configured := strings.TrimRight(strings.TrimSpace(cfg.ControlPlaneURL), "/")
	observed := strings.TrimRight(strings.TrimSpace(status.ControlPlaneURL), "/")
	if configured == "" || observed == "" {
		return NodeCheck{ID: "target", Status: NodeCheckOK, Detail: "control-plane target is not recorded in both join config and agent status"}
	}
	if configured == observed {
		return NodeCheck{ID: "target", Status: NodeCheckOK, Detail: "agent status matches the saved control-plane target"}
	}
	return NodeCheck{
		ID:          "target",
		Status:      NodeCheckFail,
		Detail:      fmt.Sprintf("agent status target %q differs from saved join target %q", observed, configured),
		Remediation: joinRemediation(configured),
	}
}

func checkNodeIdentity(status NodeStatus) NodeCheck {
	fileID := strings.TrimSpace(readTrim(nodestate.NodeIDPath(status.StateDir)))
	switch {
	case status.NodeID == "" && fileID == "":
		return NodeCheck{ID: "identity", Status: NodeCheckWarn, Detail: "node identity has not been recorded yet"}
	case status.NodeID == "" || fileID == "":
		return NodeCheck{ID: "identity", Status: NodeCheckWarn, Detail: "node identity records are incomplete (node-status record and node_id file must both be present)"}
	case status.NodeID != fileID:
		return NodeCheck{
			ID:          "identity",
			Status:      NodeCheckFail,
			Detail:      fmt.Sprintf("node-status.json records node %q but node_id file records %q", status.NodeID, fileID),
			Remediation: joinRemediation(status.ControlPlaneURL),
		}
	default:
		return NodeCheck{ID: "identity", Status: NodeCheckOK, Detail: "node-status record matches node_id file"}
	}
}

func checkStatusRecord(status NodeStatus, stateDir string) NodeCheck {
	remediation := joinRemediation(status.ControlPlaneURL)
	switch {
	case status.State == "":
		return NodeCheck{ID: "status", Status: NodeCheckFail, Detail: "no agent node-status record at " + nodestate.FilePath(stateDir), Remediation: remediation}
	case status.State != nodestate.StateConnected:
		return NodeCheck{ID: "status", Status: NodeCheckFail, Detail: fmt.Sprintf("agent state is %s (updated %s)", status.State, status.UpdatedAt), Remediation: remediation}
	case !status.Fresh:
		return NodeCheck{ID: "status", Status: NodeCheckFail, Detail: fmt.Sprintf("connected record is stale (updated %s; freshness window %ds)", status.UpdatedAt, nodeStatusFreshSeconds), Remediation: remediation}
	default:
		return NodeCheck{ID: "status", Status: NodeCheckOK, Detail: "agent connected with a fresh status record"}
	}
}

func checkBootstrapReport(stateDir string, status NodeStatus, report BootstrapReport, ok bool, readErr error) NodeCheck {
	if readErr != nil {
		return NodeCheck{
			ID:          "last-join",
			Status:      NodeCheckFail,
			Detail:      "bootstrap report unreadable: " + readErr.Error(),
			Remediation: joinRemediation(status.ControlPlaneURL),
		}
	}
	if !ok {
		return NodeCheck{ID: "last-join", Status: NodeCheckOK, Detail: "no node join report recorded at " + BootstrapReportPath(stateDir) + " (manual setup or earlier install)"}
	}
	switch report.Outcome {
	case BootstrapOutcomeSuccess:
		return NodeCheck{ID: "last-join", Status: NodeCheckOK, Detail: "last join succeeded at " + report.FinishedAt}
	case BootstrapOutcomeFailed:
		detail := "last join failed"
		if report.FailureStep != "" {
			detail += " at " + report.FailureStep
		}
		if report.FailureDetail != "" {
			detail += ": " + report.FailureDetail
		}
		return NodeCheck{ID: "last-join", Status: NodeCheckFail, Detail: detail, Remediation: joinRemediation(status.ControlPlaneURL)}
	case BootstrapOutcomeRunning:
		step := report.FailureStep
		if step == "" && len(report.Steps) > 0 {
			step = report.Steps[len(report.Steps)-1].ID
		}
		detail := "last join did not record completion"
		if step != "" {
			detail += " (interrupted at " + step + ")"
		}
		return NodeCheck{ID: "last-join", Status: NodeCheckWarn, Detail: detail, Remediation: joinRemediation(status.ControlPlaneURL)}
	default:
		return NodeCheck{ID: "last-join", Status: NodeCheckWarn, Detail: fmt.Sprintf("bootstrap report has unknown outcome %q", report.Outcome)}
	}
}

func checkStateDirPermissions(stateDir string, opts NodeInspectOptions) NodeCheck {
	goos := strings.TrimSpace(opts.GOOS)
	if goos == "" {
		goos = runtime.GOOS
	}
	info, err := os.Lstat(stateDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return NodeCheck{ID: "state-dir", Status: NodeCheckWarn, Detail: "state directory does not exist yet: " + stateDir}
		}
		return NodeCheck{ID: "state-dir", Status: NodeCheckFail, Detail: "inspect state directory: " + err.Error()}
	}
	if !info.IsDir() {
		return NodeCheck{ID: "state-dir", Status: NodeCheckFail, Detail: "state path is not a directory: " + stateDir}
	}
	if goos == platformWindows {
		if runtime.GOOS != platformWindows {
			return NodeCheck{ID: "state-dir", Status: NodeCheckUnknown, Detail: "Windows permissions require a native check"}
		}
		if err := storage.VerifyPrivateDirectory(stateDir, info); err != nil {
			return NodeCheck{ID: "state-dir", Status: NodeCheckFail, Detail: "Private Windows access could not be confirmed: " + err.Error()}
		}
		return NodeCheck{ID: "state-dir", Status: NodeCheckOK, Detail: "Windows owner and private grants verified"}
	}
	if info.Mode().Perm()&0o077 != 0 {
		return NodeCheck{
			ID:          "state-dir",
			Status:      NodeCheckWarn,
			Detail:      "state directory is accessible to group/other (mode " + fmt.Sprintf("%04o", info.Mode().Perm()) + "): " + stateDir,
			Remediation: "chmod 700 " + stateDir,
		}
	}
	return NodeCheck{ID: "state-dir", Status: NodeCheckOK, Detail: "state directory is owner-only: " + stateDir}
}

func checkSourceRoot(status *NodeStatus, opts NodeInspectOptions) NodeCheck {
	if status.Release != nil && status.Release.RuntimeSHA256 != "" {
		return NodeCheck{ID: "source", Status: NodeCheckOK, Detail: "Verified release contracts available without a checkout"}
	}
	home := strings.TrimSpace(opts.Home)
	if home == "" {
		return NodeCheck{ID: "source", Status: NodeCheckUnknown, Detail: "home directory not available; source root not inspected"}
	}
	pointer := repocontract.SourceRootPointerPath(home)
	raw, err := os.ReadFile(pointer)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return NodeCheck{ID: "source", Status: NodeCheckWarn, Detail: "no release source-root pointer at " + pointer + " (source may be a manual checkout)"}
		}
		return NodeCheck{ID: "source", Status: NodeCheckFail, Detail: "read source-root pointer: " + err.Error(), Remediation: joinRemediation(status.ControlPlaneURL)}
	}
	root := strings.TrimSpace(string(raw))
	if root == "" {
		return NodeCheck{ID: "source", Status: NodeCheckFail, Detail: "source-root pointer is empty: " + pointer, Remediation: joinRemediation(status.ControlPlaneURL)}
	}
	status.SourceRoot = root
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return NodeCheck{ID: "source", Status: NodeCheckFail, Detail: "release source root is missing: " + root, Remediation: joinRemediation(status.ControlPlaneURL)}
	}
	if _, err := os.Stat(repocontract.ContractPath(root)); err != nil {
		return NodeCheck{ID: "source", Status: NodeCheckFail, Detail: "release source root is missing .vrooli/repo-contract.json: " + root, Remediation: joinRemediation(status.ControlPlaneURL)}
	}
	return NodeCheck{ID: "source", Status: NodeCheckOK, Detail: "release source root present at " + root}
}

func checkService(status NodeStatus, opts NodeInspectOptions) []NodeCheck {
	home := strings.TrimSpace(opts.Home)
	if release := status.Release; release != nil && release.RuntimeSHA256 != "" {
		rt := DefaultRuntime()
		rt.Home = home
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := verifyManagedRegistration(ctx, rt, release.runtimeIdentity, status); err != nil {
			return []NodeCheck{{ID: "service", Status: NodeCheckFail, Detail: err.Error()}}
		}
		return []NodeCheck{
			{ID: "service", Status: NodeCheckOK, Detail: "The verified Bridge task is running for this account."},
			{ID: "autostart", Status: NodeCheckOK, Detail: "The verified task is enabled at startup."},
		}
	}
	if home == "" {
		return []NodeCheck{{ID: "service", Status: NodeCheckUnknown, Detail: "home directory not available; install ledger not inspected"}}
	}
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		return []NodeCheck{{ID: "service", Status: NodeCheckWarn, Detail: "install ledger unreadable: " + err.Error()}}
	}
	entry, found := findAgentServiceEntry(record)
	if !found {
		if status.PairingComplete {
			return []NodeCheck{{ID: "service", Status: NodeCheckFail, Detail: "no node-agent service is recorded in the install ledger", Remediation: joinRemediation(status.ControlPlaneURL)}}
		}
		return []NodeCheck{{ID: "service", Status: NodeCheckWarn, Detail: "no node-agent service is recorded yet"}}
	}
	if path := strings.TrimSpace(entry.Path); path != "" {
		if info, statErr := os.Stat(path); statErr != nil || info.IsDir() {
			return []NodeCheck{{ID: "service", Status: NodeCheckFail, Detail: "service definition is missing at " + path, Remediation: joinRemediation(status.ControlPlaneURL)}}
		}
	}
	if systemScopeServicePath(entry.Path) {
		if status.Fresh {
			return []NodeCheck{{ID: "service", Status: NodeCheckOK, Detail: "system-scope service definition present at " + entry.Path + "; liveness proven by fresh connected status"}}
		}
		return []NodeCheck{{ID: "service", Status: NodeCheckWarn, Detail: "system-scope service definition present at " + entry.Path + "; running state is verified by the agent online status"}}
	}
	serviceName := strings.TrimSpace(entry.ServiceName)
	if serviceName == "" {
		serviceName = displayServiceName(entry)
	}
	query := ServiceQuery{Manager: entry.ServiceManager, Name: serviceName, Path: entry.Path}
	probe := opts.ServiceProbe
	if probe == nil {
		probe = defaultServiceProbe
	}
	observation, probeErr := probe(query)
	if probeErr != nil {
		return []NodeCheck{{ID: "service", Status: NodeCheckWarn, Detail: "service status unavailable: " + probeErr.Error()}}
	}
	serviceCheck := NodeCheck{ID: "service", Status: NodeCheckOK, Detail: fmt.Sprintf("service %s is running", displayServiceName(entry))}
	if !observation.Running {
		state := observation.State
		if state == "" {
			state = "stopped"
		}
		detail := fmt.Sprintf("service %s is not running (state=%s", displayServiceName(entry), state)
		if observation.Detail != "" {
			detail += "; " + observation.Detail
		}
		serviceCheck = NodeCheck{ID: "service", Status: NodeCheckFail, Detail: detail + ")", Remediation: joinRemediation(status.ControlPlaneURL)}
	}
	autostart := NodeCheck{ID: "autostart", Status: NodeCheckOK, Detail: "service is enabled for auto-start"}
	if !observation.Enabled {
		autostart = NodeCheck{ID: "autostart", Status: NodeCheckFail, Detail: "service is not enabled for auto-start", Remediation: joinRemediation(status.ControlPlaneURL)}
	}
	return []NodeCheck{serviceCheck, autostart}
}

func findAgentServiceEntry(record cliinstall.InstallRecord) (cliinstall.InstallEntry, bool) {
	for _, entry := range record.Entries {
		if entry.Kind != cliinstall.EntryService {
			continue
		}
		if isAgentServiceName(entry.ServiceName) || isAgentServiceName(filepath.Base(strings.ReplaceAll(entry.Path, "\\", "/"))) {
			return entry, true
		}
	}
	return cliinstall.InstallEntry{}, false
}

func isAgentServiceName(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.TrimSuffix(name, ".service")
	agent := nodestate.AgentServiceName
	return name == agent || strings.HasSuffix(name, "."+agent)
}

func displayServiceName(entry cliinstall.InstallEntry) string {
	if name := strings.TrimSpace(entry.ServiceName); name != "" {
		return name
	}
	return filepath.Base(strings.ReplaceAll(strings.TrimSpace(entry.Path), "\\", "/"))
}

func systemScopeServicePath(path string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(path), "\\", "/"))
	return strings.HasPrefix(normalized, "/library/launchdaemons/") || strings.HasPrefix(normalized, "/etc/systemd/system/")
}

func defaultServiceProbe(query ServiceQuery) (ServiceObservation, error) {
	result, err := platformgo.NativeServiceStatus(platformgo.NativeServiceOptions{
		Name:       query.Name,
		Path:       query.Path,
		User:       !systemScopeServicePath(query.Path),
		Executable: "",
		Args:       nil,
		Kind:       platformgo.KindDaemon,
	})
	if err != nil {
		return ServiceObservation{}, err
	}
	if result.State == platformgo.ServiceStateUnknown {
		detail := strings.TrimSpace(result.Evidence.Detail)
		if detail == "" {
			detail = "service manager did not report a state"
		}
		return ServiceObservation{}, fmt.Errorf("%s", detail)
	}
	return ServiceObservation{
		Running: result.Running,
		Enabled: result.Enabled,
		State:   string(result.State),
		Detail:  strings.TrimSpace(result.Evidence.Detail),
	}, nil
}

func checkSetupSentinel(stateDir string) NodeCheck {
	entries, _ := os.ReadDir(nodestate.BootstrapDir(stateDir))
	count := 0
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasPrefix(name, "setup-") && strings.HasSuffix(name, ".done") {
			count++
		}
	}
	if count == 0 {
		return NodeCheck{ID: "setup", Status: NodeCheckWarn, Detail: "no completed setup sentinel found (setup may have been skipped)"}
	}
	return NodeCheck{ID: "setup", Status: NodeCheckOK, Detail: fmt.Sprintf("setup completed (%d recorded identity sentinel(s))", count)}
}

func checkRuntimeArtifacts(status NodeStatus, opts NodeInspectOptions) NodeCheck {
	home := strings.TrimSpace(opts.Home)
	if home == "" {
		return NodeCheck{ID: "runtime", Status: NodeCheckUnknown, Detail: "home directory not available; runtime artifacts not inspected"}
	}
	goos := strings.TrimSpace(opts.GOOS)
	if goos == "" {
		goos = runtime.GOOS
	}
	binDir := publicbundle.RuntimeBinDir(home)
	if status.Release != nil && status.Release.RuntimeSHA256 != "" {
		binDir = status.Release.runtimeIdentity.InstallDir
	}
	vrooliName, _, _ := publicbundle.Paths(publicbundle.Target{OS: goos}, false)
	cli := filepath.Join(binDir, vrooliName)
	if !fileNonEmpty(cli) {
		return NodeCheck{ID: "runtime", Status: NodeCheckFail, Detail: "Vrooli CLI is missing at " + cli, Remediation: joinRemediation(status.ControlPlaneURL)}
	}
	watchdog, loop, loopManifest := prebuiltSupportPathsFor(goos, binDir)
	var missing []string
	for _, path := range []string{watchdog, loop, loopManifest} {
		if !fileNonEmpty(path) {
			missing = append(missing, filepath.Base(path))
		}
	}
	if len(missing) == 0 {
		return NodeCheck{ID: "runtime", Status: NodeCheckOK, Detail: "Vrooli CLI and host safeguard artifacts are present in " + binDir}
	}
	detail := "Vrooli CLI present; host safeguard artifacts missing: " + strings.Join(missing, ", ")
	if strings.EqualFold(strings.TrimSpace(status.SetupProfile), setupcontract.ProfileMinimal) {
		return NodeCheck{ID: "runtime", Status: NodeCheckFail, Detail: detail, Remediation: joinRemediation(status.ControlPlaneURL)}
	}
	return NodeCheck{ID: "runtime", Status: NodeCheckWarn, Detail: detail}
}

func checkAgentBinary(status NodeStatus, opts NodeInspectOptions) NodeCheck {
	home := strings.TrimSpace(opts.Home)
	if home == "" {
		return NodeCheck{ID: "agent-binary", Status: NodeCheckUnknown, Detail: "home directory not available; agent binary not inspected"}
	}
	if release := status.Release; release != nil && release.RuntimeSHA256 != "" {
		digest := release.runtimeIdentity.AgentSHA256
		if digest == "" || status.Fresh && (status.AgentSHA256 != digest || status.reportedNodeID == "" || status.reportedNodeID != readTrim(nodestate.NodeIDPath(status.StateDir))) {
			return NodeCheck{ID: "agent-binary", Status: NodeCheckFail, Detail: "The running agent is not confirmed for this release", Remediation: joinRemediation(status.ControlPlaneURL)}
		}
		if !status.Fresh {
			return NodeCheck{ID: "agent-binary", Status: NodeCheckUnknown, Detail: "Installed agent verified. Waiting for a fresh connection."}
		}
		return NodeCheck{ID: "agent-binary", Status: NodeCheckOK, Detail: "Connected agent matches the selected release"}
	}
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		return NodeCheck{ID: "agent-binary", Status: NodeCheckUnknown, Detail: "install ledger unreadable; agent binary not inspected"}
	}
	goos := strings.TrimSpace(opts.GOOS)
	if goos == "" {
		goos = runtime.GOOS
	}
	_, _, agentName := publicbundle.Paths(publicbundle.Target{OS: goos}, false)
	agentBase := strings.ToLower(strings.TrimSuffix(agentName, filepath.Ext(agentName)))
	var checked int
	var missing []string
	for _, entry := range record.Entries {
		if entry.Kind != cliinstall.EntryBinary || entry.Scope != cliinstall.ScopeAgent {
			continue
		}
		base := strings.ToLower(filepath.Base(strings.ReplaceAll(entry.Path, "\\", "/")))
		if !strings.Contains(base, agentBase) {
			continue
		}
		checked++
		if !fileNonEmpty(entry.Path) {
			missing = append(missing, entry.Path)
		}
	}
	if checked == 0 {
		return NodeCheck{ID: "agent-binary", Status: NodeCheckUnknown, Detail: "no node-agent binary recorded in the install ledger"}
	}
	if len(missing) > 0 {
		return NodeCheck{ID: "agent-binary", Status: NodeCheckFail, Detail: "recorded node-agent binary missing: " + strings.Join(missing, ", "), Remediation: joinRemediation(status.ControlPlaneURL)}
	}
	return NodeCheck{ID: "agent-binary", Status: NodeCheckOK, Detail: fmt.Sprintf("%d recorded node-agent binary path(s) present", checked)}
}

func checkReleaseReceipt(status *NodeStatus, opts NodeInspectOptions) NodeCheck {
	home := strings.TrimSpace(opts.Home)
	if home == "" {
		return NodeCheck{ID: "release", Status: NodeCheckUnknown, Detail: "home directory not available; release receipt not inspected"}
	}
	receipt, ok, err := releaseinstall.ReadReceipt(home)
	if err != nil {
		return NodeCheck{
			ID:          "release",
			Status:      NodeCheckFail,
			Detail:      "release receipt unreadable: " + err.Error(),
			Remediation: joinRemediation(status.ControlPlaneURL),
		}
	}
	if !ok {
		return NodeCheck{
			ID:     "release",
			Status: NodeCheckOK,
			Detail: "no release receipt at " + releaseinstall.ReceiptPath(home) + " (manual source install or pre-provenance release)",
		}
	}
	var identity releaseinstall.RuntimeIdentity
	if receipt.Runtime != nil {
		verified, ok, err := releaseinstall.VerifiedRuntime(context.Background(), home)
		receipt = verified.Receipt
		identity = verified
		if err != nil || !ok {
			return NodeCheck{ID: "release", Status: NodeCheckFail, Detail: "The selected managed release could not be verified"}
		}
	}
	status.Release = &NodeRelease{
		Version:      receipt.Version,
		Channel:      receipt.Channel,
		Revision:     receipt.Revision,
		Dirty:        receipt.Dirty,
		InstalledAt:  receipt.InstalledAt,
		SourceRoot:   receipt.SourceRoot,
		SourceDigest: receipt.SourceDigest,
		SetupProfile: receipt.SetupProfile,
	}
	if receipt.Runtime != nil {
		status.Release.RuntimeSHA256 = receipt.Runtime.ManifestSHA256
		status.Release.PreviousSHA256 = receipt.Runtime.PreviousSHA256
		status.Release.runtimeIdentity = identity
	}
	detail := "installed release " + receipt.Version
	var parts []string
	if receipt.Channel != "" {
		parts = append(parts, receipt.Channel)
	}
	if revision := shortReleaseRevision(receipt.Revision, receipt.Dirty); revision != "" {
		parts = append(parts, "revision "+revision)
	}
	if len(parts) > 0 {
		detail += " (" + strings.Join(parts, ", ") + ")"
	}
	return NodeCheck{ID: "release", Status: NodeCheckOK, Detail: detail}
}

func shortReleaseRevision(revision string, dirty bool) string {
	revision = strings.TrimSpace(revision)
	if len(revision) > 12 {
		revision = revision[:12]
	}
	if dirty {
		revision += "+dirty"
	}
	return revision
}
