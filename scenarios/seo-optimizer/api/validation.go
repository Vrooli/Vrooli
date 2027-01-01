package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/metrics"
	"github.com/vrooli/maturity-go/assessment"
	repo "github.com/vrooli/repo-contract-go"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"google.golang.org/protobuf/types/known/structpb"
	"seo-optimizer-api/internal/release"
)

type pageProvider struct {
	rpc.UnimplementedScenarioValidationServiceHandler
	root     string
	evidence string
	spec     assessment.Spec
}

func registerSEOValidation() {
	root, err := repo.ResolveRepoRoot()
	if err != nil {
		log.Print("Public page validation unavailable outside a repository")
		return
	}
	path, h, err := pageHandler(root, os.Getenv("SEO_RELEASE_EVIDENCE_DIR"))
	if err != nil {
		log.Printf("Public page validation unavailable: %v", err)
		return
	}
	http.Handle(path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authn.FromThisComputer(r) {
			http.Error(w, "This validation provider is local to Test Genie.", 403)
			return
		}
		h.ServeHTTP(w, r)
	}))
}
func pageHandler(root, evidence string) (string, http.Handler, error) {
	own := repo.ScenarioRoot(root, "seo-optimizer")
	desc, err := assessment.LoadDescriber(own)
	if err != nil {
		return "", nil, err
	}
	spec, err := assessment.LoadSpecFromScenario(own)
	if err != nil {
		return "", nil, err
	}
	path, h := rpc.NewScenarioValidationServiceHandler(assessment.Serve(&pageProvider{root: root, evidence: evidence, spec: *spec}, desc))
	return path, h, nil
}

func (h *pageProvider) ValidateScenario(ctx context.Context, req *connect.Request[validation.ValidateScenarioRequest]) (*connect.Response[validation.ValidateScenarioResponse], error) {
	name := req.Msg.GetScenario()
	if !repo.IsScenarioSlug(name) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("choose an installed scenario"))
	}
	dir := repo.ScenarioRoot(h.root, name)
	if path := req.Msg.GetPath(); path != "" && filepath.Clean(path) != dir {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("validate the installed scenario path"))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	collector := metrics.Start()
	result := release.Check(name, dir, h.evidence, time.Now().UTC())
	elapsed := collector.Stop()
	var findings []assessment.Finding
	for _, f := range result.Findings {
		sev := "SEVERITY_WARNING"
		if f.State == "fail" {
			sev = "SEVERITY_ERROR"
		} else if f.State == "skipped" {
			sev = "SEVERITY_INFO"
		}
		loc := f.Route
		if loc == "" {
			loc = ".vrooli/seo.json"
		}
		findings = append(findings, assessment.Finding{Phase: "seo", Code: "public-page", Location: loc, Severity: sev, Title: f.Message, Message: f.Message, Remediation: "Reconcile the route inventory, then retain fresh deployment and visitor receipts.", Evidence: []*common.AssessmentEvidence{{Kind: "seo." + f.State, Locator: loc, Summary: f.Message}}})
	}
	a, err := assessment.BuildProtoAssessment(assessment.BuildInput{Scenario: name, Spec: h.spec, Findings: findings})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	status := validation.ValidationStatus_VALIDATION_STATUS_UNSPECIFIED
	if result.State == "unknown" || result.State == "skipped" {
		status = validation.ValidationStatus_VALIDATION_STATUS_NOT_EVALUATED
		if result.State == "skipped" {
			status = validation.ValidationStatus_VALIDATION_STATUS_SKIPPED
		}
		if len(a.Capabilities) == 1 {
			c := a.Capabilities[0]
			c.CurrentLevel, c.NextLevel, c.Clean, c.UnknownCount = "L0", "L1", false, 1
			c.CurrentSummary, c.PriorityReason = result.Findings[0].Message, result.Findings[0].Message
			c.NextUnlock = h.spec.Capabilities[0].Levels[0].NextUnlock
			a.Local.CurrentLevel, a.Local.NextLevel, a.Local.Clean, a.Local.UnknownCount = "L0", "L1", false, 1
			if focus := a.GetHighestPriorityCapability(); focus != nil {
				focus.CurrentLevel, focus.NextLevel, focus.Reason = "L0", "L1", c.CurrentSummary
			}
			a.Presentation = assessment.BuildPhasePresentation(a)
		}
	}
	detail := &structpb.Struct{}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	if err = detail.UnmarshalJSON(raw); err != nil {
		return nil, err
	}
	out, err := assessment.BuildValidationResponse(name, a, detail, elapsed, assessment.WithValidationStatus(status))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(out), nil
}
