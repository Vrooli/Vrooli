package routing_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"search-hub/internal/routing"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

type fakeEvalQuality struct {
	evidence routing.EvalQualityEvidence
}

func TestQualityJunkLeakRequiresARealMargin(t *testing.T) {
	require.False(t, routing.QualityJunkLeak(0.566, 0.566), "an exact tie must not withhold a provider")
	require.False(t, routing.QualityJunkLeak(0.575, 0.566), "a sub-margin difference must not withhold a provider")
	require.True(t, routing.QualityJunkLeak(0.576, 0.566), "the configured margin must be observable")
}

func (f fakeEvalQuality) ProviderEvals(_ context.Context, ids []string) (map[string]routing.EvalQualityEvidence, error) {
	out := map[string]routing.EvalQualityEvidence{}
	for _, id := range ids {
		out[id] = f.evidence
	}
	return out, nil
}

func TestAutomaticRoutingWithholdsFreshJunkLeakButExplicitReachesProvider(t *testing.T) {
	provider := &registryv1.ProviderDescriptor{
		ProviderId:    "synthetic.records",
		ProviderGroup: "synthetic",
		Type:          "record",
		Description:   "Synthetic records for quality-gate testing",
		State:         registryv1.ProviderState_PROVIDER_STATE_ACTIVE,
		Endpoint:      httpJSON("synthetic", "/search", `{"query":"{{query}}","limit":{{limit}}}`),
		ResultMapping: &registryv1.ResultMapping{ResultsPath: "results", IdField: "id", TitleField: "title", ScoreField: "score", ScoreScale: registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1},
	}
	quality := fakeEvalQuality{evidence: routing.EvalQualityEvidence{
		RunID: "run-junk", Fresh: true, MeanStrongTop1: 0.227, MaxGibberishScore: 0.566, SuitePresent: true, LiveReviewedPositive: true, RecentPassingRun: true,
	}}
	base := routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{provider}},
		Resolver: staticResolver{urls: map[string]string{"synthetic": "http://synthetic.test"}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://synthetic.test/search": {status: 200, body: `{"results":[{"id":"one","title":"one","score":0.9}]}`},
		}},
		EvalQuality:   quality,
		QueryTimeout:  time.Second,
		RerankTimeout: time.Second,
	}

	automatic, err := routing.NewRouter(base).Query(context.Background(), &routingv1.QueryRequest{Query: "find records", Explain: true})
	require.NoError(t, err)
	require.Empty(t, automatic.GetCorporaSearched())
	require.Contains(t, strings.Join(automatic.GetRoutingExplanation(), "\n"), "withheld (junk leak)")
	require.Contains(t, strings.Join(automatic.GetRoutingExplanation(), "\n"), "run-junk")

	explicit, err := routing.NewRouter(base).Query(context.Background(), &routingv1.QueryRequest{Query: "find records", Group: "synthetic", Explain: true})
	require.NoError(t, err)
	require.Equal(t, []string{"synthetic.records"}, explicit.GetCorporaSearched())
}

func TestDegradedEvalEvidenceDoesNotWithholdProvider(t *testing.T) {
	provider := &registryv1.ProviderDescriptor{
		ProviderId:    "synthetic.records",
		ProviderGroup: "synthetic",
		Type:          "record",
		Description:   "Synthetic records for quality-gate testing",
		State:         registryv1.ProviderState_PROVIDER_STATE_ACTIVE,
		Endpoint:      httpJSON("synthetic", "/search", `{"query":"{{query}}","limit":{{limit}}}`),
		ResultMapping: &registryv1.ResultMapping{ResultsPath: "results", IdField: "id", TitleField: "title", ScoreField: "score", ScoreScale: registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1},
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{provider}},
		Resolver: staticResolver{urls: map[string]string{"synthetic": "http://synthetic.test"}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://synthetic.test/search": {status: 200, body: `{"results":[{"id":"one","title":"one","score":0.9}]}`},
		}},
		EvalQuality:  fakeEvalQuality{evidence: routing.EvalQualityEvidence{Fresh: true, Degraded: true, SuitePresent: true, LiveReviewedPositive: true, RecentPassingRun: true}},
		QueryTimeout: time.Second,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find records"})
	require.NoError(t, err)
	require.Equal(t, []string{"synthetic.records"}, resp.GetCorporaSearched())
}

