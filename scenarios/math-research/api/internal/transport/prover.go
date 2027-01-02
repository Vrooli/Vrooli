package transport

import (
	"context"

	"connectrpc.com/connect"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
)

func (h Handler) RecoverProverHandoff(ctx context.Context, req *connect.Request[researchv1.RecoverProverHandoffRequest]) (*connect.Response[researchv1.RecoverProverHandoffResponse], error) {
	input := req.Msg
	handoff, err := h.Service.RecoverProverHandoff(ctx, input.GetProblemId(), input.GetAttemptId(), input.GetExecutionId())
	if err != nil {
		return nil, connectError(err)
	}
	a := handoff.Accounting
	return connect.NewResponse(&researchv1.RecoverProverHandoffResponse{
		ExecutionId: handoff.ExecutionID, RunId: handoff.RunID, SandboxId: handoff.SandboxID, DefinitionDigest: handoff.DefinitionDigest,
		Proof: handoff.Proof, Checkpoint: handoff.Checkpoint, ProofSource: handoff.ProofSource, CheckpointSource: handoff.CheckpointSource,
		ProofSha256: handoff.ProofSHA256(), CheckpointSha256: handoff.CheckpointSHA256(),
		Accounting: &researchv1.ProverAccounting{
			GrossTokens: a.GrossTokens, NonCacheTokens: a.NonCacheTokens, CacheReadTokens: a.CacheReadTokens, Turns: a.Turns,
			WallSeconds: a.WallSeconds, TokensKnown: a.TokensKnown, ChargeMicroUsd: a.ChargeMicroUSD, Complete: a.Complete, Model: a.Model,
		},
	}), nil
}
