package routing_test

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	"google.golang.org/protobuf/types/known/durationpb"

	"search-hub/internal/routing"
)

type statusDoer struct {
	body        string
	err         error
	statusCalls int
	searchCalls int
}

type parallelStatusDoer struct {
	mu        sync.Mutex
	delay     time.Duration
	active    int
	maxActive int
}

func (d *parallelStatusDoer) Do(req *http.Request) (*http.Response, error) {
	if !strings.HasSuffix(req.URL.Path, "/status") {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"results":[]}`)), Header: make(http.Header)}, nil
	}
	d.mu.Lock()
	d.active++
	if d.active > d.maxActive {
		d.maxActive = d.active
	}
	d.mu.Unlock()
	time.Sleep(d.delay)
	d.mu.Lock()
	d.active--
	d.mu.Unlock()
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"point_count":1}`)), Header: make(http.Header)}, nil
}

func (d *statusDoer) Do(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Path, "/status") {
		d.statusCalls++
	} else {
		d.searchCalls++
	}
	if d.err != nil {
		return nil, d.err
	}
	body := d.body
	if body == "" {
		body = `{"results":[]}`
	}
	return &http.Response{
		StatusCode: 200,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}, nil
}

func providerWithStatus(body string) *registryv1.ProviderDescriptor {
	p := cliHealthCommands()
	p.StatusEndpoint = httpJSON("cli-health", "/status", "{}")
	return p
}

// recordingRecorder captures the samples the router emits so telemetry wiring
// is testable without the metrics store.
type recordingRecorder struct {
	samples []routing.TelemetrySample
}

func (r *recordingRecorder) Record(_ context.Context, s routing.TelemetrySample) error {
	r.samples = append(r.samples, s)
	return nil
}

// TestQueryRecordsTelemetry [REQ:REQ-P1-003]
func TestQueryRecordsTelemetry(t *testing.T) {
	rec := &recordingRecorder{}
	r := routing.NewRouter(routing.Deps{
		Lister:   threeProviderLister(),
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
		Recorder: rec,
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "restart a scenario", All: true})
	require.NoError(t, err)
	require.Len(t, rec.samples, 1, "one query records exactly one telemetry sample")

	s := rec.samples[0]
	require.NotEmpty(t, s.QueryHash)
	require.NotContains(t, s.QueryHash, "restart", "query text is hashed, never stored raw")
	require.ElementsMatch(t, []string{"command", "component", "record"}, s.RoutedTypes)
	// cli-health(1) + ui-health(1) + swarm-manager(1) = 3 hits across the fan-out.
	require.Equal(t, 3, s.ResultCount)
	require.Equal(t, 1, s.ProviderResults["cli-health.commands"].HitCount)
	require.GreaterOrEqual(t, s.ProviderResults["cli-health.commands"].LatencyMs, int64(0))
	require.Equal(t, resp.GetLatencyMs(), s.LatencyMs)
	require.False(t, s.Reranked)
	require.Equal(t, "explicit_all", s.RoutingMode)
	require.Equal(t, 3, s.EligibleProviderCount)
	require.Equal(t, 3, s.SelectedProviderCount)
	require.Equal(t, 3, s.SelectedLeafCount)
	require.Zero(t, s.WidenedLeafCount)
	require.False(t, s.FanoutWidthBoundReached)
	require.Zero(t, s.WithheldExternalCount)
	require.Zero(t, s.QueuedProviderCount)
	require.Empty(t, s.ResponseDegradeReason)
}

// TestQueryRecordsZeroResultAndDegraded [REQ:REQ-P1-003]
func TestQueryRecordsZeroResultAndDegraded(t *testing.T) {
	rec := &recordingRecorder{}
	// One provider, resolvable but the HTTP call errors ⇒ degraded, zero hits.
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}},
		Resolver: threeProviderResolver(),
		Doer:     routeDoer{byURL: map[string]cannedResponse{}}, // no canned response ⇒ transport error
		Recorder: rec,
	})

	_, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
	require.NoError(t, err)
	require.Len(t, rec.samples, 1)
	require.Equal(t, 0, rec.samples[0].ResultCount)
	require.True(t, rec.samples[0].Degraded)
	provider := rec.samples[0].ProviderResults["cli-health.commands"]
	require.True(t, provider.Degraded)
	require.Equal(t, "other", provider.DegradeReason)
	require.Equal(t, "provider_leg,zero_result", rec.samples[0].ResponseDegradeReason)
}

