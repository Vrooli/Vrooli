// Package message owns explicit staged-message collection and drafting jobs.
// Commands never stage, commit, create proposals, or automatically start a new job.
package message

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/cli/internal/callerheader"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
	"github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory/advisory_v1connect"
)

var clientFactory = func(core *cliapp.ScenarioApp) advisory_v1connect.AdvisoryServiceClient {
	client, base := cliapp.NewConnectHTTPClientWithTimeout(core, 70*time.Second)
	return advisory_v1connect.NewAdvisoryServiceClient(client, base, connect.WithInterceptors(callerheader.New()))
}

// maxManifestFiles mirrors the staged-message manifest bound owned by the API
// (stagedmessages.MaxManifestFiles). It only pre-validates evidence cursor and
// file-ID ranges; the API remains authoritative for the actual manifest.
const maxManifestFiles = 32768

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	bindings := map[string]cliapp.PrimitiveHandler{
		"AdvisoryService.CollectStagedMessage":         cliapp.ProtoOperational(collect, collectionReport),
		"AdvisoryService.GetStagedMessageMetrics":      cliapp.ProtoOperational(metrics, metricsReport),
		"AdvisoryService.GetWorktreeSelectionTimeline": cliapp.ProtoOperational(timeline, timelineReport),
		"AdvisoryService.CheckStagedMessage": cliapp.ProtoOperational(check, func(_ cliapp.OperationContext, r *v1.CheckStagedMessageResponse) cliapp.OperationalReport {
			return cliapp.OperationalReport{Status: []string{fmt.Sprintf("Applicable: %t", r.GetApplicable()), "Current snapshot: " + r.GetCurrentSnapshotDigest(), r.GetReason()}}
		}),
		"AdvisoryService.StartStagedMessage":         cliapp.ProtoOperational(start, jobReport),
		"AdvisoryService.RetryStagedMessage":         cliapp.ProtoOperational(retry, jobReport),
		"AdvisoryService.StartWorktreeStagedMessage": cliapp.ProtoOperational(startWorktree, jobReport),
		"AdvisoryService.GetStagedMessageJob":        cliapp.ProtoOperational(job("status"), jobReport),
		"AdvisoryService.WaitStagedMessageJob":       cliapp.ProtoOperational(job("wait"), jobReport),
		"AdvisoryService.CancelStagedMessageJob":     cliapp.ProtoOperational(job("cancel"), jobReport),
		"AdvisoryService.ReadStagedMessageEvidence":  cliapp.ProtoOperational(evidence, evidenceReport),
	}
	return cliapp.LoadFromManifestPrimitives(manifest, "message", bindings)
}

func retry(ctx cliapp.OperationContext) (*v1.StagedMessageJob, error) {
	jobID, digest, key := strings.TrimSpace(ctx.Positional("job")), strings.TrimSpace(ctx.Flag("snapshot")), strings.TrimSpace(ctx.Flag("request-key"))
	if jobID == "" || digest == "" || key == "" {
		return nil, fmt.Errorf("a saved job ID, --snapshot, and --request-key are required")
	}
	mode, err := messageMode(ctx.Flag("mode"))
	if err != nil {
		return nil, err
	}
	r, err := clientFactory(ctx.Core()).RetryStagedMessage(context.Background(), connect.NewRequest(&v1.RetryStagedMessageRequest{
		RepositoryId: ctx.Flag("repo-id"), JobId: jobID, SnapshotDigest: digest, RequestKey: key, Mode: mode,
	}))
	if err != nil {
		return nil, err
	}
	return r.Msg, nil
}

func startWorktree(ctx cliapp.OperationContext) (*v1.StagedMessageJob, error) {
	paths := ctx.FlagValues("path")
	if len(paths) == 0 {
		return nil, fmt.Errorf("at least one --path is required")
	}
	key := strings.TrimSpace(ctx.Flag("request-key"))
	if key == "" {
		return nil, fmt.Errorf("--request-key is required")
	}
	mode, err := messageMode(ctx.Flag("mode"))
	if err != nil {
		return nil, err
	}
	note := ctx.Flag("note")
	if len(note) > 4000 {
		return nil, fmt.Errorf("--note exceeds 4000 UTF-8 bytes")
	}
	r, err := clientFactory(ctx.Core()).StartWorktreeStagedMessage(context.Background(), connect.NewRequest(&v1.StartWorktreeStagedMessageRequest{
		RepositoryId: ctx.Flag("repo-id"), Paths: paths, RequestKey: key, OperatorNote: note, Mode: mode,
	}))
	if err != nil {
		return nil, err
	}
	return r.Msg, nil
}

