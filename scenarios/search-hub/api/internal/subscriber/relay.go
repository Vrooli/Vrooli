package subscriber

import (
	"context"
	"time"

	"connectrpc.com/connect"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing/routing_v1connect"
)

func remoteSearch(client routingconnect.RoutingServiceClient) func(context.Context, string, int32, string) Result {
	return func(ctx context.Context, query string, limit int32, token string) Result {
		request := connect.NewRequest(&routingv1.QueryRequest{Query: query, Types: []string{ID}, Limit: limit})
		request.Header().Set("Authorization", "Bearer "+token)
		request.Header().Set(OriginOnlyHeader, "1")
		response, err := client.Query(ctx, request)
		if err != nil {
			return Result{Err: errUnavailable}
		}
		groups := response.Msg.GetGroups()
		if len(groups) != 1 || groups[0].GetProviderId() != ID {
			return Result{Err: errUnavailable}
		}
		group := groups[0]
		if group.GetDegraded() {
			degradations := group.GetDegradations()
			if len(degradations) == 1 {
				switch degradations[0].GetReason() {
				case "entitlement_required":
					return Result{Err: errDenied}
				case "entitlement_expired":
					return Result{Err: errExpired}
				case "timeout":
					return Result{Err: context.DeadlineExceeded}
				case "busy":
					return Result{Err: errBusy}
				}
			}
			return Result{Err: errUnavailable}
		}
		expiry, err := time.Parse(time.RFC3339Nano, response.Header().Get(ValidUntilHeader))
		if err != nil || group.GetCount() != int32(len(group.GetHits())) || group.GetCount() > limit || len(response.Msg.GetRanked()) != 0 {
			return Result{Err: errUnavailable}
		}
		for _, hit := range group.GetHits() {
			if hit.GetProviderId() != ID || hit.GetId() == "" || hit.GetMetadata().GetFields()["source_version"].GetStringValue() == "" {
				return Result{Err: errUnavailable}
			}
		}
		return Result{Hits: group.GetHits(), ValidUntil: expiry}
	}
}
