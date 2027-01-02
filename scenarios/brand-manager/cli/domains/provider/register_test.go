package provider

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	sv "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	svc "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"google.golang.org/protobuf/types/known/anypb"

	"github.com/vrooli/cli-core/cliapp"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/validation"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestRegisterLoadsProviderGroup(t *testing.T) {
	manifest, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	group, err := Register(&cliapp.ScenarioApp{}, manifest)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	names := map[string]bool{}
	for _, sub := range group.Subcommands {
		names[sub.Name] = true
	}
	if group.Name != GroupName || len(group.Subcommands) != 3 || !names["validate"] || !names["fix"] || !names["fix-apply"] {
		t.Fatalf("unexpected group: %+v", group)
	}
}

func TestPresentationReportDoesNotSynthesizeHistoricalContract(t *testing.T) {
	summary, lines := presentationReport(&commonv1.PhasePresentation{ContractVersion: "legacy"}, nil)
	if summary == "" || len(lines) != 1 {
		t.Fatalf("historical presentation must be explicit: summary=%q lines=%v", summary, lines)
	}
}

func TestFindingsExplainWarningsWithoutOfferingManualRepairsAsAutomatic(t *testing.T) {
	rows, hints := findings(&validation.BrandingScanResponse{Scenario: "sample", Findings: []*validation.BrandingFinding{
		{RuleId: "icon", Description: "Starter artwork", RecommendedRemediation: "Choose a logo", Severity: "warning"},
		{RuleId: "name", Description: "Missing home name", AutofixAvailable: true},
	}}, "")
	if len(rows) != 2 || !strings.Contains(rows[0], "Starter artwork") || !strings.Contains(rows[0], "Choose a logo") || len(hints) != 1 || hints[0] != "brand-manager provider fix sample --rule name" {
		t.Fatalf("rows %v, hints %v", rows, hints)
	}
}

type previewClient struct {
	mismatched bool
	svc.ScenarioValidationServiceClient
	request  *sv.FixRequest
	revision string
}

func (c *previewClient) PreviewFix(_ context.Context, req *connect.Request[sv.FixRequest]) (*connect.Response[sv.FixResponse], error) {
	c.request = req.Msg
	resp := connect.NewResponse(&sv.FixResponse{Scenario: req.Msg.Scenario, Candidates: []*sv.FixCandidate{{RuleId: "name", FilePath: "ui/index.html"}}})
	if c.mismatched {
		resp.Msg.Scenario = "another-app"
	}
	resp.Header().Set("X-Brand-Preview-Revision", strings.Repeat("a", 64))
	return resp, nil
}

func (c *previewClient) ApplyFix(_ context.Context, req *connect.Request[sv.FixRequest]) (*connect.Response[sv.FixResponse], error) {
	c.revision = req.Header().Get("X-Brand-Preview-Revision")
	return connect.NewResponse(&sv.FixResponse{Scenario: req.Msg.Scenario}), nil
}

func TestPreviewKeepsScopeWhenSuggestingApply(t *testing.T) {
	const path = "/tmp/Books and More"
	client := &previewClient{}
	h := handlers{client: client}
	var output strings.Builder
	opts := cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "scenario"}}, Flags: []cliapp.Flag{{Name: "path"}, {Name: "rule"}, {Name: "revision"}}},
		Flags:  map[string]string{"path": path, "rule": "name"}, Positionals: map[string]string{"scenario": "books"}, Stdout: &output,
	}
	if err := h.fix(cliapp.NewTestRunContext(opts), false); err != nil {
		t.Fatal(err)
	}
	if client.request.GetPath() != path || strings.Join(client.request.GetRuleIds(), ",") != "name" || !strings.Contains(output.String(), "fix-apply books --path '/tmp/Books and More' --rule name --revision "+strings.Repeat("a", 64)) || !strings.Contains(output.String(), "validate books --path '/tmp/Books and More'") {
		t.Fatalf("preview %v suggested %q", client.request, output.String())
	}
	opts.Flags["revision"] = strings.Repeat("a", 64)
	if err := h.fix(cliapp.NewTestRunContext(opts), true); err != nil || client.revision != opts.Flags["revision"] {
		t.Fatalf("apply revision %q, error %v", client.revision, err)
	}
	client.request = nil
	opts.Flags["rule"] = " , "
	if err := h.fix(cliapp.NewTestRunContext(opts), false); err == nil || client.request != nil {
		t.Fatalf("blank rule widened scope: %v, %v", client.request, err)
	}
}

