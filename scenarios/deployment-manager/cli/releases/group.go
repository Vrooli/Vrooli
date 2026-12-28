package releases

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

type input = cliapp.OperationContext

// Group binds the release procedures to their declared argument and output
// contracts. Lifecycle commands retain their original Connect JSON field names.
func (c *Commands) Group(manifest []byte) (cliapp.SubcommandGroup, error) {
	client := c.operationClient
	group, err := cliapp.LoadFromManifestPrimitives(manifest, "releases", map[string]cliapp.PrimitiveHandler{
		"ReleasesService.List":              legacyJSON(c.list, func(r *pb.ListReleasesResponse) error { return display(r, renderReleaseList) }),
		"ReleasesService.Get":               legacyJSON(c.get, func(r *pb.GetReleaseResponse) error { return display(r.Release, renderReleaseDetail) }),
		"ReleasesService.Dossier":           legacyJSON(c.dossier, func(r *pb.GetReleaseDossierResponse) error { return display(r.Dossier, renderDossier) }),
		"ReleasesService.GetOperation":      legacyJSON(c.operation, func(r *pb.GetReleaseOperationResponse) error { return renderProtoOperationResult(r.Operation) }),
		"ReleasesService.Start":             legacyJSON(c.start, func(r *pb.StartReleaseResponse) error { return display(r, renderStartResult) }),
		"ReleasesService.Reverify":          legacyJSON(c.verify, func(r *pb.ReverifyReleaseResponse) error { return display(r.Release, renderReleaseDetail) }),
		"ReleasesService.Reconcile":         legacyJSON(c.reconcile, renderReconciledRelease),
		"ReleasesService.RegisterCandidate": legacyJSON(c.registerCandidate, renderCandidate),
		"ReleasesService.PrepareCloudDestination": cliapp.ProtoMutation(c.prepareCloudDestination, func(_ input, r *pb.PrepareCloudDestinationResponse) cliapp.MutationReport {
			return cliapp.MutationReport{Result: []string{"Saved destination revision " + r.Destination.DestinationRevisionId}}
		}),
		"ReleasesService.RegisterDestinationRevision": legacyJSON(c.registerDestination, renderDestination),
		"health":                  cliapp.ActionCustomRenderers(c.health, renderHealth, renderHealthJSON),
		"ReleasesService.Recover": cliapp.ProtoMutationWithJSONRenderer(c.recovery, recoveryReport, connectJSON[*pb.RecoverReleaseResponse]),
		"ReleasesService.ListOperationsByProfile": cliapp.ProtoList(c.operations, operationsReport),
		"ReleasesService.StartCandidateQualification": cliapp.ProtoMutation(c.qualify, func(_ input, r *pb.StartCandidateQualificationResponse) cliapp.MutationReport {
			return cliapp.MutationReport{Result: receiptLines(r.Receipt)}
		}),
		"ReleasesService.GetCandidateQualification": cliapp.ProtoOperational(c.qualification, func(_ input, r *pb.GetCandidateQualificationResponse) cliapp.OperationalReport {
			return cliapp.OperationalReport{Status: receiptLines(r.Receipt)}
		}),
		"ReleasesService.WaitCandidateQualification": cliapp.ProtoOperational(c.waitQualification, waitReport),
		"ReleasesService.ResumeCloudOperation": cloud(client.ResumeCloudOperation, func(id string) *pb.ResumeCloudOperationRequest {
			return &pb.ResumeCloudOperationRequest{OperationId: id}
		}),
		"ReleasesService.CheckStagingOrder": cloud(client.CheckStagingOrder, func(id string) *pb.CheckStagingOrderRequest {
			return &pb.CheckStagingOrderRequest{OperationId: id}
		}),
		"ReleasesService.ObserveCloudHealth": cliapp.ProtoOperational(c.observeCloudHealth, observationReport),
		"ReleasesService.ResumeCloudVerification": cloud(client.ResumeCloudVerification, func(id string) *pb.ResumeCloudVerificationRequest {
			return &pb.ResumeCloudVerificationRequest{OperationId: id}
		}),
		"ReleasesService.ReconcileCloudRecoveryOperation": cloud(client.ReconcileCloudRecoveryOperation, func(id string) *pb.ReconcileCloudRecoveryOperationRequest {
			return &pb.ReconcileCloudRecoveryOperationRequest{OperationId: id}
		}),
		"ReleasesService.RequestCloudLeaseRenewal": cloud(client.RequestCloudLeaseRenewal, func(id string) *pb.RequestCloudLeaseRenewalRequest {
			return &pb.RequestCloudLeaseRenewalRequest{OperationId: id}
		}),
		"ReleasesService.CloseUnapprovedCloudRelease": cloud(client.CloseUnapprovedCloudRelease, func(id string) *pb.CloseUnapprovedCloudReleaseRequest {
			return &pb.CloseUnapprovedCloudReleaseRequest{OperationId: id}
		}),
		"ReleasesService.RequestCloudTeardown": cloudCommand(client.RequestCloudTeardown, teardownRequest),
	})
	if err != nil {
		return group, err
	}
	group.NeedsAPI = true
	return group, nil
}

