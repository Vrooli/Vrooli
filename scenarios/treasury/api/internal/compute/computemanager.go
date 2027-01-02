package compute

import (
	"context"
	"net/http"

	"connectrpc.com/connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
)

// ComputeManager asks the Compute Manager of this computer what reviews came to.
// It sends no credential: it only reads, and only that app knows the answer.
type ComputeManager struct {
	Client  *http.Client
	BaseURL func(context.Context) (string, error)
}

var states = map[rentalv1.SpendCostState]CostState{
	rentalv1.SpendCostState_SPEND_COST_STATE_FINAL:  Final,
	rentalv1.SpendCostState_SPEND_COST_STATE_UNUSED: Unused,
}

func (c ComputeManager) Costs(ctx context.Context, currency string, reviewDigests []string) ([]Cost, error) {
	base, err := c.BaseURL(ctx)
	if err != nil {
		return nil, err
	}
	res, err := rentalconnect.NewRentalServiceClient(c.Client, base).GetSpendCosts(ctx,
		connect.NewRequest(&rentalv1.GetSpendCostsRequest{ReviewDigests: reviewDigests, Currency: currency}))
	if err != nil {
		return nil, err
	}
	out := make([]Cost, 0, len(res.Msg.GetCosts()))
	for _, cost := range res.Msg.GetCosts() {
		// A state this version does not know is no final state.
		out = append(out, Cost{ReviewDigest: cost.GetReviewDigest(), State: states[cost.GetState()], Minor: cost.GetCostMinor()})
	}
	return out, nil
}
