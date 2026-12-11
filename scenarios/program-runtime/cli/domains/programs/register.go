package programs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/vrooli/cli-core/cliapp"
	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
	programsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs/programs_v1connect"
)

const GroupName = "programs"

type handlers struct {
	client programsconnect.ProgramServiceClient
}

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	h := &handlers{client: programsconnect.NewProgramServiceClient(httpClient, baseURL)}
	return cliapp.LoadFromManifestPrimitives(manifest, GroupName, map[string]cliapp.PrimitiveHandler{"scaffold": h.scaffoldPrimitive(), "validate": h.validatePrimitive(), "vrooli.program_runtime.v1.programs.ProgramService.ListLearningFindings": cliapp.ProtoList(h.learningFindings, h.learningFindingsReport), "ProgramService.SubmitProgram": cliapp.ProtoMutation(h.submit, h.submitReport), "ProgramService.GetProgram": cliapp.ProtoList(h.get, h.programReport), "ProgramService.WaitForProgram": cliapp.ProtoList(h.waitCommand, h.waitReport), "ProgramService.ListPrograms": cliapp.ProtoList(h.list, h.listReport), "ProgramService.PortfolioStats": cliapp.ProtoList(h.portfolio, h.portfolioReport), "vrooli.program_runtime.v1.programs.ProgramService.MineFailures": cliapp.ProtoList(h.mine, h.failureReport), "vrooli.program_runtime.v1.programs.ProgramService.MineRefusals": cliapp.ProtoList(h.mineRefusals, h.refusalReport), "vrooli.program_runtime.v1.programs.ProgramService.MineUnresolvedBindings": cliapp.ProtoList(h.mineUnresolved, h.unresolvedReport), "vrooli.program_runtime.v1.programs.ProgramService.GovernanceShare": cliapp.ProtoList(h.governanceShare, h.governanceReport)})
}

