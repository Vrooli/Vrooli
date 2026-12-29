// Package privilegebroker implements the setup-managed, local-only host action
// boundary. It intentionally has no generic command execution API.
package privilegebroker

import (
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostreboot"
	"github.com/vrooli/vrooli/internal/storageactivity"
)

const (
	ProtocolVersion = "v1"
	BridgePort      = 18767
	BridgeScenario  = "vrooli-bridge"
	RuleComment     = "vrooli-bridge-admission-v1"

	ActionBridgeUFWInspect      = "bridge.ufw.inspect"
	ActionBridgeUFWAllow        = "bridge.ufw.allow"
	ActionBridgeUFWVerify       = "bridge.ufw.verify"
	ActionBridgeUFWRevoke       = "bridge.ufw.revoke"
	ActionLocalAdmissionInspect = "local-service.admission.inspect"
	ActionLocalAdmissionEnsure  = "local-service.admission.ensure"
	ActionLocalAdmissionRevoke  = "local-service.admission.revoke"

	// Volume actions repair a storage filesystem that the kernel refuses to
	// mount read/write. They exist only for hosts without udisks2, which
	// authorises the same operations for an active session with no elevation
	// at all; where udisks2 is present the caller must prefer it.
	//
	// The family is deliberately limited to block-device operations. Mount and
	// unmount are absent because this service runs with mount-namespace
	// isolation, so a mount performed here would not propagate to the host —
	// an action that silently does nothing is worse than no action.
	ActionVolumeFilesystemCheck      = "volume.filesystem.check"
	ActionVolumeFilesystemRepair     = "volume.filesystem.repair"
	ActionVolumeSMARTInspect         = "volume.smart.inspect"
	ActionRuntimeHomeOwnershipRepair = "runtime-home.ownership.repair"
	ActionLogRotateForce             = "log.rotate.force"
	ActionJournaldVacuum             = "journald.vacuum"
	ActionDockerPruneUnusedImages    = "docker.prune.unused-images"
	ActionDockerPruneUnusedVolumes   = "docker.prune.unused-volumes"
	// No subject is accepted: the target is the authenticated Unix peer.
	ActionTemporaryActivityObserve = "storage.temporary-activity.observe"
	ActionCapabilitiesInspect      = "broker.capabilities.inspect"
	ActionKernelMemoryInspect      = "host.kernel-memory.inspect"
	ActionKernelMemoryStackSample  = "host.kernel-memory.sample-stacks"
	ActionServiceRecover           = "host.service.recover"

	// Host power actions. They exist so a human-approved maintenance decision
	// can be carried out by a scenario through the broker instead of an
	// interactive sudo prompt. The delay is a bounded scalar, never a command:
	// the argv is fixed and the scheduled unit is named so a pending reboot can
	// be found, verified and cancelled.
	ActionSystemReboot        = "host.system.coordinated-reboot"
	ActionSystemRebootCancel  = "host.system.coordinated-reboot-cancel"
	ActionSystemRebootInspect = "host.system.coordinated-reboot-inspect"

	// Cloud target actions replace the shell strings scenario-to-cloud used to
	// run over SSH. Each has a closed subject: package names from a compiled
	// allowlist, an edge port from {80, 443}, or one scenario id plus its
	// deployment workdir. None accepts a path, pattern, or command fragment.
	ActionAptPackagesEnsure = "apt.packages.ensure"
	ActionEdgeUFWAllow      = "edge.ufw.allow"
	ActionProcessStopScoped = "process.stop.scoped"
	// Caddy actions validate and reload the edge proxy after a deployment
	// snippet was written. The subject is the deployment id (audit and
	// receipt evidence only); the argv is fixed and never carries a path.
	ActionEdgeCaddyValidate = "edge.caddy.validate"
	ActionEdgeCaddyReload   = "edge.caddy.reload"
)

// Request is the complete v1 wire input. Deliberately, it has no command,
// argv, environment, working-directory, or path field.
type Request struct {
	Version   string  `json:"version"`
	RequestID string  `json:"request_id"`
	Action    string  `json:"action"`
	Subject   Subject `json:"subject"`
	// Volume carries the target of a volume.* action. It is a separate subject
	// rather than extra fields on Subject so each action family validates
	// against exactly the shape it needs and nothing else.
	Volume         *VolumeSubject         `json:"volume,omitempty"`
	SMART          *SMARTSubject          `json:"smart,omitempty"`
	RuntimeHome    *RuntimeHomeSubject    `json:"runtime_home,omitempty"`
	Log            *LogSubject            `json:"log,omitempty"`
	Journal        *JournalSubject        `json:"journal,omitempty"`
	Docker         *DockerSubject         `json:"docker,omitempty"`
	Apt            *AptSubject            `json:"apt,omitempty"`
	Edge           *EdgeSubject           `json:"edge,omitempty"`
	Process        *ProcessSubject        `json:"process,omitempty"`
	Caddy          *CaddySubject          `json:"caddy,omitempty"`
	LocalAdmission *LocalAdmissionSubject `json:"local_admission,omitempty"`
	Service        *ServiceSubject        `json:"service,omitempty"`
	// KernelMemory selects the ranking for one stack sample. It carries no
	// cache name, size, or path: the sampler's arguments stay fixed.
	KernelMemory *KernelMemorySubject `json:"kernel_memory,omitempty"`
	// Reboot scopes one host power action. The delay is the only variable
	// input and it is bounded; there is no target, command, or unit field.
	Reboot *RebootSubject `json:"reboot,omitempty"`
}

