package routing_test

import (
	"context"
	"testing"

	"search-hub/internal/routing"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"

	"github.com/stretchr/testify/require"
)

func TestExternalOptInRespectsExplicitOnlyLifecycle(t *testing.T) {
	for _, tc := range []struct{ name, query string }{
		{"empty project fallback", "obscure commands"},
		{"web-shaped query", "latest commands for Linux"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lister, resolver, doer := scopeMixSetup(noHits, oneWebHit)
			lister.providers[1].Lifecycle = registryv1.Lifecycle_LIFECYCLE_EXPERIMENTAL
			router := routing.NewRouter(routing.Deps{
				Lister: lister, Resolver: resolver, Doer: doer, AutoRouteExternal: true,
			})

			automatic, err := router.Query(context.Background(), &routingv1.QueryRequest{Query: tc.query})
			require.NoError(t, err)
			require.Contains(t, automatic.GetCorporaSearched(), "cli-health.commands")
			require.NotContains(t, automatic.GetCorporaSearched(), "web-search.live")

			explicit, err := router.Query(context.Background(), &routingv1.QueryRequest{
				Query: tc.query, Types: []string{"web"},
			})
			require.NoError(t, err)
			require.Contains(t, explicit.GetCorporaSearched(), "web-search.live")
		})
	}
}
