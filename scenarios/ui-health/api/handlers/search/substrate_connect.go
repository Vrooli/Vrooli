package search

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	repocontract "github.com/vrooli/repo-contract-go"
	searchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/search"
	"ui-health/internal/uisubstrate"
)

// UISubstrateConnectHandler exposes a typed, bounded source anatomy contract.
type UISubstrateConnectHandler struct{ repoRoot string }

func NewUISubstrateConnectHandler(repoRoot string) *UISubstrateConnectHandler {
	return &UISubstrateConnectHandler{repoRoot: repoRoot}
}

func (h *UISubstrateConnectHandler) SearchUISubstrate(_ context.Context, req *connect.Request[searchv1.SearchUISubstrateRequest]) (*connect.Response[searchv1.SearchUISubstrateResponse], error) {
	query, scenario := req.Msg.GetQuery(), req.Msg.GetScenario()
	if query == "" || scenario == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("query and scenario are required"))
	}
	root := h.repoRoot
	if root == "" {
		var err error
		root, err = repocontract.ResolveRepoRoot()
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("repository source root unavailable"))
		}
	}
	result := uisubstrate.Search(root, scenario, query, int(req.Msg.GetLimit()))
	wire := &searchv1.SearchUISubstrateResponse{Scope: result.Scope}
	for _, d := range result.Degradations {
		wire.Degradations = append(wire.Degradations, &searchv1.UISubstrateDegradation{Code: d.Code, Message: d.Message})
	}
	for _, hit := range result.Results {
		item := &searchv1.UISubstrateResult{Id: hit.ID, Title: hit.Title, Text: hit.Text, Path: hit.Path, Category: hit.Category, Score: hit.Score, Attestation: hit.Attestation}
		for _, e := range hit.Evidence {
			item.Evidence = append(item.Evidence, &searchv1.UISubstrateEvidence{Path: e.Path, Line: int32(e.Line), Sha256: e.SHA256, Role: e.Role})
		}
		wire.Results = append(wire.Results, item)
	}
	return connect.NewResponse(wire), nil
}
