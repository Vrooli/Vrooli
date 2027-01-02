package routing_test

import (
	"context"
	"errors"
	"fmt"
	aisearch "github.com/vrooli/ai-go/search"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"

	internalregistry "search-hub/internal/registry"
	"search-hub/internal/routing"
)

// --- test seams -------------------------------------------------------------

// fakeLister returns a fixed provider set, recording the filter it was asked
// for so tests can assert the router lists only ACTIVE leaves.
type fakeLister struct {
	providers  []*registryv1.ProviderDescriptor
	err        error
	mu         sync.Mutex
	lastFilter internalregistry.ListFilter
}

func (f *fakeLister) lastListFilter() internalregistry.ListFilter {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastFilter
}

func (f *fakeLister) List(_ context.Context, filter internalregistry.ListFilter) ([]*registryv1.ProviderDescriptor, error) {
	f.mu.Lock()
	f.lastFilter = filter
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	// Echo the ACTIVE-only contract the router relies on (real store filters in
	// SQL; the fake mirrors it so selection tests stay honest).
	if filter.State == int32(registryv1.ProviderState_PROVIDER_STATE_ACTIVE) {
		out := make([]*registryv1.ProviderDescriptor, 0, len(f.providers))
		for _, p := range f.providers {
			if p.GetState() == registryv1.ProviderState_PROVIDER_STATE_ACTIVE &&
				(strings.TrimSpace(filter.ProviderID) == "" || p.GetProviderId() == filter.ProviderID) {
				out = append(out, p)
			}
		}
		return out, nil
	}
	return f.providers, nil
}

// staticResolver maps scenario_id → base URL (or an error to simulate a
// stopped/unreachable scenario).
type staticResolver struct {
	urls map[string]string
	errs map[string]error
}

type orderedDescriptionIndex struct {
	order []string
	seen  int
	query routing.ProviderDescriptionQuery
}

type testDescriptionIdentityResolver struct {
	verified routing.VerifiedProviderSemanticContext
}

func (r testDescriptionIdentityResolver) ResolveProviderSemanticContext(context.Context) (routing.VerifiedProviderSemanticContext, error) {
	return r.verified, nil
}

func (i *orderedDescriptionIndex) Shortlist(_ context.Context, request routing.ProviderDescriptionQuery, profiles []routing.ProviderProfile) ([]routing.ProviderProfile, routing.DescriptionIndexResult) {
	i.seen = len(profiles)
	i.query = request
	byID := make(map[string]routing.ProviderProfile, len(profiles))
	for _, profile := range profiles {
		byID[profile.ProviderID] = profile
	}
	result := make([]routing.ProviderProfile, 0, len(profiles))
	for _, id := range i.order {
		if profile, ok := byID[id]; ok {
			result = append(result, profile)
		}
	}
	if request.Limit > 0 && len(result) > request.Limit {
		result = result[:request.Limit]
	}
	return result, routing.DescriptionIndexResult{Available: true, Total: len(profiles), Returned: len(result)}
}

func (s staticResolver) ResolveScenarioURL(_ context.Context, scenarioID string) (string, error) {
	if err, ok := s.errs[scenarioID]; ok {
		return "", err
	}
	if u, ok := s.urls[scenarioID]; ok {
		return u, nil
	}
	return "", errors.New("scenario not running")
}

// routeDoer answers by full request URL, so it is robust to the router's
// concurrent fan-out (unlike an ordered fake). A canned entry carries either a
// status+body or a transport error.
type routeDoer struct {
	byURL map[string]cannedResponse
}

type supplementalBudgetDoer struct{}

func (supplementalBudgetDoer) Do(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(string(body), " and then ") {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"results":[{"name":"candidate","description":"candidate result","score":0.9}]}`)),
		Header:     make(http.Header),
	}, nil
}

type singleReserveBudgetDoer struct{}

func (singleReserveBudgetDoer) Do(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	if req.URL.Host == "ui-backup.test" {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"results":[]}`)),
		Header:     make(http.Header),
	}, nil
}

type fairSupplementalBudgetDoer struct{}

func (fairSupplementalBudgetDoer) Do(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(body), "design a surface") && !strings.Contains(string(body), " and then ") {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"results":[{"name":"Command guide","description":"run the command","score":0.9,"displayName":"Surface","filePath":"surface.tsx","kind":"surface"}]}`)),
		Header:     make(http.Header),
	}, nil
}

type recordingRouteDoer struct {
	mu       sync.Mutex
	delegate routeDoer
	bodies   map[string][]string
}

func (d *recordingRouteDoer) Do(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	raw, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	d.bodies[req.URL.String()] = append(d.bodies[req.URL.String()], string(raw))
	d.mu.Unlock()
	return d.delegate.Do(req)
}

func (d *recordingRouteDoer) requestBodies(url string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.bodies[url]...)
}

type coalescingDoer struct {
	mu      sync.Mutex
	calls   int
	started chan struct{}
	release chan struct{}
}

func (doer *coalescingDoer) Do(req *http.Request) (*http.Response, error) {
	doer.mu.Lock()
	doer.calls++
	if doer.calls == 1 {
		close(doer.started)
	}
	doer.mu.Unlock()
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-doer.release:
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"results":[{"name":"shared","score":0.9}]}`))}, nil
	}
}

type cannedResponse struct {
	status int
	body   string
	err    error
}

func (d routeDoer) Do(req *http.Request) (*http.Response, error) {
	key := req.URL.String()
	c, ok := d.byURL[key]
	if !ok {
		return nil, errors.New("routeDoer: no canned response for " + key)
	}
	if c.err != nil {
		return nil, c.err
	}
	return &http.Response{
		StatusCode: c.status,
		Body:       io.NopCloser(strings.NewReader(c.body)),
		Header:     make(http.Header),
	}, nil
}

type deadlineDoer struct {
	slowURL string
}

type recordingBodyDoer struct {
	body     string
	request  string
	response string
}

type cancellationDoer struct {
	started   chan struct{}
	cancelled chan struct{}
}

func (d *cancellationDoer) Do(req *http.Request) (*http.Response, error) {
	close(d.started)
	<-req.Context().Done()
	close(d.cancelled)
	return nil, req.Context().Err()
}

func (d *recordingBodyDoer) Do(req *http.Request) (*http.Response, error) {
	raw, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	d.body = string(raw)
	d.request = req.URL.String()
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(d.response)), Header: make(http.Header)}, nil
}

