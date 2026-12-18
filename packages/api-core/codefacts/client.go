// Package codefacts contains the shared transport client for Code Facts.
package codefacts

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	factsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts/facts_v1connect"
)

const Scenario = "code-facts"

// ResolutionError identifies endpoint lookup failures while keeping the
// resolver's original text and unwrap chain available to consumers.
type ResolutionError struct{ Err error }

func (e *ResolutionError) Error() string { return e.Err.Error() }
func (e *ResolutionError) Unwrap() error { return e.Err }

// RequestError identifies Connect request failures while keeping the original
// error text and unwrap chain available to consumers.
type RequestError struct{ Err error }

func (e *RequestError) Error() string { return e.Err.Error() }
func (e *RequestError) Unwrap() error { return e.Err }

// URLResolver is the Code Facts endpoint lookup used by the shared client.
type URLResolver interface {
	ResolveScenarioURLDefault(context.Context, string) (string, error)
}

// Client sends Code Facts service requests through the standard scenario
// resolver and Connect transport. Callers retain ownership of request policy,
// fallback behavior, and interpretation of the returned report.
type Client struct {
	Resolver   URLResolver
	HTTPClient connect.HTTPClient
}

// Describe sends a Code Facts request without changing its target, requested
// fact families, or cache policy.
func (c Client) Describe(ctx context.Context, req *factsv1.DescribeCodeFactsRequest) (*factsv1.CodeFactsReport, error) {
	client, err := c.serviceClient(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := client.DescribeCodeFacts(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, &RequestError{Err: err}
	}
	return resp.Msg, nil
}

// DescribeFleetImports requests dependency imports for the supplied fleet
// scope and preserves the service's result envelope.
func (c Client) DescribeFleetImports(ctx context.Context, req *factsv1.DescribeFleetImportsRequest) (*factsv1.DescribeFleetImportsResponse, error) {
	client, err := c.serviceClient(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := client.DescribeFleetImports(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, &RequestError{Err: err}
	}
	return resp.Msg, nil
}

// CheckProtoAdoption requests the Code Facts proto-adoption proof.
func (c Client) CheckProtoAdoption(ctx context.Context, req *factsv1.CheckProtoAdoptionRequest) (*factsv1.ProofReport, error) {
	client, err := c.serviceClient(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := client.CheckProtoAdoption(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, &RequestError{Err: err}
	}
	return resp.Msg, nil
}

// CheckEndpointProof requests the Code Facts endpoint proof for the supplied
// target and endpoint IDs.
func (c Client) CheckEndpointProof(ctx context.Context, req *factsv1.CheckEndpointProofRequest) (*factsv1.ProofReport, error) {
	client, err := c.serviceClient(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := client.CheckEndpointProof(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, &RequestError{Err: err}
	}
	return resp.Msg, nil
}

func (c Client) serviceClient(ctx context.Context) (factsconnect.CodeFactsServiceClient, error) {
	resolver := c.Resolver
	if resolver == nil {
		resolver = discovery.NewResolver(discovery.ResolverConfig{})
	}
	baseURL, err := resolver.ResolveScenarioURLDefault(ctx, Scenario)
	if err != nil {
		return nil, &ResolutionError{Err: err}
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, &ResolutionError{Err: errors.New("Code Facts URL resolver returned an empty base URL")}
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return factsconnect.NewCodeFactsServiceClient(httpClient, baseURL), nil
}

// SurfaceRequest asks Code Facts only for the target's API surface inventory.
func SurfaceRequest(target *factsv1.CodeTarget, useCache bool) *factsv1.DescribeCodeFactsRequest {
	return &factsv1.DescribeCodeFactsRequest{
		Target: target, Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_SURFACES}, UseCache: useCache,
	}
}

// SurfaceInventoryRequest asks for surfaces and parse units, the shared input
// used by consumers that classify a surface from its configured language.
func SurfaceInventoryRequest(target *factsv1.CodeTarget, useCache bool) *factsv1.DescribeCodeFactsRequest {
	return &factsv1.DescribeCodeFactsRequest{
		Target: target,
		Include: []factsv1.FactFamily{
			factsv1.FactFamily_FACT_FAMILY_SURFACES,
			factsv1.FactFamily_FACT_FAMILY_PARSE_UNITS,
		},
		UseCache: useCache,
	}
}