func call[Req, Resp any](rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req) (*Resp, error) {
	response, err := rpc(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, err
	}
	if response == nil || response.Msg == nil {
		return nil, errors.New("missing release service response")
	}
	return response.Msg, nil
}

func cloud[T any](rpc func(context.Context, *connect.Request[T]) (*connect.Response[pb.GetReleaseOperationResponse], error), request func(string) *T) cliapp.PrimitiveHandler {
	return cloudCommand(rpc, func(_ input, id string) (*T, error) { return request(id), nil })
}

func teardownRequest(in input, id string) (*pb.RequestCloudTeardownRequest, error) {
	req := &pb.RequestCloudTeardownRequest{OperationId: id}
	if !in.FlagProvided("intent") {
		return req, nil
	}
	switch in.Flag("intent") {
	case "check":
		req.Intent = pb.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_CHECK
	case "retry":
		req.Intent = pb.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_RETRY
	case "import-retirement":
		req.Intent = pb.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_IMPORT_RETIREMENT
	case "cancel-reservation":
		req.Intent = pb.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_CANCEL_RESERVATION
	default:
		return nil, errors.New("intent must be check, cancel-reservation, import-retirement or retry")
	}
	return req, nil
}

func cloudCommand[T any](rpc func(context.Context, *connect.Request[T]) (*connect.Response[pb.GetReleaseOperationResponse], error), request func(input, string) (*T, error)) cliapp.PrimitiveHandler {
	return cliapp.ProtoMutation(func(in input) (*pb.GetReleaseOperationResponse, error) {
		id := in.Positional("operation_id")
		if in.FlagDeclared("confirm") && in.Flag("confirm") != id {
			return nil, errors.New("confirm this action with the exact operation ID")
		}
		req, err := request(in, id)
		if err != nil {
			return nil, err
		}
		r, err := call(rpc, req)
		if err == nil && r.GetOperation().GetOperationId() != id {
			return nil, errors.New("missing or mismatched cloud operation")
		}
		return r, err
	}, func(_ input, r *pb.GetReleaseOperationResponse) cliapp.MutationReport {
		op := r.Operation
		lines := []string{"Operation: " + op.OperationId, "Status: " + op.Status.String(), "Stage: " + op.ActiveStage}
		if op.Error != "" {
			lines = append(lines, "Error: "+op.Error)
		}
		return cliapp.MutationReport{Result: lines, NextCommand: []string{"deployment-manager releases operation " + op.OperationId}}
	})
}

