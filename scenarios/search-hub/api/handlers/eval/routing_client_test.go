package eval

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	internalrouting "search-hub/internal/routing"
)

type evaluationProbe struct{}

func (evaluationProbe) Query(ctx context.Context, req *routingv1.QueryRequest) (*routingv1.QueryResponse, error) {
	return &routingv1.QueryResponse{Degraded: !internalrouting.IsRoutingEvaluation(ctx), SelectorLeg: req.GetStrategyName()}, nil
}
func TestComposedSuiteKeepsAuthorityInProcess(t *testing.T) {
	ctx := internalrouting.WithRoutingEvaluation(t.Context())
	req := &routingv1.QueryRequest{StrategyName: "lexical-fallback"}
	resp, err := newRoutingQueryClient(evaluationProbe{}).Query(ctx, req)
	require.NoError(t, err)
	require.False(t, resp.Degraded)
	require.Equal(t, req.StrategyName, resp.SelectorLeg)
	_, err = newRoutingQueryClient(nil).Query(ctx, req)
	require.ErrorContains(t, err, "shared router")
}