func (h *handlers) portfolio(ctx cliapp.OperationContext) (*programsv1.PortfolioStatsResponse, error) {
	days := int64(0)
	if raw := strings.TrimSpace(ctx.Flag("window-days")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || parsed < 0 {
			return nil, fmt.Errorf("window-days must be a non-negative integer")
		}
		days = parsed
	}
	r, err := h.client.PortfolioStats(context.Background(), connect.NewRequest(&programsv1.PortfolioStatsRequest{WindowDays: int32(days), Scenario: ctx.Flag("scenario"), ProgramName: ctx.Flag("program-name"), Provenance: ctx.Flag("provenance"), IncludeAdHoc: ctx.BoolFlag("include-ad-hoc")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("portfolio stats", err, nil)
	}
	return r.Msg, nil
}

func (*handlers) portfolioReport(_ cliapp.OperationContext, r *programsv1.PortfolioStatsResponse) cliapp.ListReport {
	results := make([]string, 0, len(r.GetRows()))
	for _, row := range r.GetRows() {
		results = append(results, fmt.Sprintf("%s runs=%d success=%.3f p50=%dms p95=%dms pressure=%.3f agent=%d operator=%d test=%d callers=%d days=%d", row.GetName(), row.GetRuns(), row.GetSuccessRate(), row.GetP50Millis(), row.GetP95Millis(), row.GetBudgetPressure(), row.GetAgentRuns(), row.GetOperatorRuns(), row.GetTestRuns(), row.GetDistinctCallers(), row.GetDistinctDays()))
	}
	summary := []string{fmt.Sprintf("%d portfolio row(s), %d declared, %d executed.", len(r.GetRows()), r.GetProgramsDeclared(), r.GetProgramsExecuted())}
	summary = append(summary, "Window: "+r.GetWindowStart()+" to "+r.GetWindowEnd()+".")
	share := 0.0
	if r.GetEligibleRunDenominator() > 0 {
		share = float64(r.GetVerifiedAgentRuns()) / float64(r.GetEligibleRunDenominator())
	}
	summary = append(summary,
		fmt.Sprintf("Verified agent share: %d/%d eligible program invocations (%.1f%%).", r.GetVerifiedAgentRuns(), r.GetEligibleRunDenominator(), share*100),
		fmt.Sprintf("Agent caller identity: absent=%d present-but-unverified=%d verified=%d inconsistent=%d.", r.GetAgentIdentityAbsentRuns(), r.GetAgentIdentityPresentUnverifiedRuns(), r.GetAgentIdentityVerifiedRuns(), r.GetAgentIdentityInconsistentRuns()),
		"Eligibility exclusions: "+formatEligibilityExclusions(r.GetEligibilityExclusions()),
		"Eligibility scope: "+r.GetEligibilityScope(),
	)
	if r.GetContractIndexReason() != "" {
		summary = append(summary, "Contract metadata: "+r.GetContractIndexReason())
	}
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Program portfolio", Results: results, ListShaped: true, ResultCount: len(results)}
}

func formatEligibilityExclusions(exclusions []*programsv1.PortfolioEligibilityExclusion) string {
	items := append([]*programsv1.PortfolioEligibilityExclusion(nil), exclusions...)
	sort.Slice(items, func(i, j int) bool { return items[i].GetReason() < items[j].GetReason() })
	parts := make([]string, 0, len(items))
	for _, exclusion := range items {
		parts = append(parts, fmt.Sprintf("%s=%d", exclusion.GetReason(), exclusion.GetRuns()))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

func (h *handlers) governanceShare(ctx cliapp.OperationContext) (*programsv1.GovernanceShareResponse, error) {
	window, err := strconv.ParseInt(ctx.Flag("window-seconds"), 10, 64)
	if err != nil || window <= 0 {
		return nil, fmt.Errorf("window-seconds must be a positive integer")
	}
	r, err := h.client.GovernanceShare(context.Background(), connect.NewRequest(&programsv1.GovernanceShareRequest{WindowSeconds: window, IncludeOperator: ctx.BoolFlag("include-operator")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("governance share", err, nil)
	}
	return r.Msg, nil
}

func (*handlers) governanceReport(_ cliapp.OperationContext, r *programsv1.GovernanceShareResponse) cliapp.ListReport {
	results := []string{fmt.Sprintf("Governed calls: %d", r.GetGovernedCalls()), fmt.Sprintf("Observed calls: %d", r.GetObservedCalls()), fmt.Sprintf("Governed share: %.4f", r.GetGovernedShare()), "Window: " + r.GetWindowStart() + " to " + r.GetWindowEnd()}
	for _, command := range r.GetObservedCommands() {
		results = append(results, fmt.Sprintf("Observed %s: count=%d last_seen=%s", command.GetAttemptedName(), command.GetCount(), command.GetLastSeen()))
	}
	return cliapp.ListReport{Summary: []string{"Governed versus observed call share."}, ResultsHeading: "Governance", Results: results, ListShaped: true, ResultCount: len(results)}
}

func (h *handlers) submit(ctx cliapp.OperationContext) (*programsv1.SubmitProgramResponse, error) {
	provenance, err := parseProvenance(ctx.Flag("provenance"))
	if err != nil {
		return nil, err
	}
	source, err := programSource(ctx.Flag("source"), ctx.Flag("source-file"))
	if err != nil {
		return nil, err
	}
	async := ctx.BoolFlag("async")
	waitTimeout, err := parseWaitTimeout(ctx.Flag("wait-timeout"))
	if err != nil {
		return nil, err
	}
	if waitTimeout > 0 {
		async = true
	}
	callerValue := func(flag, env string) string {
		if raw := strings.TrimSpace(ctx.Flag(flag)); raw != "" {
			return raw
		}
		return strings.TrimSpace(os.Getenv(env))
	}
	caller := &programsv1.Caller{RunId: callerValue("caller-run-id", "VROOLI_RUN_ID"), AgentProfile: callerValue("caller-agent-profile", "VROOLI_AGENT_PROFILE"), SkillId: callerValue("caller-skill-id", "VROOLI_SKILL_ID"), Harness: callerValue("caller-harness", "VROOLI_HARNESS")}
	if caller.Harness == "" {
		caller.Harness = "cli"
	}
	r, e := h.client.SubmitProgram(context.Background(), connect.NewRequest(&programsv1.SubmitProgramRequest{SessionId: ctx.Flag("session-id"), Source: source, Provenance: provenance, IncludeMaterialized: ctx.BoolFlag("include-materialized"), Explain: ctx.BoolFlag("explain"), Async: async, Caller: caller}))
	if e != nil {
		return nil, cliapp.WrapAPIError("submit program", e, nil)
	}
	if waitTimeout > 0 && r.Msg.GetProgram() != nil {
		return h.wait(context.Background(), r.Msg.GetProgram().GetId(), waitTimeout)
	}
	return r.Msg, nil
}

// wait blocks once on the server-side wait RPC.
//
// This used to be a client-side loop calling GetProgram every 50ms — twenty
// requests a second for the whole life of the program — which contradicted the
// project rule that a caller blocks once and never polls, and which no
// non-CLI consumer could reuse. The runtime clamps the deadline, so a request
// longer than the ceiling returns the current non-terminal program and the
// caller resumes explicitly rather than spinning.
func (h *handlers) wait(parent context.Context, id string, timeout time.Duration) (*programsv1.SubmitProgramResponse, error) {
	// The transport deadline exceeds the requested wait so the server, not the
	// client, is the party that decides the wait is over.
	ctx, cancel := context.WithTimeout(parent, timeout+waitTransportMargin)
	defer cancel()
	result, err := h.client.WaitForProgram(ctx, connect.NewRequest(&programsv1.WaitForProgramRequest{
		Id:            id,
		TimeoutMillis: timeout.Milliseconds(),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("wait for program", err, nil)
	}
	return &programsv1.SubmitProgramResponse{Program: result.Msg.GetProgram()}, nil
}

// waitTransportMargin is the slack between the requested server-side wait and
// the client's transport deadline, so a wait that returns exactly at its
// deadline is never reported as a client-side timeout.
const waitTransportMargin = 15 * time.Second

func parseWaitTimeout(value string) (time.Duration, error) {
	if strings.TrimSpace(value) == "" {
		return 0, nil
	}
	duration, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("wait-timeout must be a positive duration such as 30s")
	}
	return duration, nil
}

func programSource(source, sourceFile string) (string, error) {
	if strings.TrimSpace(source) != "" && strings.TrimSpace(sourceFile) != "" {
		return "", fmt.Errorf("source and source-file are mutually exclusive")
	}
	if strings.TrimSpace(sourceFile) == "" {
		return source, nil
	}
	if sourceFile == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("read program source from stdin: %w", err)
		}
		return string(data), nil
	}
	data, err := os.ReadFile(sourceFile)
	if err != nil {
		return "", fmt.Errorf("read program source file %q: %w", sourceFile, err)
	}
	return string(data), nil
}

func (h *handlers) get(ctx cliapp.OperationContext) (*programsv1.GetProgramResponse, error) {
	r, e := h.client.GetProgram(context.Background(), connect.NewRequest(&programsv1.GetProgramRequest{Id: ctx.Positional("id")}))
	if e != nil {
		return nil, cliapp.WrapAPIError("get program", e, nil)
	}
	return r.Msg, nil
}

// waitCommand is the standalone block-once primitive. It exists as its own
// command, not only as a flag on submit, so a caller that already has a program
// id — a resumed wait, a workflow step, an operator following up — has a
// governed way to block without reimplementing a poll loop.
func (h *handlers) waitCommand(ctx cliapp.OperationContext) (*programsv1.WaitForProgramResponse, error) {
	timeout, err := parseWaitTimeout(ctx.Flag("timeout"))
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(context.Background(), timeout+waitTransportMargin)
	defer cancel()
	r, e := h.client.WaitForProgram(callCtx, connect.NewRequest(&programsv1.WaitForProgramRequest{
		Id:            ctx.Positional("id"),
		TimeoutMillis: timeout.Milliseconds(),
	}))
	if e != nil {
		return nil, cliapp.WrapAPIError("wait for program", e, nil)
	}
	return r.Msg, nil
}

func (*handlers) waitReport(_ cliapp.OperationContext, r *programsv1.WaitForProgramResponse) cliapp.ListReport {
	if r.GetTerminal() {
		summary := []string{fmt.Sprintf("Program %s is terminal: %s.", r.GetProgram().GetId(), r.GetProgram().GetStatus())}
		if line := learningSummary(r.GetProgram().GetLearningJson()); line != "" {
			summary = append(summary, line)
		}
		return cliapp.ListReport{Summary: summary}
	}
	// Not-terminal is a stated outcome, not a failure: the wait returned at its
	// bound and the caller may wait again on the same id.
	return cliapp.ListReport{Summary: []string{fmt.Sprintf(
		"Program %s is still %s after %dms; wait again on the same id to resume.",
		r.GetProgram().GetId(), r.GetProgram().GetStatus(), r.GetWaitedMillis())}}
}

func (h *handlers) list(ctx cliapp.OperationContext) (*programsv1.ListProgramsResponse, error) {
	var since int64
	if raw := strings.TrimSpace(ctx.Flag("since-seconds")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return nil, fmt.Errorf("since-seconds must be positive")
		}
		since = parsed
	}
	var limit int32
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || parsed <= 0 {
			return nil, fmt.Errorf("limit must be a positive integer")
		}
		limit = int32(parsed)
	}
	until := strings.TrimSpace(ctx.Flag("until"))
	if until != "" {
		if _, err := time.Parse(time.RFC3339Nano, until); err != nil {
			return nil, fmt.Errorf("until must be RFC3339")
		}
	}
	r, e := h.client.ListPrograms(context.Background(), connect.NewRequest(&programsv1.ListProgramsRequest{SessionId: ctx.Flag("session-id"), IncludeOperator: ctx.BoolFlag("include-operator"), Provenance: ctx.Flag("provenance"), SinceSeconds: since, Until: until, Limit: limit, ProgramName: ctx.Flag("program-name"), ProgramDigest: ctx.Flag("program-digest")}))
	if e != nil {
		return nil, cliapp.WrapAPIError("list programs", e, nil)
	}
	return r.Msg, nil
}

func (h *handlers) mine(ctx cliapp.OperationContext) (*programsv1.MineFailuresResponse, error) {
	since, until := strings.TrimSpace(ctx.Flag("since")), strings.TrimSpace(ctx.Flag("until"))
	days, limit := int64(0), int64(0)
	if raw := strings.TrimSpace(ctx.Flag("window-days")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || parsed < 1 || parsed > 90 {
			return nil, fmt.Errorf("window-days must be an integer from 1 to 90")
		}
		days = parsed
	}
	if since != "" || until != "" {
		if since == "" || until == "" || days != 0 {
			return nil, fmt.Errorf("supply both --since and --until, or --window-days, not both")
		}
		if _, err := time.Parse(time.RFC3339Nano, since); err != nil {
			return nil, fmt.Errorf("since must be RFC3339")
		}
		if _, err := time.Parse(time.RFC3339Nano, until); err != nil {
			return nil, fmt.Errorf("until must be RFC3339")
		}
	}
	if raw := strings.TrimSpace(ctx.Flag("top-limit")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || parsed < 1 || parsed > 5 {
			return nil, fmt.Errorf("top-limit must be an integer from 1 to 5")
		}
		limit = parsed
	}
	if limit > 0 && since == "" && days == 0 {
		return nil, fmt.Errorf("--top-limit requires --since/--until or --window-days")
	}
	r, e := h.client.MineFailures(context.Background(), connect.NewRequest(&programsv1.MineFailuresRequest{
		IncludeOperator: ctx.BoolFlag("include-operator"), Since: since, Until: until,
		WindowDays: int32(days), TopLimit: int32(limit),
	}))
	if e != nil {
		return nil, cliapp.WrapAPIError("mine failures", e, nil)
	}
	return r.Msg, nil
}

func (h *handlers) mineRefusals(ctx cliapp.OperationContext) (*programsv1.MineRefusalsResponse, error) {
	r, e := h.client.MineRefusals(context.Background(), connect.NewRequest(&programsv1.MineRefusalsRequest{IncludeOperator: ctx.BoolFlag("include-operator")}))
	if e != nil {
		return nil, cliapp.WrapAPIError("mine refusals", e, nil)
	}
	return r.Msg, nil
}

func (h *handlers) mineUnresolved(ctx cliapp.OperationContext) (*programsv1.MineUnresolvedBindingsResponse, error) {
	r, e := h.client.MineUnresolvedBindings(context.Background(), connect.NewRequest(&programsv1.MineUnresolvedBindingsRequest{IncludeOperator: ctx.BoolFlag("include-operator")}))
	if e != nil {
		return nil, cliapp.WrapAPIError("mine unresolved bindings", e, nil)
	}
	return r.Msg, nil
}

func (*handlers) submitReport(cliapp.OperationContext, *programsv1.SubmitProgramResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Program submitted."}}
}

func (*handlers) programReport(_ cliapp.OperationContext, r *programsv1.GetProgramResponse) cliapp.ListReport {
	summary := []string{"Program operation completed."}
	if line := learningSummary(r.GetProgram().GetLearningJson()); line != "" {
		summary = append(summary, line)
	}
	return cliapp.ListReport{Summary: summary}
}

// learningSummary renders the one line a human needs from the kernel's
// learning receipt. The full document stays in --json as learning_json.
func learningSummary(receipt string) string {
	if strings.TrimSpace(receipt) == "" {
		return ""
	}
	var parsed struct {
		Outcome  string `json:"outcome"`
		Delivery string `json:"delivery"`
		Attempts []struct {
			RecallStatus string `json:"recall_status"`
		} `json:"attempts"`
	}
	if err := json.Unmarshal([]byte(receipt), &parsed); err != nil {
		return "Learning receipt present but unreadable; inspect learning_json with --json."
	}
	recall := "unknown"
	if len(parsed.Attempts) > 0 && parsed.Attempts[0].RecallStatus != "" {
		recall = parsed.Attempts[0].RecallStatus
	}
	return fmt.Sprintf("Learning: outcome=%s delivery=%s recall_status=%s.", parsed.Outcome, parsed.Delivery, recall)
}

func (*handlers) listReport(_ cliapp.OperationContext, r *programsv1.ListProgramsResponse) cliapp.ListReport {
	results := make([]string, 0, len(r.Programs))
	for _, program := range r.GetPrograms() {
		if program == nil {
			continue
		}
		results = append(results, fmt.Sprintf("%s [%s] name=%s digest=%s session=%s library=%s", program.GetId(), program.GetStatus().String(), program.GetProgramName(), program.GetProgramDigest(), program.GetSessionId(), program.GetLibraryVersion()))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d program(s).", len(r.Programs))}, ResultsHeading: "Programs", Results: results, ListShaped: true, ResultCount: len(r.Programs)}
}

func (*handlers) failureReport(_ cliapp.OperationContext, r *programsv1.MineFailuresResponse) cliapp.ListReport {
	shapes := r.GetShapes()
	results := make([]string, 0, len(r.GetTopClasses())+len(shapes))
	if r.GetWindowStart() != "" || r.GetWindowEnd() != "" {
		for _, class := range r.GetTopClasses() {
			if class == nil {
				continue
			}
			results = append(results, fmt.Sprintf("class %s — count=%d first_seen=%s last_seen=%s cause=%s receipt=%s recovery=%s", class.GetShape(), class.GetCount(), class.GetFirstSeen(), class.GetLastSeen(), class.GetDominantFailureCause().String(), class.GetEffectReceiptStatus(), class.GetRetryRecoveryStatus()))
		}
	}
	for _, s := range shapes {
		if s == nil {
			continue
		}
		results = append(results, fmt.Sprintf("group %s caller=%s provenance=%s count=%d first_seen=%s last_seen=%s sample=%s receipt=%s recovery=%s", s.GetShape(), s.GetCallerRef(), s.GetProvenance().String(), s.GetCount(), s.GetFirstSeen(), s.GetLastSeen(), s.GetSampleProgramId(), s.GetEffectReceiptStatus(), s.GetRetryRecoveryStatus()))
	}
	summary := []string{fmt.Sprintf("%d recurring failure group(s), %d distinct failure class(es).", len(shapes), r.GetTotalFailureClasses())}
	if r.GetWindowStart() == "" && r.GetWindowEnd() == "" {
		summary[0] = fmt.Sprintf("%d recurring failure shape(s).", r.GetCount())
	}
	if r.GetWindowStart() != "" || r.GetWindowEnd() != "" {
		summary = append(summary, fmt.Sprintf("Window: [%s, %s).", r.GetWindowStart(), r.GetWindowEnd()))
		summary = append(summary, fmt.Sprintf("Eligible runs=%d terminal denominator=%d failed=%d unsettled=%d ambiguous identity=%d.", r.GetWindowRunCount(), r.GetRunDenominator(), r.GetFailedRunCount(), r.GetUnsettledRunCount(), r.GetAmbiguousIdentityRunCount()))
		summary = append(summary, fmt.Sprintf("Excluded test runs=%d (failures=%d), other provenance runs=%d; class truncated=%t, detail groups truncated=%t.", r.GetTestRunsExcluded(), r.GetTestFailuresExcluded(), r.GetOtherProvenanceRunsExcluded(), r.GetClassTruncated(), r.GetTruncated()))
	}
	return cliapp.ListReport{
		Summary:        summary,
		ResultsHeading: "Failure classes and detailed groups",
		Results:        results,
		ListShaped:     true,
		ResultCount:    len(results),
	}
}

func (*handlers) refusalReport(_ cliapp.OperationContext, r *programsv1.MineRefusalsResponse) cliapp.ListReport {
	shapes := r.GetShapes()
	results := make([]string, 0, len(shapes))
	for _, s := range shapes {
		if s == nil {
			continue
		}
		results = append(results, fmt.Sprintf("%s — %s (count=%d last_seen=%s)", s.GetBindingId(), s.GetReason(), s.GetCount(), s.GetLastSeen()))
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d recurring refusal shape(s).", len(shapes))},
		ResultsHeading: "Refusal shapes",
		Results:        results,
		ListShaped:     true,
		ResultCount:    len(shapes),
	}
}

func (*handlers) unresolvedReport(_ cliapp.OperationContext, r *programsv1.MineUnresolvedBindingsResponse) cliapp.ListReport {
	shapes := r.GetShapes()
	results := make([]string, 0, len(shapes))
	for _, s := range shapes {
		if s == nil {
			continue
		}
		results = append(results, fmt.Sprintf("%s — count=%d last_seen=%s", s.GetAttemptedName(), s.GetCount(), s.GetLastSeen()))
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d unresolved binding name(s).", len(shapes))},
		ResultsHeading: "Unresolved binding names",
		Results:        results,
		ListShaped:     true,
		ResultCount:    len(shapes),
	}
}

func parseProvenance(value string) (programsv1.Provenance, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "agent":
		return programsv1.Provenance_PROVENANCE_AGENT, nil
	case "operator":
		return programsv1.Provenance_PROVENANCE_OPERATOR, nil
	case "test":
		return programsv1.Provenance_PROVENANCE_TEST, nil
	case "replay":
		return programsv1.Provenance_PROVENANCE_REPLAY, nil
	default:
		return programsv1.Provenance_PROVENANCE_UNSPECIFIED, fmt.Errorf("provenance must be agent, operator, test, or replay")
	}
}

func (h *handlers) learningFindings(ctx cliapp.OperationContext) (*programsv1.ListLearningFindingsResponse, error) {
	limit := int64(50)
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || parsed < 1 || parsed > 100 {
			return nil, fmt.Errorf("limit must be 1..100")
		}
		limit = parsed
	}
	r, err := h.client.ListLearningFindings(context.Background(), connect.NewRequest(&programsv1.ListLearningFindingsRequest{Owner: ctx.Flag("owner"), Limit: int32(limit)}))
	if err != nil {
		return nil, cliapp.WrapAPIError("learning findings", err, nil)
	}
	return r.Msg, nil
}
func (*handlers) learningFindingsReport(_ cliapp.OperationContext, r *programsv1.ListLearningFindingsResponse) cliapp.ListReport {
	results := []string{}
	for _, f := range r.GetFindings() {
		results = append(results, fmt.Sprintf("%s owner=%s state=%s dimension=%s updated=%s", f.GetFindingId(), f.GetOwner(), f.GetState(), f.GetDimension(), f.GetUpdatedAt()))
	}
	summary := []string{fmt.Sprintf("%d unresolved learning finding(s).", len(results))}
	if r.GetTruncated() {
		summary = append(summary, "Truncated: narrow by owner; omitted findings remain unresolved.")
	}
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Learning owner queue", Results: results, ListShaped: true, ResultCount: len(results)}
}