func TestResponseDegradeReasonClassifiesCoexistingCauses(t *testing.T) {
	groups := []*routingv1.ProviderResultGroup{{ProviderId: "down", Degraded: true}}
	require.Equal(t, "router_selection_fallback,reranker_down,provider_leg,zero_result",
		routing.ResponseDegradeReason(true, true, "", groups, 0))
}

func TestQueryNoRecorderIsNoop(t *testing.T) {
	// No Recorder wired ⇒ Query still succeeds (telemetry is optional).
	r := routing.NewRouter(routing.Deps{
		Lister:   threeProviderLister(),
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
	})
	_, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "x", All: true})
	require.NoError(t, err)
}

func TestStatusReportsProviderHealthAndModels(t *testing.T) {
	// swarm-manager is unreachable; cli-health + ui-health resolve.
	resolver := staticResolver{
		urls: map[string]string{"cli-health": "http://cli-health.test", "ui-health": "http://ui-health.test"},
		errs: map[string]error{"swarm-manager": errors.New("not running")},
	}
	rrk := &fakeReranker{err: errors.New("reranker model down")} // Available ⇒ false
	r := routing.NewRouter(routing.Deps{
		Lister:   threeProviderLister(),
		Resolver: resolver,
		Doer:     threeProviderDoer(),
		Reranker: rrk,
	})

	st, err := r.Status(context.Background())
	require.NoError(t, err)
	require.Len(t, st.GetProviders(), 3)

	byID := map[string]*routingv1.ProviderHealth{}
	for _, h := range st.GetProviders() {
		byID[h.GetProviderId()] = h
	}
	require.True(t, byID["cli-health.commands"].GetReachable())
	require.False(t, byID["cli-health.commands"].GetDegraded())
	require.False(t, byID["swarm-manager.records"].GetReachable())
	require.True(t, byID["swarm-manager.records"].GetDegraded())
	require.Contains(t, byID["swarm-manager.records"].GetReachability(), "unreachable")

	require.False(t, st.GetClassifierAvailable(), "the interactive LLM classifier is retired")
	require.False(t, st.GetRerankerAvailable())
}

func TestProviderStatusProbesOnlyTheExactActiveProvider(t *testing.T) {
	selected := providerWithStatus(`{"activeGeneration":"gen-7","sourceFiles":3,"state":"ready"}`)
	selected.ProviderId = "cli-health.commands"
	other := providerWithStatus(`{"activeGeneration":"other","sourceFiles":9,"state":"ready"}`)
	other.ProviderId = "ui-health.surfaces"
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{selected, other}}
	doer := &statusDoer{body: `{"activeGeneration":"gen-7","sourceFiles":3,"state":"ready"}`}
	var logs strings.Builder
	r := routing.NewRouter(routing.Deps{
		Lister: lister,
		Resolver: staticResolver{urls: map[string]string{
			"cli-health": "http://cli-health.test",
			"ui-health":  "http://ui-health.test",
		}},
		Doer:   doer,
		Now:    func() time.Time { return time.Date(2026, 11, 24, 2, 0, 0, 0, time.UTC) },
		Logger: log.New(&logs, "", 0),
	})

	resp, err := r.ProviderStatus(context.Background(), " cli-health.commands ")
	require.NoError(t, err)
	require.Equal(t, "cli-health.commands", resp.GetProviderId())
	require.Equal(t, "gen-7", resp.GetHealth().GetActiveGeneration())
	require.True(t, resp.GetHealth().GetReachable())
	filter := lister.lastListFilter()
	require.Equal(t, int32(registryv1.ProviderState_PROVIDER_STATE_ACTIVE), filter.State)
	require.Equal(t, "cli-health.commands", filter.ProviderID)
	_, err = r.ProviderStatus(context.Background(), "cli-health.commands")
	require.NoError(t, err)
	require.Equal(t, 2, doer.statusCalls, "each selected-provider status request performs a fresh probe")
	require.Equal(t, time.Date(2026, 11, 24, 2, 0, 0, 0, time.UTC), resp.GetObservedAt().AsTime())
	require.Equal(t, 2, strings.Count(logs.String(), `provider_id="cli-health.commands"`))
	require.NotContains(t, logs.String(), `provider_id="ui-health.surfaces"`)
}

