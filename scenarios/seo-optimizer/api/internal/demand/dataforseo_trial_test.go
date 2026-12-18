package demand

import (
	"context"
	"errors"
	"math"
	"net/http"
	"testing"
	"time"
)

type trialStoreFake struct {
	budget       DataForSEOBudget
	state        string
	reservedKind string
	ref          DataForSEOTaskRef
	archived     []KeywordMetric
	reserveCalls int
	unknown      bool
}

func (s *trialStoreFake) ReserveDataForSEOTask(_ context.Context, _ Request, kind string, _ time.Time) (string, error) {
	s.reserveCalls++
	if err := ValidateNextDataForSEOTask(s.budget, kind); err != nil {
		return "", err
	}
	s.reservedKind = kind
	s.state = "reserved"
	s.budget.TaskCount++
	s.budget.SpentUSD += dataForSEOTaskCostUSD
	if kind == dataForSEOVolume {
		s.budget.VolumeTasks++
	} else {
		s.budget.IdeasTasks++
	}
	return "reservation-1", nil
}

func (s *trialStoreFake) CompleteDataForSEOTaskSubmission(_ context.Context, _ string, ref DataForSEOTaskRef) error {
	if s.state != "reserved" || ref.Kind != s.reservedKind {
		return errors.New("invalid state transition")
	}
	s.ref = ref
	s.state = "submitted"
	return nil
}

func (s *trialStoreFake) MarkDataForSEOTaskUnknown(_ context.Context, _ string, _ string, _ *DataForSEOTaskRef) error {
	s.unknown = true
	s.state = "unknown"
	return nil
}

func (s *trialStoreFake) PendingProviderTasks(_ context.Context, _ string, _ int) ([]DataForSEOTaskRef, error) {
	if s.state != "submitted" {
		return nil, nil
	}
	return []DataForSEOTaskRef{s.ref}, nil
}

func (s *trialStoreFake) RecordProviderTaskResults(_ context.Context, id string, metrics []KeywordMetric, _ time.Time) error {
	if s.state != "submitted" || id != s.ref.ID {
		return errors.New("task is not submitted")
	}
	s.archived = append([]KeywordMetric(nil), metrics...)
	s.state = "retrieved"
	return nil
}

type trialAPIFake struct {
	submitCalls int
	fetchCalls  int
	lastKind    string
	fetchData   []KeywordMetric
	submitErr   error
}

func (a *trialAPIFake) submitVolume(_ context.Context, in Request) (DataForSEOTaskRef, error) {
	return a.submit(in, dataForSEOVolume)
}

func (a *trialAPIFake) submitIdeas(_ context.Context, in Request) (DataForSEOTaskRef, error) {
	return a.submit(in, dataForSEOIdeas)
}

func (a *trialAPIFake) submit(in Request, kind string) (DataForSEOTaskRef, error) {
	a.submitCalls++
	a.lastKind = kind
	if a.submitErr != nil {
		return DataForSEOTaskRef{}, a.submitErr
	}
	return DataForSEOTaskRef{ID: "task-1", Kind: kind, TargetLine: in.Line, TargetName: in.Target, Keyword: in.Query, Location: in.Location, Language: in.Language, PeriodStart: time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), SubmittedAt: time.Now().UTC()}, nil
}

func (a *trialAPIFake) fetch(_ context.Context, _ DataForSEOTaskRef) ([]KeywordMetric, error) {
	a.fetchCalls++
	return a.fetchData, nil
}

func validTrialConfig(now time.Time) DataForSEOTrialConfig {
	return DataForSEOTrialConfig{Enabled: true, OperatorSignInReady: true, TrialCreditUSD: 1, PaidBalanceUSD: 0, PaidBalanceKnown: true,
		NoPaymentDetails: true, AutoTopUpDisabled: true, TaskPriceUSD: dataForSEOTaskCostUSD,
		PriceCheckedAt: now.Add(-time.Minute), Login: "test-only", Password: "test-only"}
}

