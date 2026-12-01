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
	for _, webShaped := range []bool{true, false} {
		name := "empty project fallback"
		if webShaped {
			name = "web-shaped query"
		}
		t.Run(name, func(t *testing.T) {
			lister, resolver, doer := scopeMixSetup(noHits, oneWebHit)
			lister.providers[1].Lifecycle = registryv1.Lifecycle_LIFECYCLE_EXPERIMENTAL
			router := routing.NewRouter(routing.Deps{
				Lister: lister, Resolver: resolver, Doer: doer, AutoRouteExternal: true,
				Classifier: &fakeClassifier{result: routing.ClassifyResult{
					Types: []string{"command"}, Confidence: 0.95, WebShaped: webShaped,
				}},
			})

			automatic, err := router.Query(context.Background(), &routingv1.QueryRequest{Query: "latest paper"})
			require.NoError(t, err)
			require.NotContains(t, automatic.GetCorporaSearched(), "web-search.live")

			explicit, err := router.Query(context.Background(), &routingv1.QueryRequest{
				Query: "latest paper", Types: []string{"web"},
			})
			require.NoError(t, err)
			require.Contains(t, explicit.GetCorporaSearched(), "web-search.live")
		})
	}
}