func (d deadlineDoer) Do(req *http.Request) (*http.Response, error) {
	if req.URL.String() == d.slowURL {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"results":[{"name":"scenario restart","description":"Restart","score":0.9}]}`)),
		Header:     make(http.Header),
	}, nil
}

// --- descriptor fixtures ----------------------------------------------------

func cliHealthCommands() *registryv1.ProviderDescriptor {
	return &registryv1.ProviderDescriptor{
		ProviderId:    "cli-health.commands",
		ProviderGroup: "cli-health",
		Bucket:        registryv1.Bucket_BUCKET_DO,
		Type:          "command",
		Description:   "CLI commands.",
		State:         registryv1.ProviderState_PROVIDER_STATE_ACTIVE,
		Endpoint: httpJSON("cli-health", "/vrooli.cli_health.v1.search.SearchService/Search",
			`{"query":"{{query}}","limit":{{limit}},"mode":"MODE_AI"}`),
		ResultMapping: &registryv1.ResultMapping{
			ResultsPath: "results", IdField: "name", TitleField: "name", ScoreField: "score",
			SnippetField: "description", PathField: "name",
			ScoreScale: registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1,
		},
	}
}

func swarmRecords() *registryv1.ProviderDescriptor {
	return &registryv1.ProviderDescriptor{
		ProviderId:    "swarm-manager.records",
		ProviderGroup: "swarm-manager",
		Bucket:        registryv1.Bucket_BUCKET_KNOW,
		Type:          "record",
		Description:   "Records.",
		State:         registryv1.ProviderState_PROVIDER_STATE_ACTIVE,
		Endpoint: httpJSON("swarm-manager", "/api/v1/search/ai",
			`{"query":"{{query}}","entity":"record","limit":{{limit}}}`),
		ResultMapping: &registryv1.ResultMapping{
			ResultsPath: "results", IdField: "id", TitleField: "payload.record_id", ScoreField: "score",
			SnippetField: "payload.scenario", PathField: "payload.record_id",
			ScoreScale: registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1,
		},
	}
}

// uiSurfacesFiltered is a synthetic multi-leaf descriptor used to exercise the
// filter_field/filter_value path end-to-end through the live fan-out.
func uiSurfacesFiltered() *registryv1.ProviderDescriptor {
	return &registryv1.ProviderDescriptor{
		ProviderId:    "ui-health.surfaces",
		ProviderGroup: "ui-health",
		Bucket:        registryv1.Bucket_BUCKET_REUSE,
		Type:          "component",
		Description:   "Surfaces.",
		State:         registryv1.ProviderState_PROVIDER_STATE_ACTIVE,
		Endpoint:      httpJSON("ui-health", "/vrooli.ui_health.v1.search.SearchService/Search", `{"query":"{{query}}","limit":{{limit}}}`),
		ResultMapping: &registryv1.ResultMapping{
			ResultsPath: "results", IdField: "filePath", TitleField: "displayName", ScoreField: "score",
			SnippetField: "description", PathField: "filePath",
			FilterField: "kind", FilterValue: "surface",
			ScoreScale: registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1,
		},
	}
}

func httpJSON(scenario, path, body string) *registryv1.Endpoint {
	return &registryv1.Endpoint{Kind: &registryv1.Endpoint_HttpJson{HttpJson: &registryv1.HttpJsonEndpoint{
		ScenarioId:   scenario,
		Path:         path,
		Method:       registryv1.HttpMethod_HTTP_METHOD_POST,
		BodyTemplate: body,
		Headers:      map[string]string{"Content-Type": "application/json"},
	}}}
}

// --- tests ------------------------------------------------------------------

func TestQueryRejectsEmptyText(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: &fakeLister{}, Resolver: staticResolver{}, Doer: routeDoer{},
	})
	_, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "   ", All: true})
	require.ErrorAs(t, err, &routing.ErrInvalidQuery{})
}

// TestConversationProviderContractPropagatesScopeLimitAndNativeEvidence [REQ:REQ-P1-010]
func TestConversationProviderContractPropagatesScopeLimitAndNativeEvidence(t *testing.T) {
	provider := &registryv1.ProviderDescriptor{
		ProviderId: "agent-manager.runs", ProviderGroup: "agent-manager", Type: "run",
		State: registryv1.ProviderState_PROVIDER_STATE_ACTIVE, Scope: registryv1.Scope_SCOPE_PROJECT,
		Endpoint: httpJSON("agent-manager", "/agent_manager.v1.ConversationSearchService/SearchConversations", `{"query":"{{query}}","pageSize":{{limit}},"filters":{"projectScopes":["{{scope_value}}"]}}`),
		ResultMapping: &registryv1.ResultMapping{
			ResultsPath: "hits", IdField: "stableHitId", TitleField: "run.label", SnippetField: "snippet",
			ScoreField: "rankEvidence.0.score", PathField: "deepLink", WeakField: "weak",
			MetadataFields:    map[string]string{"run_id": "runId", "event_id": "eventId", "provenance": "provenance"},
			RankEvidenceField: "rankEvidence", CoverageField: "coverage", DegradationsField: "degradations", NextCursorField: "nextPageCursor",
		},
	}
	doer := &recordingBodyDoer{response: `{"hits":[{"stableHitId":"hit-1","runId":"run-1","eventId":"event-1","run":{"label":"Corrected analysis"},"snippet":"adaptive phase scheduling","provenance":{"projectScope":"path:/workspace/project"},"rankEvidence":[{"leg":"CONVERSATION_SEARCH_LEG_LEXICAL","rank":1,"score":0.8,"explanation":"exact phrase"}],"deepLink":"/runs/run-1?event=event-1"},{"stableHitId":"hit-2","run":{"label":"Second"},"rankEvidence":[{"score":0.7}]}],"nextPageCursor":"cursor-2","coverage":{"catalogDocuments":"2","lexicalDocuments":"2","semanticDocuments":"1"},"degradations":[{"reason":"CONVERSATION_SEARCH_DEGRADATION_REASON_SEMANTIC_UNAVAILABLE","detail":"lexical fallback active","retryable":true}]}`}
	router := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{provider}},
		Resolver: staticResolver{urls: map[string]string{"agent-manager": "http://agent-manager.test"}},
		Doer:     doer, QueryTimeout: time.Second, PerProviderTimeout: time.Second,
	})

	response, err := router.Query(context.Background(), &routingv1.QueryRequest{Query: "corrected analysis", Types: []string{"run"}, Limit: 1, Scope: "path:/workspace/project"})
	require.NoError(t, err)
	require.Equal(t, "http://agent-manager.test/agent_manager.v1.ConversationSearchService/SearchConversations", doer.request)
	require.JSONEq(t, `{"query":"corrected analysis","pageSize":1,"filters":{"projectScopes":["/workspace/project"]}}`, doer.body)
	require.Len(t, response.GetGroups(), 1)
	group := response.GetGroups()[0]
	require.Equal(t, int32(1), group.GetCount(), "Search Hub enforces the requested per-provider limit")
	require.Equal(t, "cursor-2", group.GetNextCursor())
	require.True(t, group.GetDegraded())
	require.Equal(t, uint64(2), group.GetCoverage().GetCatalogDocuments())
	require.Len(t, group.GetDegradations(), 1)
	hit := group.GetHits()[0]
	require.Equal(t, "hit-1", hit.GetId())
	require.Equal(t, "run", hit.GetType())

	recordResponse, err := router.Query(context.Background(), &routingv1.QueryRequest{Query: "corrected analysis", Types: []string{"record"}, Limit: 1, Scope: "path:/workspace/project"})
	require.NoError(t, err)
	require.Len(t, recordResponse.GetGroups(), 1)
	require.Equal(t, "agent-manager.runs", recordResponse.GetGroups()[0].GetProviderId())
	require.Equal(t, "run", recordResponse.GetGroups()[0].GetHits()[0].GetType(), "record is a selector alias; the entity remains a run")
	require.Equal(t, "Corrected analysis", hit.GetTitle())
	require.Equal(t, "/runs/run-1?event=event-1", hit.GetPath())
	require.InDelta(t, 0.8, hit.GetScore(), 1e-9)
	require.Equal(t, "run-1", hit.GetMetadata().GetFields()["run_id"].GetStringValue())
	require.Equal(t, "path:/workspace/project", hit.GetMetadata().GetFields()["provenance"].GetStructValue().GetFields()["projectScope"].GetStringValue())
	require.Equal(t, "exact phrase", hit.GetRankEvidence()[0].GetExplanation())
}

func TestStrategyOverrideIsEvaluationOnlyAndRetiredLLMIsNotSilentlyExecuted(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: &fakeLister{}, Resolver: staticResolver{}, Doer: routeDoer{},
		StrategyCatalog: []routing.RetrievalStrategy{
			{Name: "lexical-fallback", Stages: []routing.RetrievalStage{{Kind: routing.StageLexical}}},
			{Name: "llm-classifier", Stages: []routing.RetrievalStage{{Kind: routing.StageLLM}}},
		},
	})
	for _, name := range []string{"unknown", "llm-classifier"} {
		_, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find a command", StrategyName: name, All: true})
		require.ErrorContains(t, err, "restricted to federated evaluation")
	}
	_, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find a command", StrategyName: "lexical-fallback"})
	require.ErrorContains(t, err, "restricted to federated evaluation")
	_, err = r.Query(routing.WithRoutingEvaluation(context.Background()), &routingv1.QueryRequest{Query: "find a command", StrategyName: "llm-classifier"})
	require.ErrorContains(t, err, "retired")
}

func TestPublicQueryIgnoresProviderSweepOverrides(t *testing.T) {
	r := routing.NewRouter(routing.Deps{Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer()})
	req := &routingv1.QueryRequest{Query: "restart a CLI command", Explain: true}
	baseline, err := r.Query(context.Background(), req)
	require.NoError(t, err)
	fusion := "dbsf"
	req.Overrides = &routingv1.SearchOverrides{HybridFusion: &fusion}
	req.ControlToken = "example"
	resp, err := r.Query(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, baseline.GetCorporaSearched(), resp.GetCorporaSearched())
	require.Equal(t, baseline.GetRoutingExplanation(), resp.GetRoutingExplanation())
	require.Equal(t, baseline.GetGroups()[0].GetHits()[0].GetId(), resp.GetGroups()[0].GetHits()[0].GetId())
}

func TestQueryAutomaticallyUsesModelFreeRouting(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(),
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "restart a CLI command", Explain: true})
	require.NoError(t, err)
	require.Len(t, resp.GetGroups(), 1)
	require.Equal(t, []string{"cli-health.commands"}, resp.GetCorporaSearched())
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "no LLM classifier")
}

func TestPublicQueryPreservesOriginalAndSearchesBothCompoundIntents(t *testing.T) {
	doer := &recordingRouteDoer{delegate: threeProviderDoer(), bodies: make(map[string][]string)}
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: doer,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{
		Query: "find a scenario and then run its tests", All: true, Explain: true,
	})
	require.NoError(t, err)
	require.Len(t, resp.GetGroups(), 3, "supplemental retrieval keeps one group per original provider")
	explanation := strings.Join(resp.GetRoutingExplanation(), "\n")
	require.Contains(t, explanation, "supplemental local retrieval: find a scenario")
	require.Contains(t, explanation, "supplemental local retrieval: run its tests")
	for providerURL := range doer.delegate.byURL {
		bodies := doer.requestBodies(providerURL)
		require.Len(t, bodies, 3)
		require.Contains(t, bodies[0], `"query":"find a scenario and then run its tests"`)
		require.Contains(t, bodies[1], `"query":"find a scenario"`)
		require.Contains(t, bodies[2], `"query":"run its tests"`)
	}
	require.Len(t, resp.GetQueryParts(), 2)
	for index, part := range resp.GetQueryParts() {
		require.Equal(t, fmt.Sprintf("part-%d", index+1), part.GetPartId())
		require.Equal(t, routingv1.QueryPartEvidence_SOURCE_DERIVED_SEGMENT, part.GetSource())
		require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, part.GetStatus())
		require.NotEmpty(t, part.GetSearchedProviderIds())
		require.NotEmpty(t, part.GetEvidence())
		for _, ref := range part.GetEvidence() {
			require.Equal(t, []routingv1.SearchHitReference_RetrievalSource{
				routingv1.SearchHitReference_RETRIEVAL_SOURCE_USER_QUERY,
				routingv1.SearchHitReference_RETRIEVAL_SOURCE_DERIVED_SEGMENT,
			}, ref.GetRetrievalSources())
			require.NotNil(t, ref.GroupIndex)
			require.NotNil(t, ref.HitIndex)
		}
	}
}

func TestExplicitTypeScopeDoesNotWidenAcrossCompoundParts(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(),
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{
		Query: "design a surface and then run the command",
		Types: []string{"command"},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"cli-health.commands"}, resp.GetCorporaSearched())
	require.Len(t, resp.GetQueryParts(), 2)
	for _, part := range resp.GetQueryParts() {
		require.Equal(t, []string{"cli-health.commands"}, part.GetSearchedProviderIds())
	}
}

func TestExplicitCompoundPartsRetainDegradationWhenAnotherSelectedOwnerFails(t *testing.T) {
	ui := uiSurfacesFiltered()
	ui.Type = "surface"
	ui.Description = "design surfaces"
	command := cliHealthCommands()
	command.Description = "run commands"
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{ui, command}},
		Resolver: staticResolver{urls: map[string]string{"ui-health": "http://ui-health.test", "cli-health": "http://cli-health.test"}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search":   {err: errors.New("connection refused")},
			"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[{"name":"Command result","description":"selected command result","score":0.9}]}`},
		}},
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{
		Query: "design a surface and then run the command",
		Types: []string{"surface", "command"},
	})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"cli-health.commands", "ui-health.surfaces"}, resp.GetCorporaSearched())
	require.Len(t, resp.GetQueryParts(), 2)
	for _, part := range resp.GetQueryParts() {
		require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, part.GetStatus())
		require.ElementsMatch(t, []string{"cli-health.commands", "ui-health.surfaces"}, part.GetSearchedProviderIds())
		require.True(t, part.GetDegraded(), "a failed selected owner is incomplete coverage for each explicitly selected part")
		require.True(t, part.GetPartial(), "the healthy selected owner returned evidence for this part")
		require.Equal(t, "selected_provider_degraded_on_primary_query", part.GetReason())
		require.NotEmpty(t, part.GetEvidence())
		for _, evidence := range part.GetEvidence() {
			require.Equal(t, "cli-health.commands", evidence.GetProviderId())
		}
	}
	require.False(t, resp.GetPartial(), "response partial remains reserved for caller deadline expiration")
}

func TestAutomaticCompoundQuerySearchesEachNeedAtItsOwnOwner(t *testing.T) {
	ui := uiSurfacesFiltered()
	ui.Type = "surface"
	ui.Description = "design user interfaces"
	command := cliHealthCommands()
	command.Description = "run command tests"
	strategy := routing.RetrievalStrategy{
		Name:   "lexical-single-owner",
		Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{command, ui}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test", "ui-health": "http://ui-health.test"}},
		Doer:     threeProviderDoer(), Strategy: &strategy,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "design a surface and then run the command"})
	require.NoError(t, err)
	require.Equal(t, []string{"cli-health.commands", "ui-health.surfaces"}, resp.GetCorporaSearched())
	require.Len(t, resp.GetQueryParts(), 2)
	require.Equal(t, []string{"ui-health.surfaces"}, resp.GetQueryParts()[0].GetSearchedProviderIds())
	require.Equal(t, []string{"cli-health.commands"}, resp.GetQueryParts()[1].GetSearchedProviderIds())
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, resp.GetQueryParts()[0].GetStatus())
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, resp.GetQueryParts()[1].GetStatus())
	require.Equal(t, "s.tsx", resp.GetQueryParts()[0].GetEvidence()[0].GetPath())
	require.Equal(t, "scenario restart", resp.GetQueryParts()[1].GetEvidence()[0].GetHitId())
}

func TestAutomaticThreePartCompoundKeepsEachNeedAtItsOwnOwner(t *testing.T) {
	ui := uiSurfacesFiltered()
	ui.Description = "design user interfaces and surfaces"
	command := cliHealthCommands()
	command.Description = "run command tests"
	records := swarmRecords()
	records.Description = "find project records"
	strategy := routing.RetrievalStrategy{
		Name:   "lexical-three-part",
		Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
	}
	doer := &recordingRouteDoer{
		delegate: threeProviderDoer(),
		bodies:   make(map[string][]string),
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{command, ui, records}},
		Resolver: threeProviderResolver(),
		Doer:     doer,
		Strategy: &strategy,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{
		Query: "design a surface and then run the command and then find project records",
	})
	require.NoError(t, err)
	require.Len(t, resp.GetQueryParts(), 3)
	require.Equal(t, []string{"ui-health.surfaces"}, resp.GetQueryParts()[0].GetSearchedProviderIds())
	require.Equal(t, []string{"cli-health.commands"}, resp.GetQueryParts()[1].GetSearchedProviderIds())
	require.Equal(t, []string{"swarm-manager.records"}, resp.GetQueryParts()[2].GetSearchedProviderIds())
	for _, part := range resp.GetQueryParts() {
		require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, part.GetStatus())
		require.NotEmpty(t, part.GetEvidence())
	}
	for providerURL, expectedQuery := range map[string]string{
		"http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search":   "design a surface",
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": "run the command",
		"http://swarm-manager.test/api/v1/search/ai":                              "find project records",
	} {
		bodies := doer.requestBodies(providerURL)
		require.Len(t, bodies, 1, "supplemental-only owners should receive only their derived need")
		require.Contains(t, bodies[0], expectedQuery)
		require.NotContains(t, bodies[0], "design a surface and then run the command")
	}
}

func TestAutomaticCompoundQueryKeepsHealthyOwnerWhenPeerTimesOut(t *testing.T) {
	ui := uiSurfacesFiltered()
	ui.Type = "surface"
	ui.Description = "design a surface"
	command := cliHealthCommands()
	command.Description = "run the command"
	strategy := routing.RetrievalStrategy{
		Name:   "lexical-single-owner",
		Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{command, ui}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test", "ui-health": "http://ui-health.test"}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search":   {status: 200, body: `{"results":[{"displayName":"Button surface","filePath":"s.tsx","kind":"surface","score":0.9}]}`},
			"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {err: context.DeadlineExceeded},
		}},
		Strategy: &strategy,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "design a surface and then run the command"})
	require.NoError(t, err)
	require.Equal(t, []string{"cli-health.commands", "ui-health.surfaces"}, resp.GetCorporaSearched())
	require.Len(t, resp.GetQueryParts(), 2)
	uiPart, commandPart := resp.GetQueryParts()[0], resp.GetQueryParts()[1]
	require.Equal(t, []string{"ui-health.surfaces"}, uiPart.GetSearchedProviderIds())
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, uiPart.GetStatus())
	require.Len(t, uiPart.GetEvidence(), 1)
	require.Equal(t, "s.tsx", uiPart.GetEvidence()[0].GetPath())
	require.Equal(t, []string{"cli-health.commands"}, commandPart.GetSearchedProviderIds())
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_PROVIDER_DEGRADED, commandPart.GetStatus())
	require.True(t, commandPart.GetDegraded())
	require.Empty(t, commandPart.GetEvidence())
}

