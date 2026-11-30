package recall

import (
	"context"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	routing "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	routingc "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing/routing_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"
)

const (
	subscriberAuthorization = "X-Vrooli-Subscriber-Authorization"
	subscriberValidUntil    = "X-Vrooli-Subscriber-Valid-Until"
	subscriberProvider      = "subscriber-intelligence"
	subscriberTimeout       = 2 * time.Second
)

type subscriberQuery interface {
	Query(context.Context, *connect.Request[routing.QueryRequest]) (*connect.Response[routing.QueryResponse], error)
}

type subscriberRouter struct{ client *http.Client }

func newSubscriber() subscriberQuery {
	return subscriberRouter{client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (s subscriberRouter) Query(ctx context.Context, req *connect.Request[routing.QueryRequest]) (*connect.Response[routing.QueryResponse], error) {
	endpoint, err := discovery.ResolveScenarioURLDefault(ctx, "search-hub")
	if err != nil {
		return nil, err
	}
	return routingc.NewRoutingServiceClient(s.client, endpoint).Query(ctx, req)
}

func querySubscriber(ctx context.Context, client subscriberQuery, query string, limit int32, headers http.Header) (*routing.QueryResponse, time.Time, *shared.Degradation) {
	degraded := func(reason, detail string, retryable bool) (*routing.QueryResponse, time.Time, *shared.Degradation) {
		return nil, time.Time{}, subscriberDegradation(reason, detail, retryable)
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return degraded("query_required", "Subscriber intelligence requires an explicit query.", false)
	}
	credentials := headers.Values(subscriberAuthorization)
	if len(credentials) != 1 {
		return degraded("entitlement_required", "Subscriber intelligence requires a dedicated access token.", false)
	}
	token := strings.Fields(credentials[0])
	if len(token) != 2 || !strings.EqualFold(token[0], "Bearer") {
		return degraded("entitlement_required", "Subscriber intelligence requires a dedicated access token.", false)
	}
	if client == nil {
		return degraded("provider_unavailable", "Search Hub is unavailable.", true)
	}
	ctx, cancel := context.WithTimeout(ctx, subscriberTimeout)
	defer cancel()
	req := connect.NewRequest(&routing.QueryRequest{Query: query, Limit: limit, Types: []string{subscriberProvider}})
	req.Header().Set("Authorization", "Bearer "+token[1])
	resp, err := client.Query(ctx, req)
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodeUnauthenticated, connect.CodePermissionDenied:
			return degraded("entitlement_denied", "Subscriber intelligence access could not be verified.", false)
		default:
			return degraded("provider_unavailable", "Subscriber intelligence is temporarily unavailable.", true)
		}
	}
	validUntil, parseErr := time.Parse(time.RFC3339Nano, resp.Header().Get(subscriberValidUntil))
	if parseErr != nil && hasSubscriberEvidence(resp.Msg) {
		return degraded("provider_unavailable", "Subscriber intelligence did not include a valid entitlement window.", true)
	}
	return resp.Msg, validUntil, nil
}

func subscriberDegradation(reason, detail string, retryable bool) *shared.Degradation {
	return &shared.Degradation{Reason: reason, Leg: subscriberProvider, Detail: detail, Retryable: retryable}
}

func hasSubscriberEvidence(response *routing.QueryResponse) bool {
	if len(response.GetRanked()) > 0 {
		return true
	}
	for _, group := range response.GetGroups() {
		if len(group.GetHits()) > 0 {
			return true
		}
	}
	return false
}
