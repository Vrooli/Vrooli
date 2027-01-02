package hostcheck

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/packages/hostreq"
	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
)

// hostNotKnown is the row for an item no check could reach a verdict on.
func hostNotKnown(kind string, item Item, reason, remediation string) readinessdomain.Host {
	return readinessdomain.Host{Item: readinessdomain.Item{Name: item.Name, Status: NotKnown, Detail: "Not known: " + reason + ".", Remediation: remediation}, Kind: kind, Required: item.Required}
}

const missingHostFileRemediation = "Update Vrooli, or repair the file that describes this item, then check again."

func InspectTool(item Item) readinessdomain.Host {
	if item.NotKnown != "" {
		return hostNotKnown("tool", item, item.NotKnown, missingHostFileRemediation)
	}
	result := readinessdomain.Host{Item: readinessdomain.Item{Name: item.Name, Status: "deferred", Detail: item.Notes, Remediation: "Choose this optional tool in onboarding when its capability is needed."}, Kind: "tool", Required: item.Required}
	selected := item.Status == "required" || item.Status == "opted_in"
	if !selected {
		return result
	}
	if !RunsHere(item.Platforms) {
		result.Status = "not_applicable"
		result.Detail = "This tool is not declared for the current operating system."
		result.Remediation = "This capability is not applicable on the current operating system."
		return result
	}
	if len(item.Commands) == 0 {
		result.Status = "unsupported"
		result.Detail = "The tool manifest has no executable probe command."
		result.Remediation = "Add a declared command to the tool manifest before enabling this capability."
		return result
	}
	if _, err := exec.LookPath(item.Commands[0]); err != nil {
		result.Status = "missing"
		result.Detail = "The selected tool was not found on this host."
		result.Remediation = "Install the declared host tool, then rerun validation."
		return result
	}
	result.Status = "ready"
	result.Detail = "The declared executable is available on this host."
	result.Remediation = ""
	return result
}

func InspectSafeguard(root string, item Item) readinessdomain.Host {
	if item.NotKnown != "" {
		return hostNotKnown("safeguard", item, item.NotKnown, missingHostFileRemediation)
	}
	result := readinessdomain.Host{Item: readinessdomain.Item{Name: item.Name, Status: "deferred", Detail: item.Notes, Remediation: "Review and opt into this optional safeguard only after considering its host-change risk."}, Kind: "safeguard", Required: item.Required}
	selected := item.Status == "required" || item.Status == "opted_in"
	if !selected {
		return result
	}
	if !RunsHere(item.Platforms) {
		result.Status = "not_applicable"
		result.Detail = "This safeguard is not declared for the current operating system."
		result.Remediation = "This safeguard is not applicable on the current operating system."
		return result
	}
	data, err := hostManifest(root, "safeguards", item.Name)
	if err != nil {
		return hostNotKnown("safeguard", item, err.Error(), missingHostFileRemediation)
	}
	var manifest struct {
		Handler           string `json:"handler"`
		VerificationCheck struct {
			Files []string `json:"files"`
		} `json:"verificationCheck"`
	}
	if json.Unmarshal(data, &manifest) != nil {
		return hostNotKnown("safeguard", item, "its file is not valid", missingHostFileRemediation)
	}
	if strings.TrimSpace(manifest.Handler) != "" {
		// The handler is the authority whenever one exists: the control plane
		// owns a read-only inspection half that is separate from Apply by
		// interface, and it knows the platform. Verification files are a
		// fallback for handler-less safeguards only. Statting them first made
		// every systemd path "missing" on macOS — safeguards whose manifests
		// declare macOS not applicable blocked readiness on every Mac.
		return observeHandlerSafeguard(root, item)
	}
	if len(manifest.VerificationCheck.Files) == 0 {
		result.Status = "unsupported"
		result.Detail = "The safeguard has no declarative verification probe and no handler."
		result.Remediation = "Add a verification check or a handler before enabling this safeguard."
		return result
	}
	for _, declared := range manifest.VerificationCheck.Files {
		path, resolveErr := resolveSafeguardVerificationPath(declared)
		if resolveErr != nil {
			result.Status = "unsupported"
			result.Detail = "A declared verification path could not be resolved on this host."
			result.Remediation = "Correct the safeguard's verification path declaration."
			return result
		}
		if _, err := os.Stat(path); err != nil {
			result.Status = "missing"
			result.Detail = "The safeguard has not been applied on this host."
			result.Remediation = "Apply the declared safeguard with the required host privilege, then rerun validation."
			return result
		}
	}
	result.Status = "ready"
	result.Detail = "The declared safeguard verification files are present."
	result.Remediation = ""
	return result
}