func TestPassingReportRetainsWarningAndSkippedReason(t *testing.T) {
	native := &validation.BrandingScanResponse{Scenario: "books", Findings: []*validation.BrandingFinding{
		{RuleId: "name", Severity: "warning", Description: "Missing home label", AutofixAvailable: true},
	}, Summary: &validation.BrandingScanSummary{Checked: 1, Skipped: 1, Warnings: 1, Autofixable: 1}}
	detail, err := anypb.New(native)
	if err != nil {
		t.Fatal(err)
	}
	resp := &sv.ValidateScenarioResponse{Scenario: "books", Status: sv.ValidationStatus_VALIDATION_STATUS_PASSED, NativeDetail: detail, Assessment: &commonv1.MaturityAssessment{
		Presentation: &commonv1.PhasePresentation{ContractVersion: "v1", UnknownCount: 1, Capabilities: []*commonv1.PhaseCapabilityPresentation{
			{Id: "name", CurrentLevel: "L1", CurrentSummary: "Review the app name"},
			{Id: "ver", CurrentLevel: "L0", UnknownCount: 1, CurrentSummary: "No approved brand linked", NextUnlock: "Link a delivery record."},
		}},
	}}
	report := validationReport(resp, "/tmp/Books")
	rows := strings.Join(report.Results, "\n")
	if len(report.Results) != 2 || strings.Count(rows, "No approved brand linked") != 1 || !strings.Contains(rows, "Link a delivery record.") || !strings.Contains(rows, "Missing home label") || report.Summary[0] != "books · Review needed · 1 warning · 1 skipped" || report.Summary[1] != "1 of 2 checked · 0 clear · 1 automatic fix" || len(report.RetrievalHints) != 1 || report.RetrievalHints[0] != "brand-manager provider fix books --path /tmp/Books --rule name" {
		t.Fatalf("report %+v", report)
	}
	resp.Scenario = "different"
	if mismatched := validationReport(resp, ""); len(mismatched.RetrievalHints) != 0 || !strings.Contains(strings.Join(mismatched.Summary, " "), "different app") {
		t.Fatalf("offered repair against mismatched evidence: %+v", mismatched)
	}
}

type validationClient struct {
	svc.ScenarioValidationServiceClient
	status sv.ValidationStatus
}

func (c validationClient) ValidateScenario(_ context.Context, req *connect.Request[sv.ValidateScenarioRequest]) (*connect.Response[sv.ValidateScenarioResponse], error) {
	return connect.NewResponse(&sv.ValidateScenarioResponse{Scenario: req.Msg.Scenario, Status: c.status}), nil
}

func TestValidationRendersBeforeReturningOutcome(t *testing.T) {
	for _, tc := range []struct {
		status sv.ValidationStatus
		failed bool
	}{
		{sv.ValidationStatus_VALIDATION_STATUS_PASSED, false},
		{sv.ValidationStatus_VALIDATION_STATUS_SKIPPED, false},
		{sv.ValidationStatus_VALIDATION_STATUS_FAILED, true},
		{sv.ValidationStatus_VALIDATION_STATUS_NOT_EVALUATED, true},
		{sv.ValidationStatus_VALIDATION_STATUS_UNSPECIFIED, true},
		{sv.ValidationStatus(99), true},
	} {
		for _, json := range []bool{false, true} {
			var output strings.Builder
			h := handlers{client: validationClient{status: tc.status}}
			ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
				Schema:      cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "scenario"}}, Flags: []cliapp.Flag{{Name: "path"}}},
				Positionals: map[string]string{"scenario": "books"}, Stdout: &output, JSON: json,
			})
			err := h.validationCommand().Run(ctx)
			if (err != nil) != tc.failed || !strings.Contains(output.String(), "books") {
				t.Fatalf("status=%v json=%v error=%v report=%q", tc.status, json, err, output.String())
			}
		}
	}
}

func TestPassingHeadlineRequiresCompleteCoverageToSayClear(t *testing.T) {
	p := &commonv1.PhasePresentation{ContractVersion: "v1", Clean: true, Capabilities: []*commonv1.PhaseCapabilityPresentation{{Id: "icon", Clean: true}}}
	response := &sv.ValidateScenarioResponse{Scenario: "books", Status: sv.ValidationStatus_VALIDATION_STATUS_PASSED, Assessment: &commonv1.MaturityAssessment{Presentation: p}}
	scan := &validation.BrandingScanResponse{Scenario: "books", Status: "passed"}
	if got := headline(response, scan); got != "books · All checks clear" {
		t.Fatal(got)
	}
	p.Capabilities[0].Clean = false
	if got := headline(response, scan); got != "books · Incomplete evidence" {
		t.Fatal(got)
	}
	p.Capabilities[0].Clean = true
	scan.Summary = &validation.BrandingScanSummary{Warnings: 1}
	if got := headline(response, scan); got != "books · Review needed · 1 warning" {
		t.Fatal(got)
	}
	scan.Summary = nil
	p.UnknownCount = 1
	if got := headline(response, scan); got != "books · Partial check · 1 skipped" {
		t.Fatal(got)
	}
	p.UnknownCount = 0
	if got := headline(response, nil); got != "books · Incomplete evidence" {
		t.Fatal(got)
	}
}

func TestMismatchedPreviewCannotSuggestAnApplyCommand(t *testing.T) {
	h := handlers{client: &previewClient{mismatched: true}}
	var output strings.Builder
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "path"}, {Name: "rule"}}, Positionals: []cliapp.Positional{{Name: "scenario"}}}, Positionals: map[string]string{"scenario": "books"}, Stdout: &output})
	if err := h.fix(ctx, false); err == nil || !strings.Contains(err.Error(), "different app") || strings.Contains(output.String(), "fix-apply") {
		t.Fatalf("unverified preview: %q, %v", output.String(), err)
	}
}
