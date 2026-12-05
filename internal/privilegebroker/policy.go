package privilegebroker

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
)

const policyFilesystemFixer = "ntfsfix"

var (
	errSubjectNotAllowed = errors.New("subject_not_allowed")
	errActionNotAllowed  = errors.New("action_not_allowed")
)

// Validate rejects every request shape outside the immutable v1 registry.
func Validate(req Request) error {
	if req.Version != ProtocolVersion {
		return fmt.Errorf("unsupported_version")
	}
	if strings.TrimSpace(req.RequestID) == "" || len(req.RequestID) > 128 {
		return fmt.Errorf("invalid_request_id")
	}
	if req.LocalAdmission != nil && req.Action != ActionLocalAdmissionInspect && req.Action != ActionLocalAdmissionEnsure && req.Action != ActionLocalAdmissionRevoke {
		return errSubjectNotAllowed
	}
	if req.SMART != nil && req.Action != ActionVolumeSMARTInspect {
		return errSubjectNotAllowed
	}
	if req.Service != nil && req.Action != ActionServiceRecover {
		return errSubjectNotAllowed
	}
	if req.Reboot != nil && req.Action != ActionSystemReboot {
		return errSubjectNotAllowed
	}
	if req.KernelMemory != nil && req.Action != ActionKernelMemoryStackSample {
		return errSubjectNotAllowed
	}
	switch req.Action {
	case ActionServiceRecover:
		return validateServiceRecovery(req)
	case ActionSystemReboot:
		return validateSystemReboot(req)
	case ActionSystemRebootCancel, ActionSystemRebootInspect:
		return validateSystemRebootCancel(req)
	case ActionKernelMemoryStackSample:
		return validateKernelMemoryStacks(req)
	case ActionLocalAdmissionInspect, ActionLocalAdmissionEnsure, ActionLocalAdmissionRevoke:
		if req.LocalAdmission == nil || !admissionID.MatchString(req.LocalAdmission.Binding) || req.Subject != (Subject{}) || req.Volume != nil || req.RuntimeHome != nil || req.Log != nil || req.Journal != nil || req.Docker != nil || req.Apt != nil || req.Edge != nil || req.Process != nil || req.Caddy != nil {
			return fmt.Errorf("local_binding_subject_required")
		}
		return nil
	case ActionTemporaryActivityObserve, ActionCapabilitiesInspect, ActionKernelMemoryInspect:
		return rejectOtherSubjects(req, false, false)
	case ActionBridgeUFWInspect, ActionBridgeUFWAllow, ActionBridgeUFWVerify, ActionBridgeUFWRevoke:
		return validateBridge(req)
	case ActionVolumeFilesystemCheck, ActionVolumeFilesystemRepair:
		return validateVolume(req)
	case ActionVolumeSMARTInspect:
		return validateSMART(req)
	case ActionRuntimeHomeOwnershipRepair:
		return validateRuntimeHome(req)
	case ActionLogRotateForce, ActionJournaldVacuum, ActionDockerPruneUnusedImages, ActionDockerPruneUnusedVolumes:
		return validateStorageAction(req)
	case ActionAptPackagesEnsure:
		return validateApt(req)
	case ActionEdgeUFWAllow:
		return validateEdge(req)
	case ActionProcessStopScoped:
		return validateProcess(req)
	case ActionEdgeCaddyValidate, ActionEdgeCaddyReload:
		return validateCaddy(req)
	default:
		return errActionNotAllowed
	}
}

func validateSMART(req Request) error {
	if req.SMART == nil || req.Volume != nil || req.RuntimeHome != nil || req.Log != nil || req.Journal != nil || req.Docker != nil || req.Apt != nil || req.Edge != nil || req.Process != nil || req.Caddy != nil || req.LocalAdmission != nil || req.Subject != (Subject{}) {
		return fmt.Errorf("smart_subject_required")
	}
	device := strings.TrimSpace(req.SMART.Device)
	serial := strings.TrimSpace(req.SMART.Serial)
	if device == "" || strings.Contains(device, "..") || !volumeDevicePattern.MatchString(device) {
		return fmt.Errorf("invalid_device")
	}
	if serial == "" || len(serial) > 128 || !smartSerialPattern.MatchString(serial) {
		return fmt.Errorf("device_identity_required")
	}
	return nil
}