func TestAutomaticCompoundUsesOneEligibleReserveAfterPrimaryOwnerFailure(t *testing.T) {
	ui := uiSurfacesFiltered()
	ui.Type = "surface"
	ui.Description = "design a mobile interface for a fitness tracker"
	reserve := cliHealthCommands()
	reserve.ProviderId = "ui-backup.pages"
	reserve.ProviderGroup = "ui-backup"
	reserve.Type = "page"
	reserve.Description = "design mobile interface"
	reserve.Endpoint = httpJSON("ui-backup", "/search", `{"query":"{{query}}","limit":{{limit}}}`)
	records := swarmRecords()
	records.Description = "find project records"
	strategy := routing.RetrievalStrategy{
		Name:   "lexical-primary-with-reserve",
		Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
	}
	recorder := &telemetryCapture{}
	r := routing.NewRouter(routing.Deps{
		Lister: &fakeLister{providers: []*registryv1.ProviderDescriptor{ui, reserve, records}},
		Resolver: staticResolver{urls: map[string]string{
			"ui-health": "http://ui-health.test", "ui-backup": "http://ui-backup.test", "swarm-manager": "http://swarm-manager.test",
		}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search": {err: errors.New("connection refused")},
			"http://ui-backup.test/search":                                          {status: 200, body: `{"results":[{"name":"Fitness interface guide","description":"Mobile tracker surface","score":0.9}]}`},
			"http://swarm-manager.test/api/v1/search/ai":                            {status: 200, body: `{"results":[{"id":"record-1","payload":{"record_id":"fitness-record","scenario":"project record"},"score":0.8}]}`},
		}},
		Strategy: &strategy,
		Recorder: recorder,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "design a mobile interface for a fitness tracker and then find project records"})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"swarm-manager.records", "ui-backup.pages", "ui-health.surfaces"}, resp.GetCorporaSearched())
	require.Len(t, resp.GetQueryParts(), 2)
	designPart, recordsPart := resp.GetQueryParts()[0], resp.GetQueryParts()[1]
	require.ElementsMatch(t, []string{"ui-health.surfaces", "ui-backup.pages"}, designPart.GetSearchedProviderIds())
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, designPart.GetStatus())
	require.True(t, designPart.GetDegraded())
	require.True(t, designPart.GetPartial())
	require.Equal(t, "supplemental_provider_fallback", designPart.GetReason())
	require.Len(t, designPart.GetEvidence(), 1)
	require.Equal(t, "ui-backup.pages", designPart.GetEvidence()[0].GetProviderId())
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, recordsPart.GetStatus())
	require.False(t, recordsPart.GetDegraded())
	require.False(t, recordsPart.GetPartial())
	require.Len(t, recordsPart.GetEvidence(), 1)
	require.Equal(t, 3, recorder.sample.SelectedProviderCount)
	require.Equal(t, 1, recorder.sample.SelectedLeafCount)
	require.Equal(t, 2, recorder.sample.WidenedLeafCount, "derived owner and used reserve both count as bounded widening")
}

func TestAutomaticCompoundPrimaryFailureWithHealthyEmptyReserveStaysDegradedWithoutPartialEvidence(t *testing.T) {
	ui := uiSurfacesFiltered()
	ui.Type = "surface"
	ui.Description = "design a mobile interface for a fitness tracker"
	reserve := cliHealthCommands()
	reserve.ProviderId = "ui-backup.pages"
	reserve.ProviderGroup = "ui-backup"
	reserve.Type = "page"
	reserve.Description = "design mobile interface"
	reserve.Endpoint = httpJSON("ui-backup", "/search", `{"query":"{{query}}","limit":{{limit}}}`)
	command := cliHealthCommands()
	command.Description = "run command tests"
	strategy := routing.RetrievalStrategy{
		Name:   "lexical-primary-with-empty-reserve",
		Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
	}
	r := routing.NewRouter(routing.Deps{
		Lister: &fakeLister{providers: []*registryv1.ProviderDescriptor{ui, reserve, command}},
		Resolver: staticResolver{urls: map[string]string{
			"ui-health": "http://ui-health.test", "ui-backup": "http://ui-backup.test", "cli-health": "http://cli-health.test",
		}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search":   {err: errors.New("connection refused")},
			"http://ui-backup.test/search":                                            {status: 200, body: `{"results":[]}`},
			"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[{"name":"Command guide","description":"run command tests","score":0.9}]}`},
		}},
		Strategy: &strategy,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "design a mobile interface for a fitness tracker and then run command tests"})
	require.NoError(t, err)
	require.Len(t, resp.GetQueryParts(), 2)
	designPart := resp.GetQueryParts()[0]
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_PROVIDER_DEGRADED, designPart.GetStatus())
	require.ElementsMatch(t, []string{"ui-health.surfaces", "ui-backup.pages"}, designPart.GetSearchedProviderIds())
	require.True(t, designPart.GetDegraded())
	require.False(t, designPart.GetPartial())
	require.Equal(t, "supplemental_provider_fallback_no_evidence", designPart.GetReason())
	require.Empty(t, designPart.GetEvidence())
	commandPart := resp.GetQueryParts()[1]
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, commandPart.GetStatus())
	require.False(t, commandPart.GetDegraded(), "the failed design owner must not taint its healthy peer")
}

func TestAutomaticCompoundHealthyEmptyOwnersStaySearchedEmpty(t *testing.T) {
	ui := uiSurfacesFiltered()
	ui.Type = "surface"
	ui.Description = "design a surface"
	command := cliHealthCommands()
	command.Description = "run a command"
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{ui, command}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test", "ui-health": "http://ui-health.test"}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search":   {status: 200, body: `{"results":[]}`},
			"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[]}`},
		}},
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "design a surface and then run a command"})
	require.NoError(t, err)
	require.Len(t, resp.GetQueryParts(), 2)
	for _, part := range resp.GetQueryParts() {
		require.Equal(t, routingv1.QueryPartEvidence_STATUS_SEARCHED_EMPTY, part.GetStatus())
		require.False(t, part.GetDegraded())
		require.False(t, part.GetPartial())
	}
}

func TestAutomaticCompoundSupplementalBudgetExhaustionIsTopLevelDegradedWithoutQueryDeadlinePartial(t *testing.T) {
	ui := uiSurfacesFiltered()
	ui.Type = "surface"
	ui.Description = "design a surface"
	command := cliHealthCommands()
	command.Description = "run the command"
	strategy := routing.RetrievalStrategy{
		Name:   "lexical-supplemental-budget",
		Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{ui, command}},
		Resolver: staticResolver{urls: map[string]string{"ui-health": "http://ui-health.test", "cli-health": "http://cli-health.test"}},
		Doer:     supplementalBudgetDoer{}, Strategy: &strategy,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "design a surface and then run the command"})
	require.NoError(t, err)
	require.Len(t, resp.GetQueryParts(), 2)
	require.True(t, resp.GetDegraded())
	require.False(t, resp.GetPartial(), "the top-level partial flag is reserved for expiration of the caller query deadline")
	var reasons []string
	for _, degradation := range resp.GetDegradations() {
		reasons = append(reasons, degradation.GetReason())
	}
	require.Contains(t, reasons, "supplemental_query_budget_exhausted")
	require.NotContains(t, reasons, "query_deadline_partial", "the caller query deadline did not expire")
	var exhaustedPart bool
	for _, part := range resp.GetQueryParts() {
		if part.GetReason() == "supplemental_query_budget_exhausted" {
			exhaustedPart = true
		}
	}
	require.True(t, exhaustedPart, "the unqueried derived part must identify its local budget outcome")
}

func TestAutomaticCompoundFairPartBudgetsKeepLaterOwnerEvidence(t *testing.T) {
	ui := uiSurfacesFiltered()
	ui.Type = "surface"
	ui.Description = "design a surface"
	command := cliHealthCommands()
	command.Description = "run the command"
	strategy := routing.RetrievalStrategy{
		Name:   "lexical-fair-part-budget",
		Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{ui, command}},
		Resolver: staticResolver{urls: map[string]string{"ui-health": "http://ui-health.test", "cli-health": "http://cli-health.test"}},
		Doer:     fairSupplementalBudgetDoer{}, Strategy: &strategy,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "design a surface and then run the command"})
	require.NoError(t, err)
	require.Len(t, resp.GetQueryParts(), 2)
	require.True(t, resp.GetDegraded())
	require.False(t, resp.GetPartial(), "part-local budget exhaustion is not caller query-deadline expiration")
	require.Equal(t, "supplemental_part_budget_exhausted", resp.GetQueryParts()[0].GetReason())
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, resp.GetQueryParts()[1].GetStatus(), "the later part should retain its budget share")
	require.False(t, resp.GetQueryParts()[1].GetDegraded())
	require.NotEmpty(t, resp.GetQueryParts()[1].GetEvidence())
	var reasons []string
	for _, degradation := range resp.GetDegradations() {
		reasons = append(reasons, degradation.GetReason())
	}
	require.Contains(t, reasons, "supplemental_part_budget_exhausted")
	require.NotContains(t, reasons, "supplemental_query_budget_exhausted")
}

func TestAutomaticSingleQueryUsesOneEligibleReserveAfterPrimaryFailure(t *testing.T) {
	primary := uiSurfacesFiltered()
	primary.Type = "surface"
	primary.Description = "design mobile surface for a fitness tracker"
	reserve := cliHealthCommands()
	reserve.ProviderId = "ui-backup.pages"
	reserve.ProviderGroup = "ui-backup"
	reserve.Type = "page"
	reserve.Description = "design mobile surface"
	reserve.Endpoint = httpJSON("ui-backup", "/search", `{"query":"{{query}}","limit":{{limit}}}`)
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{primary, reserve}},
		Resolver: staticResolver{urls: map[string]string{"ui-health": "http://ui-health.test", "ui-backup": "http://ui-backup.test"}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search": {err: errors.New("connection refused")},
			"http://ui-backup.test/search":                                          {status: 200, body: `{"results":[{"name":"Fitness interface guide","description":"Mobile tracker surface","score":0.9}]}`},
		}},
		Strategy: &routing.RetrievalStrategy{
			Name:   "single-query-reserve",
			Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
		},
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "design a mobile surface for a fitness tracker"})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"ui-health.surfaces", "ui-backup.pages"}, resp.GetCorporaSearched())
	require.Len(t, resp.GetQueryParts(), 1)
	part := resp.GetQueryParts()[0]
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, part.GetStatus())
	require.ElementsMatch(t, []string{"ui-health.surfaces", "ui-backup.pages"}, part.GetSearchedProviderIds())
	require.True(t, part.GetDegraded())
	require.True(t, part.GetPartial())
	require.Equal(t, "automatic_provider_fallback", part.GetReason())
	require.Len(t, part.GetEvidence(), 1)
	require.Equal(t, "ui-backup.pages", part.GetEvidence()[0].GetProviderId())
}

func TestAutomaticSingleQueryPrimaryFailureWithEmptyReserveRemainsDegraded(t *testing.T) {
	primary := uiSurfacesFiltered()
	primary.Type = "surface"
	primary.Description = "design mobile surface for a fitness tracker"
	reserve := cliHealthCommands()
	reserve.ProviderId = "ui-backup.pages"
	reserve.ProviderGroup = "ui-backup"
	reserve.Type = "page"
	reserve.Description = "design mobile surface"
	reserve.Endpoint = httpJSON("ui-backup", "/search", `{"query":"{{query}}","limit":{{limit}}}`)
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{primary, reserve}},
		Resolver: staticResolver{urls: map[string]string{"ui-health": "http://ui-health.test", "ui-backup": "http://ui-backup.test"}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search": {err: errors.New("connection refused")},
			"http://ui-backup.test/search":                                          {status: 200, body: `{"results":[]}`},
		}},
		Strategy: &routing.RetrievalStrategy{
			Name:   "single-query-empty-reserve",
			Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
		},
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "design a mobile surface for a fitness tracker"})
	require.NoError(t, err)
	require.Len(t, resp.GetQueryParts(), 1)
	part := resp.GetQueryParts()[0]
	require.ElementsMatch(t, []string{"ui-health.surfaces", "ui-backup.pages"}, part.GetSearchedProviderIds())
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_PROVIDER_DEGRADED, part.GetStatus())
	require.True(t, part.GetDegraded())
	require.False(t, part.GetPartial())
	require.Equal(t, "automatic_provider_fallback_no_evidence", part.GetReason())
	require.Empty(t, part.GetEvidence())
}

