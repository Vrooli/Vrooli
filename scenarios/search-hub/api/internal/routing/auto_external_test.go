package routing_test

import (
	"context"
	"strings"
	"testing"

	"search-hub/internal/routing"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"

	"github.com/stretchr/testify/require"
)

// scopeMixLister/Resolver/Doer back the OT-P2-002 tests: one project provider
// (cli-health.commands) + one SCOPE_EXTERNAL provider (web-search.live).
func scopeMixSetup(projectHits, externalHits string) (*fakeLister, staticResolver, routeDoer) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), webSearchLive()}}
	resolver := staticResolver{urls: map[string]string{
		"cli-health": "http://cli-health.test",
		"web-search": "http://web-search.test",
	}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search":         {status: 200, body: projectHits},
		"http://web-search.test/vrooli.web_search.v1.livesearch.LiveSearchService/Search": {status: 200, body: externalHits},
	}}
	return lister, resolver, doer
}

const (
	oneCommandHit = `{"results":[{"name":"scenario restart","description":"Restart","score":0.9}]}`
	noHits        = `{"results":[]}`
	oneWebHit     = `{"results":[{"url":"https://x","title":"X","snippet":"s","score":0.5}]}`
)

// TestAutoRouteExternalFlagOffPreservesWithhold is the regression guard: with
// the flag OFF (default), a confidently web-shaped query STILL withholds the
// external provider — current behavior is unchanged.
func TestAutoRouteExternalFlagOffPreservesWithhold(t *testing.T) {
	lister, resolver, doer := scopeMixSetup(oneCommandHit, oneWebHit)
	r := routing.NewRouter(routing.Deps{
		Lister: lister, Resolver: resolver, Doer: doer,
		// AutoRouteExternal defaults to false.
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "latest commands for Linux", Explain: true})
	require.NoError(t, err)
	require.NotContains(t, resp.GetCorporaSearched(), "web-search.live", "flag OFF must never auto-hit external, even web-shaped")
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "withheld 1 external")
}

// TestAutoRouteExternalFoldsInWebShaped: flag ON + web-shaped
// folds the external provider into the fan-out.
func TestAutoRouteExternalFoldsInWebShaped(t *testing.T) {
	lister, resolver, doer := scopeMixSetup(oneCommandHit, oneWebHit)
	rec := &recordingRecorder{}
	r := routing.NewRouter(routing.Deps{
		Lister: lister, Resolver: resolver, Doer: doer,
		Recorder: rec, AutoRouteExternal: true,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "latest commands for Linux", Explain: true})
	require.NoError(t, err)
	require.Contains(t, resp.GetCorporaSearched(), "web-search.live", "web-shaped + opt-in folds external in")
	require.Contains(t, resp.GetCorporaSearched(), "cli-health.commands")
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "auto-routed 1 external")
	require.Len(t, rec.samples, 1)
	require.True(t, rec.samples[0].AutoRoutedExternal, "telemetry records the auto-route")
	require.False(t, rec.samples[0].Escalated)
}

// A project term takes precedence even when the query contains "latest".
func TestAutoRouteExternalProjectTermsOverrideRecency(t *testing.T) {
	lister, resolver, doer := scopeMixSetup(oneCommandHit, oneWebHit)
	r := routing.NewRouter(routing.Deps{
		Lister: lister, Resolver: resolver, Doer: doer, AutoRouteExternal: true,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "latest CLI commands", Explain: true})
	require.NoError(t, err)
	require.NotContains(t, resp.GetCorporaSearched(), "web-search.live", "project query stays local")
}

// TestAutoRouteExternalNotWebShapedWithholds: flag ON but the lexical rules did not
// judge the query web-shaped ⇒ withheld (the project corpus answered).
func TestAutoRouteExternalNotWebShapedWithholds(t *testing.T) {
	lister, resolver, doer := scopeMixSetup(oneCommandHit, oneWebHit)
	r := routing.NewRouter(routing.Deps{
		Lister: lister, Resolver: resolver, Doer: doer, AutoRouteExternal: true,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "commands to restart a scenario", Explain: true})
	require.NoError(t, err)
	require.NotContains(t, resp.GetCorporaSearched(), "web-search.live")
	require.Contains(t, resp.GetCorporaSearched(), "cli-health.commands")
}

