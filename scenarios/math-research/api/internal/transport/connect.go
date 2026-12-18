package transport

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	"google.golang.org/protobuf/types/known/timestamppb"

	"math-research/internal/research"
)

type Handler struct {
	Service *research.Service
}

func (h Handler) RegisterProblem(ctx context.Context, req *connect.Request[researchv1.RegisterProblemRequest]) (*connect.Response[researchv1.RegisterProblemResponse], error) {
	input := req.Msg
	problem, err := h.Service.RegisterProblem(ctx, research.Problem{
		ID: input.Id, SourceURL: input.SourceUrl, Statement: input.Statement, Target: input.Target,
	})
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.RegisterProblemResponse{Problem: problemProto(problem)}), nil
}

func (h Handler) GetProblem(ctx context.Context, req *connect.Request[researchv1.GetProblemRequest]) (*connect.Response[researchv1.GetProblemResponse], error) {
	problem, err := h.Service.GetProblem(ctx, req.Msg.Id)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.GetProblemResponse{Problem: problemProto(problem)}), nil
}

func (h Handler) CheckProof(ctx context.Context, req *connect.Request[researchv1.CheckProofRequest]) (*connect.Response[researchv1.CheckProofResponse], error) {
	receipt, err := h.Service.CheckProof(ctx, req.Msg.ProblemId, req.Msg.Proof)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.CheckProofResponse{Receipt: receiptProto(receipt)}), nil
}

func (h Handler) ReplayProof(ctx context.Context, req *connect.Request[researchv1.ReplayProofRequest]) (*connect.Response[researchv1.ReplayProofResponse], error) {
	receipt, err := h.Service.ReplayProof(ctx, req.Msg.ProblemId, req.Msg.ReceiptId)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.ReplayProofResponse{Receipt: receiptProto(receipt)}), nil
}

func (h Handler) PrepareAttempt(ctx context.Context, req *connect.Request[researchv1.PrepareAttemptRequest]) (*connect.Response[researchv1.PrepareAttemptResponse], error) {
	prepared, err := h.Service.PrepareAttempt(ctx, req.Msg.ProblemId, req.Msg.AttemptId, req.Msg.ResumeFrom)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.PrepareAttemptResponse{
		Attempt: attemptProto(prepared.Attempt), Problem: problemProto(prepared.Problem), ResumeCheckpoint: prepared.ResumeCheckpoint,
	}), nil
}

func (h Handler) GetAttempt(ctx context.Context, req *connect.Request[researchv1.GetAttemptRequest]) (*connect.Response[researchv1.GetAttemptResponse], error) {
	attempt, err := h.Service.GetAttempt(ctx, req.Msg.ProblemId, req.Msg.AttemptId)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.GetAttemptResponse{Attempt: attemptProto(attempt)}), nil
}

func (h Handler) FinishAttempt(ctx context.Context, req *connect.Request[researchv1.FinishAttemptRequest]) (*connect.Response[researchv1.FinishAttemptResponse], error) {
	input := req.Msg
	attempt, err := h.Service.FinishAttempt(ctx, input.ProblemId, input.AttemptId, input.ExecutionId, input.Checkpoint, input.Proof)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.FinishAttemptResponse{Attempt: attemptProto(attempt)}), nil
}

func problemProto(p research.Problem) *researchv1.Problem {
	return &researchv1.Problem{
		Id: p.ID, SourceUrl: p.SourceURL, Statement: p.Statement, Target: p.Target,
		TargetSha256: p.TargetSHA256, RegisteredAt: timestamppb.New(p.RegisteredAt),
		StatementSha256: p.StatementSHA256, StatementReview: reviewProto(p.Review),
	}
}

func receiptProto(r research.ProofReceipt) *researchv1.ProofReceipt {
	return &researchv1.ProofReceipt{
		ReceiptId: r.ID, ProblemId: r.ProblemID, Verdict: r.Verdict, TargetSha256: r.TargetSHA256,
		CandidateSha256: r.CandidateSHA256, LeanToolchain: r.LeanToolchain, MathlibCommit: r.MathlibCommit,
		CheckerSha256: r.CheckerSHA256, Axioms: r.Axioms, Diagnostics: r.Diagnostics, CheckedAt: timestamppb.New(r.CheckedAt),
	}
}

func attemptProto(a research.Attempt) *researchv1.Attempt {
	out := &researchv1.Attempt{
		ProblemId: a.ProblemID, AttemptId: a.ID, ResumeFrom: a.ResumeFrom, Status: a.Status(),
		StartedAt: timestamppb.New(a.StartedAt), ExecutionId: a.ExecutionID,
		Checkpoint: a.Checkpoint, ProofReceiptId: a.ProofReceiptID, Verdict: a.Verdict,
	}
	if !a.FinishedAt.IsZero() {
		out.FinishedAt = timestamppb.New(a.FinishedAt)
	}
	return out
}

func connectError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	case errors.Is(err, research.ErrInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, research.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, research.ErrConflict):
		return connect.NewError(connect.CodeAlreadyExists, err)
	case errors.Is(err, research.ErrPrecondition):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, research.ErrCheckUnavailable), errors.Is(err, research.ErrCatalogUnavailable), errors.Is(err, research.ErrProverUnavailable):
		return connect.NewError(connect.CodeUnavailable, err)
	case errors.Is(err, research.ErrCheckerBusy):
		return connect.NewError(connect.CodeResourceExhausted, err)
	default:
		slog.Error("math research storage operation failed", "err", err)
		return connect.NewError(connect.CodeInternal, errors.New("research storage operation failed"))
	}
}
