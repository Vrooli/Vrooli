package scopes

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	scopesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	"google.golang.org/protobuf/encoding/protojson"
)

func (h *handlers) accessCall(ctx cliapp.OperationContext) (*scopesv1.GetCorpusAccessResponse, error) {
	resp, err := h.client.GetCorpusAccess(context.Background(), connect.NewRequest(&scopesv1.GetCorpusAccessRequest{Scope: ctx.Positional("scope")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read corpus access", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) accessReport(_ cliapp.OperationContext, msg *scopesv1.GetCorpusAccessResponse) cliapp.ListReport {
	policy := msg.GetPolicy()
	report := cliapp.ListReport{
		Summary: []string{fmt.Sprintf("%s corpus, revision %d, owner %s", policy.GetMode(), msg.GetRevision(), policy.GetOwner())},
	}
	if policy.GetTenant() != "" {
		report.Results = append(report.Results, fmt.Sprintf("Tenant %s, validity ends %s.", policy.GetTenant(), policy.GetValidUntil().AsTime()))
	}
	for _, g := range policy.GetGrants() {
		report.Results = append(report.Results, fmt.Sprintf("%s %s/%s %v", g.GetPrincipalKind(), g.GetProvider(), g.GetSubject(), g.GetPermissions()))
	}
	return report
}

func (h *handlers) replaceAccessCall(ctx cliapp.OperationContext) (*scopesv1.ReplaceCorpusAccessResponse, error) {
	revision, err := strconv.ParseInt(ctx.Flag("expected-revision"), 10, 64)
	if err != nil || revision < 0 {
		return nil, errors.New("--expected-revision must be a nonnegative integer")
	}
	file, err := os.Open(ctx.Flag("policy-file"))
	if err != nil {
		return nil, fmt.Errorf("open corpus policy file: %w", err)
	}
	defer file.Close()
	const maxPolicyBytes = 256 << 10
	raw, err := io.ReadAll(io.LimitReader(file, maxPolicyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read corpus policy file: %w", err)
	}
	if len(raw) > maxPolicyBytes {
		return nil, errors.New("corpus policy exceeds 256 KiB")
	}
	policy := &scopesv1.CorpusAccessPolicy{}
	if err := protojson.Unmarshal(raw, policy); err != nil {
		return nil, fmt.Errorf("decode corpus policy: %w", err)
	}
	resp, err := h.client.ReplaceCorpusAccess(context.Background(), connect.NewRequest(&scopesv1.ReplaceCorpusAccessRequest{
		Scope: ctx.Positional("scope"), Policy: policy, ExpectedRevision: revision, Reason: ctx.Flag("reason"),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("replace corpus access", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) replaceAccessReport(_ cliapp.OperationContext, msg *scopesv1.ReplaceCorpusAccessResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Committed corpus access revision %d.", msg.GetRevision())}}
}