func TestDataForSEOTrialDefaultsClosedAndMissingConfigMakesNoCall(t *testing.T) {
	calls := 0
	transport := roundTripFunc(func(*http.Request) (*http.Response, error) { calls++; return nil, errors.New("unexpected network") })
	client := &http.Client{Transport: transport}
	provider, err := NewDataForSEO("", "", client)
	if err == nil || provider != nil {
		t.Fatal("missing credentials should not create a provider client")
	}
	store := &trialStoreFake{}
	config := DataForSEOTrialConfigFromEnv(func(string) string { return "" })
	gateway := NewDataForSEOTrialGateway(config, store, client)
	if gateway.Status().Available {
		t.Fatal("empty config must be unavailable")
	}
	_, err = gateway.Submit(context.Background(), Request{Line: "O3", Query: "query", Location: "United States", Language: "English"}, dataForSEOVolume)
	if err == nil || calls != 0 || store.reserveCalls != 0 {
		t.Fatalf("disabled gate sent or reserved a request: err=%v network=%d reserve=%d", err, calls, store.reserveCalls)
	}
}

func TestDataForSEOTrialConfigRequiresEveryGate(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct {
		name   string
		change func(*DataForSEOTrialConfig)
	}{
		{"disabled", func(c *DataForSEOTrialConfig) { c.Enabled = false }},
		{"no operator answer", func(c *DataForSEOTrialConfig) { c.OperatorSignInReady = false }},
		{"missing credit", func(c *DataForSEOTrialConfig) { c.TrialCreditUSD = 0 }},
		{"non-finite credit", func(c *DataForSEOTrialConfig) { c.TrialCreditUSD = math.NaN() }},
		{"infinite credit", func(c *DataForSEOTrialConfig) { c.TrialCreditUSD = math.Inf(1) }},
		{"unknown paid balance", func(c *DataForSEOTrialConfig) { c.PaidBalanceKnown = false }},
		{"paid balance", func(c *DataForSEOTrialConfig) { c.PaidBalanceUSD = .01 }},
		{"payment detail gate", func(c *DataForSEOTrialConfig) { c.NoPaymentDetails = false }},
		{"auto top up", func(c *DataForSEOTrialConfig) { c.AutoTopUpDisabled = false }},
		{"price changed", func(c *DataForSEOTrialConfig) { c.TaskPriceUSD = .09 }},
		{"stale price check", func(c *DataForSEOTrialConfig) { c.PriceCheckedAt = now.Add(-2 * time.Hour) }},
		{"missing credentials", func(c *DataForSEOTrialConfig) { c.Password = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := validTrialConfig(now)
			tc.change(&config)
			if config.Status(now).Available {
				t.Fatal("gate should be closed")
			}
		})
	}
}

func TestDataForSEOBudgetEnforcesTaskCountSpendAndTaskMix(t *testing.T) {
	cases := []struct {
		name   string
		budget DataForSEOBudget
		kind   string
		wantOK bool
	}{
		{"first volume", DataForSEOBudget{}, dataForSEOVolume, true},
		{"second volume", DataForSEOBudget{TaskCount: 1, SpentUSD: .06, VolumeTasks: 1}, dataForSEOVolume, true},
		{"one idea after two volumes", DataForSEOBudget{TaskCount: 2, SpentUSD: .12, VolumeTasks: 2}, dataForSEOIdeas, true},
		{"fourth task refused", DataForSEOBudget{TaskCount: 3, SpentUSD: .18, VolumeTasks: 2, IdeasTasks: 1}, dataForSEOVolume, false},
		{"third volume refused", DataForSEOBudget{TaskCount: 2, SpentUSD: .12, VolumeTasks: 2}, dataForSEOVolume, false},
		{"second idea refused", DataForSEOBudget{TaskCount: 1, SpentUSD: .06, IdeasTasks: 1}, dataForSEOIdeas, false},
		{"spend cap refused", DataForSEOBudget{TaskCount: 2, SpentUSD: .15, VolumeTasks: 2}, dataForSEOIdeas, false},
		{"unknown outcome halts grant", DataForSEOBudget{TaskCount: 1, SpentUSD: .06, VolumeTasks: 1, Halted: true}, dataForSEOIdeas, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateNextDataForSEOTask(tc.budget, tc.kind)
			if (err == nil) != tc.wantOK {
				t.Fatalf("ValidateNextDataForSEOTask() error=%v, wantOK=%v", err, tc.wantOK)
			}
		})
	}
}