// TestFallbackEscalationOnEmptyProject: flag ON, not web-shaped, but the project
// corpus returns NO hits ⇒ escalate to the external provider.
func TestFallbackEscalationOnEmptyProject(t *testing.T) {
	lister, resolver, doer := scopeMixSetup(noHits, oneWebHit)
	rec := &recordingRecorder{}
	r := routing.NewRouter(routing.Deps{
		Lister: lister, Resolver: resolver, Doer: doer,
		Recorder: rec, AutoRouteExternal: true,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "obscure commands", Explain: true})
	require.NoError(t, err)
	require.Contains(t, resp.GetCorporaSearched(), "web-search.live", "empty project corpus escalates to external")
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "escalated to 1 external")
	require.Len(t, rec.samples, 1)
	require.True(t, rec.samples[0].Escalated, "telemetry records the escalation")
	require.False(t, rec.samples[0].AutoRoutedExternal)
}

// TestFallbackEscalationFlagOffStaysEmpty: flag OFF, empty project corpus ⇒ NO
// escalation (the result is honestly empty).
func TestFallbackEscalationFlagOffStaysEmpty(t *testing.T) {
	lister, resolver, doer := scopeMixSetup(noHits, oneWebHit)
	r := routing.NewRouter(routing.Deps{
		Lister: lister, Resolver: resolver, Doer: doer,
		// flag off
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "obscure commands"})
	require.NoError(t, err)
	require.NotContains(t, resp.GetCorporaSearched(), "web-search.live", "no escalation when the flag is off")
}

// TestFallbackEscalationOnWeakScores [REQ:REQ-P0-004]: flag ON, the project
// corpus answered but every hit scored below the weakness threshold
// (SEARCH_HUB_AUTO_EXTERNAL_THRESHOLD, normalized-score regime) ⇒ the router
// folds the withheld external provider in via the same path as the zero-hit
// round, the --explain reason line distinguishes "below the weakness
// threshold" from "empty", and telemetry records Escalated=true.
func TestFallbackEscalationOnWeakScores(t *testing.T) {
	weakCommandHit := `{"results":[{"name":"scenario restart","description":"Restart","score":0.2}]}`
	lister, resolver, doer := scopeMixSetup(weakCommandHit, oneWebHit)
	rec := &recordingRecorder{}
	r := routing.NewRouter(routing.Deps{
		Lister: lister, Resolver: resolver, Doer: doer,
		Recorder: rec, AutoRouteExternal: true,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "obscure commands", Explain: true})
	require.NoError(t, err)
	require.Contains(t, resp.GetCorporaSearched(), "web-search.live", "all-below-threshold project hits escalate to external")
	explanation := strings.Join(resp.GetRoutingExplanation(), "\n")
	require.Contains(t, explanation, "below the weakness threshold", "the reason line names the threshold cause")
	require.NotContains(t, explanation, "project results were empty", "a low-scoring round is not reported as empty")
	require.Len(t, rec.samples, 1)
	require.True(t, rec.samples[0].Escalated, "telemetry records the escalation")
	require.False(t, rec.samples[0].AutoRoutedExternal)
}

// TestFallbackEscalationFlagOffIgnoresWeakScores: flag OFF (default), weak
// project scores ⇒ NO escalation — default behavior is byte-for-byte the
// pre-feature withhold (parity guard for the weak-hit extension).
func TestFallbackEscalationFlagOffIgnoresWeakScores(t *testing.T) {
	weakCommandHit := `{"results":[{"name":"scenario restart","description":"Restart","score":0.2}]}`
	lister, resolver, doer := scopeMixSetup(weakCommandHit, oneWebHit)
	r := routing.NewRouter(routing.Deps{
		Lister: lister, Resolver: resolver, Doer: doer,
		// flag off
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "obscure commands"})
	require.NoError(t, err)
	require.NotContains(t, resp.GetCorporaSearched(), "web-search.live", "weak scores never escalate when the flag is off")
}

// TestNoEscalationWhenProjectHasHits: flag ON, project corpus answered ⇒ no
// escalation (escalation only fires on an empty/weak project result).
func TestNoEscalationWhenProjectHasHits(t *testing.T) {
	// The project hit exactly meets the configured threshold.
	t.Setenv("SEARCH_HUB_RETRIEVAL_STRATEGY_PATH", "")
	t.Setenv("SEARCH_HUB_AUTO_EXTERNAL_THRESHOLD", "0.9")
	_, factors, _, err := routing.LoadStrategySnapshot()
	require.NoError(t, err)
	require.Equal(t, 0.9, factors.AutoExternalThreshold)
	lister, resolver, doer := scopeMixSetup(oneCommandHit, oneWebHit)
	r := routing.NewRouter(routing.Deps{
		RouterFactors: &factors,
		Lister:        lister, Resolver: resolver, Doer: doer, AutoRouteExternal: true,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "commands to restart a scenario"})
	require.NoError(t, err)
	require.NotContains(t, resp.GetCorporaSearched(), "web-search.live", "a non-empty project corpus does not escalate")
}