func (c *Commands) operations(in input) (*pb.ListReleaseOperationsByProfileResponse, error) {
	var size int64
	if in.FlagProvided("page-size") {
		n, err := strconv.ParseInt(in.Flag("page-size"), 10, 32)
		if err != nil || n < 0 || n > 100 {
			return nil, errors.New("page-size must be between 0 and 100")
		}
		size = n
	}
	return call(c.operationClient.ListOperationsByProfile, &pb.ListReleaseOperationsByProfileRequest{ProfileId: in.Positional("profile_id"), PageSize: int32(size), PageToken: in.Flag("page-token")})
}
func operationsReport(_ input, r *pb.ListReleaseOperationsByProfileResponse) cliapp.ListReport {
	n := len(r.OperationIds)
	report := cliapp.ListReport{Summary: []string{fmt.Sprintf("%d release operations", n)}, Results: r.OperationIds, ResultCount: n, ListShaped: true}
	if r.NextPageToken != "" {
		report.RetrievalHints = []string{"Next page: --page-token " + r.NextPageToken}
	}
	return report
}

func (c *Commands) qualify(in input) (*pb.StartCandidateQualificationResponse, error) {
	return call(c.operationClient.StartCandidateQualification, &pb.StartCandidateQualificationRequest{CandidateId: in.Positional("candidate_id"), CandidateIntentId: in.Positional("candidate_intent_id")})
}
func (c *Commands) qualification(in input) (*pb.GetCandidateQualificationResponse, error) {
	return call(c.operationClient.GetCandidateQualification, &pb.GetCandidateQualificationRequest{ReceiptId: in.Positional("receipt_id")})
}
func (c *Commands) waitQualification(in input) (*pb.WaitCandidateQualificationResponse, error) {
	req := &pb.WaitCandidateQualificationRequest{ReceiptId: in.Positional("receipt_id"), WaitId: in.Positional("wait_id")}
	if in.FlagProvided("timeout") {
		timeout, err := time.ParseDuration(in.Flag("timeout"))
		if err != nil || timeout <= 0 {
			return nil, errors.New("timeout must be a positive duration such as 30s")
		}
		req.Timeout = durationpb.New(timeout)
	}
	if in.FlagProvided("after-revision") {
		n, err := strconv.ParseUint(in.Flag("after-revision"), 10, 64)
		if err != nil {
			return nil, errors.New("after-revision must be an unsigned integer")
		}
		req.AfterRevision = n
	}
	return call(c.operationClient.WaitCandidateQualification, req)
}
func receiptLines(r *validation.ValidationReceipt) []string {
	return []string{"Receipt: " + r.GetReceiptId(), "State: " + r.GetState().String(), fmt.Sprintf("Revision: %d", r.GetRevision())}
}
func waitReport(_ input, r *pb.WaitCandidateQualificationResponse) cliapp.OperationalReport {
	lines := receiptLines(r.Receipt)
	if r.TimedOut {
		lines = append(lines, "Wait timed out")
	}
	if r.WaitCancelled {
		lines = append(lines, "Wait cancelled")
	}
	return cliapp.OperationalReport{Status: lines}
}

