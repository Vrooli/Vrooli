package setup

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	valuespkg "github.com/vrooli/vrooli/internal/values"
)

// renderRequirementVerboseSection prints the pre-existing per-item block
// (one block per tool/safeguard with reasons, notes, declarer). Used by
// --verbose and by `vrooli setup explain`.
func renderRequirementVerboseSection(w io.Writer, heading string, items []vrooliruntime.ItemStatus, executed bool) {
	if len(items) == 0 {
		return
	}

	_, _ = fmt.Fprintf(w, "[INFO]    %s:\n", heading)
	for _, item := range items {
		renderRequirementVerboseItem(w, item, executed)
	}
}

// renderRequirementVerboseItem prints a single item's full block (no heading).
func renderRequirementVerboseItem(w io.Writer, item vrooliruntime.ItemStatus, executed bool) {
	_, _ = fmt.Fprintf(
		w,
		"  - %s [%s] %s | declared by %s\n",
		item.Name,
		requirementScope(item.Required),
		describeExecutionState(item, executed),
		describeProvenance(item),
	)
	if reasons := strings.Join(valuespkg.UniqueStringsOrdered(item.Reasons), "; "); reasons != "" {
		_, _ = fmt.Fprintf(w, "    reasons: %s\n", reasons)
	}
	if notes := strings.Join(valuespkg.UniqueStringsOrdered(item.Notes), "; "); notes != "" {
		_, _ = fmt.Fprintf(w, "    notes: %s\n", notes)
	}
	if choice := operatorChoiceLabel(item.OperatorChoice); choice != "" {
		_, _ = fmt.Fprintf(w, "    operator choice: %s\n", choice)
	}
	if len(item.Config) > 0 {
		if data, err := json.Marshal(item.Config); err == nil {
			_, _ = fmt.Fprintf(w, "    config: %s\n", data)
		}
	}
}

func operatorChoiceNote(item vrooliruntime.ItemStatus) string {
	switch item.BlockingReason {
	case hostreqkit.BlockingOperatorChoiceMissing:
		return "no operator choice recorded"
	case hostreqkit.BlockingOperatorDeclined:
		return "operator declined"
	}
	return ""
}

func operatorChoiceLabel(choice hostreqspec.OperatorChoice) string {
	switch choice {
	case hostreqspec.OperatorChoiceOptedIn:
		return "opted_in"
	case hostreqspec.OperatorChoiceDeclined:
		return "declined"
	case hostreqspec.OperatorChoiceNotRecorded, "":
		return "not_recorded"
	default:
		return string(choice)
	}
}

func appendRequirementItems(dst []vrooliruntime.ItemStatus, items []vrooliruntime.ItemStatus) []vrooliruntime.ItemStatus {
	dst = append(dst, items...)
	for _, item := range items {
		if item.Name != "remote_desktop_access" || item.SelectedProvider != "gnome-user-shared" || item.CredentialStoreState == "ready" {
			continue
		}
		dependency := item
		dependency.Name = "credential_store"
		dependency.Command = ""
		dependency.Notes = []string{"dependency of remote_desktop_access; credential-store state: " + item.CredentialStoreState}
		dependency.Reasons = []string{"remote_desktop_access requires credential-store readiness"}
		dst = append(dst, dependency)
	}
	return dst
}

func summarizeHost(host vrooliruntime.Host) string {
	parts := []string{host.OS}
	if strings.TrimSpace(host.PackageManager) != "" {
		parts = append(parts, "pkg="+host.PackageManager)
	}
	return strings.Join(parts, " ")
}

func summarizeExecutionStates(items []vrooliruntime.ItemStatus, executed bool) string {
	counts := map[string]int{}
	for _, item := range items {
		counts[describeExecutionState(item, executed)]++
	}

	labels := make([]string, 0, len(counts))
	for label := range counts {
		labels = append(labels, label)
	}
	slices.Sort(labels)

	parts := make([]string, 0, len(labels))
	for _, label := range labels {
		parts = append(parts, fmt.Sprintf("%d %s", counts[label], label))
	}
	return strings.Join(parts, ", ")
}

func describeExecutionState(item vrooliruntime.ItemStatus, executed bool) string {
	switch item.ExecutionState {
	case vrooliruntime.ExecutionAlreadyPresent:
		return "already_present"
	case vrooliruntime.ExecutionWouldInstall:
		return "would_install"
	case vrooliruntime.ExecutionWouldApply:
		return "would_apply"
	case vrooliruntime.ExecutionInstalled:
		return "installed"
	case vrooliruntime.ExecutionApplied:
		return "applied"
	case vrooliruntime.ExecutionRebootRequired:
		return "reboot_required"
	case vrooliruntime.ExecutionManualActionRequired:
		return "manual_action_required"
	case vrooliruntime.ExecutionUnsupported:
		return "unsupported"
	case vrooliruntime.ExecutionNotApplicable:
		return "not_applicable"
	case vrooliruntime.ExecutionFailed:
		return "failed"
	case vrooliruntime.ExecutionPending:
		if executed {
			return "pending"
		}
		if item.Kind == hostreqspec.KindSafeguard {
			return "planned_apply"
		}
		return "planned_install"
	default:
		if executed {
			return string(item.ExecutionState)
		}
		return "planned"
	}
}

func describeProvenance(item vrooliruntime.ItemStatus) string {
	if len(item.Provenance) == 0 {
		return "unknown"
	}

	parts := make([]string, 0, len(item.Provenance))
	for _, provenance := range item.Provenance {
		parts = append(parts, fmt.Sprintf("%s:%s (%s)", provenance.Kind, provenance.Name, provenance.Source))
	}
	return strings.Join(parts, ", ")
}

func displaySelection(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func requirementScope(required bool) string {
	if required {
		return "required"
	}
	return "optional"
}

// findItemByName returns the matching ItemStatus from the report (case-
// insensitive), searching tools first then safeguards. Used by `setup explain`.