// KernelMemorySubject picks how a stack sample is ranked.
type KernelMemorySubject struct {
	// Sort is "size" (bytes held, the default) or "count" (outstanding
	// allocations). A small-object leak only appears in a count ranking.
	Sort string `json:"sort,omitempty"`
}

// RebootSubject scopes one reboot or its cancellation.
type RebootSubject struct {
	// DelayMinutes defers the reboot. Zero reboots now, which is why the
	// caller must already hold a human decision; the broker cannot tell.
	DelayMinutes int `json:"delay_minutes"`
	// DecisionID is the operator decision that authorised this reboot. It is
	// audit evidence only; the broker never verifies it.
	DecisionID string `json:"decision_id,omitempty"`
	// DispatchDeadline is the exclusive expiry of the authorizing decision.
	DispatchDeadline *time.Time `json:"dispatch_deadline,omitempty"`
}

type ServiceSubject struct {
	Unit      string `json:"unit"`
	Operation string `json:"operation"`
}

// CaddySubject scopes a validate/reload to the deployment whose snippet
// changed. It is evidence, not an input: the policy validates the whole
// main Caddyfile and reloads the one caddy unit regardless.
type CaddySubject struct {
	DeploymentID string `json:"deployment_id"`
}

// AptSubject names packages to ensure. Every name must appear in
// AptAllowedPackages; the policy never forwards an unlisted name to apt.
type AptSubject struct {
	Packages []string `json:"packages"`
}

// EdgeSubject names one public edge port for the HTTP/ACME path. Only 80 and
// 443 are admissible; the management port is never touched by this action.
type EdgeSubject struct {
	Port int `json:"port"`
}

// ProcessSubject scopes a stop to one scenario inside one deployment workdir.
// The stop runs through the lifecycle owner by scenario id; there is no
// process name, pattern, or signal field.
type ProcessSubject struct {
	Scenario string `json:"scenario"`
	Workdir  string `json:"workdir"`
}

type LogSubject struct {
	Stanza string `json:"stanza"`
}

type JournalSubject struct {
	MaxUseBytes int64 `json:"max_use_bytes"`
}

type DockerSubject struct {
	VolumeNames []string `json:"volume_names,omitempty"`
}

// VolumeSubject identifies a storage volume for a volume.* action. There is no
// command, argument, option, or mountpoint field: the policy builds a fixed
// argv from the filesystem type alone.
type VolumeSubject struct {
	Device     string `json:"device"`
	Filesystem string `json:"filesystem"`
	// UUID and Serial bind the request to a specific disk. At least one is
	// required, so a renumbered or replugged device cannot inherit approval.
	UUID   string `json:"uuid,omitempty"`
	Serial string `json:"serial,omitempty"`
}

// SMARTSubject binds a read-only SMART probe to one whole block device and its
// stable serial. The broker chooses the exact smartctl flags; callers cannot
// request self-tests, configuration changes, or arbitrary device commands.
type SMARTSubject struct {
	Device string `json:"device"`
	Serial string `json:"serial"`
}

type RuntimeHomeSubject struct {
	Class       string `json:"class"`
	ExpectedUID uint32 `json:"expected_uid"`
	ExpectedGID uint32 `json:"expected_gid"`
}

type Subject struct {
	Scenario    string `json:"scenario"`
	CandidateIP string `json:"candidate_ip"`
	Port        int    `json:"port"`
}

type Result struct {
	Version           string                    `json:"version"`
	RequestID         string                    `json:"request_id,omitempty"`
	Action            string                    `json:"action,omitempty"`
	Status            string                    `json:"status"`
	Code              string                    `json:"code,omitempty"`
	Changed           bool                      `json:"changed,omitempty"`
	Evidence          Evidence                  `json:"evidence,omitempty"`
	TemporaryActivity *storageactivity.Snapshot `json:"temporary_activity,omitempty"`
	HostReboot        *hostreboot.Status        `json:"host_reboot,omitempty"`
	Capabilities      []string                  `json:"capabilities,omitempty"`
	// AppRecord is the version of the app record this helper reads. A helper from
	// before it was reported sends none.
	AppRecord          int                                    `json:"app_record,omitempty"`
	LocalAdmission     *LocalAdmissionReport                  `json:"local_admission,omitempty"`
	KernelMemory       *hostinventory.KernelMemoryReport      `json:"kernel_memory,omitempty"`
	KernelMemoryStacks *hostinventory.KernelMemoryStackReport `json:"kernel_memory_stacks,omitempty"`
}

type Evidence struct {
	Available bool   `json:"available"`
	Active    bool   `json:"active"`
	RuleFound bool   `json:"rule_found"`
	Managed   bool   `json:"managed"`
	Detail    string `json:"detail,omitempty"`
	// Volume-action evidence. Mounted and IdentityVerified record the broker's
	// own checks rather than the caller's claims; ExitCode preserves the tool's
	// status so a corrected-errors result is not mistaken for a failure.
	Mounted          bool   `json:"mounted,omitempty"`
	IdentityVerified bool   `json:"identity_verified,omitempty"`
	ExitCode         int    `json:"exit_code,omitempty"`
	Scanned          uint64 `json:"scanned,omitempty"`
	Repaired         uint64 `json:"repaired,omitempty"`
	Failed           uint64 `json:"failed,omitempty"`
}

func NewFailure(requestID, action, code string) Result {
	return Result{Version: ProtocolVersion, RequestID: strings.TrimSpace(requestID), Action: strings.TrimSpace(action), Status: "failed", Code: code}
}