func collect(ctx cliapp.OperationContext) (*v1.StagedMessageCollection, error) {
	r, err := clientFactory(ctx.Core()).CollectStagedMessage(context.Background(), connect.NewRequest(&v1.CollectStagedMessageRequest{RepositoryId: ctx.Flag("repo-id")}))
	if err != nil {
		return nil, err
	}
	return r.Msg, nil
}

func metrics(ctx cliapp.OperationContext) (*v1.StagedMessageMetrics, error) {
	response, err := clientFactory(ctx.Core()).GetStagedMessageMetrics(context.Background(), connect.NewRequest(&v1.GetStagedMessageMetricsRequest{}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func check(ctx cliapp.OperationContext) (*v1.CheckStagedMessageResponse, error) {
	digest := strings.TrimSpace(ctx.Flag("snapshot"))
	if digest == "" {
		return nil, fmt.Errorf("--snapshot is required")
	}
	r, err := clientFactory(ctx.Core()).CheckStagedMessage(context.Background(), connect.NewRequest(&v1.CheckStagedMessageRequest{RepositoryId: ctx.Flag("repo-id"), SnapshotDigest: digest}))
	if err != nil {
		return nil, err
	}
	return r.Msg, nil
}

func start(ctx cliapp.OperationContext) (*v1.StagedMessageJob, error) {
	key, collection, digest := strings.TrimSpace(ctx.Flag("request-key")), strings.TrimSpace(ctx.Flag("collection")), strings.TrimSpace(ctx.Flag("snapshot"))
	parent := strings.TrimSpace(ctx.Flag("continue-from"))
	if key == "" || digest == "" || (collection == "" && parent == "") {
		return nil, fmt.Errorf("--request-key, --snapshot and either --collection or --continue-from are required; collection never starts an agent")
	}
	if parent != "" && collection != "" {
		return nil, fmt.Errorf("choose either --collection for a new draft or --continue-from for deeper investigation")
	}
	contexts, note, err := draftContext(ctx, parent)
	if err != nil {
		return nil, err
	}
	r, err := clientFactory(ctx.Core()).StartStagedMessage(context.Background(), connect.NewRequest(&v1.StartStagedMessageRequest{RepositoryId: ctx.Flag("repo-id"), CollectionId: collection, SnapshotDigest: digest, SelectedContextIds: contexts, RequestKey: key, OperatorNote: note, ContinuationOfJobId: parent}))
	if err != nil {
		return nil, err
	}
	return r.Msg, nil
}

func evidence(ctx cliapp.OperationContext) (*v1.ReadStagedMessageEvidenceResponse, error) {
	id, digest := strings.TrimSpace(ctx.Positional("job")), strings.TrimSpace(ctx.Flag("snapshot"))
	if id == "" || digest == "" {
		return nil, fmt.Errorf("a job ID and --snapshot are required")
	}
	cursor, err := strconv.ParseUint(ctx.Flag("cursor"), 10, 32)
	if err != nil || cursor > maxManifestFiles {
		return nil, fmt.Errorf("--cursor must be 0 through %d", maxManifestFiles)
	}
	limit, err := strconv.ParseUint(ctx.Flag("max-bytes"), 10, 32)
	if err != nil || limit < 1024 || limit > 49152 {
		return nil, fmt.Errorf("--max-bytes must be 1024 through 49152")
	}
	inventory := ctx.BoolFlag("inventory")
	ids, err := evidenceIDs(ctx.FlagValues("file-id"), inventory, cursor)
	if err != nil {
		return nil, err
	}
	r, err := clientFactory(ctx.Core()).ReadStagedMessageEvidence(context.Background(), connect.NewRequest(&v1.ReadStagedMessageEvidenceRequest{RepositoryId: ctx.Flag("repo-id"), JobId: id, SnapshotDigest: digest, Cursor: uint32(cursor), MaxBytes: uint32(limit), InventoryOnly: inventory, FileIds: ids}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodePermissionDenied {
			return nil, fmt.Errorf("staged evidence is limited to a verified workflow-bound child with git-control-tower:read; run this command from that workflow or ask its owner to read it: %w", err)
		}
		return nil, err
	}
	return r.Msg, nil
}

func evidenceReport(_ cliapp.OperationContext, r *v1.ReadStagedMessageEvidenceResponse) cliapp.OperationalReport {
	report := cliapp.OperationalReport{Status: []string{"Snapshot: " + r.GetSnapshotDigest(), fmt.Sprintf("Files in page: %d; selection: %d; end reached: %t", len(r.GetFiles()), r.GetTotalFiles(), r.GetComplete())}}
	for _, file := range r.GetFiles() {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: fmt.Sprintf("%d: %s", file.GetFileId(), file.GetPath()), Items: []string{file.GetPatch(), file.GetOmissionReason()}})
	}
	if !r.GetComplete() && r.GetNextCursor() > 0 {
		report.NextSteps = []string{fmt.Sprintf("Read the next immutable evidence page with --cursor %d using the same job and snapshot; use --json for structured coverage details.", r.GetNextCursor())}
	}
	if !r.GetComplete() && r.GetNextCursor() == 0 {
		report.NextSteps = []string{"Retry only the requested file IDs absent from this page; targeted reads do not use a sequential cursor."}
	}
	return report
}

func job(action string) func(cliapp.OperationContext) (*v1.StagedMessageJob, error) {
	return func(ctx cliapp.OperationContext) (*v1.StagedMessageJob, error) {
		id, key := strings.TrimSpace(ctx.Positional("job")), strings.TrimSpace(ctx.Flag("request-key"))
		if id == "" && key == "" {
			return nil, fmt.Errorf("a job ID or --request-key is required")
		}
		req := &v1.StagedMessageJobRequest{RepositoryId: ctx.Flag("repo-id"), JobId: id, RequestKey: key}
		if err := setJobTimeout(req, action, ctx); err != nil {
			return nil, err
		}
		client := clientFactory(ctx.Core())
		var r *connect.Response[v1.StagedMessageJob]
		var err error
		switch action {
		case "status":
			r, err = client.GetStagedMessageJob(context.Background(), connect.NewRequest(req))
		case "wait":
			r, err = client.WaitStagedMessageJob(context.Background(), connect.NewRequest(req))
		case "cancel":
			r, err = client.CancelStagedMessageJob(context.Background(), connect.NewRequest(req))
		}
		if err != nil {
			return nil, err
		}
		return r.Msg, nil
	}
}

func collectionReport(_ cliapp.OperationContext, r *v1.StagedMessageCollection) cliapp.OperationalReport {
	report := cliapp.OperationalReport{Status: []string{"Collection: " + r.GetId(), "Status: " + r.GetStatus(), "Snapshot: " + r.GetSnapshot().GetDigest(), fmt.Sprintf("Suggestions: %d; possible related contexts: %d", len(r.GetSuggestions()), len(r.GetContexts()))}, NextSteps: []string{"Review the evidence; start drafting only with message start and an explicit request key. No agent was started."}}
	for _, s := range r.GetSuggestions() {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: s.GetId(), Items: []string{s.GetTitle(), s.GetBody()}})
	}
	for _, c := range r.GetContexts() {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: c.GetId(), Items: []string{c.GetTitle(), c.GetDetail(), "Possible paths: " + strings.Join(c.GetMatchedPaths(), ", ")}})
	}
	for _, o := range r.GetOmissions() {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Evidence limitation", Items: []string{o.GetPath(), o.GetReason()}})
	}
	return report
}

