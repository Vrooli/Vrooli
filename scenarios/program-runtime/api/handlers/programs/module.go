package programs

import (
	"context"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"

	"program-runtime/internal/budgets"
	"program-runtime/internal/module"
	internalprograms "program-runtime/internal/programs"
	"program-runtime/internal/tasks"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/provenance"
	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
	programsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs/programs_v1connect"
)

type handler struct {
	programsconnect.UnimplementedProgramServiceHandler
	service   *internalprograms.Service
	authoring internalprograms.AuthoringDeps
	discovery internalprograms.DiscoveryEvalDeps
	learning  *tasks.Store
}

func Module(service *internalprograms.Service, authoring internalprograms.AuthoringDeps, discovery ...internalprograms.DiscoveryEvalDeps) module.Module {
	return ModuleWithLearning(service, authoring, nil, discovery...)
}

func ModuleWithLearning(service *internalprograms.Service, authoring internalprograms.AuthoringDeps, learning *tasks.Store, discovery ...internalprograms.DiscoveryEvalDeps) module.Module {
	var discoveryDeps internalprograms.DiscoveryEvalDeps
	if len(discovery) > 0 {
		discoveryDeps = discovery[0]
	}
	return module.Module{Name: "programs", Mount: func(r *mux.Router) {
		path, h := programsconnect.NewProgramServiceHandler(&handler{service: service, authoring: authoring, discovery: discoveryDeps, learning: learning})
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: h})
	}, Endpoints: Endpoints}
}

func (h *handler) ListLearningFindings(ctx context.Context, req *connect.Request[programsv1.ListLearningFindingsRequest]) (*connect.Response[programsv1.ListLearningFindingsResponse], error) {
	if h.learning == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("learning store unavailable"))
	}
	limit := int(req.Msg.GetLimit())
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 100 || len(req.Msg.GetOwner()) > 128 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("limit must be 1..100 and owner bounded"))
	}
	findings, err := h.learning.ListLearningFindings(ctx, req.Msg.GetOwner())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response := &programsv1.ListLearningFindingsResponse{Truncated: len(findings) > limit}
	for _, f := range findings[:min(limit, len(findings))] {
		response.Findings = append(response.Findings, &programsv1.LearningFinding{FindingId: f.ID, Owner: f.Owner, State: f.State, Dimension: f.Dimension, Correction: f.Correction, Evidence: f.Evidence, UpdatedAt: f.UpdatedAt})
	}
	return connect.NewResponse(response), nil
}

func (h *handler) RunDiscoveryEval(ctx context.Context, req *connect.Request[programsv1.RunDiscoveryEvalRequest]) (*connect.Response[programsv1.RunDiscoveryEvalResponse], error) {
	deps := h.discovery
	if suite := req.Msg.GetSuite(); suite != "" {
		deps.SuitePath = suite
	}
	result := internalprograms.RunDiscoveryEval(ctx, deps, req.Msg.GetMode(), req.Msg.GetMaxCases())
	response := &programsv1.RunDiscoveryEvalResponse{Suite: result.Suite, Status: result.Status, Reason: result.Reason, Cases: int32(len(result.Cases)), Met: int32(result.Met), Missed: int32(result.Missed), WrongSelection: int32(result.Wrong), NullVerdict: int32(result.Null), Floor: int32(result.Floor), FloorReason: result.FloorReason, FloorMet: result.FloorMet}
	for _, item := range result.Cases {
		response.Results = append(response.Results, &programsv1.DiscoveryCaseResult{CaseId: item.ID, Intent: item.Intent, ExpectedBindingId: item.Expected, SelectedBindingId: item.Selected, Met: item.Met, NullVerdict: item.NullVerdict, WrongSelection: item.WrongSelection, Reason: item.Reason})
	}
	return connect.NewResponse(response), nil
}

func (h *handler) SubmitProgram(ctx context.Context, req *connect.Request[programsv1.SubmitProgramRequest]) (*connect.Response[programsv1.SubmitProgramResponse], error) {
	if req.Msg.GetProvenance() == programsv1.Provenance_PROVENANCE_AGENT && !provenance.FromContext(ctx).IsVerifiedAgent() {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("agent provenance requires server-verified agent identity"))
	}
	if h.service == nil || !h.service.HasSessionAuthorizer() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("session admission authorization is unavailable"))
	}
	caller := internalprograms.Caller{}
	if value := req.Msg.GetCaller(); value != nil {
		caller = internalprograms.Caller{RunID: value.GetRunId(), AgentProfile: value.GetAgentProfile(), SkillID: value.GetSkillId(), Harness: value.GetHarness()}
	}
	p, diagnostics, err := h.service.SubmitDeclared(ctx, req.Msg.SessionId, req.Msg.Source, req.Msg.Provenance, req.Msg.IncludeMaterialized, req.Msg.Explain, internalprograms.Identity{}, caller, req.Msg.Async)
	if err != nil {
		// A synchronous submission that outran its bound is DeadlineExceeded,
		// not InvalidArgument: the request was well-formed and the program is
		// still running. The accepted program travels with the error so the
		// caller has an id to wait on rather than a lost submission.
		var deadline *internalprograms.SyncDeadlineExceededError
		if errors.As(err, &deadline) {
			return nil, connect.NewError(connect.CodeDeadlineExceeded, err)
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&programsv1.SubmitProgramResponse{Program: p, Diagnostics: diagnostics}), nil
}