// Inspect samples independent host requirements with a bounded
// worker pool. Safeguard inspection is read-only, but a readiness response can
// contain dozens of safeguards and the native handlers may inspect different
// files, devices, or host services. Keeping the pool bounded avoids turning a
// large selection into an unbounded burst while preventing one slow item from
// serialising every other item behind it. Results retain the catalog order so
// the API remains deterministic.
func Inspect(root string, requirements Requirements) []readinessdomain.Host {
	type task struct {
		index       int
		kind        string
		requirement Item
	}
	tasks := make([]task, 0, len(requirements.Tools)+len(requirements.Safeguards))
	for _, item := range requirements.Tools {
		tasks = append(tasks, task{index: len(tasks), kind: "tool", requirement: item})
	}
	for _, item := range requirements.Safeguards {
		tasks = append(tasks, task{index: len(tasks), kind: "safeguard", requirement: item})
	}
	if len(tasks) == 0 {
		return nil
	}

	results := make([]readinessdomain.Host, len(tasks))
	jobs := make(chan task)
	workers := 8
	if len(tasks) < workers {
		workers = len(tasks)
	}
	var group sync.WaitGroup
	group.Add(workers)
	for worker := 0; worker < workers; worker++ {
		go func() {
			defer group.Done()
			for current := range jobs {
				if current.kind == "tool" {
					results[current.index] = InspectTool(current.requirement)
					continue
				}
				results[current.index] = InspectSafeguard(root, current.requirement)
			}
		}()
	}
	for _, current := range tasks {
		jobs <- current
	}
	close(jobs)
	group.Wait()
	return results
}

// observeHandlerSafeguard reports a handler-owned safeguard through the control
// plane's read-only observation boundary. The boundary never calls Apply, so
// this stays safe to run before the operator has consented to anything.
//
// The mapping is deliberately not collapsed into ready/missing. A safeguard
// that applied but needs a reboot has not taken effect, and a probe that could
// not run is not a host fault; flattening either into "missing" would report a
// gap the operator cannot act on and would send them to fix a healthy host.
func observeHandlerSafeguard(root string, item Item) readinessdomain.Host {
	result := readinessdomain.Host{Item: readinessdomain.Item{Name: item.Name}, Kind: "safeguard", Required: item.Required}

	observed, err := hostreq.ObserveSafeguard(root, item.Name, nil)
	if err != nil {
		return hostNotKnown("safeguard", item, "the check could not run: "+err.Error(), "Run `vrooli setup` on this computer. It says how it went.")
	}

	result.Detail = lastNote(observed.Notes)

	switch observed.ExecutionState {
	case "already_present", "applied", "installed":
		result.Status = "ready"
		if result.Detail == "" {
			result.Detail = "The control-plane handler reports this safeguard is in place."
		}
	case "pending", "would_apply", "would_install":
		result.Status = "missing"
		if result.Detail == "" {
			result.Detail = "The control-plane handler reports this safeguard is not in place."
		}
		// The detail above is the handler's own reason, and it is often more
		// specific than "apply this" -- a missing credential, an absent device.
		// The remediation must not talk past it.
		result.Remediation = "Run `vrooli setup` on this computer to make this change. Give first what is named above, when something is."
	case "reboot_required":
		result.Status = "degraded"
		if result.Detail == "" {
			result.Detail = "This safeguard is configured but does not take effect until the host reboots."
		}
		result.Remediation = "Reboot the host to activate this safeguard."
	case "manual_action_required":
		result.Status = "missing"
		if result.Detail == "" {
			result.Detail = "This safeguard requires an action Vrooli will not take on the operator's behalf."
		}
		result.Remediation = "Complete the manual step this safeguard declares, then rerun validation."
	case "unsupported":
		result.Status = "unsupported"
		if result.Detail == "" {
			result.Detail = "This safeguard does not apply to this host."
		}
		result.Remediation = "Deselect this safeguard, or run on a host it supports."
	case "not_applicable":
		result.Status = "not_applicable"
		if result.Detail == "" {
			result.Detail = "This safeguard does not apply to this host."
		}
		result.Remediation = "No action is required on this operating system."
	default:
		// "failed" and any state added later. An inspection that did not reach
		// a verdict must not be rendered as one.
		result.Status = NotKnown
		if result.Detail == "" {
			result.Detail = "The control-plane handler did not reach a verdict for this safeguard."
		}
		result.Remediation = "Run `vrooli setup` on this computer. It says how it went."
	}
	return result
}

// lastNote returns the most specific line a handler emitted. Handler notes are
// ordered general-to-specific, with the deciding observation last.
func lastNote(notes []string) string {
	for index := len(notes) - 1; index >= 0; index-- {
		if trimmed := strings.TrimSpace(notes[index]); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// resolveSafeguardVerificationPath expands the portable tokens a safeguard
// manifest is allowed to use in a verification path.
//
// Safeguard manifests declare user-scoped paths as $USER_HOME/... so one
// declaration serves every account and every platform. Reading such a path
// literally reports every user-scoped safeguard as unapplied, which is a false
// negative on a required item — and a completion gate built on a false
// negative would block a host that is in fact correctly configured. The
// expansion uses the same api-core storage resolver the rest of the repository
// uses, so onboarding does not invent a second path vocabulary.
func resolveSafeguardVerificationPath(declared string) (string, error) {
	declared = strings.TrimSpace(declared)
	if declared == "" {
		return "", fmt.Errorf("safeguard verification path is empty")
	}
	return storage.ResolvePortablePath("safeguard verification", storage.PortablePath{Value: declared}, storage.HostPlatform(), storage.PlatformSeams{})
}