// TestEscalationDegradesGracefullyOnGovernorReject: flag ON, empty project, and
// the external provider returns a rate-limited (non-2xx) response ⇒ escalation
// still happens, the group is degraded, and the query never fails.
func TestEscalationDegradesGracefullyOnGovernorReject(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), webSearchLive()}}
	resolver := staticResolver{urls: map[string]string{
		"cli-health": "http://cli-health.test",
		"web-search": "http://web-search.test",
	}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search":         {status: 200, body: noHits},
		"http://web-search.test/vrooli.web_search.v1.livesearch.LiveSearchService/Search": {status: 429, body: `rate-limited, try later`},
	}}
	r := routing.NewRouter(routing.Deps{
		Lister: lister, Resolver: resolver, Doer: doer, AutoRouteExternal: true,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "obscure commands"})
	require.NoError(t, err, "a rate-limited external provider never fails the query")
	require.Contains(t, resp.GetCorporaSearched(), "web-search.live", "escalation still reached the external provider")
	require.True(t, resp.GetDegraded(), "the rate-limited external leaf degrades the response")
}

// TestExplicitPathUnaffectedByFlag: an explicit --all reaches external whether
// or not the flag is set (the flag only governs the automatic path).
func TestExplicitPathUnaffectedByFlag(t *testing.T) {
	lister, resolver, doer := scopeMixSetup(noHits, oneWebHit)
	r := routing.NewRouter(routing.Deps{
		Lister: lister, Resolver: resolver, Doer: doer,
		// flag off
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
	require.NoError(t, err)
	require.Contains(t, resp.GetCorporaSearched(), "web-search.live")
}

func TestExternalThresholdFrozenAtStartup(t *testing.T) {
	t.Setenv("SEARCH_HUB_RETRIEVAL_STRATEGY_PATH", "")
	t.Setenv("SEARCH_HUB_AUTO_EXTERNAL_THRESHOLD", "0.95")
	active, factors, catalog, err := routing.LoadStrategySnapshot()
	require.NoError(t, err)
	lister, resolver, doer := scopeMixSetup(oneCommandHit, oneWebHit)
	router := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer, AutoRouteExternal: true, Strategy: &active, RouterFactors: &factors, StrategyCatalog: catalog})
	t.Setenv("SEARCH_HUB_AUTO_EXTERNAL_THRESHOLD", "0.1")
	resp, err := router.Query(t.Context(), &routingv1.QueryRequest{Query: "commands to restart a scenario", Explain: true})
	require.NoError(t, err)
	require.Contains(t, resp.CorporaSearched, "web-search.live")
	require.Contains(t, strings.Join(resp.RoutingExplanation, " "), "score threshold=0.95")
}

func TestExternalFallbackEvidenceBelongsToOriginalQuery(t *testing.T) {
	lister, resolver, doer := scopeMixSetup(noHits, oneWebHit)
	rec := &recordingRecorder{}
	router := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer, Recorder: rec, AutoRouteExternal: true})
	resp, err := router.Query(t.Context(), &routingv1.QueryRequest{Query: "obscure commands"})
	require.NoError(t, err)
	require.Len(t, resp.QueryParts, 1)
	part := resp.QueryParts[0]
	require.Contains(t, part.SearchedProviderIds, "web-search.live")
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, part.Status)
	require.Len(t, part.Evidence, 1)
	require.Equal(t, "web-search.live", part.Evidence[0].ProviderId)
	require.Equal(t, []routingv1.SearchHitReference_RetrievalSource{routingv1.SearchHitReference_RETRIEVAL_SOURCE_USER_QUERY}, part.Evidence[0].RetrievalSources)
	require.Zero(t, rec.samples[0].WithheldExternalCount)
}