func TestAutomaticSingleQueryReserveBudgetIsDistinctFromCallerDeadline(t *testing.T) {
	primary := uiSurfacesFiltered()
	primary.Type = "surface"
	primary.Description = "design mobile surface for a fitness tracker"
	reserve := cliHealthCommands()
	reserve.ProviderId = "ui-backup.pages"
	reserve.ProviderGroup = "ui-backup"
	reserve.Type = "page"
	reserve.Description = "design mobile surface"
	reserve.Endpoint = httpJSON("ui-backup", "/search", `{"query":"{{query}}","limit":{{limit}}}`)
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{primary, reserve}},
		Resolver: staticResolver{urls: map[string]string{"ui-health": "http://ui-health.test", "ui-backup": "http://ui-backup.test"}},
		Doer:     singleReserveBudgetDoer{},
		Strategy: &routing.RetrievalStrategy{
			Name:   "single-query-reserve-budget",
			Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
		},
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "design a mobile surface for a fitness tracker"})
	require.NoError(t, err)
	require.True(t, resp.GetDegraded())
	require.False(t, resp.GetPartial(), "the internal recovery budget is not expiration of the caller query deadline")
	require.Len(t, resp.GetQueryParts(), 1)
	require.Equal(t, "supplemental_query_budget_exhausted", resp.GetQueryParts()[0].GetReason())
	var reasons []string
	for _, degradation := range resp.GetDegradations() {
		reasons = append(reasons, degradation.GetReason())
	}
	require.Contains(t, reasons, "supplemental_query_budget_exhausted")
	require.NotContains(t, reasons, "query_deadline_partial")
}

func TestAutomaticSupplementalProviderFailureOpensCircuitAndKeepsPeerEvidence(t *testing.T) {
	ui := uiSurfacesFiltered()
	ui.Type = "surface"
	ui.Description = "design a surface"
	command := cliHealthCommands()
	command.Description = "run the command"
	strategy := routing.RetrievalStrategy{
		Name:   "lexical-supplemental-breaker",
		Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
	}
	uiURL := "http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search"
	commandURL := "http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search"
	doer := &recordingRouteDoer{
		delegate: routeDoer{byURL: map[string]cannedResponse{
			uiURL:      {status: 200, body: `{"results":[{"displayName":"Button surface","filePath":"s.tsx","kind":"surface","score":0.9}]}`},
			commandURL: {err: errors.New("connection refused")},
		}},
		bodies: make(map[string][]string),
	}
	now := time.Now()
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{command, ui}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test", "ui-health": "http://ui-health.test"}},
		Doer:     doer,
		Strategy: &strategy,
		ProviderBreaker: routing.RerankBreakerConfig{
			FailureThreshold: 1, Cooldown: time.Minute,
		},
		Now: func() time.Time { return now },
	})
	query := &routingv1.QueryRequest{Query: "design a surface and then run the command"}
	first, err := r.Query(context.Background(), query)
	require.NoError(t, err)
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, first.GetQueryParts()[0].GetStatus())
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_PROVIDER_DEGRADED, first.GetQueryParts()[1].GetStatus())
	require.True(t, first.GetDegraded())
	require.Len(t, doer.requestBodies(commandURL), 1)

	second, err := r.Query(context.Background(), query)
	require.NoError(t, err)
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, second.GetQueryParts()[0].GetStatus())
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_PROVIDER_DEGRADED, second.GetQueryParts()[1].GetStatus())
	require.Len(t, doer.requestBodies(commandURL), 1, "the second automatic request should honor the provider circuit")
	var commandGroup *routingv1.ProviderResultGroup
	for _, group := range second.GetGroups() {
		if group.GetProviderId() == "cli-health.commands" {
			commandGroup = group
		}
	}
	require.NotNil(t, commandGroup)
	require.True(t, commandGroup.GetDegraded())
	require.Contains(t, commandGroup.GetNote(), "circuit unavailable")
	require.Equal(t, []string{"ui-health.surfaces"}, second.GetQueryParts()[0].GetSearchedProviderIds(), "the healthy part should remain scoped to its selected owner only")
}

func TestAutomaticCompoundQueryReportsMissingOwnerWithoutWidening(t *testing.T) {
	ui := uiSurfacesFiltered()
	ui.Type = "surface"
	ui.Description = "design user interfaces"
	strategy := routing.RetrievalStrategy{
		Name:   "lexical-single-owner",
		Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{ui}},
		Resolver: staticResolver{urls: map[string]string{"ui-health": "http://ui-health.test"}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[{"displayName":"Button surface","filePath":"s.tsx","kind":"surface","score":0.9}]}`},
		}},
		Strategy: &strategy,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "design a surface and then run the command"})
	require.NoError(t, err)
	require.Equal(t, []string{"ui-health.surfaces"}, resp.GetCorporaSearched(), "the absent command owner must not widen into an unrelated provider set")
	require.Len(t, resp.GetQueryParts(), 2)
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, resp.GetQueryParts()[0].GetStatus())
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_NOT_ROUTED, resp.GetQueryParts()[1].GetStatus())
	require.Equal(t, "no_positive_provider_evidence", resp.GetQueryParts()[1].GetReason())
}

func TestAutomaticLexicalBoundaryDoesNotBreakEqualOwnerTieByID(t *testing.T) {
	first := cliHealthCommands()
	first.Description = "run command"
	second := cliHealthCommands()
	second.ProviderId = "other.commands"
	second.ProviderGroup = "other"
	second.Endpoint = httpJSON("other", "/search", `{"query":"{{query}}"}`)
	second.Description = first.Description
	strategy := routing.RetrievalStrategy{
		Name:   "lexical-single-owner",
		Stages: []routing.RetrievalStage{{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": float64(1)}}},
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{first, second}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test", "other": "http://other.test"}},
		Doer:     threeProviderDoer(), Strategy: &strategy,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "run command"})
	require.NoError(t, err)
	require.Empty(t, resp.GetGroups(), "stable provider-ID ordering is not relevance evidence")
	require.Empty(t, resp.GetCorporaSearched())
	require.Len(t, resp.GetQueryParts(), 1)
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_NOT_ROUTED, resp.GetQueryParts()[0].GetStatus())
	require.Equal(t, "ambiguous_lexical_boundary", resp.GetQueryParts()[0].GetReason())
}

func TestUniqueOneEditCandidateRoutesThroughModelFreeFallback(t *testing.T) {
	strategy := routing.RetrievalStrategy{
		Name: "lexical-typo-fallback",
		Stages: []routing.RetrievalStage{
			{Kind: routing.StageLexical, Params: map[string]interface{}{"shortlist_width": 1, "typo_policy": "one_edit_unique"}},
		},
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer: routeDoer{byURL: map[string]cannedResponse{
			"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[{"name":"command","description":"Run command","score":0.9}]}`},
		}},
		Strategy: &strategy,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "commnad", Explain: true})
	require.NoError(t, err)
	require.Len(t, resp.GetGroups(), 1)
	require.Equal(t, "cli-health.commands", resp.GetGroups()[0].GetProviderId())
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "bounded one-edit lexical evidence")
	require.Len(t, resp.GetQueryParts(), 1)
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, resp.GetQueryParts()[0].GetStatus())
	require.Len(t, resp.GetCorrectionCandidates(), 1)
	correction := resp.GetCorrectionCandidates()[0]
	require.Equal(t, "commnad", correction.GetSubmittedValue())
	require.Equal(t, "command", correction.GetCandidateValue())
	require.Equal(t, "cli-health.commands", correction.GetProviderId())
	require.Equal(t, routingv1.CorrectionCandidate_STRENGTH_BAND_POSSIBLE, correction.GetStrength())
	require.NotNil(t, correction.GetEvidence(), "suggestion cites a concrete returned hit")
}

func TestSemanticStrategyRanksEveryEligibleLeafBeforeBoundedSelection(t *testing.T) {
	index := &orderedDescriptionIndex{order: []string{"swarm-manager.records", "cli-health.commands", "ui-health.surfaces"}}
	strategy := routing.RetrievalStrategy{
		Name: "semantic-test",
		Stages: []routing.RetrievalStage{
			{Kind: routing.StageEmbedding, Params: map[string]interface{}{"candidate_scope": "all"}},
			{Kind: routing.StageCrossEncoder, Params: map[string]interface{}{"fanout_width": float64(2)}},
		},
	}
	semanticIdentity := semanticIdentityForTest(t)
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(),
		DescriptionIndex: index, DescriptionIdentity: testDescriptionIdentityResolver{verified: semanticIdentity}, Strategy: &strategy, RouterFactors: &routing.RouterFactorValues{
			MaxFanoutWidth: 2, AutoExternalThreshold: 0.45, PerProviderTimeout: 4 * time.Second,
			Concurrency: 8, QueryBudget: 25 * time.Second, ZeroYieldMinimumRoutes: 5,
			DemotionWindow: 15 * time.Minute,
		},
	})

	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorAgent, Subject: "agent-test", Verified: true})
	resp, err := r.Query(ctx, &routingv1.QueryRequest{Query: "where are the records", Explain: true})
	require.NoError(t, err)
	require.Equal(t, 3, index.seen, "semantic selection must rank every eligible leaf before fan-out")
	require.Equal(t, "operation-test", index.query.OperationID)
	require.Equal(t, "tenant-test", index.query.TenantID)
	require.Equal(t, "arm-test", index.query.ArmID)
	require.Equal(t, "recipe-test", index.query.RecipeID)
	require.Equal(t, "where are the records", index.query.Text)
	require.Equal(t, 3, index.query.Limit)
	require.Equal(t, "agent-test", index.query.Attribution.CallerID)
	require.Equal(t, "file:///rights/receipt.json", index.query.Attribution.RightsEvidenceURI)
	require.Equal(t, strings.Repeat("d", 64), index.query.Attribution.RightsEvidenceSHA256)
	require.Equal(t, "file:///quality/evidence.json", index.query.Attribution.QualityEvidenceURI)
	require.Equal(t, strings.Repeat("c", 64), index.query.Attribution.QualityEvidenceSHA256)
	require.Len(t, resp.GetGroups(), 2, "the active strategy still applies its bounded fan-out")
	require.Contains(t, resp.GetCorporaSearched(), "swarm-manager.records")
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "semantic provider-description index ranked 3 eligible leaves")
}

func TestSemanticStrategyDoesNotRouteProfilesThatExplicitlyExcludeTheQuery(t *testing.T) {
	provider := cliHealthCommands()
	provider.ProviderId = "code-facts.contracts"
	provider.ProviderGroup = "code-facts"
	provider.Description = "ordinary implementation references"
	provider.RoutingProfile = &registryv1.RoutingProfile{Exclusions: []string{"ordinary implementation"}}
	index := &orderedDescriptionIndex{order: []string{provider.GetProviderId()}}
	strategy := routing.RetrievalStrategy{
		Name:   "semantic-exclusion-test",
		Stages: []routing.RetrievalStage{{Kind: routing.StageEmbedding, Params: map[string]interface{}{"candidate_scope": "all"}}},
	}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{provider}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}}, Doer: threeProviderDoer(),
		DescriptionIndex: index, DescriptionIdentity: testDescriptionIdentityResolver{verified: semanticIdentityForTest(t)}, Strategy: &strategy,
	})
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorAgent, Subject: "agent-test", Verified: true})
	resp, err := r.Query(ctx, &routingv1.QueryRequest{Query: "ordinary implementation", Explain: true})
	require.NoError(t, err)
	require.Equal(t, 1, index.seen)
	require.Empty(t, resp.GetGroups(), "the semantic candidate is excluded by its declared negative profile")
	require.Empty(t, resp.GetCorporaSearched())
	require.Len(t, resp.GetQueryParts(), 1)
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_NOT_ROUTED, resp.GetQueryParts()[0].GetStatus())
	require.Equal(t, "routing_profile_exclusion", resp.GetQueryParts()[0].GetReason())
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "excluded by routing profile")
}

type staleFleetIndex struct{}

func (staleFleetIndex) Shortlist(_ context.Context, request routing.ProviderDescriptionQuery, profiles []routing.ProviderProfile) ([]routing.ProviderProfile, routing.DescriptionIndexResult) {
	return routing.RankFleetDescriptions(request, profiles, []aisearch.SearchResult{{
		Score: 1, Payload: map[string]any{"provider_id": "cli-health.commands", "source_id": "cli-health.commands",
			"embedding_recipe_id": request.RecipeID, "segment_sha256": routing.ProviderSegmentDigest("retired records owner")},
	}})
}

func TestStaleSemanticEvidenceFallsBackToCurrentLexicalOwner(t *testing.T) {
	strategy := routing.RetrievalStrategy{Name: "semantic-test", Stages: []routing.RetrievalStage{{Kind: routing.StageEmbedding, Params: map[string]interface{}{"candidate_scope": "all"}}}}
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(),
		DescriptionIndex: staleFleetIndex{}, DescriptionIdentity: testDescriptionIdentityResolver{verified: semanticIdentityForTest(t)}, Strategy: &strategy,
	})
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorAgent, Subject: "agent-test", Verified: true})
	resp, err := r.Query(ctx, &routingv1.QueryRequest{Query: "where are the records", Explain: true})
	require.NoError(t, err)
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), " "), "fleet_semantic_no_current_evidence")
	require.Len(t, resp.GetGroups(), 1)
	require.Equal(t, "swarm-manager.records", resp.GetGroups()[0].GetProviderId())
}

