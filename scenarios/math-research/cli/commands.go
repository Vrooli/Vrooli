package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	researchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research/research_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

func commandGroups() ([]cliapp.SubcommandGroup, error) {
	bindings := []struct {
		group    string
		handlers map[string]cliapp.PrimitiveHandler
	}{
		{"problem", map[string]cliapp.PrimitiveHandler{
			"MathResearchService.RegisterProblem": cliapp.ProtoMutation(registerProblem, func(_ cliapp.OperationContext, p *researchv1.Problem) cliapp.MutationReport {
				return cliapp.MutationReport{Result: []string{p.Id, p.SourceUrl, p.TargetSha256}}
			}),
			"MathResearchService.GetProblem": cliapp.ProtoList(getProblem, func(_ cliapp.OperationContext, p *researchv1.Problem) cliapp.ListReport {
				return cliapp.ListReport{Summary: []string{p.Id, p.SourceUrl, p.StatementSha256, p.TargetSha256}, Results: []string{p.Statement}}
			}),
			"MathResearchService.RecordStatementReview": cliapp.ProtoMutation(recordStatementReview, func(_ cliapp.OperationContext, r *researchv1.StatementReview) cliapp.MutationReport {
				return cliapp.MutationReport{Result: []string{r.ProblemId, r.Reviewer, r.TargetSha256}}
			}),
		}},
		{"catalog", map[string]cliapp.PrimitiveHandler{
			"MathResearchService.PreviewCatalogEntry": cliapp.ProtoList(previewCatalogEntry, renderCatalogSnapshot),
			"MathResearchService.ImportCatalogEntry": cliapp.ProtoMutation(importCatalogEntry, func(_ cliapp.OperationContext, snapshot *researchv1.CatalogSnapshot) cliapp.MutationReport {
				return cliapp.MutationReport{Result: catalogSnapshotSummary(snapshot)}
			}),
			"MathResearchService.GetCatalogSnapshot":    cliapp.ProtoList(getCatalogSnapshot, renderCatalogSnapshot),
			"MathResearchService.SearchCatalogPriority": cliapp.ProtoList(searchCatalogPriority, renderCatalogSnapshot),
		}},
		{"claim", map[string]cliapp.PrimitiveHandler{
			"MathResearchService.RecordReviewedClaim": cliapp.ProtoMutation(recordReviewedClaim, func(_ cliapp.OperationContext, claim *researchv1.ReviewedClaim) cliapp.MutationReport {
				return cliapp.MutationReport{Result: claimSummary(claim)}
			}),
			"MathResearchService.GetReviewedClaim":   cliapp.ProtoList(getReviewedClaim, renderReviewedClaim),
			"MathResearchService.ListReviewedClaims": cliapp.ProtoList(listReviewedClaims, renderReviewedClaims),
			"MathResearchService.RecordResearchReplay": cliapp.ProtoMutation(recordResearchReplay, func(_ cliapp.OperationContext, replay *researchv1.ResearchReplay) cliapp.MutationReport {
				return cliapp.MutationReport{Result: []string{replay.GetReplayId(), replay.GetInput().GetClaimId(), replay.GetInput().GetOutcome().String()}}
			}),
			"MathResearchService.RecordPeerReview": cliapp.ProtoMutation(recordPeerReview, renderRecordedPeerReview),
			"MathResearchService.GetPeerReviews":   cliapp.ProtoList(getPeerReviews, renderPeerReviews),
		}},
		{"proof", map[string]cliapp.PrimitiveHandler{
			"MathResearchService.CheckProof": cliapp.ProtoMutation(checkProof, func(_ cliapp.OperationContext, r *researchv1.ProofReceipt) cliapp.MutationReport {
				return cliapp.MutationReport{Result: receiptSummary(r), Changes: []string{r.Diagnostics}}
			}),
			"MathResearchService.ReplayProof": cliapp.ProtoList(replayProof, func(_ cliapp.OperationContext, r *researchv1.ProofReceipt) cliapp.ListReport {
				return cliapp.ListReport{Summary: receiptSummary(r), Results: []string{r.Diagnostics}}
			}),
			"MathResearchService.ExportProof": cliapp.ProtoMutationWithJSONRenderer(exportProof, func(ctx cliapp.OperationContext, r *researchv1.ExportProofResponse) cliapp.MutationReport {
				return cliapp.MutationReport{Result: []string{ctx.Flag("output"), r.Sha256}}
			}, renderExportProofJSON),
			"MathResearchService.ReplayExport": cliapp.ProtoList(replayProofExport, func(_ cliapp.OperationContext, r *researchv1.ProofReceipt) cliapp.ListReport {
				return cliapp.ListReport{Summary: receiptSummary(r), Results: []string{r.Diagnostics}}
			}),
			"MathResearchService.RecordProofProvenance": cliapp.ProtoMutation(recordProofProvenance, func(_ cliapp.OperationContext, event *researchv1.ProofProvenanceEvent) cliapp.MutationReport {
				return cliapp.MutationReport{Result: []string{event.State, event.Destination, event.Evidence}}
			}),
			"MathResearchService.GetProofStatus": cliapp.ProtoList(getProofStatus, renderProofStatus),
		}},
		{"attempt", map[string]cliapp.PrimitiveHandler{
			"MathResearchService.PrepareAttempt": cliapp.ProtoMutationWithJSONRenderer(prepareAttempt, func(_ cliapp.OperationContext, r *researchv1.PrepareAttemptResponse) cliapp.MutationReport {
				return cliapp.MutationReport{Result: attemptSummary(r.Attempt)}
			}, renderPreparedJSON),
			"MathResearchService.GetAttempt": cliapp.ProtoList(getAttempt, func(_ cliapp.OperationContext, a *researchv1.Attempt) cliapp.ListReport {
				return cliapp.ListReport{Summary: attemptSummary(a), Results: []string{a.Checkpoint}}
			}),
			"MathResearchService.FinishAttempt": cliapp.ProtoMutation(finishAttempt, func(_ cliapp.OperationContext, a *researchv1.Attempt) cliapp.MutationReport {
				return cliapp.MutationReport{Result: attemptSummary(a)}
			}),
			"MathResearchService.RecoverProverHandoff": cliapp.ProtoMutation(recoverProverHandoff, func(_ cliapp.OperationContext, h *researchv1.RecoverProverHandoffResponse) cliapp.MutationReport {
				return cliapp.MutationReport{Result: []string{h.GetExecutionId(), h.GetRunId(), h.GetProofSha256(), h.GetCheckpointSha256()}}
			}),
		}},
	}
	groups := make([]cliapp.SubcommandGroup, 0, len(bindings))
	for _, entry := range bindings {
		group, err := cliapp.LoadFromManifestPrimitives(manifest, entry.group, entry.handlers)
		if err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}
	return groups, nil
}