// SMARTArgs returns a fixed read-only health and attribute query.
func SMARTArgs(req Request) (string, []string, error) {
	if err := Validate(req); err != nil {
		return "", nil, fmt.Errorf("validate privileged SMART request: %w", err)
	}
	return "smartctl", []string{"-j", "-H", "-A", strings.TrimSpace(req.SMART.Device)}, nil
}

const managedLogStanza = "vrooli-log-volume-bounds"

// hasCloudSubject reports whether any cloud-target subject is present, so the
// older action families can refuse a request that smuggles one alongside.
func hasCloudSubject(req Request) bool {
	return req.Apt != nil || req.Edge != nil || req.Process != nil || req.Caddy != nil || req.LocalAdmission != nil
}

func validateStorageAction(req Request) error {
	if req.Subject != (Subject{}) || req.Volume != nil || req.RuntimeHome != nil || hasCloudSubject(req) {
		return errSubjectNotAllowed
	}
	switch req.Action {
	case ActionLogRotateForce:
		if req.Log == nil || req.Journal != nil || req.Docker != nil || strings.TrimSpace(req.Log.Stanza) != managedLogStanza {
			return fmt.Errorf("managed_log_stanza_required")
		}
	case ActionJournaldVacuum:
		if req.Journal == nil || req.Log != nil || req.Docker != nil || req.Journal.MaxUseBytes <= 0 {
			return fmt.Errorf("positive_journal_size_required")
		}
	case ActionDockerPruneUnusedImages:
		if req.Docker == nil || req.Log != nil || req.Journal != nil || len(req.Docker.VolumeNames) != 0 {
			return fmt.Errorf("image_prune_subject_required")
		}
	case ActionDockerPruneUnusedVolumes:
		if req.Docker == nil || req.Log != nil || req.Journal != nil {
			return fmt.Errorf("volume_prune_subject_required")
		}
		// An empty list means Docker itself selects volumes that are not
		// referenced by any container. This is the safe automatic cleanup
		// mode; named volume removal remains available only when an explicit
		// list is supplied.
		for _, name := range req.Docker.VolumeNames {
			name = strings.TrimSpace(name)
			if name == "" || name == "*" || strings.ContainsAny(name, "/\\ \t\r\n") || len(name) > 128 {
				return fmt.Errorf("invalid_volume_name")
			}
		}
	}
	return nil
}

func validateRuntimeHome(req Request) error {
	if req.Subject != (Subject{}) || req.Volume != nil || req.RuntimeHome == nil || hasCloudSubject(req) {
		return fmt.Errorf("runtime_home_subject_required")
	}
	switch strings.TrimSpace(req.RuntimeHome.Class) {
	case "bin", "cache", "logs", "metrics", "processes", "build", "test_runs", "backups", "artifacts", "secrets_enc":
	default:
		return fmt.Errorf("runtime_home_class_not_allowed")
	}
	if req.RuntimeHome.ExpectedUID == 0 || req.RuntimeHome.ExpectedGID == 0 {
		return fmt.Errorf("runtime_home_identity_required")
	}
	return nil
}

// validateBridge enforces the bridge admission shape. A bridge request that
// also carries a volume subject is rejected: each action family must arrive in
// exactly its own shape, never a union of both.
func validateBridge(req Request) error {
	if req.Volume != nil || req.RuntimeHome != nil || hasCloudSubject(req) {
		return errSubjectNotAllowed
	}
	if req.Subject.Scenario != BridgeScenario {
		return fmt.Errorf("scenario_not_allowed")
	}
	if req.Subject.Port != BridgePort {
		return fmt.Errorf("port_not_allowed")
	}
	ip := net.ParseIP(strings.TrimSpace(req.Subject.CandidateIP))
	if ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() {
		return fmt.Errorf("invalid_candidate_ip")
	}
	return nil
}