func TestQualityGateOptOutIsOwnerRecordedAndDoesNotWithhold(t *testing.T) {
	provider := &registryv1.ProviderDescriptor{
		ProviderId:           "synthetic.records",
		ProviderGroup:        "synthetic",
		Type:                 "record",
		Description:          "Synthetic records for quality-gate testing",
		State:                registryv1.ProviderState_PROVIDER_STATE_ACTIVE,
		JunkLeakOptOutReason: "external corpus has an intentionally broad query distribution",
		Endpoint:             httpJSON("synthetic", "/search", `{"query":"{{query}}","limit":{{limit}}}`),
		ResultMapping:        &registryv1.ResultMapping{ResultsPath: "results", IdField: "id", TitleField: "title", ScoreField: "score", ScoreScale: registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1},
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{provider}},
		Resolver: staticResolver{urls: map[string]string{"synthetic": "http://synthetic.test"}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://synthetic.test/search": {status: 200, body: `{"results":[{"id":"one","title":"one","score":0.9}]}`},
		}},
		EvalQuality:  fakeEvalQuality{evidence: routing.EvalQualityEvidence{Fresh: true, SuitePresent: true, LiveReviewedPositive: true, RecentPassingRun: true, MeanStrongTop1: 0.227, MaxGibberishScore: 0.566}},
		QueryTimeout: time.Second,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find records", Explain: true})
	require.NoError(t, err)
	require.Equal(t, []string{"synthetic.records"}, resp.GetCorporaSearched())
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "quality gate opted out")
}

func TestAutomaticRoutingRequiresRecentReviewedSuiteEvidence(t *testing.T) {
	provider := &registryv1.ProviderDescriptor{
		ProviderId:    "synthetic.records",
		ProviderGroup: "synthetic",
		Type:          "record",
		Description:   "Synthetic records for lifecycle evidence testing",
		Lifecycle:     registryv1.Lifecycle_LIFECYCLE_PRODUCTION,
		State:         registryv1.ProviderState_PROVIDER_STATE_ACTIVE,
		Endpoint:      httpJSON("synthetic", "/search", `{"query":"{{query}}","limit":{{limit}}}`),
		ResultMapping: &registryv1.ResultMapping{ResultsPath: "results", IdField: "id", TitleField: "title", ScoreField: "score", ScoreScale: registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1},
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{provider}},
		Resolver: staticResolver{urls: map[string]string{"synthetic": "http://synthetic.test"}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://synthetic.test/search": {status: 200, body: `{"results":[{"id":"one","title":"one","score":0.9}]}`},
		}},
		EvalQuality: fakeEvalQuality{evidence: routing.EvalQualityEvidence{}},
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find records", Explain: true})
	require.NoError(t, err)
	require.Empty(t, resp.GetCorporaSearched())
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "no suite")
}

type observedQuality struct {
	ids   []string
	calls int
	err   error
}

func (q *observedQuality) ProviderEvals(ctx context.Context, ids []string) (map[string]routing.EvalQualityEvidence, error) {
	q.calls++
	q.ids = append(q.ids, ids...)
	out, _ := fakeEvalQuality{evidence: routing.EvalQualityEvidence{SuitePresent: true, LiveReviewedPositive: true, RecentPassingRun: true}}.ProviderEvals(ctx, ids)
	return out, q.err
}

func TestExactOwnerOnlyReadsMatchingQualityEvidence(t *testing.T) {
	q := &observedQuality{}
	r := routing.NewRouter(routing.Deps{Lister: threeProviderLister(), EvalQuality: q, Resolver: threeProviderResolver(), Doer: threeProviderDoer()})
	req := &routingv1.QueryRequest{Query: "Who owns cli-health?"}
	resp, err := r.Query(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, []string{"cli-health.commands"}, q.ids)
	require.Equal(t, []string{"search-hub.registry"}, resp.CorporaSearched)
	q.err = context.DeadlineExceeded
	resp, err = r.Query(t.Context(), req)
	require.NoError(t, err)
	require.Empty(t, resp.CorporaSearched)
	require.Equal(t, 2, q.calls, "unavailable exact owner must not trigger a fleet search")
	require.Empty(t, resp.Groups)
	require.Len(t, resp.QueryParts, 1)
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_NOT_ROUTED, resp.QueryParts[0].Status)
	require.Equal(t, "registry_owner_unavailable", resp.QueryParts[0].Reason)
	require.True(t, resp.GetDegraded())
}

func TestQualitySnapshotScopeAndFailure(t *testing.T) {
	q := &observedQuality{err: context.DeadlineExceeded}
	l := threeProviderLister()
	l.providers[2].Lifecycle = registryv1.Lifecycle_LIFECYCLE_EXPERIMENTAL
	r := routing.NewRouter(routing.Deps{Lister: l, EvalQuality: q, Resolver: threeProviderResolver(), Doer: threeProviderDoer()})
	status, err := r.Status(t.Context())
	require.NoError(t, err)
	require.Len(t, status.Providers, 3)
	require.Equal(t, 1, q.calls)
	require.Len(t, q.ids, 3)
	for _, h := range status.Providers {
		require.False(t, h.AutomaticEligible)
		require.Contains(t, h.AutomaticExclusionReason, "quality evidence unavailable")
	}
	q.ids = nil
	_, err = r.ProviderStatus(t.Context(), "cli-health.commands")
	require.NoError(t, err)
	require.Equal(t, []string{"cli-health.commands"}, q.ids)
	q.ids = nil
	_, err = r.Query(t.Context(), &routingv1.QueryRequest{Query: "find recent commands"})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{l.providers[0].ProviderId, l.providers[1].ProviderId}, q.ids)
	require.Equal(t, 3, q.calls)
}
