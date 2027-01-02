// Package validation exposes brand-manager's ScenarioValidationService handler:
// the served Connect-RPC surface test-genie's `branding` delegated phase calls.
// It wraps the transport-agnostic branding scan (internal/validation) in the
// shared scenario-validation contract + maturity assessment.
package validation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"

	"github.com/vrooli/api-core/metrics"
	"github.com/vrooli/maturity-go/assessment"
	repocontract "github.com/vrooli/repo-contract-go"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"

	"brand-manager/handlers/internal/rpcerr"
	"brand-manager/internal/appfiles"
	"brand-manager/internal/catalog"
	bscan "brand-manager/internal/validation"
)

// Handler implements scenariovalidationconnect.ScenarioValidationServiceHandler.
type Handler struct {
	// scenarioDir is the repository contract’s directory for target scenarios
	// and brand-manager's own maturity spec. Resolved once at construction.
	scenarioDir string
}

// NewHandler resolves the repo root and returns a branding validation handler.
// A resolution failure is non-fatal: the handler still serves but reports an
// error per request (so a misconfigured environment degrades, not crashes).
func NewHandler() *Handler {
	root := ""
	if contract, repoRoot, err := repocontract.LoadDefaultFromEnvOrCWD(); err == nil {
		root = filepath.Join(repoRoot, contract.Layout().ScenarioDir)
	}
	return &Handler{scenarioDir: root}
}

// resolveTarget turns a (scenario, path) request into a concrete scenario name
// and readable root directory.
func (h *Handler) resolveTarget(scenario, path string) (string, string, error) {
	scenario = strings.TrimSpace(scenario)
	path = strings.TrimSpace(path)
	if path == "" {
		if !repocontract.IsScenarioSlug(scenario) {
			return "", "", connect.NewError(connect.CodeInvalidArgument, errors.New("provide a valid scenario name or path"))
		}
		if h.scenarioDir == "" {
			return "", "", connect.NewError(connect.CodeInternal, errors.New("repository root could not be resolved"))
		}
		path = filepath.Join(h.scenarioDir, scenario)
	} else if scenario == "" {
		scenario = filepath.Base(filepath.Clean(path))
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", "", providerError(fmt.Errorf("locate scenario %q: %w", scenario, err))
	}
	if !info.IsDir() {
		return "", "", connect.NewError(connect.CodeInvalidArgument, errors.New("The scenario path must be a directory."))
	}
	return scenario, path, nil
}

// Keep validation, preview and apply consistent. A malformed target or broken
// policy is a precondition failure even when its cause is a JSON parse error.
func providerError(err error) error {
	failure := func(code connect.Code, message string) error { return connect.NewError(code, errors.New(message)) }
	switch {
	case errors.Is(err, appfiles.ErrRollback):
		return failure(connect.CodeDataLoss, "Some files could not be restored. Inspect the app before retrying.")
	case errors.Is(err, catalog.ErrChanged):
		return failure(connect.CodeAborted, catalog.ErrChanged.Error())
	case errors.Is(err, appfiles.ErrInvalidTarget):
		return failure(connect.CodeFailedPrecondition, "Check that the page and manifest are regular files.")
	case errors.Is(err, bscan.ErrUnknownRule):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, os.ErrPermission):
		return failure(connect.CodePermissionDenied, "Check access to the app files and library.")
	case errors.Is(err, bscan.ErrPolicy):
		return failure(connect.CodeFailedPrecondition, "Cannot read the release policy. Check Brand Manager settings.")
	case errors.Is(err, bscan.ErrInspection):
		return failure(connect.CodeFailedPrecondition, catalog.InspectionMessage(err))
	case errors.Is(err, os.ErrNotExist):
		return failure(connect.CodeNotFound, "Scenario folder not found. Check the name or path.")
	default:
		return rpcerr.Failure(nil, "branding check", err)
	}
}