func TestSemanticStrategyRefusesBeforeIndexWhenOwnerIdentityIsMissing(t *testing.T) {
	index := &orderedDescriptionIndex{order: []string{"swarm-manager.records"}}
	strategy := routing.RetrievalStrategy{
		Name:   "semantic-test",
		Stages: []routing.RetrievalStage{{Kind: routing.StageEmbedding, Params: map[string]interface{}{"candidate_scope": "all"}}},
	}
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(),
		DescriptionIndex: index, Strategy: &strategy,
	})
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorAgent, Subject: "agent-test", Verified: true})
	resp, err := r.Query(ctx, &routingv1.QueryRequest{Query: "where are the records", Explain: true})
	require.NoError(t, err)
	require.Equal(t, 0, index.seen, "semantic index must not be invoked without current owner identity and rights receipt")
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "routing_identity_unavailable")
	require.NotEmpty(t, resp.GetGroups(), "the local lexical fallback remains available")
}

type testProviderRightsVerifier struct {
	digest string
	err    error
}

func (v testProviderRightsVerifier) VerifyCurrentAllowedProviderRights(context.Context, routing.ProviderDescriptionIdentity) (string, error) {
	return v.digest, v.err
}

func semanticIdentityForTest(t *testing.T) routing.VerifiedProviderSemanticContext {
	t.Helper()
	verified, err := routing.VerifyProviderSemanticContext(context.Background(), routing.ProviderDescriptionIdentity{
		OperationID: "operation-test", TenantID: "tenant-test", ArmID: "arm-test", RecipeID: "recipe-test",
		RightsReceiptURI: "file:///rights/receipt.json", QualityEvidenceURI: "file:///quality/evidence.json",
		QualityEvidenceSHA256: strings.Repeat("c", 64),
	}, testProviderRightsVerifier{digest: strings.Repeat("d", 64)})
	require.NoError(t, err)
	return verified
}

func TestProviderSemanticContextRequiresAllowedCanonicalReceiptVerification(t *testing.T) {
	identity := routing.ProviderDescriptionIdentity{
		OperationID: "operation-test", TenantID: "tenant-test", ArmID: "arm-test", RecipeID: "recipe-test",
		RightsReceiptURI: "file:///rights/receipt.json", QualityEvidenceURI: "file:///quality/evidence.json",
		QualityEvidenceSHA256: strings.Repeat("c", 64),
	}
	_, err := routing.VerifyProviderSemanticContext(context.Background(), identity, testProviderRightsVerifier{err: errors.New("receipt is unknown or stale")})
	require.Error(t, err)
	_, err = routing.VerifyProviderSemanticContext(context.Background(), identity, testProviderRightsVerifier{digest: "not-a-sha256"})
	require.Error(t, err)
}

func TestQueryReturnsPartialResultsWhenDeadlineLeavesProviderPending(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}},
		Resolver: staticResolver{urls: map[string]string{
			"cli-health":    "http://cli-health.test",
			"swarm-manager": "http://swarm-manager.test",
		}},
		Doer:               deadlineDoer{slowURL: "http://swarm-manager.test/api/v1/search/ai"},
		Concurrency:        2,
		PerProviderTimeout: 250 * time.Millisecond,
		QueryTimeout:       20 * time.Millisecond,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "restart", All: true, Explain: true})
	require.NoError(t, err)
	require.True(t, resp.GetPartial())
	require.Equal(t, int32(1), resp.GetPendingProviders())
	require.Contains(t, resp.GetCorporaSearched(), "cli-health.commands")
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "1 provider(s) pending")
	require.NotEmpty(t, resp.GetGroups()[0].GetHits())
}

func TestQueryCancellationCancelsProviderTransport(t *testing.T) {
	doer := &cancellationDoer{started: make(chan struct{}), cancelled: make(chan struct{})}
	router := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     doer, QueryTimeout: time.Second, PerProviderTimeout: time.Second,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = router.Query(ctx, &routingv1.QueryRequest{Query: "cancelled lookup", All: true})
	}()
	<-doer.started
	cancel()
	select {
	case <-doer.cancelled:
	case <-time.After(time.Second):
		t.Fatal("provider transport did not observe query cancellation")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("query did not return after cancellation")
	}
}

func TestExplicitTypeFanOut(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}}
	resolver := staticResolver{urls: map[string]string{
		"cli-health":    "http://cli-health.test",
		"swarm-manager": "http://swarm-manager.test",
	}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[{"name":"scenario restart","description":"Restart a scenario","score":0.91}]}`},
		"http://swarm-manager.test/api/v1/search/ai":                              {status: 200, body: `{"results":[{"id":"pt-1","score":0.77,"payload":{"record_id":"rec-abc","scenario":"agent-manager"}}]}`},
	}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{
		Query: "restart a scenario", Types: []string{"command", "record"}, Limit: 5,
	})
	require.NoError(t, err)
	require.False(t, resp.GetReranked(), "pre-rerank: ranked list is empty, grouping only")
	require.False(t, resp.GetDegraded())
	require.Empty(t, resp.GetRanked())
	require.Equal(t, int32(registryv1.ProviderState_PROVIDER_STATE_ACTIVE), lister.lastListFilter().State,
		"router must list only ACTIVE providers (gap stubs are not callable)")

	require.Len(t, resp.GetGroups(), 2)
	// Deterministic provider_id order.
	require.Equal(t, "cli-health.commands", resp.GetGroups()[0].GetProviderId())
	require.Equal(t, "swarm-manager.records", resp.GetGroups()[1].GetProviderId())
	require.Equal(t, []string{"cli-health.commands", "swarm-manager.records"}, resp.GetCorporaSearched())

	cli := resp.GetGroups()[0]
	require.Equal(t, int32(1), cli.GetCount())
	require.False(t, cli.GetDegraded())
	require.Equal(t, "scenario restart", cli.GetHits()[0].GetTitle())
	require.Equal(t, "cli-health", cli.GetHits()[0].GetProviderGroup())
	require.Equal(t, "command", cli.GetHits()[0].GetType())
	require.InDelta(t, 0.91, cli.GetHits()[0].GetScore(), 1e-9)

	sm := resp.GetGroups()[1]
	require.Equal(t, int32(1), sm.GetCount())
	require.Equal(t, "rec-abc", sm.GetHits()[0].GetTitle())
	require.Equal(t, "agent-manager", sm.GetHits()[0].GetSnippet())
	require.Equal(t, "pt-1", sm.GetHits()[0].GetId())
}

func TestDegradedProviderDoesNotFailQuery(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}}
	resolver := staticResolver{urls: map[string]string{
		"cli-health":    "http://cli-health.test",
		"swarm-manager": "http://swarm-manager.test",
	}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[{"name":"scenario logs","score":0.5}]}`},
		"http://swarm-manager.test/api/v1/search/ai":                              {status: 500, body: `boom`},
	}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "logs", All: true})
	require.NoError(t, err)
	require.True(t, resp.GetDegraded(), "one degraded provider flags the whole response degraded")

	bySvc := groupsByID(resp.GetGroups())
	require.False(t, bySvc["cli-health.commands"].GetDegraded())
	require.Equal(t, int32(1), bySvc["cli-health.commands"].GetCount())

	bad := bySvc["swarm-manager.records"]
	require.True(t, bad.GetDegraded())
	require.Contains(t, bad.GetNote(), "HTTP 500")
	require.Empty(t, bad.GetHits())
}

// TestUnreachableProviderDegrades [REQ:REQ-P0-007]
func TestUnreachableProviderDegrades(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}}
	resolver := staticResolver{urls: map[string]string{"swarm-manager": "http://swarm-manager.test"}, errs: map[string]error{"cli-health": errors.New("scenario not running")}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: threeProviderDoer()})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
	require.NoError(t, err)
	require.True(t, resp.GetDegraded())
	require.Len(t, resp.GetGroups(), 2)
	require.NotEmpty(t, groupsByID(resp.Groups)["swarm-manager.records"].GetHits())
	require.True(t, groupsByID(resp.Groups)["cli-health.commands"].GetDegraded())
	require.Contains(t, groupsByID(resp.Groups)["cli-health.commands"].GetNote(), "unreachable")

	// A resolver-level stopped signal opens the provider breaker immediately;
	// the next automatic/explicit attempt must fail locally instead of paying
	// the resolver's full retry/timeout path again.
	resp, err = r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
	require.NoError(t, err)
	require.True(t, groupsByID(resp.Groups)["cli-health.commands"].GetDegraded())
	require.Contains(t, groupsByID(resp.Groups)["cli-health.commands"].GetNote(), "circuit unavailable")
}

func TestIdenticalConcurrentProviderCallsAreCoalesced(t *testing.T) {
	doer := &coalescingDoer{started: make(chan struct{}), release: make(chan struct{})}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     doer,
	})
	results := make(chan *routingv1.QueryResponse, 2)
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			response, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "same", All: true})
			results <- response
			errs <- err
		}()
	}
	<-doer.started
	time.Sleep(20 * time.Millisecond)
	close(doer.release)
	for range 2 {
		require.NoError(t, <-errs)
		require.Equal(t, int32(1), (<-results).GetGroups()[0].GetCount())
	}
	doer.mu.Lock()
	defer doer.mu.Unlock()
	require.Equal(t, 1, doer.calls)
}

func TestProviderCircuitFailsFastAndRecoversWithProbe(t *testing.T) {
	now := time.Date(2026, 7, 12, 0, 0, 0, 0, time.UTC)
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {err: errors.New("connection refused")},
	}}
	r := routing.NewRouter(routing.Deps{
		Lister:          &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}},
		Resolver:        staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:            doer,
		Now:             func() time.Time { return now },
		ProviderBreaker: routing.RerankBreakerConfig{FailureThreshold: 2, Cooldown: time.Minute},
	})
	for range 2 {
		resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
		require.NoError(t, err)
		require.True(t, resp.GetDegraded())
	}
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
	require.NoError(t, err)
	require.Contains(t, resp.GetGroups()[0].GetNote(), "circuit unavailable")
	now = now.Add(time.Minute)
	resp, err = r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
	require.NoError(t, err)
	require.Contains(t, resp.GetGroups()[0].GetNote(), "connection refused", "the half-open probe reached the live provider")
}

func TestTransportErrorDegrades(t *testing.T) {
	primary := cliHealthCommands()
	reserve := cliHealthCommands()
	reserve.ProviderId = "backup.commands"
	reserve.ProviderGroup = "backup"
	reserve.Description = "find CLI Health Commands"
	reserve.Endpoint = httpJSON("backup", "/search", `{"query":"{{query}}","limit":{{limit}}}`)
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{primary, reserve}}
	resolver := staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test", "backup": "http://backup.test"}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {err: context.DeadlineExceeded},
	}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find CLI Health Commands", Explain: true})
	require.NoError(t, err)
	require.True(t, resp.GetGroups()[0].GetDegraded())
	require.Contains(t, resp.GetGroups()[0].GetNote(), "request failed")
	require.NotEmpty(t, resp.GetDegradations())
	require.Equal(t, "provider", resp.GetDegradations()[0].GetComponent())
	require.Equal(t, "cli-health.commands", resp.GetDegradations()[0].GetProviderId())
	require.Len(t, resp.GetQueryParts(), 1)
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_PROVIDER_DEGRADED, resp.GetQueryParts()[0].GetStatus())
	require.Equal(t, []string{"cli-health.commands"}, resp.GetQueryParts()[0].GetSearchedProviderIds())
	require.Equal(t, []string{"cli-health.commands"}, resp.GetCorporaSearched(), "the exact named owner must not widen to a lexical reserve")
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "exact eligible provider identity matched")
}

func TestFilterFieldAppliedThroughFanOut(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{uiSurfacesFiltered()}}
	resolver := staticResolver{urls: map[string]string{"ui-health": "http://ui-health.test"}}
	// Mixed kinds in one response; only kind=="surface" rows survive the filter.
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[
			{"displayName":"Button","filePath":"a.tsx","kind":"surface","score":0.8},
			{"displayName":"WidgetX","filePath":"w.tsx","kind":"widget","score":0.9},
			{"displayName":"Card","filePath":"b.tsx","kind":"surface","score":0.7}
		]}`},
	}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "button", Types: []string{"component"}, Limit: 10})
	require.NoError(t, err)
	g := resp.GetGroups()[0]
	require.Equal(t, int32(2), g.GetCount(), "the widget row is filtered out by filter_field=kind/filter_value=surface")
	require.Equal(t, "Button", g.GetHits()[0].GetTitle())
	require.Equal(t, "Card", g.GetHits()[1].GetTitle())
}

func TestGroupScopingLimitsToScenario(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}}
	resolver := staticResolver{urls: map[string]string{"swarm-manager": "http://swarm-manager.test"}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://swarm-manager.test/api/v1/search/ai": {status: 200, body: `{"results":[{"id":"pt-1","score":0.6,"payload":{"record_id":"rec-x","scenario":"s"}}]}`},
	}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer})

	// --group with no narrower selector ⇒ every active leaf in that group only.
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", Group: "swarm-manager"})
	require.NoError(t, err)
	require.Len(t, resp.GetGroups(), 1)
	require.Equal(t, "swarm-manager.records", resp.GetGroups()[0].GetProviderId())
}

func TestPerProviderLimitCapsHits(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}}
	resolver := staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[
			{"name":"a","score":0.9},{"name":"b","score":0.8},{"name":"c","score":0.7}
		]}`},
	}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true, Limit: 2})
	require.NoError(t, err)
	require.Equal(t, int32(2), resp.GetGroups()[0].GetCount(), "hits are capped to the per-provider limit")
}