func TestProviderStatusLogsSuccessfulProbeWithUsableTimestamp(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	p := providerWithStatus(`{"last_indexed_at":"2026-12-22T11:59:00Z","point_count":4}`)
	p.ProviderId = "cli-health.commands"
	var logs strings.Builder
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{p}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     &statusDoer{body: `{"last_indexed_at":"2026-12-22T11:59:00Z","point_count":4}`},
		Logger:   log.New(&logs, "", 0),
		Now:      func() time.Time { return now },
	})

	resp, err := r.ProviderStatus(context.Background(), "cli-health.commands")
	require.NoError(t, err)
	require.Equal(t, "1m0s", resp.GetHealth().GetIndexAge())
	require.False(t, resp.GetHealth().GetDegraded())
	require.Regexp(t, `search_hub_status_probe provider_id="cli-health\.commands" probe_id="sh2-status-[0-9a-f]+" effective_timeout_ms=2000 elapsed_ms=\d+ terminal_class="success" usable_timestamp=true`, logs.String())
}

func TestProviderStatusLogsDeadlineAndKeepsFreshnessUnknown(t *testing.T) {
	p := providerWithStatus("")
	p.ProviderId = "cli-health.commands"
	var logs strings.Builder
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{p}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     &statusDoer{err: context.DeadlineExceeded},
		Logger:   log.New(&logs, "", 0),
	})

	resp, err := r.ProviderStatus(context.Background(), "cli-health.commands")
	require.NoError(t, err, "a nested provider deadline remains a degraded provider result")
	require.Equal(t, "unreported: status probe failed: context deadline exceeded", resp.GetHealth().GetIndexAge())
	require.True(t, resp.GetHealth().GetDegraded())
	require.Contains(t, resp.GetHealth().GetDegradedStages(), "provider_status_unavailable")
	require.Regexp(t, `search_hub_status_probe provider_id="cli-health\.commands" probe_id="sh2-status-[0-9a-f]+" effective_timeout_ms=2000 elapsed_ms=\d+ terminal_class="deadline" usable_timestamp=false`, logs.String())
}

func TestProviderStatusRejectsMissingOrInactiveProvider(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}},
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
	})
	_, err := r.ProviderStatus(context.Background(), " ")
	var invalid routing.ErrInvalidProviderStatusRequest
	require.ErrorAs(t, err, &invalid)
	_, err = r.ProviderStatus(context.Background(), "not.registered")
	var notFound routing.ErrProviderStatusNotFound
	require.ErrorAs(t, err, &notFound)
}

func TestStatusProbesProvidersConcurrently(t *testing.T) {
	p1 := providerWithStatus("")
	p1.ProviderId = "cli-health.commands"
	p2 := providerWithStatus("")
	p2.ProviderId = "ui-health.surfaces"
	doer := &parallelStatusDoer{delay: 120 * time.Millisecond}
	r := routing.NewRouter(routing.Deps{
		Lister: &fakeLister{providers: []*registryv1.ProviderDescriptor{p1, p2}},
		Resolver: staticResolver{urls: map[string]string{
			"cli-health": "http://cli-health.test",
			"ui-health":  "http://ui-health.test",
		}},
		Doer: doer,
	})
	start := time.Now()
	_, err := r.Status(context.Background())
	require.NoError(t, err)
	require.Less(t, time.Since(start), 210*time.Millisecond, "status must be bounded by the slowest provider probe")
	doer.mu.Lock()
	maxActive := doer.maxActive
	doer.mu.Unlock()
	require.Equal(t, 2, maxActive, "both provider probes should overlap")
}