// WaitForProgram blocks server-side until the program is terminal or the
// bounded deadline elapses. It replaces a client-side GetProgram loop that ran
// at twenty requests a second and existed only in the CLI.
func (h *handler) WaitForProgram(ctx context.Context, req *connect.Request[programsv1.WaitForProgramRequest]) (*connect.Response[programsv1.WaitForProgramResponse], error) {
	p, err := h.service.Get(ctx, req.Msg.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err := internalprograms.RequireCallerOwner(ctx, p); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	waited := budgets.BoundWait(time.Duration(req.Msg.GetTimeoutMillis()) * time.Millisecond)
	p, terminal, err := h.service.Wait(ctx, req.Msg.GetId(), waited)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&programsv1.WaitForProgramResponse{
		Program:      p,
		Terminal:     terminal,
		WaitedMillis: waited.Milliseconds(),
	}), nil
}

func (h *handler) GetProgram(ctx context.Context, req *connect.Request[programsv1.GetProgramRequest]) (*connect.Response[programsv1.GetProgramResponse], error) {
	p, err := h.service.Get(ctx, req.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err := internalprograms.RequireCallerOwner(ctx, p); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	return connect.NewResponse(&programsv1.GetProgramResponse{Program: p}), nil
}

func (h *handler) ListPrograms(ctx context.Context, req *connect.Request[programsv1.ListProgramsRequest]) (*connect.Response[programsv1.ListProgramsResponse], error) {
	var since time.Time
	if seconds := req.Msg.GetSinceSeconds(); seconds > 0 {
		since = time.Now().UTC().Add(-time.Duration(seconds) * time.Second)
	}
	var until time.Time
	if raw := req.Msg.GetUntil(); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		until = parsed
	}
	items, err := h.service.ListFilteredWithIdentityWithError(ctx, req.Msg.SessionId, req.Msg.IncludeOperator, req.Msg.GetProvenance(), since, until, req.Msg.GetLimit(), req.Msg.GetProgramName(), req.Msg.GetProgramDigest())
	if err != nil {
		if strings.HasPrefix(err.Error(), "unknown provenance") {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	visible := items[:0]
	for _, item := range items {
		if internalprograms.RequireCallerOwner(ctx, item) == nil {
			visible = append(visible, item)
		}
	}
	return connect.NewResponse(&programsv1.ListProgramsResponse{Programs: visible}), nil
}

func (h *handler) PortfolioStats(ctx context.Context, req *connect.Request[programsv1.PortfolioStatsRequest]) (*connect.Response[programsv1.PortfolioStatsResponse], error) {
	response, err := h.service.PortfolioStats(ctx, req.Msg)
	if err != nil {
		if strings.HasPrefix(err.Error(), "unknown provenance") {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(response), nil
}

func (h *handler) MineFailures(ctx context.Context, req *connect.Request[programsv1.MineFailuresRequest]) (*connect.Response[programsv1.MineFailuresResponse], error) {
	if req.Msg.GetSince() != "" || req.Msg.GetUntil() != "" || req.Msg.GetWindowDays() != 0 || req.Msg.GetTopLimit() != 0 {
		response, err := h.service.MineFailureCohort(ctx, req.Msg)
		if err != nil {
			if errors.Is(err, internalprograms.ErrInvalidFailureCohortRequest) {
				return nil, connect.NewError(connect.CodeInvalidArgument, err)
			}
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		return connect.NewResponse(response), nil
	}
	shapes := h.service.MineFailures(ctx, req.Msg.IncludeOperator)
	return connect.NewResponse(&programsv1.MineFailuresResponse{Shapes: shapes, Count: int64(len(shapes))}), nil
}

func (h *handler) MineRefusals(ctx context.Context, req *connect.Request[programsv1.MineRefusalsRequest]) (*connect.Response[programsv1.MineRefusalsResponse], error) {
	shapes := h.service.MineRefusals(ctx, req.Msg.IncludeOperator)
	return connect.NewResponse(&programsv1.MineRefusalsResponse{Shapes: shapes, Count: int64(len(shapes))}), nil
}

func (h *handler) MineUnresolvedBindings(ctx context.Context, req *connect.Request[programsv1.MineUnresolvedBindingsRequest]) (*connect.Response[programsv1.MineUnresolvedBindingsResponse], error) {
	shapes := h.service.MineUnresolvedBindings(ctx, req.Msg.GetIncludeOperator())
	return connect.NewResponse(&programsv1.MineUnresolvedBindingsResponse{Shapes: shapes, Count: int64(len(shapes))}), nil
}

func (h *handler) GovernanceShare(ctx context.Context, req *connect.Request[programsv1.GovernanceShareRequest]) (*connect.Response[programsv1.GovernanceShareResponse], error) {
	window := time.Duration(req.Msg.GetWindowSeconds()) * time.Second
	if window <= 0 {
		window = 24 * time.Hour
	}
	end := time.Now().UTC()
	governed, observed, commands, err := h.service.GovernanceShare(ctx, end.Add(-window), req.Msg.GetIncludeOperator())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	total := governed + observed
	share := float64(0)
	if total > 0 {
		share = float64(governed) / float64(total)
	}
	return connect.NewResponse(&programsv1.GovernanceShareResponse{GovernedCalls: governed, ObservedCalls: observed, GovernedShare: share, WindowSeconds: int64(window / time.Second), WindowStart: end.Add(-window).Format(time.RFC3339Nano), WindowEnd: end.Format(time.RFC3339Nano), ObservedCommands: commands}), nil
}

// RunAuthoringEval measures first-attempt authoring correctness against the
// versioned corpus.
//
// It reports `unavailable` with a stated reason only when a dependency is
// genuinely missing. It must never return a fixed unavailable response: that is
// indistinguishable from an honest degradation to every caller, and it passes
// the floor gate trivially because a floor comparison is skipped when nothing
// was measured.
func (h *handler) RunAuthoringEval(ctx context.Context, req *connect.Request[programsv1.RunAuthoringEvalRequest]) (*connect.Response[programsv1.RunAuthoringEvalResponse], error) {
	deps := h.authoring
	if suite := req.Msg.GetSuite(); suite != "" {
		deps.SuitePath = suite
	}
	// The eval must carry a deadline, not merely respect one it happens to be
	// given. Go's http.Server write timeout does not create a context deadline,
	// so without this the run's per-case reserve had nothing to measure against:
	// it would author twelve programs at up to three minutes each and be severed
	// mid-write — the `unexpected EOF` this repair exists to remove. Bounded
	// here so the eval always returns a result: `measured` when it finished,
	// `partial` when it stopped early and said how much it skipped.
	ctx, cancel := context.WithTimeout(ctx, budgets.AuthoringEval)
	defer cancel()
	result := internalprograms.RunAuthoringEval(ctx, deps)
	cases := make([]*programsv1.AuthoringCaseResult, 0, len(result.Cases))
	for _, item := range result.Cases {
		cases = append(cases, &programsv1.AuthoringCaseResult{
			CaseId:                  item.CaseID,
			Authored:                item.Authored,
			FirstAttemptOk:          item.FirstAttempt,
			Cause:                   item.Cause,
			AgentBytes:              item.AgentBytes,
			Model:                   item.Model,
			RuleId:                  item.RuleID,
			FailureDetail:           item.FailureDetail,
			TaskSha256:              item.TaskSHA256,
			SourceSha256:            item.SourceSHA256,
			GenerationElapsedMs:     item.GenerationElapsedMS,
			ExecutionElapsedMs:      item.ExecutionElapsedMS,
			OracleElapsedMs:         item.OracleElapsedMS,
			ElapsedToFirstWorkingMs: item.ElapsedToFirstWorkingMS,
			CaseStartOffsetMs:       item.CaseStartOffsetMS,
			CaseStatus:              item.CaseStatus,
			AttemptCount:            item.AttemptCount,
			RetryCount:              item.RetryCount,
			FixtureCalls:            item.FixtureCalls,
			AuthorProvider:          item.AuthorProvider,
		})
	}
	ruleMisses := make([]*programsv1.AuthoringRuleMiss, 0, len(result.RuleMisses))
	for _, item := range result.RuleMisses {
		ruleMisses = append(ruleMisses, &programsv1.AuthoringRuleMiss{RuleId: item.RuleID, Count: item.Count})
	}
	return connect.NewResponse(&programsv1.RunAuthoringEvalResponse{
		Suite:               result.Suite,
		Status:              result.Status,
		Reason:              result.Reason,
		Floor:               result.Floor,
		Met:                 result.Met,
		Missed:              result.Missed,
		WrongResult:         result.WrongResult,
		Unavailable:         result.Unavailable,
		FloorMet:            result.FloorMet,
		Cases:               int32(len(result.Cases)),
		Results:             cases,
		NotAttempted:        result.NotAttempted,
		HarnessStamp:        result.HarnessStamp,
		RuleMisses:          ruleMisses,
		ReceiptVersion:      result.ReceiptVersion,
		CorpusSha256:        result.CorpusSHA256,
		InstructionSha256:   result.InstructionSHA256,
		RuntimeRevision:     result.RuntimeRevision,
		AuthorRole:          result.AuthorRole,
		AuthorSchemaSha256:  result.AuthorSchemaSHA256,
		RoutePolicyRevision: result.RoutePolicyRevision,
		StartedAt:           result.StartedAt,
		ElapsedMs:           result.ElapsedMS,
		TotalBudgetMs:       result.TotalBudgetMS,
		PerCaseReserveMs:    result.PerCaseReserveMS,
	}), nil
}