// volumeDevicePattern accepts a plain Linux block device path and nothing else,
// so a device string can never smuggle an option or a shell fragment into the
// argv the policy builds.
var (
	volumeDevicePattern = regexp.MustCompile(`^/dev/[A-Za-z0-9][A-Za-z0-9._/-]{0,62}$`)
	smartSerialPattern  = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)
)

// volumeFilesystems maps an accepted filesystem type onto its repair family.
// Membership means a fixed argv exists for that family.
var volumeFilesystems = map[string]string{
	"ntfs": "ntfs", "ntfs3": "ntfs",
	"ext2": "ext", "ext3": "ext", "ext4": "ext",
	"exfat": "exfat",
	"vfat":  "vfat", "fat32": "vfat", "msdos": "vfat",
}

// validateVolume enforces the volume shape: a plain device path, a filesystem
// with a known adapter, and at least one identifier that survives a replug.
func validateVolume(req Request) error {
	if req.Volume == nil {
		return fmt.Errorf("volume_subject_required")
	}
	if req.Subject != (Subject{}) || req.RuntimeHome != nil || hasCloudSubject(req) {
		return errSubjectNotAllowed
	}
	device := strings.TrimSpace(req.Volume.Device)
	if device == "" || strings.Contains(device, "..") || !volumeDevicePattern.MatchString(device) {
		return fmt.Errorf("invalid_device")
	}
	if _, ok := volumeFilesystems[strings.ToLower(strings.TrimSpace(req.Volume.Filesystem))]; !ok {
		return fmt.Errorf("filesystem_not_allowed")
	}
	if strings.TrimSpace(req.Volume.UUID) == "" && strings.TrimSpace(req.Volume.Serial) == "" {
		// A device path alone cannot prove which disk is present. Refusing is
		// the only safe answer for an action that writes filesystem metadata.
		return fmt.Errorf("device_identity_required")
	}
	if len(req.Volume.UUID) > 128 || len(req.Volume.Serial) > 128 {
		return fmt.Errorf("invalid_device_identity")
	}
	return nil
}

// VolumeArgs returns the fixed tool and argv for a volume action, only after
// Validate has accepted the request. The check variants are the tools' explicit
// no-action modes and never write.
func VolumeArgs(req Request) (string, []string, error) {
	if err := Validate(req); err != nil {
		return "", nil, fmt.Errorf("validate privileged volume request: %w", err)
	}
	device := strings.TrimSpace(req.Volume.Device)
	family := volumeFilesystems[strings.ToLower(strings.TrimSpace(req.Volume.Filesystem))]
	repair := req.Action == ActionVolumeFilesystemRepair
	switch family {
	case "ntfs":
		if repair {
			return policyFilesystemFixer, []string{"-d", device}, nil
		}
		return policyFilesystemFixer, []string{"-n", device}, nil
	case "ext":
		if repair {
			return "e2fsck", []string{"-f", "-y", device}, nil
		}
		return "e2fsck", []string{"-f", "-n", device}, nil
	case "exfat":
		if repair {
			return "fsck.exfat", []string{"-y", device}, nil
		}
		return "fsck.exfat", []string{"-n", device}, nil
	case "vfat":
		if repair {
			return "fsck.fat", []string{"-a", device}, nil
		}
		return "fsck.fat", []string{"-n", device}, nil
	default:
		return "", nil, fmt.Errorf("filesystem_not_allowed")
	}
}

// UFWArgs returns a fixed argv only after Validate has accepted the request.
// The executor always invokes ufw directly; callers cannot influence a shell.
func UFWArgs(req Request) ([]string, error) {
	if err := Validate(req); err != nil {
		return nil, err
	}
	ip := net.ParseIP(strings.TrimSpace(req.Subject.CandidateIP)).String()
	base := []string{"from", ip, "to", "any", "port", "18767", "proto", "tcp", "comment", RuleComment}
	switch req.Action {
	case ActionBridgeUFWInspect, ActionBridgeUFWVerify:
		return []string{"status", "numbered"}, nil
	case ActionBridgeUFWAllow:
		return append([]string{"allow"}, base...), nil
	case ActionBridgeUFWRevoke:
		return append([]string{"delete", "allow"}, base...), nil
	default:
		return nil, errActionNotAllowed
	}
}