func metricsReport(_ cliapp.OperationContext, r *v1.StagedMessageMetrics) cliapp.OperationalReport {
	report := cliapp.OperationalReport{Status: []string{
		"Observed at: " + r.GetObservedAt(),
		fmt.Sprintf("Jobs: %d; terminal: %d; awaiting provider: %d; failed: %d", r.GetJobs(), r.GetTerminalJobs(), r.GetAwaitingProviderJobs(), r.GetFailedJobs()),
		fmt.Sprintf("Terminal duration: %d known of %d terminal jobs / %d ms total; %d samples (unknown %d, capped %t), p50 %s, p95 %s, p99 %s",
			r.GetTerminalDurationCount(), r.GetTerminalJobs(), r.GetTerminalDurationMillisTotal(),
			r.GetTerminalDurationSampleCount(), r.GetTerminalDurationUnknownCount(), r.GetTerminalDurationSamplesCapped(),
			metricPercentile(r.TerminalDurationP50Millis), metricPercentile(r.TerminalDurationP95Millis), metricPercentile(r.TerminalDurationP99Millis)),
		fmt.Sprintf("Active queue age: %d samples (unknown %d), p50 %s, p95 %s, p99 %s",
			r.GetActiveQueueAgeCount(), r.GetActiveQueueAgeUnknownCount(),
			metricPercentile(r.ActiveQueueAgeP50Millis), metricPercentile(r.ActiveQueueAgeP95Millis), metricPercentile(r.ActiveQueueAgeP99Millis)),
		fmt.Sprintf("Queue capture to first stage: %d samples (unknown %d, capped %t), p50 %s, p95 %s, p99 %s",
			r.GetQueueToStageCount(), r.GetQueueToStageUnknownCount(), r.GetQueueToStageSamplesCapped(),
			metricPercentile(r.QueueToStageP50Millis), metricPercentile(r.QueueToStageP95Millis), metricPercentile(r.QueueToStageP99Millis)),
		fmt.Sprintf("Queue capture to suggestion job: %d samples (unknown %d, capped %t), p50 %s, p95 %s, p99 %s",
			r.GetQueueToAttachedJobCount(), r.GetQueueToAttachedJobUnknownCount(), r.GetQueueToAttachedJobSamplesCapped(),
			metricPercentile(r.QueueToAttachedJobP50Millis), metricPercentile(r.QueueToAttachedJobP95Millis), metricPercentile(r.QueueToAttachedJobP99Millis)),
		fmt.Sprintf("Agent Manager Start call: %d samples (unknown %d, pending %d, capped %t), p50 %s, p95 %s, p99 %s",
			r.GetProviderStartCallSampleCount(), r.GetProviderStartCallUnknownCount(), r.GetProviderStartCallPendingCount(), r.GetProviderStartCallSamplesCapped(),
			metricPercentile(r.ProviderStartCallP50Millis), metricPercentile(r.ProviderStartCallP95Millis), metricPercentile(r.ProviderStartCallP99Millis)),
		fmt.Sprintf("Proven zero-work refusals: %d; duplicate retries: %d", r.GetProvenZeroWorkRefusals(), r.GetDuplicateRetries()),
		fmt.Sprintf("AI usage: %d tokens across %d known jobs (%d unknown); charge %d micro-USD across %d known jobs (%d unknown)",
			r.GetTokensUsedTotal(), r.GetTokenUsageKnownJobs(), r.GetTokenUsageUnknownJobs(),
			r.GetChargeMicroUsdTotal(), r.GetChargeKnownJobs(), r.GetChargeUnknownJobs()),
		fmt.Sprintf("Execution start known: %d jobs (%d unknown); ambiguous owner outcomes: %d of %d jobs (%s); jobs with duplicate retries: %d",
			r.GetExecutionStartKnownJobs(), r.GetExecutionStartUnknownJobs(), r.GetAmbiguousOutcomeJobs(), r.GetJobs(), metricRatio(r.AmbiguousOutcomeRate), r.GetJobsWithDuplicateRetries()),
		fmt.Sprintf("Actual retries: %d attempts; %d of %d retry-eligible jobs retried (%s); lineage known for %d jobs (%d unknown)",
			r.GetRetryAttempts(), r.GetRetriedEligibleJobs(), r.GetRetryEligibleJobs(), metricRatio(r.RetryRate),
			r.GetRetryLineageKnownJobs(), r.GetRetryLineageUnknownJobs()),
		fmt.Sprintf("Stuck dispatch: %d; stuck reconciliation: %d (threshold %d seconds)", r.GetStuckDispatch(), r.GetStuckReconciliation(), r.GetStuckThresholdSeconds()),
	}}
	if r.FailureRate != nil {
		report.Status = append(report.Status, fmt.Sprintf("Failure rate: %.4f", r.GetFailureRate()))
	}
	codes := make([]string, 0, len(r.GetFailuresByCode()))
	for code := range r.GetFailuresByCode() {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		report.Status = append(report.Status, fmt.Sprintf("Failures %s: %d", code, r.GetFailuresByCode()[code]))
	}
	return report
}

