package compute_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"

	"treasury/internal/compute"
)

type rentals struct {
	rentalconnect.UnimplementedRentalServiceHandler
}

func (rentals) GetSpendCosts(_ context.Context, req *connect.Request[rentalv1.GetSpendCostsRequest]) (*connect.Response[rentalv1.GetSpendCostsResponse], error) {
	states := []rentalv1.SpendCostState{rentalv1.SpendCostState_SPEND_COST_STATE_FINAL, rentalv1.SpendCostState_SPEND_COST_STATE_UNUSED, rentalv1.SpendCostState_SPEND_COST_STATE_OPEN, 99}
	out := &rentalv1.GetSpendCostsResponse{}
	for i, digest := range req.Msg.GetReviewDigests() {
		out.Costs = append(out.Costs, &rentalv1.SpendCost{ReviewDigest: digest, State: states[i], CostMinor: 7})
	}
	return connect.NewResponse(out), nil
}

func TestOnlyTheTwoFinalStatesAreReadAsFinal(t *testing.T) {
	_, handler := rentalconnect.NewRentalServiceHandler(rentals{})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := compute.ComputeManager{Client: http.DefaultClient, BaseURL: func(context.Context) (string, error) { return server.URL, nil }}

	got, err := client.Costs(context.Background(), "USD", []string{"a", "b", "c", "d"})

	require.NoError(t, err)
	assert.Equal(t, []compute.Cost{{ReviewDigest: "a", State: compute.Final, Minor: 7}, {ReviewDigest: "b", State: compute.Unused, Minor: 7}, {ReviewDigest: "c", Minor: 7}, {ReviewDigest: "d", Minor: 7}}, got)
}