func TestStatusBoundsProbeConcurrencyAndCachesWarmReads(t *testing.T) {
	providers := make([]*registryv1.ProviderDescriptor, 0, 4)
	for i := 0; i < 4; i++ {
		p := providerWithStatus("")
		p.ProviderId = "cli-health.commands-" + string(rune('a'+i))
		providers = append(providers, p)
	}
	doer := &parallelStatusDoer{delay: 40 * time.Millisecond}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: providers},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     doer, Concurrency: 2,
	})
	_, err := r.Status(context.Background())
	require.NoError(t, err)
	doer.mu.Lock()
	maxActive := doer.maxActive
	doer.mu.Unlock()
	require.LessOrEqual(t, maxActive, 2, "status probes must respect router concurrency")
	_, err = r.Status(context.Background())
	require.NoError(t, err)
	doer.mu.Lock()
	maxActive = doer.maxActive
	doer.mu.Unlock()
	require.LessOrEqual(t, maxActive, 2)
}

func TestStatusReportsProbedIndexAgeAndPointCount(t *testing.T) {
	now := time.Date(2026, 8, 12, 8, 0, 0, 0, time.UTC)
	doer := &statusDoer{body: `{"last_indexed_at":"2026-08-12T07:30:00Z","point_count":42}`}
	p := providerWithStatus(doer.body)
	p.IndexTimestampField = "last_indexed_at"
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{p}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     doer,
		Now:      func() time.Time { return now },
	})

	st, err := r.Status(context.Background())
	require.NoError(t, err)
	require.Len(t, st.GetProviders(), 1)
	h := st.GetProviders()[0]
	require.Equal(t, "endpoint resolved", h.GetReachability())
	require.Equal(t, "30m0s", h.GetIndexAge())
	require.Equal(t, int64(42), h.GetPointCount())
	require.Equal(t, "2026-08-12T07:30:00Z", h.GetLastIndexedAt().AsTime().Format(time.RFC3339))
	require.Equal(t, 1, doer.statusCalls)
}

func TestStatusMapsTypedProviderIndexState(t *testing.T) {
	now := time.Unix(1787139260, 0).UTC().Add(5 * time.Minute)
	doer := &statusDoer{body: `{"activeGeneration":"g7","state":"updating","sourceFiles":"100","searchDocuments":"80","semanticCards":"60","graphFacts":"40","lastReconcileAtUnix":"1787139260","degradedStages":["semantic"],"drifted":true}`}
	p := providerWithStatus(doer.body)
	p.IndexTimestampField = "lastReconcileAtUnix"
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{p}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     doer, Now: func() time.Time { return now },
	})

	status, err := r.Status(context.Background())
	require.NoError(t, err)
	health := status.GetProviders()[0]
	require.Equal(t, "g7", health.GetActiveGeneration())
	require.Equal(t, int64(100), health.GetSourceFiles())
	require.Equal(t, int64(80), health.GetPointCount())
	require.Equal(t, int64(60), health.GetSemanticCards())
	require.Equal(t, int64(40), health.GetGraphFacts())
	require.Equal(t, "updating", health.GetIndexState())
	require.Equal(t, []string{"semantic"}, health.GetDegradedStages())
	require.True(t, health.GetDrifted())
	require.True(t, health.GetDegraded())
	require.Equal(t, "5m0s", health.GetIndexAge())
}