func metricPercentile(value *int64) string {
	if value == nil {
		return "unavailable"
	}
	return fmt.Sprintf("%d ms", *value)
}

func metricRatio(value *float64) string {
	if value == nil {
		return "unavailable"
	}
	return fmt.Sprintf("%.2f%%", *value*100)
}

func jobReport(_ cliapp.OperationContext, r *v1.StagedMessageJob) cliapp.OperationalReport {
	report := cliapp.OperationalReport{Status: []string{"Job: " + r.GetId(), "Status: " + r.GetStatus(), "Snapshot: " + r.GetSnapshotDigest(), "Phase: " + r.GetPhase(), r.GetError()}}
	if result := r.GetResult(); result != nil {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Suggested message", Items: []string{result.GetTitle(), result.GetBody()}})
	}
	if !r.GetApplicable() {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Applicability", Items: []string{r.GetApplicabilityReason()}})
	}
	if r.GetStatus() == "queued" || r.GetStatus() == "running" || r.GetStatus() == "cancelling" {
		report.NextSteps = []string{"git-control-tower message wait " + r.GetId() + " --repo-id " + r.GetRepositoryId() + " --json", "Cancellation remains pending until Agent Manager confirms its disposition."}
	} else {
		report.NextSteps = []string{"Review the result before filling the commit editor. Repository commit remains a separate action."}
	}
	return report
}