func registerProblem(ctx cliapp.OperationContext) (*researchv1.Problem, error) {
	statement, err := readText(ctx.Flag("statement"))
	if err != nil {
		return nil, err
	}
	target, err := readText(ctx.Flag("target"))
	if err != nil {
		return nil, err
	}
	response, err := call(ctx, researchconnect.MathResearchServiceClient.RegisterProblem, &researchv1.RegisterProblemRequest{
		Id: ctx.Positional("id"), SourceUrl: ctx.Flag("source-url"), Statement: statement, Target: target,
	})
	return response.GetProblem(), err
}

func getProblem(ctx cliapp.OperationContext) (*researchv1.Problem, error) {
	response, err := call(ctx, researchconnect.MathResearchServiceClient.GetProblem, &researchv1.GetProblemRequest{
		Id: ctx.Positional("id"),
	})
	return response.GetProblem(), err
}

func checkProof(ctx cliapp.OperationContext) (*researchv1.ProofReceipt, error) {
	proof, err := readText(ctx.Flag("proof"))
	if err != nil {
		return nil, err
	}
	response, err := call(ctx, researchconnect.MathResearchServiceClient.CheckProof, &researchv1.CheckProofRequest{
		ProblemId: ctx.Positional("problem-id"), Proof: proof,
	})
	return response.GetReceipt(), err
}