func (h *Handler) ValidateScenario(
	ctx context.Context,
	req *connect.Request[scenariovalidationv1.ValidateScenarioRequest],
) (*connect.Response[scenariovalidationv1.ValidateScenarioResponse], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	scenario, root, err := h.resolveTarget(req.Msg.GetScenario(), req.Msg.GetPath())
	if err != nil {
		return nil, err
	}
	spec, err := h.loadSpec()
	if err != nil {
		return nil, rpcerr.Failure(nil, "loading the branding descriptor", err)
	}

	collector := metrics.Start()
	scan, err := bscan.ScanScenario(scenario, root)
	if err != nil {
		collector.Stop()
		return nil, providerError(err)
	}
	native, err := scanToProto(scan)
	if err != nil {
		collector.Stop()
		return nil, rpcerr.Failure(nil, "building branding details", err)
	}

	maturity, err := bscan.BuildMaturityAssessment(scan, *spec)
	if err != nil {
		collector.Stop()
		return nil, rpcerr.Failure(nil, "building the branding assessment", err)
	}
	native.Assessment = maturity

	execMetrics := collector.Stop()
	var opts []assessment.ValidationResponseOption
	if scan.AllSkipped() {
		opts = append(opts, assessment.WithValidationStatus(scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_SKIPPED))
	}
	resp, err := assessment.BuildValidationResponse(scenario, maturity, native, execMetrics, opts...)
	if err != nil {
		return nil, rpcerr.Failure(nil, "building the validation response", err)
	}
	return connect.NewResponse(resp), nil
}

const revisionHeader = "X-Brand-Preview-Revision"

func (h *Handler) PreviewFix(
	ctx context.Context,
	req *connect.Request[scenariovalidationv1.FixRequest],
) (*connect.Response[scenariovalidationv1.FixResponse], error) {
	return h.fix(ctx, req.Msg, false, "")
}

func (h *Handler) ApplyFix(
	ctx context.Context,
	req *connect.Request[scenariovalidationv1.FixRequest],
) (*connect.Response[scenariovalidationv1.FixResponse], error) {
	return h.fix(ctx, req.Msg, true, req.Header().Get(revisionHeader))
}

func (h *Handler) fix(ctx context.Context, req *scenariovalidationv1.FixRequest, apply bool, expected string) (*connect.Response[scenariovalidationv1.FixResponse], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	scenario, root, err := h.resolveTarget(req.GetScenario(), req.GetPath())
	if err != nil {
		return nil, err
	}
	candidates, messages, err := bscan.BuildFixCandidates(scenario, root, req.GetRuleIds(), apply, expected)
	if err != nil {
		return nil, providerError(err)
	}
	applied := false
	out := make([]*scenariovalidationv1.FixCandidate, 0, len(candidates))
	for _, c := range candidates {
		applied = applied || c.Applied
		out = append(out, &scenariovalidationv1.FixCandidate{
			RuleId:      c.RuleID,
			FilePath:    c.FilePath,
			Description: c.Description,
			Before:      c.Before,
			After:       c.After,
			Applied:     c.Applied,
		})
	}
	resp := connect.NewResponse(&scenariovalidationv1.FixResponse{
		Scenario: scenario,
		// A successful ApplyFix call is not itself evidence of a write. The shared
		// contract reserves applied=true for responses that carry at least one
		// candidate actually written to disk.
		Applied:    applied,
		Candidates: out,
		Messages:   messages,
	})
	if !apply && len(candidates) > 0 {
		resp.Header().Set(revisionHeader, catalog.Revision(candidates))
	}
	return resp, nil
}

func (h *Handler) loadSpec() (*assessment.Spec, error) {
	if h.scenarioDir == "" {
		return nil, errors.New("repository root could not be resolved to load the branding maturity spec")
	}
	return assessment.LoadSpecFromScenario(filepath.Join(h.scenarioDir, "brand-manager"))
}