// --- Host power and kernel-memory subjects ---

const (
	// rebootMaxDelayMinutes bounds a scheduled reboot to one week. A longer
	// delay is not a maintenance window; it is a forgotten request.
	rebootMaxDelayMinutes = 7 * 24 * 60
	// rebootDecisionIDMax bounds the audit-only decision reference.
	rebootDecisionIDMax = 128
)

// rebootDecisionIDPattern keeps the decision reference to the identifier
// alphabet, so an audit record cannot carry a path, a command fragment, or a
// line break supplied by a caller.
var rebootDecisionIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)

// rejectOtherSubjects enforces "exactly one subject family" for the actions
// that carry no subject of their own. allowKernelMemory and allowReboot name
// the only families the caller may also carry, so a new family cannot silently
// ride along on an action that would ignore it.
func rejectOtherSubjects(req Request, allowKernelMemory, allowReboot bool) error {
	switch {
	case req.Subject != (Subject{}) || req.Volume != nil || req.SMART != nil ||
		req.RuntimeHome != nil || req.Log != nil || req.Journal != nil ||
		req.Docker != nil || req.Apt != nil || req.Edge != nil ||
		req.Process != nil || req.Caddy != nil || req.LocalAdmission != nil ||
		req.Service != nil || hasCloudSubject(req):
		return errSubjectNotAllowed
	case req.KernelMemory != nil && !allowKernelMemory:
		return errSubjectNotAllowed
	case req.Reboot != nil && !allowReboot:
		return errSubjectNotAllowed
	}
	return nil
}

// validateKernelMemoryStacks accepts an empty or one-of-two ranking. It carries
// no cache name, size, path, or duration: the sampler's argv stays fixed and
// only the sort key varies.
func validateKernelMemoryStacks(req Request) error {
	if err := rejectOtherSubjects(req, true, false); err != nil {
		return err
	}
	if req.KernelMemory == nil {
		return nil
	}
	if _, err := NormalizeKernelMemorySort(req.KernelMemory.Sort); err != nil {
		return fmt.Errorf("kernel_memory_sort_invalid")
	}
	return nil
}

// validateSystemReboot requires a delay in range. The delay is the only input;
// there is no target, unit, or command. The caller owns the authorization
// decision, and the broker enforces the supplied decision expiry.
func validateSystemReboot(req Request) error {
	if req.Reboot == nil {
		return fmt.Errorf("reboot_subject_required")
	}
	if err := rejectOtherSubjects(req, false, true); err != nil {
		return err
	}
	if !rebootDecisionIDPattern.MatchString(req.RequestID) {
		return fmt.Errorf("reboot_operation_id_invalid")
	}
	if req.Reboot.DelayMinutes < 0 || req.Reboot.DelayMinutes > rebootMaxDelayMinutes {
		return fmt.Errorf("reboot_delay_out_of_range")
	}
	if id := req.Reboot.DecisionID; id != "" &&
		(len(id) > rebootDecisionIDMax || !rebootDecisionIDPattern.MatchString(id)) {
		return fmt.Errorf("reboot_decision_id_invalid")
	}
	if req.Reboot.DecisionID != "" && (req.Reboot.DispatchDeadline == nil || req.Reboot.DispatchDeadline.IsZero()) {
		return fmt.Errorf("reboot_decision_deadline_required")
	}
	return nil
}

// validateSystemRebootCancel takes no subject: there is exactly one scheduled
// reboot slot per host, named by the broker, so a cancellation cannot be aimed
// at anything else.
func validateSystemRebootCancel(req Request) error {
	return rejectOtherSubjects(req, false, false)
}