func TestDataForSEOTrialOneAndMultiStageTransitionsArchiveSourceRows(t *testing.T) {
	now := time.Now().UTC()
	store := &trialStoreFake{}
	api := &trialAPIFake{fetchData: []KeywordMetric{{Keyword: "workflow automation", SeedKeyword: "workflow automation", Name: "monthly_search_volume", Value: floatPtr(123), Unit: "searches/month", Provider: dataForSEOProvider, SourceURL: "https://docs.dataforseo.com/v3/keywords_data/google_ads/search_volume/task_get/", Location: "United States", Language: "English", PeriodStart: timePtr(time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)), PeriodEnd: timePtr(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)), ObservedAt: now, ProviderTaskID: "task-1", ProviderCostUSD: floatPtr(.06)}}}
	gateway := &DataForSEOTrialGateway{config: validTrialConfig(now), store: store, api: api, now: func() time.Time { return now }}
	request := Request{Line: "O3", Target: "N06", Query: "workflow automation", Location: "United States", Language: "English"}
	ref, err := gateway.Submit(context.Background(), request, dataForSEOVolume)
	if err != nil {
		t.Fatal(err)
	}
	if store.state != "submitted" || api.submitCalls != 1 || api.lastKind != dataForSEOVolume || api.fetchCalls != 0 {
		t.Fatalf("unexpected submit transition: state=%s api=%+v", store.state, api)
	}
	metrics, err := gateway.Fetch(context.Background(), "O3", ref.ID)
	if err != nil {
		t.Fatal(err)
	}
	if store.state != "retrieved" || api.fetchCalls != 1 || len(metrics) != 1 || len(store.archived) != 1 {
		t.Fatalf("unexpected fetch/archive transition: state=%s api=%+v archived=%+v", store.state, api, store.archived)
	}
	if metrics[0].Provider != dataForSEOProvider || metrics[0].Value == nil || *metrics[0].Value != 123 || metrics[0].ProviderCostUSD == nil || *metrics[0].ProviderCostUSD != .06 {
		t.Fatalf("provider source result lost provenance: %+v", metrics[0])
	}

	// The single keyword-ideas task is a separate one-stage submit and uses the
	// same shared grant ledger rather than acquiring a fresh limit.
	_, err = gateway.Submit(context.Background(), Request{Line: "O3", Target: "N15", Query: "classroom activity", Location: "United States", Language: "English"}, dataForSEOIdeas)
	if err != nil || store.state != "submitted" || api.lastKind != dataForSEOIdeas || store.budget.TaskCount != 2 {
		t.Fatalf("unexpected keyword-ideas transition: err=%v store=%+v api=%+v", err, store, api)
	}
}

func TestDataForSEOTrialBudgetRefusalPreventsProviderCall(t *testing.T) {
	now := time.Now().UTC()
	store := &trialStoreFake{budget: DataForSEOBudget{TaskCount: 3, SpentUSD: .18, VolumeTasks: 2, IdeasTasks: 1}}
	api := &trialAPIFake{}
	gateway := &DataForSEOTrialGateway{config: validTrialConfig(now), store: store, api: api, now: func() time.Time { return now }}
	_, err := gateway.Submit(context.Background(), Request{Line: "O3", Query: "extra", Location: "United States", Language: "English"}, dataForSEOVolume)
	if err == nil || api.submitCalls != 0 {
		t.Fatalf("budget refusal must happen before provider call; err=%v calls=%d", err, api.submitCalls)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func floatPtr(v float64) *float64    { return &v }
func timePtr(v time.Time) *time.Time { return &v }
