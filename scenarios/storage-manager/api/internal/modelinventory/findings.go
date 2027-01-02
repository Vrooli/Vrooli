package modelinventory

import "fmt"

const largeUncoveredBytes = 1 << 30

func findings(roots []Root) []Finding {
	var out []Finding
	seen := make(map[string]bool)
	add := func(finding Finding) {
		// A declaration and an owner report may name the same physical path.
		key := finding.Code + "\x00" + finding.Path
		if finding.Path == "" {
			key = finding.Code + "\x00" + finding.RootID
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, finding)
		}
	}
	for _, root := range roots {
		finding := Finding{RootID: root.ID, Owner: root.Owner, Path: root.CanonicalPath, AllocatedBytes: root.AllocatedBytes}
		if finding.Path == "" {
			finding.Path = root.Path
		}
		if root.Status == "partial" || root.Status == "unknown" {
			finding.Code, finding.Severity = "MODEL_COVERAGE_INCOMPLETE", "warning"
			finding.Message = root.Evidence
			add(finding)
		}
		switch {
		case root.Policy == Uncovered && root.hasFiles:
			finding.Code, finding.Severity = "MODEL_RETENTION_UNCOVERED", "warning"
			if root.AllocatedBytes != nil && *root.AllocatedBytes >= largeUncoveredBytes {
				finding.Severity = "error"
			}
			finding.Message = root.PolicyReason
		case root.Policy == Unknown && root.hasFiles:
			finding.Code, finding.Severity = "MODEL_RETENTION_UNKNOWN", "warning"
			finding.Message = root.PolicyReason
		default:
			continue
		}
		add(finding)
	}
	// A single location above the owner's budget is a sufficient signal even
	// when that declaration also measures a second location.
	for _, root := range roots {
		if root.AllocatedBytes == nil || root.BudgetBytes == nil || *root.AllocatedBytes <= *root.BudgetBytes {
			continue
		}
		out = append(out, Finding{
			Code: "MODEL_STORAGE_OVER_BUDGET", Severity: "warning", RootID: root.ID,
			Owner: root.Owner, Path: root.CanonicalPath, AllocatedBytes: root.AllocatedBytes,
			Message: fmt.Sprintf("This location alone exceeds the declared %d-byte budget.", *root.BudgetBytes),
		})
	}
	return out
}

func appendRuntimeRoots(report *Report, policies map[string]rootPolicy) {
	if report.Runtime.Decision == nil {
		return
	}
	for _, store := range report.Runtime.Decision.Stores {
		if store.ModelRoot == "" {
			continue
		}
		policy := policies[store.Resource]
		report.Roots = append(report.Roots, Root{
			ID: store.Resource + "/models/effective", Owner: store.Resource, Entry: "models",
			Kind: "owner_reported", Path: store.ModelRoot, Policy: policy.policy, PolicyReason: policy.reason,
		})
	}
}

func reconcileOwnerLocations(roots []Root, policies map[string]rootPolicy) {
	effective := make(map[string]Root)
	for _, root := range roots {
		if root.Kind == "owner_reported" {
			effective[root.Owner+"/"+root.Entry] = root
		}
	}
	for i := range roots {
		root := &roots[i]
		if _, covered := policies[root.Owner]; !covered || root.Kind != "declared" || (root.Entry != "models" && root.Entry != "model_staging") {
			continue
		}
		ownerRoot, ok := effective[root.Owner+"/"+root.Entry]
		if ok && (root.Path == ownerRoot.Path || root.CanonicalPath != "" && root.CanonicalPath == ownerRoot.CanonicalPath) {
			continue
		}
		if ok {
			root.Policy = AlarmOnly
			root.PolicyReason = "This declaration is outside the effective location reported by the owner."
		} else if root.Policy == Automatic || root.Policy == ApprovalRequired {
			root.Policy = Unknown
			root.PolicyReason = "The owner did not confirm which location its model policy covers."
		}
	}
}