func TestStatusMapsConversationProviderOperationalStates(t *testing.T) {
	now := time.Date(2026, 9, 4, 20, 5, 0, 0, time.UTC)
	cases := []struct {
		name             string
		state            string
		degradations     string
		wantDegraded     bool
		wantEligible     bool
		wantDrifted      bool
		wantDegradedText string
	}{
		{name: "healthy", state: "CONVERSATION_INDEX_STATE_READY", wantEligible: true},
		{name: "not ready", state: "NOT_READY", wantDegraded: true, wantEligible: true},
		{name: "lexical only", state: "CONVERSATION_INDEX_STATE_DEGRADED", degradations: `,"degradations":[{"reason":"CONVERSATION_SEARCH_DEGRADATION_REASON_SEMANTIC_UNAVAILABLE","detail":"semantic unavailable","retryable":true}]`, wantDegraded: true, wantEligible: true, wantDegradedText: "semantic unavailable"},
		{name: "stale", state: "CONVERSATION_INDEX_STATE_STALE", wantDegraded: true, wantEligible: false},
		{name: "reindexing", state: "CONVERSATION_INDEX_STATE_BUILDING", wantDegraded: true, wantEligible: true},
		{name: "schema mismatch", state: "CONVERSATION_INDEX_STATE_LAYOUT_MISMATCH", wantDegraded: true, wantEligible: true, wantDrifted: true},
		{name: "unavailable", state: "CONVERSATION_INDEX_STATE_UNAVAILABLE", wantDegraded: true, wantEligible: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"state":"` + tc.state + `","activeGeneration":"g7","lastIndexedAt":"2026-09-04T20:00:00Z","coverage":{"catalogDocuments":"8","lexicalDocuments":"8","semanticDocuments":"5"}` + tc.degradations + `}`
			doer := &statusDoer{body: body}
			p := providerWithStatus(body)
			p.IndexTimestampField = "lastIndexedAt"
			p.Lifecycle = registryv1.Lifecycle_LIFECYCLE_PRODUCTION
			r := routing.NewRouter(routing.Deps{
				Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{p}},
				Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
				Doer:     doer, Now: func() time.Time { return now },
			})
			status, err := r.Status(context.Background())
			require.NoError(t, err)
			health := status.GetProviders()[0]
			require.Equal(t, tc.state, health.GetIndexState())
			require.Equal(t, int64(8), health.GetPointCount())
			require.Equal(t, tc.wantDegraded, health.GetDegraded())
			require.Equal(t, tc.wantEligible, health.GetAutomaticEligible())
			require.Equal(t, tc.wantDrifted, health.GetDrifted())
			if tc.wantDegradedText != "" {
				require.Contains(t, strings.Join(health.GetDegradedStages(), " "), tc.wantDegradedText)
			}
		})
	}
}

// TestStatusExcludesProviderPastFreshnessBudget [REQ:REQ-P0-007]
func TestStatusExcludesProviderPastFreshnessBudget(t *testing.T) {
	now := time.Date(2026, 8, 12, 8, 0, 0, 0, time.UTC)
	doer := &statusDoer{body: `{"last_indexed_at":"2026-08-12T07:30:00Z","point_count":42}`}
	p := providerWithStatus(doer.body)
	p.Lifecycle = registryv1.Lifecycle_LIFECYCLE_PRODUCTION
	p.FreshnessBudget = durationpb.New(15 * time.Minute)
	peer := providerWithStatus("")
	peer.ProviderId = "cli-health.docs"
	peer.Lifecycle = p.Lifecycle
	peer.FreshnessBudget = durationpb.New(30 * time.Minute)
	r := routing.NewRouter(routing.Deps{
		Lister:      &fakeLister{providers: []*registryv1.ProviderDescriptor{p, peer}},
		Resolver:    staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Concurrency: 1, Doer: doer, Now: func() time.Time { return now },
	})

	st, err := r.Status(context.Background())
	require.NoError(t, err)
	require.Len(t, st.Providers, 2)
	byID := map[string]*routingv1.ProviderHealth{}
	for _, h := range st.Providers {
		byID[h.ProviderId] = h
	}
	current := byID[peer.ProviderId]
	require.True(t, current.GetAutomaticEligible())
	require.False(t, current.GetDegraded())
	h := byID[p.ProviderId]
	require.True(t, h.GetReachable())
	require.True(t, h.GetDegraded())
	require.Contains(t, h.GetDegradedStages(), "provider_index_stale")
	require.False(t, h.GetAutomaticEligible())
	require.Contains(t, h.GetAutomaticExclusionReason(), "stale index")
	require.Contains(t, h.GetAutomaticExclusionReason(), "15m0s")
	require.Equal(t, "15m0s", h.GetFreshnessBudget())
}

func TestStatusReportsExplicitIndexAgeAbsence(t *testing.T) {
	tests := []struct {
		name  string
		body  string
		err   error
		field string
		want  string
	}{
		{name: "future index timestamp", body: `{"last_indexed_at":"2999-01-01T00:00:00Z"}`, want: "unreported: provider index timestamp is in the future"},
		{name: "no timestamp is unreported", body: `{"point_count":9}`, want: "unreported: status response has no usable declared index timestamp"},
		{name: "declared timestamp does not borrow another key", body: `{"last_indexed_at":"2026-08-12T07:30:00Z","point_count":9}`, field: "indexedAt", want: "unreported: status response has no usable declared index timestamp"},
		{name: "probe timeout is unreported", err: context.DeadlineExceeded, want: "unreported: status probe failed: context deadline exceeded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := providerWithStatus(tt.body)
			p.IndexTimestampField = tt.field
			r := routing.NewRouter(routing.Deps{
				Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{p}},
				Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
				Doer:     &statusDoer{body: tt.body, err: tt.err},
			})
			st, err := r.Status(context.Background())
			require.NoError(t, err)
			health := st.GetProviders()[0]
			require.Equal(t, tt.want, health.GetIndexAge())
			require.True(t, health.GetDegraded(), "unreported declared status must not look healthy")
			require.Contains(t, health.GetDegradedStages(), "provider_status_unavailable")
		})
	}
}

func TestStatusReportsMissingStatusEndpointAsNotApplicable(t *testing.T) {
	p := providerWithStatus("")
	p.StatusEndpoint = nil
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{p}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     &statusDoer{},
	})

	st, err := r.Status(context.Background())
	require.NoError(t, err)
	require.Equal(t, "not_applicable: provider has no status_endpoint", st.GetProviders()[0].GetIndexAge())
}

func TestStatusProbeDoesNotRunOnQueryPath(t *testing.T) {
	doer := &statusDoer{}
	p := providerWithStatus("")
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{p}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}},
		Doer:     doer,
	})

	_, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "probe", All: true})
	require.NoError(t, err)
	require.Zero(t, doer.statusCalls)
	require.Equal(t, 1, doer.searchCalls)
}

func TestStatusNoModelsWiredReportsUnavailable(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{cliHealthCommands()}},
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
	})
	st, err := r.Status(context.Background())
	require.NoError(t, err)
	require.False(t, st.GetClassifierAvailable(), "no classifier wired ⇒ unavailable")
	require.False(t, st.GetRerankerAvailable(), "no reranker wired ⇒ unavailable")
	require.Len(t, st.GetProviders(), 1)
	require.True(t, st.GetProviders()[0].GetReachable())
}

func TestStatusListerErrorPropagates(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{err: errors.New("db down")},
		Resolver: threeProviderResolver(),
		Doer:     threeProviderDoer(),
	})
	_, err := r.Status(context.Background())
	require.Error(t, err, "a registry read failure is a real error (unlike per-provider failures)")
}

func TestTelemetrySeparatesInternalWorkFromInteractiveQueries(t *testing.T) {
	ctx := t.Context()
	for _, tt := range []struct {
		ctx         context.Context
		query, mode string
	}{
		{ctx, "Who owns cli-health?", "automatic"},
		{routing.WithRoutingEvaluation(ctx), "Who owns cli-health?", "routing_evaluation"},
		{routing.WithRoutingEvaluation(ctx), "CLI command", "routing_evaluation"},
		{routing.WithBackgroundEvaluation(ctx), "CLI command", "background_evaluation"},
		{routing.WithRecoveryProbe(ctx), "CLI command", "recovery"},
		{ctx, "cli-health.commands", "automatic"},
	} {
		rec := &recordingRecorder{}
		r := routing.NewRouter(routing.Deps{Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(), Recorder: rec})
		_, err := r.Query(tt.ctx, &routingv1.QueryRequest{Query: tt.query})
		require.NoError(t, err)
		require.Len(t, rec.samples, 1)
		require.Equal(t, tt.mode, rec.samples[0].RoutingMode)
		require.Empty(t, rec.samples[0].ResponseDegradeReason)
	}
}

func TestFleetStatusRechecksRegistryAndFreshnessBeforeReusingProbe(t *testing.T) {
	now := time.Date(2026, 8, 12, 8, 0, 0, 0, time.UTC)
	p := providerWithStatus("")
	p.FreshnessBudget = durationpb.New(2 * time.Second)
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{p}}
	doer := &statusDoer{body: `{"last_indexed_at":"2026-08-12T08:00:00Z","point_count":42}`}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}}, Doer: doer, Now: func() time.Time { return now }})
	read := func() *routingv1.ProviderHealth {
		st, err := r.Status(t.Context())
		require.NoError(t, err)
		require.Len(t, st.Providers, 1)
		return st.Providers[0]
	}
	require.True(t, read().AutomaticEligible)
	now = now.Add(3 * time.Second)
	warm := read()
	require.Equal(t, 1, doer.statusCalls)
	require.Equal(t, "3s", warm.IndexAge)
	require.False(t, warm.AutomaticEligible)
	require.True(t, warm.Degraded)
	p.IndexTimestampField = "other"
	require.True(t, read().Degraded)
	require.Equal(t, 2, doer.statusCalls)
	lister.providers = nil
	st, err := r.Status(t.Context())
	require.NoError(t, err)
	require.Empty(t, st.Providers)
	lister.err = errors.New("registry unavailable")
	_, err = r.Status(t.Context())
	require.ErrorIs(t, err, lister.err)
}

func TestFleetStatusNeverCachesFailedProbeOrCancelledRequest(t *testing.T) {
	doer := &statusDoer{err: errors.New("owner offline")}
	r := routing.NewRouter(routing.Deps{
		Lister:   &fakeLister{providers: []*registryv1.ProviderDescriptor{providerWithStatus("")}},
		Resolver: staticResolver{urls: map[string]string{"cli-health": "http://cli-health.test"}}, Doer: doer})
	first, err := r.Status(t.Context())
	require.NoError(t, err)
	require.True(t, first.Providers[0].Degraded)
	doer.err = nil
	doer.body = `{"last_indexed_at":"2026-08-12T08:00:00Z","point_count":42}`
	second, err := r.Status(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 42, second.Providers[0].PointCount)
	require.Equal(t, 2, doer.statusCalls)
	// A newer explicit failure must also retire a previously healthy observation.
	doer.err = errors.New("owner stopped")
	selected, err := r.ProviderStatus(t.Context(), "cli-health.commands")
	require.NoError(t, err)
	require.True(t, selected.Health.Degraded)
	third, err := r.Status(t.Context())
	require.NoError(t, err)
	require.True(t, third.Providers[0].Degraded)
	require.Equal(t, 4, doer.statusCalls)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = r.Status(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

func TestFleetObservationsFollowCallerAddressAndExpiry(t *testing.T) {
	now := time.Date(2026, 8, 12, 8, 0, 0, 0, time.UTC)
	p := providerWithStatus("")
	lister := &fakeLister{providers: []*registryv1.ProviderDescriptor{p}}
	resolver := staticResolver{urls: map[string]string{"cli-health": "http://first.test"}}
	doer := &statusDoer{}
	r := routing.NewRouter(routing.Deps{Lister: lister, Resolver: resolver, Doer: doer, Now: func() time.Time { return now }})
	check := func(subject string, want int) {
		t.Helper()
		ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: subject, Verified: true})
		for range 2 {
			st, err := r.Status(ctx)
			require.NoError(t, err)
			require.EqualValues(t, want, st.Providers[0].PointCount)
			require.Equal(t, want, doer.statusCalls)
		}
	}
	doer.body = `{"last_indexed_at":"2026-08-12T08:00:00Z","point_count":1}`
	check("one", 1)
	doer.body = `{"last_indexed_at":"2026-08-12T08:00:00Z","point_count":2}`
	check("two", 2)
	resolver.urls["cli-health"] = "http://second.test"
	doer.body = `{"last_indexed_at":"2026-08-12T08:00:00Z","point_count":3}`
	check("two", 3)
	now = now.Add(5 * time.Second)
	doer.body = `{"last_indexed_at":"2026-08-12T08:00:00Z","point_count":4}`
	check("two", 4)
	lister.providers = nil
	_, err := r.Status(t.Context())
	require.NoError(t, err)
	lister.providers = []*registryv1.ProviderDescriptor{p}
	doer.body = `{"last_indexed_at":"2026-08-12T08:00:00Z","point_count":5}`
	check("two", 5)
}
