package codefacts

import (
	"context"

	"connectrpc.com/connect"
	sharedcodefacts "github.com/vrooli/api-core/codefacts"

	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

type URLResolver = sharedcodefacts.URLResolver

type Client struct {
	resolver   URLResolver
	httpClient connect.HTTPClient
}

func NewClient(resolver URLResolver, httpClient connect.HTTPClient) *Client {
	return &Client{resolver: resolver, httpClient: httpClient}
}

func (c *Client) CheckProtoAdoption(ctx context.Context, scenario string) (*factsv1.ProofReport, error) {
	return (sharedcodefacts.Client{Resolver: c.resolver, HTTPClient: c.httpClient}).CheckProtoAdoption(ctx, &factsv1.CheckProtoAdoptionRequest{
		Target:   scenarioTarget(scenario),
		UseCache: true,
	})
}

func (c *Client) CheckEndpointProof(ctx context.Context, scenario string, endpointIDs []string) (*factsv1.ProofReport, error) {
	return (sharedcodefacts.Client{Resolver: c.resolver, HTTPClient: c.httpClient}).CheckEndpointProof(ctx, &factsv1.CheckEndpointProofRequest{
		Target:      scenarioTarget(scenario),
		EndpointIds: endpointIDs,
		UseCache:    true,
	})
}

func scenarioTarget(scenario string) *factsv1.CodeTarget {
	return &factsv1.CodeTarget{
		Kind:     factsv1.TargetKind_TARGET_KIND_SCENARIO,
		Scenario: scenario,
	}
}
