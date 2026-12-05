package publications

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	publicationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/publications"
	publicationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/publications/publications_v1connect"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, base := cliapp.NewConnectHTTPClient(core)
	h := handlers{client: publicationsconnect.NewPublicationsServiceClient(httpClient, base)}
	return cliapp.LoadFromManifestPrimitives(manifest, "publications", map[string]cliapp.PrimitiveHandler{
		"PublicationsService.Publish":    cliapp.ProtoMutation(h.publish, publishReport),
		"PublicationsService.GetCurrent": cliapp.ProtoList(h.current, currentReport),
		"PublicationsService.Withdraw":   cliapp.ProtoMutation(h.withdraw, withdrawReport),
	})
}

type handlers struct {
	client publicationsconnect.PublicationsServiceClient
}

func (h handlers) publish(ctx cliapp.OperationContext) (*publicationsv1.PublishResponse, error) {
	revision, err := expectedRevision(ctx.Flag("expected-revision"))
	if err != nil {
		return nil, err
	}
	req := &publicationsv1.PublishRequest{
		Scope: ctx.Positional("scope"), EntryId: ctx.Positional("entry-id"),
		PublicationId: ctx.Flag("publication-id"), ExpectedRevision: revision,
		RequestKey: ctx.Flag("request-key"), ExpectedBodySha256: ctx.Flag("expected-body-sha256"),
		ReuseTerms: ctx.Flag("reuse-terms"), RightsBasis: ctx.Flag("rights-basis"),
		IncludeSourceReference: ctx.Flag("include-source-reference") == "true",
	}
	response, err := h.client.Publish(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("publish journal artifact", err, nil)
	}
	return response.Msg, nil
}

func (h handlers) current(ctx cliapp.OperationContext) (*publicationsv1.GetCurrentResponse, error) {
	req := &publicationsv1.GetCurrentRequest{PublicationId: ctx.Positional("publication-id")}
	response, err := h.client.GetCurrent(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("check current publication", err, nil)
	}
	return response.Msg, nil
}

func (h handlers) withdraw(ctx cliapp.OperationContext) (*publicationsv1.WithdrawResponse, error) {
	revision, err := expectedRevision(ctx.Flag("expected-revision"))
	if err != nil {
		return nil, err
	}
	req := &publicationsv1.WithdrawRequest{
		Scope: ctx.Positional("scope"), PublicationId: ctx.Positional("publication-id"),
		ExpectedRevision: revision, RequestKey: ctx.Flag("request-key"), Reason: ctx.Flag("reason"),
	}
	response, err := h.client.Withdraw(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("withdraw publication", err, nil)
	}
	return response.Msg, nil
}

func publishReport(_ cliapp.OperationContext, response *publicationsv1.PublishResponse) cliapp.MutationReport {
	r := response.GetReceipt()
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Published %s version %d.", r.GetPublicationId(), r.GetArtifactVersion())}}
}

func currentReport(_ cliapp.OperationContext, response *publicationsv1.GetCurrentResponse) cliapp.ListReport {
	r := response.GetReceipt()
	state := "unavailable"
	switch r.GetState() {
	case publicationsv1.PublicationState_PUBLICATION_STATE_AVAILABLE:
		state = "available"
	case publicationsv1.PublicationState_PUBLICATION_STATE_WITHDRAWN:
		state = "withdrawn"
	}
	out := cliapp.ListReport{
		Summary: []string{fmt.Sprintf("Publication %s is %s (revision %d, artifact version %d).", r.GetPublicationId(), state, r.GetRevision(), r.GetArtifactVersion())},
	}
	if a := response.GetArtifact(); a != nil {
		out.Results = []string{"SHA-256 " + a.GetBodySha256(), "Reuse terms " + a.GetReuseTerms(), "Rights basis " + a.GetRightsBasis(), a.GetBody()}
	}
	return out
}

func withdrawReport(_ cliapp.OperationContext, response *publicationsv1.WithdrawResponse) cliapp.MutationReport {
	r := response.GetReceipt()
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Withdrew %s at revision %d.", r.GetPublicationId(), r.GetRevision())}}
}

func expectedRevision(raw string) (int64, error) {
	revision, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || revision < 0 {
		return 0, errors.New("--expected-revision must be a nonnegative integer")
	}
	return revision, nil
}
