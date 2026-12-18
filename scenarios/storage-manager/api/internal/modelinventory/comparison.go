package modelinventory

import (
	"storage-manager/internal/census"
)

func Compare(report *Report, prior *census.ModelStorageSample) Comparison {
	out := Comparison{Status: "unknown", Roots: []RootChange{}}
	if prior == nil {
		out.Evidence = "No earlier model storage observation is available in recent census history."
		return out
	}
	if !prior.ObservedAt.Before(report.ObservedAt) {
		out.Evidence = "The recorded baseline does not precede this model storage observation."
		return out
	}
	out.PriorObservedAt = &prior.ObservedAt
	earlier := make(map[string]census.ModelRootSample, len(prior.Roots))
	for _, root := range prior.Roots {
		earlier[root.ID] = root
	}
	for _, root := range report.Roots {
		previous, exists := earlier[root.ID]
		row := RootChange{RootID: root.ID}
		switch {
		case !exists:
			row.Evidence = "The earlier observation did not include this root."
		case root.Path == "" || root.Path != previous.Path:
			row.Evidence = "The root location differs from the earlier observation."
		case root.CanonicalPath != "" && previous.CanonicalPath != "" && root.CanonicalPath != previous.CanonicalPath:
			row.Evidence = "The root resolved to a different filesystem path in the earlier observation."
		default:
			before := comparableBytes(previous.Status, previous.AllocatedBytes)
			current := comparableBytes(root.Status, root.AllocatedBytes)
			if before == nil || current == nil {
				row.Evidence = "Both observations need a measured or confirmed-absent location."
				break
			}
			delta := *current - *before
			row.PreviousAllocatedBytes, row.AllocatedDeltaBytes = before, &delta
			out.Status = "observed"
		}
		out.Roots = append(out.Roots, row)
	}
	if out.Status == "unknown" {
		out.Evidence = "No root has comparable measurements in both observations."
	}
	return out
}

func comparableBytes(status string, bytes *int64) *int64 {
	if status == "absent" {
		zero := int64(0)
		return &zero
	}
	if status == "measured" {
		return bytes
	}
	return nil
}