func TestExplainListsSelectorAndProviders(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}}
	resolver := staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[]}`},
	}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", Types: []string{"command"}, Explain: true})
	require.NoError(t, err)
	require.NotEmpty(t, resp.GetRoutingExplanation())
	joined := strings.Join(resp.GetRoutingExplanation(), "\n")
	require.Contains(t, joined, "command")
	require.Contains(t, joined, "cli-health.commands")
}

func TestListerErrorPropagates(t *testing.T) {
	lister := &fakeLister{err: errors.New("db down")}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: staticResolver{}, Doer: routeDoer{}})
	_, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
	require.Error(t, err)
	require.NotErrorIs(t, err, routing.ErrInvalidQuery{}, "a registry failure is not a caller error")
}

// --- classifier (Phase 5 automatic routing) --------------------------------

func threeProviderLister() *fakeLister {
	return &fakeLister{providers: []*registryv1.ProviderDescriptor{
		cliHealthCommands(), uiSurfacesFiltered(), swarmRecords(),
	}}
}

func threeProviderResolver() staticResolver {
	return staticResolver{urls: map[string]string{
		"cli-health":    "http://cli-health.test",
		"ui-health":     "http://ui-health.test",
		"swarm-manager": "http://swarm-manager.test",
	}}
}

func threeProviderDoer() routeDoer {
	return routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[{"name":"scenario restart","description":"Restart","score":0.9}]}`},
		"http://ui-health.test/vrooli.ui_health.v1.search.SearchService/Search":   {status: 200, body: `{"results":[{"displayName":"Settings","filePath":"s.tsx","kind":"surface","score":0.6}]}`},
		"http://swarm-manager.test/api/v1/search/ai":                              {status: 200, body: `{"results":[{"id":"pt-1","score":0.7,"payload":{"record_id":"rec-a","scenario":"x"}}]}`},
	}}
}

func TestAutoRouteDoesNotCacheProviderSelections(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(),
	})

	first, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "  Restart   A CLI command  "})
	require.NoError(t, err)
	second, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "restart a command on CLI"})
	require.NoError(t, err)
	require.Equal(t, first.GetGroups()[0].GetProviderId(), second.GetGroups()[0].GetProviderId())
}

func TestAutoRouteLexicalFallbackAbstainsWithoutPositiveEvidence(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(),
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "something vague", Explain: true})
	require.NoError(t, err)
	require.Empty(t, resp.GetGroups(), "model-free fallback must not fan out to providers with zero lexical evidence")
	require.True(t, resp.GetDegraded(), "the selector reports that it abstained without positive evidence")
	require.Equal(t, "lexical", resp.GetSelectorLeg())
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "no positive lexical evidence")
	require.Len(t, resp.GetQueryParts(), 1)
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_NOT_ROUTED, resp.GetQueryParts()[0].GetStatus())
	require.Equal(t, "no_lexical_evidence", resp.GetQueryParts()[0].GetReason())
}

func TestAutoRouteCrossEncoderErrorFallsBackToPositiveLexicalCandidates(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(), Reranker: &fakeReranker{err: errors.New("model unreachable")},
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find a CLI command component", Explain: true})
	require.NoError(t, err, "a cross-encoder failure never fails the query")
	require.Len(t, resp.GetGroups(), 2, "lexical fallback keeps only providers with positive query evidence")
	require.ElementsMatch(t, []string{"cli-health.commands", "ui-health.surfaces"}, resp.GetCorporaSearched())
	require.True(t, resp.GetDegraded(), "cross-encoder selection failure flags the response degraded")
	require.Equal(t, "lexical", resp.GetSelectorLeg())
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "cross-encoder and configured reranker fallback unavailable")
	require.NotEmpty(t, resp.GetDegradations())
	components := make([]string, 0, len(resp.GetDegradations()))
	for _, degradation := range resp.GetDegradations() {
		components = append(components, degradation.GetComponent())
	}
	require.Contains(t, components, "selector")
}

func TestAutoRouteDoesNotCallCrossEncoderWithoutLexicalCandidates(t *testing.T) {
	rr := &fakeReranker{scoreByID: map[string]float64{}}
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(), Reranker: rr,
	})
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "something vague", Explain: true})
	require.NoError(t, err)
	require.Empty(t, resp.GetGroups())
	require.False(t, rr.called, "reranking cannot recover provider candidates with no lexical evidence")
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_NOT_ROUTED, resp.GetQueryParts()[0].GetStatus())
}

func TestAutomaticFanoutFusesMultipleProviderGroups(t *testing.T) {
	rr := &fakeReranker{scoreByID: map[string]float64{
		"scenario restart": 0.4,
		"s.tsx":            0.7,
		"pt-1":             0.9,
	}}
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(), Reranker: rr,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "command component record", Explain: true})
	require.NoError(t, err)
	require.Len(t, resp.GetGroups(), 3)
	require.True(t, resp.GetReranked(), "bounded multi-provider routing must use cross-provider fusion")
	require.Equal(t, "rerank_score", resp.GetOrderedBy())
	require.NotEqual(t, "none", resp.GetRerankerLeg())
	require.Len(t, resp.GetRanked(), 3)
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "reranked 3 candidate")
	require.Len(t, resp.GetQueryParts(), 1)
	part := resp.GetQueryParts()[0]
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, part.GetStatus())
	require.Len(t, part.GetEvidence(), 3)
	for _, ref := range part.GetEvidence() {
		require.NotNil(t, ref.RankedIndex)
		require.Equal(t, []routingv1.SearchHitReference_RetrievalSource{routingv1.SearchHitReference_RETRIEVAL_SOURCE_USER_QUERY}, ref.GetRetrievalSources())
	}
}

func TestExplicitSelectorBypassesAutomaticSelection(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(),
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", Types: []string{"command"}})
	require.NoError(t, err)
	require.Equal(t, "none", resp.GetSelectorLeg())
	require.Len(t, resp.GetGroups(), 1)
	require.Equal(t, "cli-health.commands", resp.GetGroups()[0].GetProviderId())
}

func groupsByID(groups []*routingv1.ProviderResultGroup) map[string]*routingv1.ProviderResultGroup {
	out := make(map[string]*routingv1.ProviderResultGroup, len(groups))
	for _, g := range groups {
		out[g.GetProviderId()] = g
	}
	return out
}

// --- reranker (Phase 6 unified ranking) ------------------------------------

// fakeReranker records the candidates it was handed and orders them by a fixed
// score map keyed on hit id (or errors). It lets the router's rerank wiring be
// tested without a model.
type fakeReranker struct {
	scoreByID        map[string]float64
	err              error
	blockUntilCancel bool
	called           bool
	calls            int
	gotQuery         string
	gotCount         int
}

type rewritingReranker struct {
	rewrite func([]*routingv1.SearchHit) []*routingv1.SearchHit
}

func (r *rewritingReranker) Rerank(_ context.Context, _ string, candidates []*routingv1.SearchHit) ([]*routingv1.SearchHit, error) {
	return r.rewrite(candidates), nil
}

func (*rewritingReranker) Available(context.Context) bool { return true }

type telemetryCapture struct{ sample routing.TelemetrySample }

func (c *telemetryCapture) Record(_ context.Context, sample routing.TelemetrySample) error {
	c.sample = sample
	return nil
}

func (f *fakeReranker) Rerank(ctx context.Context, query string, candidates []*routingv1.SearchHit) ([]*routingv1.SearchHit, error) {
	f.called = true
	f.calls++
	f.gotQuery = query
	f.gotCount = len(candidates)
	if f.blockUntilCancel {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if f.err != nil {
		return nil, f.err
	}
	scores := make([]float64, len(candidates))
	for i, h := range candidates {
		scores[i] = f.scoreByID[h.GetId()]
	}
	return applyRerankForTest(candidates, scores), nil
}

func (f *fakeReranker) Available(context.Context) bool { return f.err == nil }

// applyRerankForTest mirrors the production applyRerank ordering (descending,
// stable) for the fake — the routing package's own applyRerank is unexported, so
// the external test reconstructs the contract it relies on.
func applyRerankForTest(candidates []*routingv1.SearchHit, scores []float64) []*routingv1.SearchHit {
	ranked := make([]*routingv1.SearchHit, len(candidates))
	copy(ranked, candidates)
	for i, h := range ranked {
		h.RerankScore = scores[i]
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		return ranked[i].GetRerankScore() > ranked[j].GetRerankScore()
	})
	return ranked
}

func TestRerankProducesUnifiedRankedList(t *testing.T) {
	// swarm-manager's record (raw provider score 0.7) is the best answer; the
	// reranker must float it above cli-health's command (raw 0.9) — proving the
	// unified list is NOT just the per-provider scores interleaved.
	rr := &fakeReranker{scoreByID: map[string]float64{
		"scenario restart": 0.4, // cli-health hit (its PathField=name → id="scenario restart")
		"pt-1":             0.95,
	}}
	recorder := &telemetryCapture{}
	r := routing.NewRouter(routing.Deps{
		Recorder: recorder,
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}},
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
		Reranker: rr,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "restart a scenario", All: true, Explain: true})
	require.NoError(t, err)
	require.True(t, rr.called)
	require.Equal(t, "restart a scenario", rr.gotQuery)
	require.Equal(t, 2, rr.gotCount, "every group's hit is fused into the shortlist")

	require.True(t, resp.GetReranked(), "a successful rerank flags the response reranked")
	require.Equal(t, "rerank_score", resp.GetOrderedBy())
	require.False(t, resp.GetDegraded())
	require.Len(t, resp.GetRanked(), 2)
	require.Equal(t, "pt-1", resp.GetRanked()[0].GetId(), "highest rerank_score ranks first across providers")
	require.InDelta(t, 0.95, resp.GetRanked()[0].GetRerankScore(), 1e-9)
	for i := 1; i < len(resp.GetRanked()); i++ {
		require.LessOrEqual(t, resp.GetRanked()[i].GetRerankScore(), resp.GetRanked()[i-1].GetRerankScore())
	}

	// The unified ranked list owns hit payloads after reranking. Provider groups
	// remain as bounded summaries for counts and degradation provenance.
	require.Len(t, resp.GetGroups(), 2)
	for _, group := range resp.GetGroups() {
		require.NotZero(t, group.GetCount())
		require.Empty(t, group.GetHits(), "reranked hits must not be duplicated under provider groups")
	}
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "reranked 2 candidate")
	require.Equal(t, 2, recorder.sample.RerankCandidateCount)
}

func TestBackgroundEvaluationBypassesModelsAndFansOutExplicitly(t *testing.T) {
	rr := &fakeReranker{scoreByID: map[string]float64{}}
	r := routing.NewRouter(routing.Deps{
		Lister:   threeProviderLister(),
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
		Reranker: rr,
	})

	ctx := routing.WithBackgroundEvaluation(context.Background())
	resp, err := r.Query(ctx, &routingv1.QueryRequest{Query: "restart a scenario", Explain: true})
	require.NoError(t, err)
	require.Len(t, resp.GetGroups(), 3)
	require.Equal(t, "none", resp.GetSelectorLeg())
	require.False(t, rr.called, "background evaluation must not consume reranker capacity")
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "background evaluation")
}

func TestBackgroundEvaluationCanScopeToOneProvider(t *testing.T) {
	lister := threeProviderLister()
	r := routing.NewRouter(routing.Deps{
		Lister:   lister,
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
	})
	ctx := routing.WithBackgroundEvaluationProvider(context.Background(), "cli-health.commands")
	resp, err := r.Query(ctx, &routingv1.QueryRequest{Query: "restart a scenario"})
	require.NoError(t, err)
	require.Equal(t, "cli-health.commands", lister.lastListFilter().ProviderID)
	require.Len(t, resp.GetGroups(), 1)
	require.Equal(t, "cli-health.commands", resp.GetGroups()[0].GetProviderId())
}

func TestRoutingEvaluationUsesAutomaticSelectionWithoutReranking(t *testing.T) {
	rr := &fakeReranker{scoreByID: map[string]float64{}}
	r := routing.NewRouter(routing.Deps{
		Lister:   threeProviderLister(),
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
		Reranker: rr,
	})

	resp, err := r.Query(routing.WithRoutingEvaluation(context.Background()), &routingv1.QueryRequest{
		Query: "restart a CLI command", Explain: true,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"cli-health.commands"}, resp.GetRoutingTrace().GetSelectedProviderIds())
	require.False(t, rr.called, "router evaluation should not require optional reranking")
	require.Equal(t, []string{"cli-health.commands"}, resp.GetCorporaSearched())
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "provider selection remains automatic")
}

