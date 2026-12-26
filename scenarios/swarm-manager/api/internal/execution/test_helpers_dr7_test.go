package execution

// Test-only helpers moved from production files by the private-function debt lens.
func buildPhasedPlanSnapshot(item backlogItem, record Record, planHandle, projectRoot string, rendered renderedPlanContent) (phasedPlanSnapshot, error) {
	return buildPhasedPlanSnapshotWithScope(item, record, planHandle, projectRoot, rendered, nil)
}
