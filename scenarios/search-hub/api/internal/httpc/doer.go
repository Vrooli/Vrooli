// Package httpc names search-hub's outbound HTTP seam. The interface and its
// test fake are owned by api-core (apihttp.Doer, apihttptest.FakeDoer); this
// package binds the bounded default client and API Core's shared resolver.
package httpc

import (
	"context"
	"net/http"
	"time"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/discovery"
)

// Doer is api-core's outbound HTTP interface.
type Doer = apihttp.Doer

// NewDefault returns the bounded outbound client the provider fan-out uses.
func NewDefault() Doer {
	return &http.Client{Timeout: 30 * time.Second}
}

// ScenarioResolver adapts the shared API Core resolver to provider clients.
// The caller context carries cancellation and per-query cache observations.
type ScenarioResolver struct{}

func (ScenarioResolver) ResolveScenarioURL(ctx context.Context, scenarioID string) (string, error) {
	return discovery.ResolveScenarioURLDefault(ctx, scenarioID)
}