func TestRecoveryProbeRunsUnattendedAfterDecayAndRestoresAutomaticRouting(t *testing.T) {
	now := time.Date(2026, 8, 12, 0, 0, 0, 0, time.UTC)
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {
			status: 200,
			body:   `{"results":[]}`,
		},
	}}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     doer,
		Now:      func() time.Time { return now },
	})

	for i := 0; i < 5; i++ {
		resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find a command"})
		require.NoError(t, err)
		require.False(t, resp.GetDegraded())
		require.Len(t, resp.GetGroups(), 1)
		require.Empty(t, resp.GetGroups()[0].GetHits())
	}

	now = now.Add(16 * time.Minute)
	doer.byURL["http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search"] = cannedResponse{
		status: 200,
		body:   `{"results":[{"name":"recovery command","description":"Recovered","score":0.9}]}`,
	}
	recovered, err := r.ProbeProviderRecovery(context.Background(), "cli-health.commands", "find a command")
	require.NoError(t, err)
	require.True(t, recovered, "the unattended probe must restore a provider after a graded hit")

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find a command"})
	require.NoError(t, err)
	require.Len(t, resp.GetGroups(), 1, "automatic routing resumes after the background probe")
	require.Equal(t, "recovery command", resp.GetGroups()[0].GetHits()[0].GetTitle())
}

// TestDemotedProviderWithholdingIsAttributable pins the S8 acceptance: a
// graded-empty demotion withholds a provider before fan-out, so it produces no
// result group. The query explanation must name the withheld provider and its
// demotion reason, and the response must remain degraded rather than appear as
// a clean empty success.
func TestDemotedProviderWithholdingIsAttributable(t *testing.T) {
	now := time.Date(2026, 8, 12, 0, 0, 0, 0, time.UTC)
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[]}`},
	}}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     doer,
		Now:      func() time.Time { return now },
	})

	for i := 0; i < 5; i++ {
		resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find a command"})
		require.NoError(t, err)
		require.False(t, resp.GetDegraded(), "a healthy empty route is not degraded before demotion")
	}

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find a command", Explain: true})
	require.NoError(t, err)
	require.True(t, resp.GetDegraded(), "a withheld provider must not be presented as a clean empty success")
	require.Empty(t, resp.GetGroups(), "a demoted provider is withheld before fan-out")
	joined := strings.Join(resp.GetRoutingExplanation(), "\n")
	require.Contains(t, joined, "withheld (demoted): cli-health.commands")
	require.Contains(t, joined, "demoted from automatic routing after 5 successful empty route(s)")
}

// TestDemotedProviderNamedWhilePeerStillAnswers covers the mixed round: one
// demoted provider is withheld while a healthy peer still returns hits. The
// response is not empty and not necessarily degraded, but the withheld provider
// must still be named so the omission is attributable.
func TestDemotedProviderNamedWhilePeerStillAnswers(t *testing.T) {
	now := time.Date(2026, 8, 12, 0, 0, 0, 0, time.UTC)
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[]}`},
		"http://swarm-manager.test/api/v1/search/ai":                              {status: 200, body: `{"results":[{"id":"pt-1","score":0.7,"payload":{"record_id":"rec-a","scenario":"x"}}]}`},
	}}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test", "swarm-manager": "http://swarm-manager.test"}},
		Doer:     doer,
		Now:      func() time.Time { return now },
	})

	for i := 0; i < 5; i++ {
		_, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find a CLI command and swarm record"})
		require.NoError(t, err)
	}

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "find a CLI command and swarm record", Explain: true})
	require.NoError(t, err)
	groups := groupsByID(resp.GetGroups())
	require.Contains(t, groups, "swarm-manager.records", "the healthy peer still answers")
	require.NotContains(t, groups, "cli-health.commands", "the demoted provider is withheld")
	joined := strings.Join(resp.GetRoutingExplanation(), "\n")
	require.Contains(t, joined, "withheld (demoted): cli-health.commands")
}

func TestRecoveryProbeClearsFailureCircuitWithoutInteractiveTraffic(t *testing.T) {
	now := time.Date(2026, 8, 12, 0, 0, 0, 0, time.UTC)
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {
			status: 200,
			body:   `{"results":[{"name":"recovered command","description":"Recovered","score":0.9}]}`,
		},
	}}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     doer,
		Now:      func() time.Time { return now },
	})
	doer.byURL["http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search"] = cannedResponse{status: 503, body: `unavailable`}
	for i := 0; i < 3; i++ {
		_, _ = r.Query(context.Background(), &routingv1.QueryRequest{Types: []string{"command"}, Query: "find a command"})
	}
	doer.byURL["http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search"] = cannedResponse{
		status: 200,
		body:   `{"results":[{"name":"recovered command","description":"Recovered","score":0.9}]}`,
	}
	now = now.Add(time.Minute + time.Second)

	// The public recovery operation is the same operation owned by the
	// unattended cycle. No interactive Query is issued.
	recovered, err := r.ProbeProviderRecovery(context.Background(), "cli-health.commands", "find a command")
	require.NoError(t, err)
	require.True(t, recovered, "failure breaker should recover without interactive traffic")
}

func TestRerankDegradesToGroupingOnError(t *testing.T) {
	rr := &fakeReranker{err: errors.New("model unreachable")}
	recorder := &telemetryCapture{}
	r := routing.NewRouter(routing.Deps{
		Recorder: recorder,
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}},
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
		Reranker: rr,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true, Explain: true})
	require.NoError(t, err, "a reranker failure never fails the query")
	require.False(t, resp.GetReranked(), "degraded ⇒ keep honest by-provider grouping")
	require.Empty(t, resp.GetRanked())
	require.True(t, resp.GetDegraded(), "reranker failure flags the response degraded")
	require.NotEmpty(t, resp.GetGroups(), "the grouping is still returned")
	require.NotEmpty(t, resp.GetDegradations())
	require.Equal(t, "reranker", resp.GetDegradations()[0].GetComponent())
	require.True(t, resp.GetDegradations()[0].GetFallbackActive())
	require.Len(t, resp.GetQueryParts(), 1)
	require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, resp.GetQueryParts()[0].GetStatus())
	for _, group := range resp.GetGroups() {
		require.NotEmpty(t, group.GetHits(), "rerank failure must preserve provider hit evidence")
	}
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "reranker unavailable")
	require.Equal(t, 2, recorder.sample.RerankCandidateCount)
}

func TestMalformedRerankerOutputPreservesMultiOwnerEvidence(t *testing.T) {
	for name, rewrite := range map[string]func([]*routingv1.SearchHit) []*routingv1.SearchHit{
		"incomplete": func(candidates []*routingv1.SearchHit) []*routingv1.SearchHit {
			return candidates[:len(candidates)-1]
		},
		"foreign candidate": func(candidates []*routingv1.SearchHit) []*routingv1.SearchHit {
			ranked := append([]*routingv1.SearchHit(nil), candidates...)
			ranked[0] = &routingv1.SearchHit{ProviderId: "unselected.owner", Id: "invented", Type: "skill", Path: "invented"}
			return ranked
		},
		"invalid score after valid candidate": func(candidates []*routingv1.SearchHit) []*routingv1.SearchHit {
			ranked := make([]*routingv1.SearchHit, len(candidates))
			for i, candidate := range candidates {
				ranked[i] = &routingv1.SearchHit{ProviderId: candidate.GetProviderId(), Id: candidate.GetId(), Type: candidate.GetType(), Path: candidate.GetPath(), RerankScore: 0.5}
			}
			ranked[0].RerankScore = 0.75
			ranked[len(ranked)-1].RerankScore = math.NaN()
			return ranked
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := routing.NewRouter(routing.Deps{
				Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}},
				Resolver: threeProviderResolver(),
				Doer:     threeProviderDoer(),
				Reranker: &rewritingReranker{rewrite: rewrite},
			})
			resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", Types: []string{"command", "record"}})
			require.NoError(t, err)
			require.True(t, resp.GetDegraded())
			require.False(t, resp.GetReranked())
			require.Empty(t, resp.GetRanked())
			require.Contains(t, resp.GetDegradations()[0].GetReason(), "reranker_invalid_output")
			require.ElementsMatch(t, []string{"cli-health.commands", "swarm-manager.records"}, resp.GetCorporaSearched())
			require.Len(t, resp.GetQueryParts(), 1)
			require.Equal(t, routingv1.QueryPartEvidence_STATUS_CANDIDATES_RETURNED, resp.GetQueryParts()[0].GetStatus())
			require.NotEmpty(t, resp.GetQueryParts()[0].GetEvidence())
			for _, group := range resp.GetGroups() {
				require.NotEmpty(t, group.GetHits(), "invalid reranker output must preserve provider hits")
				for _, hit := range group.GetHits() {
					require.Zero(t, hit.GetRerankScore(), "invalid reranker scores must not partially mutate fallback groups")
				}
			}
		})
	}
}

func TestRerankSkippedForSingleCandidate(t *testing.T) {
	rr := &fakeReranker{err: errors.New("should not be called")}
	recorder := &telemetryCapture{}
	r := routing.NewRouter(routing.Deps{
		Recorder: recorder,
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}},
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
		Reranker: rr,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true, Explain: true})
	require.NoError(t, err)
	require.False(t, rr.called, "one candidate cannot benefit from reranking")
	require.False(t, resp.GetReranked())
	require.False(t, resp.GetDegraded())
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "reranker skipped (single provider group)")
	require.Equal(t, 0, recorder.sample.RerankCandidateCount)
}

// TestRerankSkipKeepsDegradedPeerAttributable reproduces the wake-86 Q12/HO1
// transient: one healthy provider returns hits while a peer is unreachable, so
// the reranker is skipped for a single hit-bearing group. The response must stay
// attributable (degraded) and the healthy hits must remain discoverable, never a
// clean empty success that hides the routed peer failure.
func TestRerankSkipKeepsDegradedPeerAttributable(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}}
	resolver := staticResolver{
		urls: map[string]string{"cli-health": "http://cli-health.test"},
		errs: map[string]error{"swarm-manager": errors.New("scenario \"swarm-manager\" is not running")},
	}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[{"name":"scenario restart","description":"Restart","score":0.9}]}`},
	}}
	r := routing.NewRouter(routing.Deps{
		Lister:   lister,
		Resolver: resolver,
		Doer:     doer,
		Reranker: &fakeReranker{err: errors.New("reranker must not be invoked for one hit-bearing group")},
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "restart a scenario", All: true, Explain: true})
	require.NoError(t, err)
	require.False(t, resp.GetReranked(), "single hit-bearing group has nothing to rerank")
	require.True(t, resp.GetDegraded(), "an unreachable routed peer must flag the response degraded")

	bySvc := groupsByID(resp.GetGroups())
	require.Equal(t, int32(1), bySvc["cli-health.commands"].GetCount(), "the healthy provider's hit survives")
	require.True(t, bySvc["swarm-manager.records"].GetDegraded(), "the unreachable peer is attributed in its group")
	require.Contains(t, bySvc["swarm-manager.records"].GetNote(), "unreachable")

	// The hit must remain discoverable from the ordinary response: when the
	// reranker is skipped the unified list stays empty by design, so the
	// grouping must carry it. A consumer can never see a bare empty success.
	discoverable := len(resp.GetRanked()) > 0
	for _, g := range resp.GetGroups() {
		discoverable = discoverable || len(g.GetHits()) > 0
	}
	require.True(t, discoverable, "hits must be present in ranked or groups, not lost")

	joined := strings.Join(resp.GetRoutingExplanation(), "\n")
	require.Contains(t, joined, "reranker skipped (single provider group)")
}

func TestRerankTimeoutDegradesBeforeQueryTimeout(t *testing.T) {
	rr := &fakeReranker{blockUntilCancel: true}
	r := routing.NewRouter(routing.Deps{
		Lister:        &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}},
		Resolver:      threeProviderResolver(),
		Doer:          threeProviderDoer(),
		Reranker:      rr,
		QueryTimeout:  2 * time.Second,
		RerankTimeout: 10 * time.Millisecond,
	})

	start := time.Now()
	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true, Explain: true})
	elapsed := time.Since(start)
	require.NoError(t, err)
	require.Less(t, elapsed, 150*time.Millisecond, "rerank timeout should not consume the whole query budget")
	require.True(t, resp.GetDegraded())
	require.False(t, resp.GetReranked())
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "reranker unavailable")
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "context deadline exceeded")
}

func TestRerankBreakerOpensAfterRepeatedFailures(t *testing.T) {
	rr := &fakeReranker{err: errors.New("model killed")}
	recorder := &telemetryCapture{}
	r := routing.NewRouter(routing.Deps{
		Recorder: recorder,
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}},
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
		Reranker: rr,
		RerankBreaker: routing.RerankBreakerConfig{
			FailureThreshold: 2,
			Cooldown:         time.Minute,
		},
	})

	for i := 0; i < 2; i++ {
		resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true, Explain: true})
		require.NoError(t, err)
		require.True(t, resp.GetDegraded())
		require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "reranker unavailable")
	}

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true, Explain: true})
	require.NoError(t, err)
	require.True(t, resp.GetDegraded())
	require.False(t, resp.GetReranked())
	require.Equal(t, 2, rr.calls, "open circuit skips the reranker call")
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "reranker circuit open")
	require.Equal(t, 0, recorder.sample.RerankCandidateCount)
}

func TestRerankBreakerHalfOpenSuccessClosesBreaker(t *testing.T) {
	now := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	rr := &fakeReranker{err: errors.New("model killed"), scoreByID: map[string]float64{
		"scenario restart": 0.8,
		"pt-1":             0.9,
	}}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), swarmRecords()}},
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
		Reranker: rr,
		Now:      func() time.Time { return now },
		RerankBreaker: routing.RerankBreakerConfig{
			FailureThreshold: 1,
			Cooldown:         time.Minute,
		},
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true, Explain: true})
	require.NoError(t, err)
	require.True(t, resp.GetDegraded())

	resp, err = r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true, Explain: true})
	require.NoError(t, err)
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "reranker circuit open")
	require.Equal(t, 1, rr.calls)

	rr.err = nil
	now = now.Add(61 * time.Second)
	resp, err = r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true, Explain: true})
	require.NoError(t, err)
	require.True(t, resp.GetReranked(), "half-open successful probe reranks")
	require.False(t, resp.GetDegraded())

	resp, err = r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true, Explain: true})
	require.NoError(t, err)
	require.True(t, resp.GetReranked(), "success closes the breaker for following queries")
	require.Equal(t, 3, rr.calls)
}

func TestNoRerankerKeepsGroupingOnly(t *testing.T) {
	// No Reranker wired ⇒ the Phase-4/5 behavior is preserved exactly.
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}},
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
	require.NoError(t, err)
	require.False(t, resp.GetReranked())
	require.Empty(t, resp.GetRanked())
	require.False(t, resp.GetDegraded())
	require.NotEmpty(t, resp.GetGroups())
	for _, group := range resp.GetGroups() {
		require.NotEmpty(t, group.GetHits(), "grouped-only responses must preserve provider hit evidence")
	}
}

func TestRerankSkippedWhenNoHits(t *testing.T) {
	// All providers return empty: there is nothing to rerank, so reranked stays
	// false WITHOUT flagging degraded (an empty result set is not a failure).
	rr := &fakeReranker{scoreByID: map[string]float64{}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[]}`},
	}}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     doer,
		Reranker: rr,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
	require.NoError(t, err)
	require.False(t, rr.called, "reranker is not invoked when there are zero candidates")
	require.False(t, resp.GetReranked())
	require.False(t, resp.GetDegraded(), "an empty result set is not a degradation")
}

