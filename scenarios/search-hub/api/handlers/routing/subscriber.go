package routing

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	aisearch "github.com/vrooli/ai-go/search"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	"google.golang.org/protobuf/proto"

	internalrouting "search-hub/internal/routing"
	"search-hub/internal/subscriber"
)

// withoutSubscriber leaves normal registry routing untouched. With only the
// reserved selector present the registry is bypassed entirely.
func withoutSubscriber(req *routingv1.QueryRequest) (*routingv1.QueryRequest, bool) {
	if !slices.ContainsFunc(req.GetTypes(), func(value string) bool { return strings.TrimSpace(value) == subscriber.ID }) {
		return req, false
	}
	local := proto.CloneOf(req)
	local.Types = slices.DeleteFunc(local.Types, func(value string) bool {
		value = strings.TrimSpace(value)
		return value == "" || value == subscriber.ID
	})
	if len(local.GetTypes()) == 0 && !local.GetAll() {
		return nil, true
	}
	return local, true
}

func (h *connectHandler) queryWithSubscriber(ctx context.Context, request *connect.Request[routingv1.QueryRequest], local *routingv1.QueryRequest) (*connect.Response[routingv1.QueryResponse], error) {
	query := strings.TrimSpace(request.Msg.GetQuery())
	if query == "" || len(query) > subscriber.MaxQueryBytes {
		return nil, toConnectError(internalrouting.ErrInvalidQuery{Reason: "subscriber query text must contain at most 4096 bytes and cannot be empty"})
	}
	if _, err := aisearch.ParseScope(strings.TrimSpace(request.Msg.GetScope())); err != nil {
		return nil, toConnectError(internalrouting.ErrInvalidQuery{Reason: err.Error()})
	}
	start := time.Now()
	type completed struct {
		result  subscriber.Result
		elapsed time.Duration
	}
	call := func(ctx context.Context, header http.Header) completed {
		result := h.deps.Subscriber.Query(ctx, query, request.Msg.GetLimit(), header)
		return completed{result, time.Since(start)}
	}
	response := connect.NewResponse(&routingv1.QueryResponse{})
	var done completed
	if local == nil {
		done = call(ctx, request.Header())
	} else {
		remoteCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		result := make(chan completed, 1)
		header := request.Header().Clone()
		go func() { result <- call(remoteCtx, header) }()
		localResponse, err := h.queryLocal(ctx, local)
		if err != nil {
			return nil, err
		}
		response = connect.NewResponse(proto.CloneOf(localResponse.Msg))
		select {
		case done = <-result:
		case <-ctx.Done():
			done = completed{subscriber.Result{Err: ctx.Err()}, time.Since(start)}
		}
	}
	group := done.result.Group(time.Now(), done.elapsed)
	msg := response.Msg
	msg.Groups = append(msg.Groups, group)
	msg.LatencyMs = time.Since(start).Milliseconds()
	response.Header().Set("Cache-Control", "private, no-store")
	response.Header().Add("Vary", "Authorization")
	if group.GetDegraded() {
		msg.Degraded = true
		for _, status := range group.GetDegradations() {
			msg.Degradations = append(msg.Degradations, &routingv1.SearchDegradation{
				Component: "provider", ProviderId: subscriber.ID, Reason: status.GetReason(),
				Leg: status.GetLeg(), Detail: status.GetDetail(), Retryable: status.GetRetryable(),
			})
		}
	} else {
		msg.CorporaSearched = append(msg.CorporaSearched, subscriber.ID)
		response.Header().Set(subscriber.ValidUntilHeader, done.result.ValidUntil.UTC().Format(time.RFC3339Nano))
	}
	return response, nil
}