func (c *Commands) recovery(in input) (*pb.RecoverReleaseResponse, error) {
	req := &pb.RecoverReleaseRequest{ReleaseId: in.Positional("release_id"), ReviewKey: in.Flag("review-key"), CandidateId: in.Flag("candidate-id"), DestinationRevisionId: in.Flag("destination-revision-id"), Action: in.Flag("action"), DataCompatibility: in.Flag("data-compatibility"), PreviewRef: strings.TrimSpace(in.Flag("preview-ref")), RepairBundleSha256: strings.TrimSpace(in.Flag("repair-bundle-sha256")), IdempotencyKey: strings.TrimSpace(in.Flag("idempotency-key")), Confirmation: in.Flag("confirmation"), DryRun: in.BoolFlag("dry-run")}
	if !req.DryRun && strings.TrimSpace(req.Confirmation) == "" {
		return nil, errors.New("confirmation is required unless --dry-run is set")
	}
	if in.FlagProvided("expected-predecessor-revision") {
		n, err := strconv.ParseInt(in.Flag("expected-predecessor-revision"), 10, 64)
		if err != nil || n < 0 {
			return nil, errors.New("invalid predecessor revision")
		}
		req.ExpectedPredecessorRevision = n
	}
	artifacts, err := parseRepairArtifacts(in.Flag("repair-artifacts"))
	if err != nil {
		return nil, err
	}
	req.RepairArtifactIds = artifacts
	r, err := call(c.operationClient.Recover, req)
	if err == nil && r.GetReceipt() == nil {
		return nil, errors.New("typed recovery response did not include a receipt")
	}
	return r, err
}
func recoveryReport(_ input, r *pb.RecoverReleaseResponse) cliapp.MutationReport {
	receipt := r.Receipt
	lines := []string{"Recovery: " + r.ReleaseId, "Action: " + receipt.Action, "Outcome: " + receipt.Outcome}
	if receipt.ExternalReceipt != "" {
		lines = append(lines, "Receipt: "+receipt.ExternalReceipt)
	}
	if receipt.PreviewRef != "" {
		lines = append(lines, "Preview reference: "+receipt.PreviewRef)
	}
	return cliapp.MutationReport{Result: lines}
}

func parseRepairArtifacts(value string) (map[string]int64, error) {
	result := map[string]int64{}
	for _, entry := range strings.Split(strings.TrimSpace(value), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return nil, fmt.Errorf("invalid --repair-artifacts entry %q; expected platform=id", entry)
		}
		id, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("invalid repair artifact id %q", parts[1])
		}
		result[strings.TrimSpace(parts[0])] = id
	}
	return result, nil
}

// The governed recovery program checks Connect JSON keys such as dryRun
// and externalReceipt before accepting the preview or effect receipt.
func connectJSON[T proto.Message](ctx cliapp.RunContext, r T) error {
	body, err := protojson.Marshal(r)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(ctx.Stdout(), string(body))
	return err
}

func legacyJSON[T proto.Message](op func(input) (T, error), human func(T) error) cliapp.PrimitiveHandler {
	return cliapp.ProtoCustomRenderers(op, func(_ cliapp.RunContext, r T) error { return human(r) }, connectJSON[T])
}
func display(r proto.Message, render func([]byte) error) error {
	body, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(r)
	if err != nil {
		return err
	}
	return render(body)
}

func (c *Commands) observeCloudHealth(in input) (*pb.ObserveCloudHealthResponse, error) {
	id := in.Positional("operation_id")
	r, err := call(c.operationClient.ObserveCloudHealth, &pb.ObserveCloudHealthRequest{OperationId: id})
	if err != nil {
		return nil, err
	}
	if r.OperationId != id || r.DeploymentId == "" || r.ReleaseId == "" || r.ProfileId == "" || !r.ObservedAt.IsValid() {
		return nil, errors.New("service observation is incomplete or belongs to another operation")
	}
	return r, nil
}

func observationReport(_ input, r *pb.ObserveCloudHealthResponse) cliapp.OperationalReport {
	status := "Needs attention"
	if r.Healthy {
		status = "Healthy"
	}
	lines := []string{status + " · " + r.DeploymentId, "Observed " + r.ObservedAt.AsTime().UTC().Format(time.RFC3339), "Operation " + r.OperationId + " · Release " + r.ReleaseId}
	if r.TlsStatus != "" {
		lines = append(lines, "TLS "+r.TlsStatus)
	}
	if r.ObservedReleaseDigest != "" {
		lines = append(lines, "Running "+r.ObservedReleaseDigest)
	}
	if r.ExpectedReleaseDigest != "" && r.ExpectedReleaseDigest != r.ObservedReleaseDigest {
		lines = append(lines, "Expected "+r.ExpectedReleaseDigest)
	}
	if r.ReasonCode != "" {
		lines = append(lines, r.ReasonCode)
	}
	if r.Details != "" {
		lines = append(lines, r.Details)
	}
	return cliapp.OperationalReport{Status: lines}
}
