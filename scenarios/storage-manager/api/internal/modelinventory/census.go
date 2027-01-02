package modelinventory

import (
	"context"
	"strings"

	"storage-manager/internal/census"
)

// AddToCensus records model coverage without adding overlapping amounts to
// census byte totals. Both scheduled and on-demand host censuses use it.
func (s *Service) AddToCensus(ctx context.Context, snapshot *census.Report) {
	report, err := s.Read(ctx)
	findings := snapshot.Findings
	if err != nil {
		findings = append(findings, census.Finding{
			Code: "MODEL_COVERAGE_INCOMPLETE", Severity: "warning", Message: err.Error(),
			Disposition: census.DispositionUnreadableUnknown,
		})
		snapshot.Findings = findings
		return
	}
	if len(report.Coverage.Evidence) > 0 {
		findings = append(findings, census.Finding{
			Code: "MODEL_COVERAGE_INCOMPLETE", Severity: "warning",
			Message: strings.Join(report.Coverage.Evidence, " | "), Disposition: census.DispositionUnreadableUnknown,
		})
	}
	for _, item := range report.Findings {
		disposition := census.DispositionUnreadableUnknown
		switch item.Code {
		case "MODEL_RETENTION_UNCOVERED":
			disposition = census.DispositionUnownedReadable
		case "MODEL_STORAGE_OVER_BUDGET":
			disposition = census.DispositionOwnedProtected
		}
		findings = append(findings, census.Finding{
			Code: item.Code, Severity: item.Severity, Owner: item.Owner, Path: item.Path, Message: item.Message,
			Disposition: disposition, ObservedBytes: item.AllocatedBytes,
		})
	}
	snapshot.Findings = findings
	snapshot.ModelStorage = &census.ModelStorageSample{ObservedAt: report.ObservedAt, Roots: []census.ModelRootSample{}}
	for _, root := range report.Roots {
		snapshot.ModelStorage.Roots = append(snapshot.ModelStorage.Roots, census.ModelRootSample{
			ID: root.ID, Path: root.Path, CanonicalPath: root.CanonicalPath, Status: root.Status, AllocatedBytes: root.AllocatedBytes,
		})
	}
}
