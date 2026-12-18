package journal

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	journalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"
)

type journalTrustClient interface {
	SetSourceTrust(context.Context, *connect.Request[journalv1.SetSourceTrustRequest]) (*connect.Response[journalv1.SetSourceTrustResponse], error)
	ListSourceTrust(context.Context, *connect.Request[journalv1.ListSourceTrustRequest]) (*connect.Response[journalv1.ListSourceTrustResponse], error)
}

func (h *handlers) setTrustCall(ctx cliapp.OperationContext) (*journalv1.SetSourceTrustResponse, error) {
	state, ok := sharedv1.TrustState_value["TRUST_STATE_"+strings.ToUpper(ctx.Positional("state"))]
	if !ok || state == 0 {
		return nil, fmt.Errorf("state must be unreviewed, accepted, disputed, or quarantined")
	}
	revision, err := strconv.ParseInt(ctx.Flag("expected-revision"), 10, 64)
	if err != nil || revision < 0 {
		return nil, fmt.Errorf("expected-revision is required and must be nonnegative")
	}
	target, err := trustTarget(ctx)
	if err != nil {
		return nil, err
	}
	reply, err := h.trust.SetSourceTrust(context.Background(), connect.NewRequest(&journalv1.SetSourceTrustRequest{
		Scope: ctx.Flag("scope"), Target: target, State: sharedv1.TrustState(state),
		Reason: ctx.Flag("reason"), ExpectedRevision: &revision,
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("set source trust", err, nil)
	}
	if reply == nil || reply.Msg.GetDecision() == nil {
		return nil, fmt.Errorf("server returned no source trust decision")
	}
	return reply.Msg, nil
}

func trustTarget(ctx cliapp.OperationContext) (*sharedv1.TrustTarget, error) {
	count := 0
	for _, flag := range []string{"source-id", "artifact-uri", "evidence-chain", "entry-id"} {
		if ctx.Flag(flag) != "" {
			count++
		}
	}
	if count != 1 || (ctx.Flag("artifact-version") != "" && ctx.Flag("artifact-uri") == "") {
		return nil, fmt.Errorf("specify exactly one of --source-id, --artifact-uri, --evidence-chain, or --entry-id; --artifact-version requires --artifact-uri")
	}
	target := &sharedv1.TrustTarget{}
	switch {
	case ctx.Flag("source-id") != "":
		target.Identifier = &sharedv1.TrustTarget_SourceId{SourceId: ctx.Flag("source-id")}
	case ctx.Flag("artifact-uri") != "":
		target.Identifier = &sharedv1.TrustTarget_Artifact{Artifact: &sharedv1.ArtifactTarget{Uri: ctx.Flag("artifact-uri"), Version: ctx.Flag("artifact-version")}}
	case ctx.Flag("evidence-chain") != "":
		target.Identifier = &sharedv1.TrustTarget_EvidenceChainId{EvidenceChainId: ctx.Flag("evidence-chain")}
	default:
		target.Identifier = &sharedv1.TrustTarget_EntryId{EntryId: ctx.Flag("entry-id")}
	}
	return target, nil
}

func (h *handlers) listTrustCall(ctx cliapp.OperationContext) (*journalv1.ListSourceTrustResponse, error) {
	after, err := strconv.ParseInt(ctx.Flag("after-revision"), 10, 64)
	if err != nil || after < 0 {
		return nil, fmt.Errorf("after-revision must be nonnegative")
	}
	limit, err := strconv.Atoi(ctx.Flag("limit"))
	if err != nil || limit < 1 || limit > 500 {
		return nil, fmt.Errorf("limit must be 1–500")
	}
	reply, err := h.trust.ListSourceTrust(context.Background(), connect.NewRequest(&journalv1.ListSourceTrustRequest{
		Scope: ctx.Flag("scope"), AfterRevision: after, Limit: int32(limit),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list source trust", err, nil)
	}
	if reply == nil || reply.Msg == nil {
		return nil, fmt.Errorf("server returned no source trust history")
	}
	return reply.Msg, nil
}

func (h *handlers) setTrustReport(_ cliapp.OperationContext, msg *journalv1.SetSourceTrustResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Recorded trust revision %d.", msg.GetDecision().GetRevision())},
		Changes: []string{fmt.Sprintf("Invalidated %d summaries.", msg.GetInvalidatedSummaries())}}
}

func (h *handlers) listTrustReport(_ cliapp.OperationContext, msg *journalv1.ListSourceTrustResponse) cliapp.ListReport {
	lines := make([]string, 0, len(msg.GetDecisions()))
	for _, decision := range msg.GetDecisions() {
		target := decision.GetTarget()
		name := target.GetSourceId() + target.GetEvidenceChainId() + target.GetEntryId()
		if artifact := target.GetArtifact(); artifact != nil {
			name = artifact.GetUri()
			if artifact.GetVersion() != "" {
				name += " @ " + artifact.GetVersion()
			}
		}
		state := strings.ToLower(strings.TrimPrefix(decision.GetState().String(), "TRUST_STATE_"))
		lines = append(lines, fmt.Sprintf("%d %s %s — %s", decision.GetRevision(), state, name, decision.GetReason()))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Trust revision %d", msg.GetRevision())}, Results: lines}
}