func replayProof(ctx cliapp.OperationContext) (*researchv1.ProofReceipt, error) {
	response, err := call(ctx, researchconnect.MathResearchServiceClient.ReplayProof, &researchv1.ReplayProofRequest{
		ProblemId: ctx.Positional("problem-id"), ReceiptId: ctx.Positional("receipt-id"),
	})
	return response.GetReceipt(), err
}

func prepareAttempt(ctx cliapp.OperationContext) (*researchv1.PrepareAttemptResponse, error) {
	return call(ctx, researchconnect.MathResearchServiceClient.PrepareAttempt, &researchv1.PrepareAttemptRequest{
		ProblemId: ctx.Positional("problem-id"), AttemptId: ctx.Positional("attempt-id"), ResumeFrom: ctx.Flag("resume-from"),
	})
}

func getAttempt(ctx cliapp.OperationContext) (*researchv1.Attempt, error) {
	response, err := call(ctx, researchconnect.MathResearchServiceClient.GetAttempt, &researchv1.GetAttemptRequest{
		ProblemId: ctx.Positional("problem-id"), AttemptId: ctx.Positional("attempt-id"),
	})
	return response.GetAttempt(), err
}

func finishAttempt(ctx cliapp.OperationContext) (*researchv1.Attempt, error) {
	checkpoint, err := readText(ctx.Flag("checkpoint"))
	if err != nil {
		return nil, err
	}
	var proof string
	if ctx.FlagProvided("proof") {
		proof, err = readText(ctx.Flag("proof"))
		if err != nil {
			return nil, err
		}
	}
	response, err := call(ctx, researchconnect.MathResearchServiceClient.FinishAttempt, &researchv1.FinishAttemptRequest{
		ProblemId: ctx.Positional("problem-id"), AttemptId: ctx.Positional("attempt-id"),
		ExecutionId: ctx.Flag("execution-id"), Checkpoint: checkpoint, Proof: proof,
	})
	return response.GetAttempt(), err
}

func recoverProverHandoff(ctx cliapp.OperationContext) (*researchv1.RecoverProverHandoffResponse, error) {
	return call(ctx, researchconnect.MathResearchServiceClient.RecoverProverHandoff, &researchv1.RecoverProverHandoffRequest{
		ProblemId: ctx.Positional("problem-id"), AttemptId: ctx.Positional("attempt-id"), ExecutionId: ctx.Flag("execution-id"),
	})
}

func call[Req, Resp any](
	ctx cliapp.OperationContext,
	invoke func(researchconnect.MathResearchServiceClient, context.Context, *connect.Request[Req]) (*connect.Response[Resp], error),
	request *Req,
) (*Resp, error) {
	httpClient, base := cliapp.NewConnectHTTPClient(ctx.Core())
	client := researchconnect.NewMathResearchServiceClient(httpClient, base)
	response, err := invoke(client, context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func readText(path string) (string, error) {
	const limit = 1 << 20
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return "", fmt.Errorf("read %q: %w", path, err)
	}
	if len(body) > limit || !utf8.Valid(body) || strings.TrimSpace(string(body)) == "" {
		return "", fmt.Errorf("%q must contain non-empty UTF-8 text no larger than 1 MiB", path)
	}
	return string(body), nil
}

func renderPreparedJSON(ctx cliapp.RunContext, response *researchv1.PrepareAttemptResponse) error {
	options := protojson.MarshalOptions{UseProtoNames: true}
	attempt, err := options.Marshal(response.Attempt)
	if err != nil {
		return err
	}
	var output map[string]json.RawMessage
	if err := json.Unmarshal(attempt, &output); err != nil {
		return err
	}
	output["problem"], err = options.Marshal(response.Problem)
	if err != nil {
		return err
	}
	output["resume_checkpoint"], err = json.Marshal(response.ResumeCheckpoint)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(ctx.Stdout())
	encoder.SetIndent("", "  ")
	return encoder.Encode(output)
}

func receiptSummary(r *researchv1.ProofReceipt) []string {
	return []string{r.Verdict, r.ReceiptId, r.LeanToolchain, r.MathlibCommit}
}

func attemptSummary(a *researchv1.Attempt) []string {
	return []string{a.AttemptId, a.Status, a.Verdict, a.ProofReceiptId}
}