func TestAutomaticExternalNeverBypassesExclusionOrWidth(t *testing.T) {
	for _, query := range []string{"latest commands for Linux", "obscure commands"} {
		for _, rule := range []string{"exclusion", "width"} {
			t.Run(query+"/"+rule, func(t *testing.T) {
				lister, resolver, doer := scopeMixSetup(noHits, oneWebHit)
				_, factors, err := routing.LoadActiveStrategy()
				require.NoError(t, err)
				if rule == "exclusion" {
					lister.providers[1].RoutingProfile = &registryv1.RoutingProfile{Exclusions: []string{"commands"}}
				} else {
					factors.MaxFanoutWidth = 1
				}
				strategy := routing.RetrievalStrategy{Name: "bounded", Stages: []routing.RetrievalStage{{Kind: routing.StageLexical}}}
				rec := &recordingRecorder{}
				router := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer, AutoRouteExternal: true, RouterFactors: &factors, Strategy: &strategy, Recorder: rec})
				resp, err := router.Query(t.Context(), &routingv1.QueryRequest{Query: query, Explain: true})
				require.NoError(t, err)
				require.Equal(t, []string{"cli-health.commands"}, resp.CorporaSearched)
				require.Equal(t, 1, rec.samples[0].WithheldExternalCount)
				require.False(t, rec.samples[0].AutoRoutedExternal || rec.samples[0].Escalated)
				if rule == "width" {
					require.True(t, rec.samples[0].FanoutWidthBoundReached)
				}
				explicit, err := router.Query(t.Context(), &routingv1.QueryRequest{Query: query, All: true})
				require.NoError(t, err)
				require.ElementsMatch(t, []string{"cli-health.commands", "web-search.live"}, explicit.CorporaSearched)
			})
		}
	}
}

func TestStrongProjectResultSkipsExternalQualityRead(t *testing.T) {
	lister, resolver, doer := scopeMixSetup(oneCommandHit, oneWebHit)
	evidence := &observedQuality{}
	router := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer, EvalQuality: evidence, AutoRouteExternal: true})
	resp, err := router.Query(t.Context(), &routingv1.QueryRequest{Query: "commands to restart a scenario"})
	require.NoError(t, err)
	require.Equal(t, []string{"cli-health.commands"}, resp.CorporaSearched)
	require.Equal(t, []string{"cli-health.commands"}, evidence.ids)
	require.Equal(t, 1, evidence.calls)
}

func TestExternalWidthRequiresEvidenceAtCutoff(t *testing.T) {
	for _, tie := range []bool{true, false} {
		lister, resolver, doer := scopeMixSetup(oneCommandHit, oneWebHit)
		a, b := lister.providers[1], webSearchLive()
		a.ProviderId, b.ProviderId = "external.a", "external.b"
		a.Description = "Linux kernel"
		if tie {
			b.Description = a.Description
		}
		lister.providers = append(lister.providers, b)
		_, factors, err := routing.LoadActiveStrategy()
		require.NoError(t, err)
		factors.MaxFanoutWidth = 2
		strategy := routing.RetrievalStrategy{Name: "bounded", Stages: []routing.RetrievalStage{{Kind: routing.StageLexical}}}
		rec := &recordingRecorder{}
		router := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer, AutoRouteExternal: true, RouterFactors: &factors, Strategy: &strategy, Recorder: rec})
		resp, err := router.Query(t.Context(), &routingv1.QueryRequest{Query: "latest commands for Linux", Explain: true})
		require.NoError(t, err)
		want := []string{"cli-health.commands"}
		if !tie {
			want = append(want, "external.a")
		}
		require.ElementsMatch(t, want, resp.CorporaSearched)
		require.Equal(t, 3-len(want), rec.samples[0].WithheldExternalCount)
		require.True(t, rec.samples[0].FanoutWidthBoundReached)
	}
}

func TestExternalFullQueryCannotFillCompoundParts(t *testing.T) {
	lister, resolver, doer := scopeMixSetup(noHits, oneWebHit)
	router := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer, AutoRouteExternal: true})
	resp, err := router.Query(t.Context(), &routingv1.QueryRequest{Query: "find a scenario and then run its tests"})
	require.NoError(t, err)
	require.Contains(t, resp.CorporaSearched, "web-search.live")
	require.Len(t, resp.QueryParts, 2)
	for _, part := range resp.QueryParts {
		require.Empty(t, part.Evidence)
		require.NotContains(t, part.SearchedProviderIds, "web-search.live")
	}
}