// --- scope-aware routing (external providers withheld from auto) ------------

// webSearchLive is a SCOPE_EXTERNAL provider (live web search). It must be
// withheld from automatic/classifier routing and reachable only via the
// explicit --all / --type web selectors.
func webSearchLive() *registryv1.ProviderDescriptor {
	return &registryv1.ProviderDescriptor{
		ProviderId:    "web-search.live",
		ProviderGroup: "web-search",
		Bucket:        registryv1.Bucket_BUCKET_KNOW,
		Type:          "web",
		Description:   "Live web search.",
		Scope:         registryv1.Scope_SCOPE_EXTERNAL,
		State:         registryv1.ProviderState_PROVIDER_STATE_ACTIVE,
		Endpoint: httpJSON("web-search", "/vrooli.web_search.v1.livesearch.LiveSearchService/Search",
			`{"query":"{{query}}","limit":{{limit}}}`),
		ResultMapping: &registryv1.ResultMapping{
			ResultsPath: "results", IdField: "url", TitleField: "title", ScoreField: "score",
			SnippetField: "snippet", PathField: "url",
			ScoreScale: registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1,
		},
	}
}

func TestAutoRouteWithholdsExternalScope(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), webSearchLive()}}
	resolver := staticResolver{urls: map[string]string{
		"cli-health": "http://cli-health.test",
		"web-search": "http://web-search.test",
	}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[{"name":"scenario restart","description":"Restart","score":0.9}]}`},
	}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "restart a CLI command", Explain: true})
	require.NoError(t, err)
	require.Contains(t, resp.GetCorporaSearched(), "cli-health.commands")
	require.NotContains(t, resp.GetCorporaSearched(), "web-search.live", "automatic routing must never hit an external provider")
	require.Contains(t, strings.Join(resp.GetRoutingExplanation(), "\n"), "withheld 1 external")
}

func TestAutoRouteWidenStillExcludesExternalScope(t *testing.T) {
	// Even on the widen-on-low-confidence path, the external provider is never
	// in the candidate set, so widening cannot reach it.
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), webSearchLive()}}
	resolver := staticResolver{urls: map[string]string{
		"cli-health": "http://cli-health.test",
		"web-search": "http://web-search.test",
	}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search": {status: 200, body: `{"results":[]}`},
	}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "search for CLI commands on the web"})
	require.NoError(t, err)
	require.NotContains(t, resp.GetCorporaSearched(), "web-search.live")
}

func TestExplicitAllReachesExternalScope(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), webSearchLive()}}
	resolver := staticResolver{urls: map[string]string{
		"cli-health": "http://cli-health.test",
		"web-search": "http://web-search.test",
	}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://cli-health.test/vrooli.cli_health.v1.search.SearchService/Search":         {status: 200, body: `{"results":[]}`},
		"http://web-search.test/vrooli.web_search.v1.livesearch.LiveSearchService/Search": {status: 200, body: `{"results":[{"url":"https://x","title":"X","snippet":"s","score":0.5}]}`},
	}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
	require.NoError(t, err)
	require.Contains(t, resp.GetCorporaSearched(), "web-search.live", "--all reaches external providers")
	require.Contains(t, resp.GetCorporaSearched(), "cli-health.commands")
}

func TestExplicitTypeWebReachesExternalScope(t *testing.T) {
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands(), webSearchLive()}}
	resolver := staticResolver{urls: map[string]string{"web-search": "http://web-search.test"}}
	doer := routeDoer{byURL: map[string]cannedResponse{
		"http://web-search.test/vrooli.web_search.v1.livesearch.LiveSearchService/Search": {status: 200, body: `{"results":[{"url":"https://x","title":"X","snippet":"s","score":0.5}]}`},
	}}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", Types: []string{"web"}})
	require.NoError(t, err)
	require.Equal(t, []string{"web-search.live"}, resp.GetCorporaSearched())
}

func TestConcurrentProviderCallsDoNotShareAcrossPrincipals(t *testing.T) {
	doer := &coalescingDoer{started: make(chan struct{}), release: make(chan struct{})}
	r := routing.NewRouter(routing.Deps{Lister: &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}}, Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}}, Doer: doer})
	errs := make(chan error, 2)
	for _, subject := range []string{"alice", "bob"} {
		ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorAgent, Subject: subject, Verified: true})
		go func() { _, err := r.Query(ctx, &routingv1.QueryRequest{Query: "same", All: true}); errs <- err }()
	}
	<-doer.started
	require.Eventually(t, func() bool { doer.mu.Lock(); defer doer.mu.Unlock(); return doer.calls == 2 }, time.Second, time.Millisecond)
	close(doer.release)
	for range 2 {
		require.NoError(t, <-errs)
	}
}

func TestRegisteredOwnershipUsesOnlyEligibleDescriptors(t *testing.T) {
	for _, query := range []string{"Who owns cli-health?", "which scenario owns cli-health.commands", "Who owns the provider group cli-health?"} {
		t.Run(query, func(t *testing.T) {
			recorder := &telemetryCapture{}
			model := &fakeReranker{}
			r := routing.NewRouter(routing.Deps{Lister: threeProviderLister(), Recorder: recorder, Reranker: model})
			resp, err := r.Query(routing.WithRoutingEvaluation(context.Background()), &routingv1.QueryRequest{Query: query, Explain: true})
			require.NoError(t, err)
			require.False(t, model.called)
			require.Equal(t, "exact_registry_owner", resp.GetRoutingTrace().GetSelectionReason())
			require.Equal(t, []string{"search-hub.registry"}, resp.GetCorporaSearched())
			require.Len(t, resp.GetQueryParts(), 1)
			require.Len(t, resp.QueryParts[0].Evidence, 1)
			require.True(t, strings.HasSuffix(resp.Groups[0].Hits[0].Title, ": cli-health"))
			require.Empty(t, recorder.sample.ProviderResults)
			require.Equal(t, 1, recorder.sample.ResultCount)
		})
	}
}

func TestOwnershipCannotReplaceContentOrExplicitRetrieval(t *testing.T) {
	r := routing.NewRouter(routing.Deps{Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer()})
	for _, req := range []*routingv1.QueryRequest{
		{Query: "Who owns cli-health?", All: true},
		{Query: "Who owns cli-health?", Types: []string{"command"}},
		{Query: "Who owns cli-health?", Group: "cli-health"},
		{Query: "Who owns cli-health and is it running?"},
		{Query: "Who owns group cli-health.commands?"},
		{Query: "Who owns provider cli-health?"},
		{Query: "cli-health.commands"},
		{Query: "Who owns cli-health.commands and how do I run it?"},
	} {
		resp, err := r.Query(context.Background(), req)
		require.NoError(t, err)
		require.NotContains(t, resp.GetCorporaSearched(), "search-hub.registry", req.String())
	}
}

func BenchmarkRegisteredOwnership(b *testing.B) {
	r := routing.NewRouter(routing.Deps{Lister: threeProviderLister()})
	req := &routingv1.QueryRequest{Query: "Who owns cli-health?"}
	for b.Loop() {
		resp, err := r.Query(b.Context(), req)
		if err != nil || len(resp.GetGroups()) != 1 {
			b.Fatal(err)
		}
	}
}

func TestOwnershipRefusesAmbiguousExternalAndExcludedDescriptors(t *testing.T) {
	collision := swarmRecords()
	collision.ProviderId = "cli-health"
	hidden := swarmRecords()
	hidden.Scope = registryv1.Scope_SCOPE_EXTERNAL
	hidden.ProviderId = "cli-health"
	shadow := swarmRecords()
	shadow.Scope = registryv1.Scope_SCOPE_EXTERNAL
	shadow.ProviderId = "search-hub.registry"
	external := cliHealthCommands()
	external.Scope = registryv1.Scope_SCOPE_EXTERNAL
	excluded := cliHealthCommands()
	excluded.RoutingProfile = &registryv1.RoutingProfile{Exclusions: []string{"who owns"}}
	for _, providers := range [][]*registryv1.ProviderDescriptor{{cliHealthCommands(), collision}, {external}, {excluded}, {cliHealthCommands(), hidden}, {cliHealthCommands(), shadow}} {
		r := routing.NewRouter(routing.Deps{Lister: &fakeLister{providers: providers}, Resolver: threeProviderResolver(), Doer: threeProviderDoer()})
		resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "who owns cli-health?"})
		require.NoError(t, err)
		require.NotContains(t, resp.GetCorporaSearched(), "search-hub.registry")
	}
}

type segmentOwner struct{}

func (segmentOwner) Do(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	name := "original"
	switch {
	case strings.Contains(string(body), `"query":"find the build command"`):
		name = "build"
	case strings.Contains(string(body), `"query":"find the test command"`):
		name = "test"
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"results":[{"name":%q,"score":0.9}]}`, name)))}, nil
}

func TestSegmentEvidenceNeverBecomesAnotherPartsPrimaryEvidence(t *testing.T) {
	for _, group := range []string{"", "cli-health"} {
		t.Run("group="+group, func(t *testing.T) {
			r := routing.NewRouter(routing.Deps{Lister: &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}}, Resolver: threeProviderResolver(), Doer: segmentOwner{}})
			resp, err := r.Query(t.Context(), &routingv1.QueryRequest{Query: "find the build command and find the test command", Group: group, Limit: 1})
			require.NoError(t, err)
			require.Len(t, resp.QueryParts, 2)
			for i, derived := range []string{"build", "test"} {
				got := map[string][]routingv1.SearchHitReference_RetrievalSource{}
				for _, ref := range resp.QueryParts[i].Evidence {
					got[ref.HitId] = ref.RetrievalSources
				}
				require.Equal(t, map[string][]routingv1.SearchHitReference_RetrievalSource{
					"original": {routingv1.SearchHitReference_RETRIEVAL_SOURCE_USER_QUERY},
					derived:    {routingv1.SearchHitReference_RETRIEVAL_SOURCE_DERIVED_SEGMENT},
				}, got)
			}
		})
	}
}
