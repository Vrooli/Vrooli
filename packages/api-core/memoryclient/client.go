// Package memoryclient writes observations through Vrooli Memory's journal.
package memoryclient

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	journal "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/journal"
	journalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/journal/journal_v1connect"
)

const Scenario = "vrooli-memory"

type URLResolver interface {
	ResolveScenarioURLDefault(context.Context, string) (string, error)
}

type Client struct {
	httpClient connect.HTTPClient
	resolver   URLResolver
}

type Observation struct {
	Text        string
	Evidence    string
	RoutingHint string
	// RequestKey identifies this observation at the source. The journal key
	// also includes the content so a changed observation can be recorded.
	RequestKey string
}

func New(httpClient connect.HTTPClient, resolver URLResolver) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if resolver == nil {
		resolver = discovery.NewResolver(discovery.ResolverConfig{})
	}
	return &Client{httpClient: httpClient, resolver: resolver}
}

// Remember writes one observation and returns its durable entry ID.
func (c *Client) Remember(ctx context.Context, observation Observation) (string, error) {
	baseURL, err := c.resolver.ResolveScenarioURLDefault(ctx, Scenario)
	if err != nil {
		return "", connect.NewError(connect.CodeUnavailable, fmt.Errorf("resolve %s: %w", Scenario, err))
	}
	client := journalconnect.NewJournalServiceClient(c.httpClient, strings.TrimRight(baseURL, "/"))
	requestKey := observation.RequestKey
	if requestKey != "" {
		content := fmt.Sprintf("%q\n%q\n%q", observation.Text, observation.Evidence, observation.RoutingHint)
		requestKey = fmt.Sprintf("%s/%x", requestKey, sha256.Sum256([]byte(content)))
	}
	response, err := client.Remember(ctx, connect.NewRequest(&journal.RememberRequest{
		Observations: []string{observation.Text},
		Evidence:     observation.Evidence,
		RoutingHint:  observation.RoutingHint,
		RequestKey:   requestKey,
	}))
	if err != nil {
		return "", fmt.Errorf("remember observation: %w", err)
	}
	entries := response.Msg.GetEntries()
	if len(entries) != 1 || strings.TrimSpace(entries[0].GetId()) == "" {
		return "", connect.NewError(connect.CodeInternal, fmt.Errorf("%s returned no durable observation receipt", Scenario))
	}
	return entries[0].GetId(), nil
}
