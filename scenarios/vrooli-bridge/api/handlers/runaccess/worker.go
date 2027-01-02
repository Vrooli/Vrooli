package runaccess

import (
	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/platform-go/nodestate"

	"vrooli-bridge/internal/dispatch"
	"vrooli-bridge/internal/presence"
)

// CheckWorker applies the advertised managed limit to preview, dispatch and
// final delivery. An offline queue can predate the first heartbeat. No
// profile or heartbeat can confer permissions missing in the registry.
func CheckWorker(health presence.HealthSnapshot, node dispatch.TargetNode, job dispatch.Job, outputs []dispatch.ArtifactOutput) error {
	profile, managed := health.Details[jobcase.ManagedProfile]
	if job.Verb == jobcase.LifecycleQualify {
		if managed || health.OwnLimit != nodestate.LevelOperate || health.ReadingsOnly ||
			health.Details[jobcase.LabProfile] != jobcase.DisposableLab ||
			health.Details[jobcase.Capability] != jobcase.CapabilityVersion ||
			node.OS != "windows" || node.Arch != "amd64" || job.DeviceID != "" || job.LeaseToken != "" || len(job.CredentialInjections) != 0 {
			return dispatch.ErrInvalidJob{Field: "job", Reason: "lifecycle qualification requires an explicitly approved disposable operate Windows amd64 worker"}
		}
		return nil
	}
	if !managed {
		return nil
	}
	if profile == jobcase.InventoryProfile && health.ReadingsOnly && health.OwnLimit == nodestate.LevelLook &&
		job.Case(node).IsInventory() && job.DeviceID == "" && job.LeaseToken == "" && len(job.CredentialInjections) == 0 && len(outputs) == 0 {
		return nil
	}
	return dispatch.ErrInvalidJob{Field: "job", Reason: "the managed inventory connection requires look-only access, vrooli host inventory --json and a 1–900 second timeout"}
}