func messageMode(raw string) (v1.StagedMessageMode, error) {
	mode := v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "quick":
	case "deep":
		mode = v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP
	default:
		return mode, fmt.Errorf("--mode must be quick or deep")
	}
	return mode, nil
}

func draftContext(ctx cliapp.OperationContext, parent string) ([]string, string, error) {
	contexts := ctx.FlagValues("context-id")
	if len(contexts) > 20 {
		return nil, "", fmt.Errorf("select at most 20 context IDs")
	}
	seen := map[string]bool{}
	for _, id := range contexts {
		if strings.TrimSpace(id) == "" || seen[id] {
			return nil, "", fmt.Errorf("context IDs must be nonempty and unique")
		}
		seen[id] = true
	}
	note := ctx.Flag("note")
	if len(note) > 4000 {
		return nil, "", fmt.Errorf("--note exceeds 4000 UTF-8 bytes")
	}
	if parent != "" && (len(contexts) > 0 || note != "") {
		return nil, "", fmt.Errorf("continuation preserves the original context and note; omit --context-id and --note")
	}
	return contexts, note, nil
}

func evidenceIDs(values []string, inventory bool, cursor uint64) ([]uint32, error) {
	var ids []uint32
	seen := map[uint64]bool{}
	for _, value := range values {
		id, err := strconv.ParseUint(value, 10, 32)
		if err != nil || id < 1 || id > maxManifestFiles || seen[id] {
			return nil, fmt.Errorf("--file-id must be a unique stable ID from 1 through %d", maxManifestFiles)
		}
		seen[id] = true
		ids = append(ids, uint32(id))
	}
	if len(ids) > 64 || (len(ids) > 0 && (inventory || cursor != 0)) {
		return nil, fmt.Errorf("select at most 64 file IDs without --inventory or a nonzero --cursor")
	}
	return ids, nil
}

func setJobTimeout(req *v1.StagedMessageJobRequest, action string, ctx cliapp.OperationContext) error {
	if action == "wait" {
		seconds, err := strconv.ParseInt(ctx.Flag("timeout"), 10, 32)
		if err != nil || seconds < 1 || seconds > 55 {
			return fmt.Errorf("--timeout must be 1 through 55 seconds")
		}
		req.TimeoutSeconds = int32(seconds)
	}
	return nil
}
