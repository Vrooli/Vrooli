package validation

import (
	"encoding/json"
	"fmt"

	brandingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/validation"
	"google.golang.org/protobuf/types/known/structpb"

	"brand-manager/internal/catalog"
	bscan "brand-manager/internal/validation"
)

// scanToProto packs a branding scan into its native proto detail (assessment is
// attached by the caller after it is built).
func scanToProto(scan *bscan.ScanResult) (*brandingv1.BrandingScanResponse, error) {
	status := "passed"
	if scan.AllSkipped() {
		status = "skipped"
	} else if len(scan.Findings) > 0 {
		status = "issues_found"
	} else if len(scan.Skipped) > 0 {
		status = "partial"
	}
	summary := brandingv1.BrandingScanSummary{
		Checked: int32(len(catalog.Questions()) - len(scan.Skipped)),
		Skipped: int32(len(scan.Skipped)),
	}
	out := make([]*brandingv1.BrandingFinding, 0, len(scan.Findings))
	for _, f := range scan.Findings {
		evidence, err := evidenceToStruct(f.Evidence)
		if err != nil {
			return nil, fmt.Errorf("encode %s branding evidence: %w", f.RuleID, err)
		}
		summary.TotalFindings++
		if f.AutofixAvailable {
			summary.Autofixable++
		}
		switch f.Severity {
		case bscan.SeverityError:
			summary.Errors++
		case bscan.SeverityWarning:
			summary.Warnings++
		case bscan.SeverityInfo:
			summary.Infos++
		}
		out = append(out, &brandingv1.BrandingFinding{
			Id:                     findingID(scan.Scenario, f.RuleID, f.FilePath),
			RuleId:                 f.RuleID,
			Scenario:               scan.Scenario,
			FilePath:               f.FilePath,
			Severity:               string(f.Severity),
			Title:                  f.Title,
			Description:            f.Description,
			Evidence:               evidence,
			WhyItMatters:           f.WhyItMatters,
			RecommendedRemediation: f.RecommendedRemediation,
			AutofixAvailable:       f.AutofixAvailable,
		})
	}
	return &brandingv1.BrandingScanResponse{
		Scenario: scan.Scenario,
		Status:   status,
		Findings: out,
		Summary:  &summary,
	}, nil
}

func findingID(scenario, rule, loc string) string {
	return fmt.Sprintf("branding:%s:%s:%s", scenario, rule, loc)
}

func evidenceToStruct(evidence map[string]any) (*structpb.Struct, error) {
	out := &structpb.Struct{}
	if len(evidence) == 0 {
		return out, nil
	}
	// JSON normalizes typed slices such as the catalog's []string issue list.
	payload, err := json.Marshal(evidence)
	if err != nil {
		return nil, err
	}
	if err := out.UnmarshalJSON(payload); err != nil {
		return nil, err
	}
	return out, nil
}
