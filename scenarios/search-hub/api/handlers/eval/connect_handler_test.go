package eval_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/connectx"
	connectxtest "github.com/vrooli/api-core/connectxtest"

	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval"
	evalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval/eval_v1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"

	handler "search-hub/handlers/eval"
	internaleval "search-hub/internal/eval"
	internalregistry "search-hub/internal/registry"
	internalrouting "search-hub/internal/routing"
)

// fakeStore is a hand-written eval.Store fake. The real persistence path is
// covered by internal/eval/store_test.go; here we assert the handler's
// orchestration and error translation.
type fakeStore struct {
	suites     map[string]*evalv1.EvalSuite
	runs       map[string]*evalv1.EvalRun
	appended   []*evalv1.EvalRun
	batchCalls int
	batchErr   error
	upsertErr  error
	validation *internaleval.CorpusValidationRecord
}

func newFakeStore() *fakeStore {
	return &fakeStore{suites: map[string]*evalv1.EvalSuite{}, runs: map[string]*evalv1.EvalRun{}}
}

func (f *fakeStore) UpsertSuite(_ context.Context, s *evalv1.EvalSuite) (bool, error) {
	if f.upsertErr != nil {
		return false, f.upsertErr
	}
	_, existed := f.suites[s.GetSuiteId()]
	f.suites[s.GetSuiteId()] = s
	return !existed, nil
}

func (f *fakeStore) ListSuites(_ context.Context, filter internaleval.ListSuitesFilter) ([]*evalv1.EvalSuite, error) {
	out := []*evalv1.EvalSuite{}
	for _, s := range f.suites {
		if filter.ProviderID == "" || s.GetProviderId() == filter.ProviderID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeStore) GetSuite(_ context.Context, id string) (*evalv1.EvalSuite, error) {
	if s, ok := f.suites[id]; ok {
		return s, nil
	}
	return nil, internaleval.ErrSuiteNotFound{SuiteID: id}
}

func (f *fakeStore) DeleteSuite(_ context.Context, id string) error {
	if _, ok := f.suites[id]; !ok {
		return internaleval.ErrSuiteNotFound{SuiteID: id}
	}
	delete(f.suites, id)
	return nil
}

func (f *fakeStore) AppendRun(_ context.Context, run *evalv1.EvalRun) error {
	f.appended = append(f.appended, run)
	f.runs[run.GetRunId()] = run
	return nil
}

func (f *fakeStore) AppendRuns(_ context.Context, runs []*evalv1.EvalRun) error {
	f.batchCalls++
	if f.batchErr != nil {
		return f.batchErr
	}
	// Validate the whole batch before mutating the fake, matching the atomic
	// contract required of production Store implementations.
	for _, run := range runs {
		if run == nil || strings.TrimSpace(run.GetRunId()) == "" {
			return errors.New("invalid run in batch")
		}
		if _, exists := f.runs[run.GetRunId()]; exists {
			return fmt.Errorf("duplicate run id %q", run.GetRunId())
		}
	}
	for _, run := range runs {
		f.appended = append(f.appended, run)
		f.runs[run.GetRunId()] = run
	}
	return nil
}

func (f *fakeStore) ListRuns(_ context.Context, filter internaleval.ListRunsFilter) ([]*evalv1.EvalRun, error) {
	out := []*evalv1.EvalRun{}
	for _, r := range f.runs {
		if r.GetSuiteId() == filter.SuiteID && (filter.Tag == "" || r.GetTag() == filter.Tag) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeStore) GetRun(_ context.Context, id string) (*evalv1.EvalRun, error) {
	if r, ok := f.runs[id]; ok {
		return r, nil
	}
	return nil, internaleval.ErrRunNotFound{RunID: id}
}

func (f *fakeStore) LatestCorpusValidation(context.Context, string) (*internaleval.CorpusValidationRecord, error) {
	return f.validation, nil
}

// fakeRunner returns a canned run (or error) and records its inputs.
type fakeRunner struct {
	out      *evalv1.EvalRun
	err      error
	lastTag  string
	lastID   string
	lastLim  int32
	gotSuite *evalv1.EvalSuite
}

type failingStrategyRunner struct {
	failName string
	calls    []string
}

func (f *failingStrategyRunner) Run(context.Context, *evalv1.EvalSuite, string, int32) (*evalv1.EvalRun, error) {
	return nil, errors.New("ordinary runner should not be used")
}

func (f *failingStrategyRunner) RunWithStrategy(_ context.Context, suite *evalv1.EvalSuite, tag string, _ int32, strategyName string) (*evalv1.EvalRun, error) {
	f.calls = append(f.calls, strategyName)
	if strategyName == f.failName {
		return nil, errors.New("simulated late-arm provider failure")
	}
	return &evalv1.EvalRun{RunId: fmt.Sprintf("run-%s", strategyName), SuiteId: suite.GetSuiteId(), Tag: tag}, nil
}

func (f *fakeRunner) Run(_ context.Context, suite *evalv1.EvalSuite, tag string, limit int32) (*evalv1.EvalRun, error) {
	f.gotSuite = suite
	f.lastTag = tag
	f.lastID = suite.GetSuiteId()
	f.lastLim = limit
	if f.err != nil {
		return nil, f.err
	}
	return f.out, nil
}

func newClient(t *testing.T, store internaleval.Store, runner handler.Runner) evalconnect.EvalServiceClient {
	t.Helper()
	logger, _ := connectxtest.NewLogger(t)
	path, h := evalconnect.NewEvalServiceHandler(handler.NewConnectHandler(handler.Deps{Store: store, Runner: runner, Logger: logger}))
	server := connectxtest.StartTestServer(t, connectx.ServiceMount{Path: path, Handler: h})
	return evalconnect.NewEvalServiceClient(server.Client(), server.URL)
}

func newComposedClient(t *testing.T, store internaleval.Store, registry internalregistry.Store, providerDirect, federated handler.Runner) evalconnect.EvalServiceClient {
	t.Helper()
	logger, _ := connectxtest.NewLogger(t)
	path, h := evalconnect.NewEvalServiceHandler(handler.NewConnectHandler(handler.Deps{
		Store: store, Registry: registry, Runner: providerDirect, Federated: federated, Logger: logger,
	}))
	server := connectxtest.StartTestServer(t, connectx.ServiceMount{Path: path, Handler: h})
	return evalconnect.NewEvalServiceClient(server.Client(), server.URL)
}

func newOrphanClient(t *testing.T, store internaleval.Store, registry *fakeRegistry) evalconnect.EvalServiceClient {
	t.Helper()
	logger, _ := connectxtest.NewLogger(t)
	path, h := evalconnect.NewEvalServiceHandler(handler.NewConnectHandler(handler.Deps{Store: store, Registry: registry, Logger: logger}))
	server := connectxtest.StartTestServer(t, connectx.ServiceMount{Path: path, Handler: h})
	return evalconnect.NewEvalServiceClient(server.Client(), server.URL)
}

type fakeRegistry struct {
	providers map[string]*registryv1.ProviderDescriptor
}

func (f *fakeRegistry) Upsert(context.Context, *registryv1.ProviderDescriptor, string) (bool, string, error) {
	return false, "", nil
}

func (f *fakeRegistry) List(context.Context, internalregistry.ListFilter) ([]*registryv1.ProviderDescriptor, error) {
	out := make([]*registryv1.ProviderDescriptor, 0, len(f.providers))
	for _, provider := range f.providers {
		out = append(out, provider)
	}
	return out, nil
}

func (f *fakeRegistry) Get(_ context.Context, id string) (*registryv1.ProviderDescriptor, error) {
	if provider, ok := f.providers[id]; ok {
		return provider, nil
	}
	return nil, internalregistry.ErrProviderNotFound{ProviderID: id}
}
func (f *fakeRegistry) Token(context.Context, string) (string, error) { return "", nil }
func (f *fakeRegistry) Delete(context.Context, string) (bool, error)  { return false, nil }

func validSuite() *evalv1.EvalSuite {
	return &evalv1.EvalSuite{
		SuiteId:    "cli-health.commands.primary",
		ProviderId: "cli-health.commands",
		Name:       "primary",
		Cases:      []*evalv1.EvalCase{{CaseId: "c1", Query: "q", ExpectWithinTopK: 3}},
	}
}

func TestRegisterSuiteCreated(t *testing.T) {
	store := newFakeStore()
	client := newClient(t, store, &fakeRunner{})

	resp, err := client.RegisterSuite(context.Background(), connect.NewRequest(&evalv1.RegisterSuiteRequest{Suite: validSuite()}))
	require.NoError(t, err)
	require.True(t, resp.Msg.GetCreated())
	require.Equal(t, "cli-health.commands.primary", resp.Msg.GetSuite().GetSuiteId())
}

func TestReapOrphanSuitesRequiresExplicitConfirmation(t *testing.T) {
	store := newFakeStore()
	suite := validSuite()
	store.suites[suite.GetSuiteId()] = suite
	registry := &fakeRegistry{providers: map[string]*registryv1.ProviderDescriptor{}}
	client := newOrphanClient(t, store, registry)

	dryRun, err := client.ReapOrphanSuites(context.Background(), connect.NewRequest(&evalv1.ReapOrphanSuitesRequest{}))
	require.NoError(t, err)
	require.Len(t, dryRun.Msg.GetOrphanSuites(), 1)
	require.Empty(t, dryRun.Msg.GetReapedSuiteIds())
	require.Contains(t, store.suites, suite.GetSuiteId())

	confirmed, err := client.ReapOrphanSuites(context.Background(), connect.NewRequest(&evalv1.ReapOrphanSuitesRequest{Confirm: true}))
	require.NoError(t, err)
	require.Equal(t, []string{suite.GetSuiteId()}, confirmed.Msg.GetReapedSuiteIds())
	require.NotContains(t, store.suites, suite.GetSuiteId())
}

func TestRegisterSuiteInvalidArgument(t *testing.T) {
	store := newFakeStore()
	store.upsertErr = internaleval.ErrInvalidSuite{Field: "cases", Reason: "required"}
	client := newClient(t, store, &fakeRunner{})

	_, err := client.RegisterSuite(context.Background(), connect.NewRequest(&evalv1.RegisterSuiteRequest{Suite: validSuite()}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestGetSuiteNotFound(t *testing.T) {
	client := newClient(t, newFakeStore(), &fakeRunner{})
	_, err := client.GetSuite(context.Background(), connect.NewRequest(&evalv1.GetSuiteRequest{SuiteId: "nope"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestGetSuiteReportsRerankQualificationRefusalWithoutOwnerReceipt(t *testing.T) {
	store := newFakeStore()
	suite := validSuite()
	store.suites[suite.GetSuiteId()] = suite
	client := newClient(t, store, &fakeRunner{})

	resp, err := client.GetSuite(context.Background(), connect.NewRequest(&evalv1.GetSuiteRequest{SuiteId: suite.GetSuiteId()}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.GetRerankQualification())
	require.False(t, resp.Msg.GetRerankQualification().GetQualified())
	require.Equal(t, "owner_receipt_missing", resp.Msg.GetRerankQualification().GetRefusalReason())
}

func TestGetLatestCorpusValidationReturnsRedactedReceiptIdentity(t *testing.T) {
	store := newFakeStore()
	store.validation = &internaleval.CorpusValidationRecord{
		CreatedAt: time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC),
		Result: &evalv1.ValidateCorpusResponse{
			SuiteId: "search-hub.docs.primary", ProviderId: "search-hub.docs",
			SuiteSha256: strings.Repeat("a", 64), DenominatorSha256: strings.Repeat("b", 64),
			DenominatorCaseIds: []string{"routing-trust"},
			Rollup:             &evalv1.CorpusValidationRollup{Positives: 1, Live: 1},
			Cases:              []*evalv1.CorpusValidationCase{{CaseId: "routing-trust", ProbedQueries: []string{"private query text"}, Message: "private provider detail"}},
		},
	}
	client := newClient(t, store, &fakeRunner{})

	resp, err := client.GetLatestCorpusValidation(context.Background(), connect.NewRequest(&evalv1.GetLatestCorpusValidationRequest{SuiteId: " search-hub.docs.primary "}))
	require.NoError(t, err)
	require.True(t, resp.Msg.GetFound())
	require.Equal(t, "search-hub.docs.primary", resp.Msg.GetSuiteId())
	require.Equal(t, "search-hub.docs", resp.Msg.GetProviderId())
	require.Equal(t, strings.Repeat("a", 64), resp.Msg.GetSuiteSha256())
	require.Equal(t, strings.Repeat("b", 64), resp.Msg.GetDenominatorSha256())
	require.Equal(t, []string{"routing-trust"}, resp.Msg.GetDenominatorCaseIds())
	require.Equal(t, "2026-11-11T10:00:00Z", resp.Msg.GetCreatedAt())
	require.Len(t, resp.Msg.GetReceiptSha256(), 64)
	require.NotContains(t, resp.Msg.String(), "private query text")
	require.NotContains(t, resp.Msg.String(), "private provider detail")
}

func TestGetLatestCorpusValidationNotFoundAndRequiresSuiteID(t *testing.T) {
	client := newClient(t, newFakeStore(), &fakeRunner{})
	resp, err := client.GetLatestCorpusValidation(context.Background(), connect.NewRequest(&evalv1.GetLatestCorpusValidationRequest{SuiteId: "search-hub.docs.primary"}))
	require.NoError(t, err)
	require.False(t, resp.Msg.GetFound())
	require.Equal(t, "search-hub.docs.primary", resp.Msg.GetSuiteId())

	_, err = client.GetLatestCorpusValidation(context.Background(), connect.NewRequest(&evalv1.GetLatestCorpusValidationRequest{}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestRunSuiteExecutesAndPersists(t *testing.T) {
	store := newFakeStore()
	_, _ = store.UpsertSuite(context.Background(), validSuite())
	runner := &fakeRunner{out: &evalv1.EvalRun{RunId: "run-xyz", SuiteId: "cli-health.commands.primary", Tag: "cross-encoder"}}
	client := newClient(t, store, runner)

	resp, err := client.RunSuite(context.Background(), connect.NewRequest(&evalv1.RunSuiteRequest{
		SuiteId: "cli-health.commands.primary", Tag: "cross-encoder", Limit: 7,
	}))
	require.NoError(t, err)
	require.Equal(t, "run-xyz", resp.Msg.GetRun().GetRunId())
	require.Equal(t, "cross-encoder", runner.lastTag)
	require.EqualValues(t, 7, runner.lastLim)
	require.Equal(t, "cli-health.commands.primary", runner.gotSuite.GetSuiteId())
	require.Len(t, store.appended, 1, "the run must be persisted")
	require.Equal(t, "run-xyz", store.appended[0].GetRunId())
}

func TestReviewTemplateUsesComposedRouterSuite(t *testing.T) {
	store := newFakeStore()
	suite := validSuite()
	suite.Cases[0].ExpectIds = []string{"command.run"}
	suite.Cases[0].Scope = "scenario:cli-health"
	suite.Cases[0].ExpectedIdentityField = "command_id"
	suite.Cases[0].ExpectMinScore = 0.4
	suite.Cases[0].ExpectMinMargin = 0.2
	store.suites[suite.GetSuiteId()] = suite
	h := handler.NewConnectHandler(handler.Deps{
		Store: store,
		Registry: &fakeRegistry{providers: map[string]*registryv1.ProviderDescriptor{
			suite.GetProviderId(): {ProviderId: suite.GetProviderId()},
		}},
	})

	request := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/eval/review-template/router.routing", nil),
		map[string]string{"suite_id": internaleval.RouterSuiteID})
	response := httptest.NewRecorder()
	h.ReviewTemplate(response, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())

	var template internaleval.IndependentReviewTemplate
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &template))
	require.Equal(t, internaleval.RouterSuiteID, template.SuiteID)
	require.NotEmpty(t, template.CorpusSHA256)
	require.Len(t, template.Cases, 1)
	require.Equal(t, suite.GetProviderId(), template.Cases[0].ExpectedProviderID)
	require.Equal(t, "scenario:cli-health", template.Cases[0].Scope)
	require.Equal(t, "command_id", template.Cases[0].ExpectedIdentityField)
	require.EqualValues(t, 3, template.Cases[0].ExpectWithinTopK)
	require.Equal(t, 0.4, template.Cases[0].ExpectMinScore)
	require.Equal(t, 0.2, template.Cases[0].ExpectMinMargin)
	require.NotContains(t, response.Body.String(), `"query":`)
}

type freezeStore struct {
	*fakeStore
	frozen *evalv1.EvalSuite
}

func (s *freezeStore) FreezeFixedDenominator(_ context.Context, suite *evalv1.EvalSuite, reviewer, evidence string) (*evalv1.FixedDenominatorSnapshot, error) {
	s.frozen = suite
	return internaleval.NewFixedDenominatorSnapshot(suite, reviewer, evidence, time.Now())
}

func (*freezeStore) GetFixedDenominator(context.Context, string) (*evalv1.FixedDenominatorSnapshot, error) {
	return nil, nil
}

type freezeVerifier func(context.Context, *evalv1.EvalSuite, string, string) error

func (v freezeVerifier) VerifyIndependentDenominatorReview(ctx context.Context, suite *evalv1.EvalSuite, reviewer, evidence string) error {
	return v(ctx, suite, reviewer, evidence)
}

func TestFreezeComposedRouterSuiteRequiresReviewOfExactComposition(t *testing.T) {
	store := &freezeStore{fakeStore: newFakeStore()}
	suite := validSuite()
	suite.Cases[0].ExpectIds = []string{"command.run"}
	store.suites[suite.GetSuiteId()] = suite
	const reviewer = "test-reviewer"
	const evidence = "source-ledger://entries/test-review"
	var verified *evalv1.EvalSuite
	reviewErr := errors.New("review does not bind current corpus")
	h := handler.NewConnectHandler(handler.Deps{
		Store: store,
		Registry: &fakeRegistry{providers: map[string]*registryv1.ProviderDescriptor{
			suite.GetProviderId(): {ProviderId: suite.GetProviderId()},
		}},
		DenominatorReviewReceipt: freezeVerifier(func(_ context.Context, current *evalv1.EvalSuite, who, uri string) error {
			verified = current
			require.Equal(t, reviewer, who)
			require.Equal(t, evidence, uri)
			require.Equal(t, internaleval.RouterSuiteID, current.GetSuiteId())
			require.Len(t, current.GetCases(), 1)
			require.Equal(t, suite.GetProviderId(), current.GetCases()[0].GetExpectedProviderId())
			return reviewErr
		}),
	})
	request := connect.NewRequest(&evalv1.FreezeFixedDenominatorRequest{
		SuiteId: internaleval.RouterSuiteID, ReviewerId: reviewer, ReviewEvidenceUri: evidence,
	})
	_, err := h.FreezeFixedDenominator(context.Background(), request)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.NotNil(t, verified)
	require.Nil(t, store.frozen)

	reviewErr = nil
	response, err := h.FreezeFixedDenominator(context.Background(), request)
	require.NoError(t, err)
	require.Same(t, verified, store.frozen)
	require.Equal(t, internaleval.RouterSuiteID, response.Msg.GetSnapshot().GetSuiteId())
}

func TestRunComposedRouterSuiteDefaultsToFederatedRunner(t *testing.T) {
	store := newFakeStore()
	providerSuite := validSuite()
	store.suites[providerSuite.GetSuiteId()] = providerSuite
	providerDirect := &fakeRunner{out: &evalv1.EvalRun{RunId: "direct-should-not-run", SuiteId: "router.routing"}}
	federated := &fakeRunner{out: &evalv1.EvalRun{RunId: "federated-router-run", SuiteId: internaleval.RouterSuiteID}}
	client := newComposedClient(t, store, &fakeRegistry{providers: map[string]*registryv1.ProviderDescriptor{
		providerSuite.GetProviderId(): {ProviderId: providerSuite.GetProviderId()},
	}}, providerDirect, federated)

	resp, err := client.RunSuite(context.Background(), connect.NewRequest(&evalv1.RunSuiteRequest{SuiteId: internaleval.RouterSuiteID}))
	require.NoError(t, err)
	require.Equal(t, "federated-router-run", resp.Msg.GetRun().GetRunId())
	require.Equal(t, internaleval.RouterSuiteID, federated.lastID)
	require.Nil(t, providerDirect.gotSuite)
	require.Len(t, store.appended, 1)
}

func TestCompareStrategiesDoesNotPersistSuccessfulPrefixWhenLaterArmFails(t *testing.T) {
	store := newFakeStore()
	store.suites[internaleval.RouterSuiteID] = &evalv1.EvalSuite{SuiteId: internaleval.RouterSuiteID}
	runner := &failingStrategyRunner{failName: "lexical-typo-cross-encoder"}
	logger, _ := connectxtest.NewLogger(t)
	path, h := evalconnect.NewEvalServiceHandler(handler.NewConnectHandler(handler.Deps{
		Store:          store,
		Registry:       &fakeRegistry{providers: map[string]*registryv1.ProviderDescriptor{}},
		Federated:      runner,
		ActiveStrategy: "lexical-cross-encoder",
		StrategyCatalog: []internalrouting.RetrievalStrategy{
			{Name: "lexical-cross-encoder", Stages: []internalrouting.RetrievalStage{{Kind: internalrouting.StageLexical}}},
			{Name: "lexical-fallback", Stages: []internalrouting.RetrievalStage{{Kind: internalrouting.StageLexical}}},
			{Name: "lexical-typo-cross-encoder", Stages: []internalrouting.RetrievalStage{{Kind: internalrouting.StageLexical}}},
		},
		Logger: logger,
	}))
	server := connectxtest.StartTestServer(t, connectx.ServiceMount{Path: path, Handler: h})
	client := evalconnect.NewEvalServiceClient(server.Client(), server.URL)

	_, err := client.CompareStrategies(context.Background(), connect.NewRequest(&evalv1.CompareStrategiesRequest{
		SuiteId:       internaleval.RouterSuiteID,
		StrategyNames: []string{"lexical-cross-encoder", "lexical-fallback", "lexical-typo-cross-encoder"},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Equal(t, []string{"lexical-cross-encoder", "lexical-fallback", "lexical-typo-cross-encoder"}, runner.calls)
	require.Empty(t, store.appended, "failed comparison must not leave successful prefix runs in history")
	require.Zero(t, store.batchCalls, "persistence must not start until every arm has completed")
}

func TestCompareStrategiesBatchPersistenceFailureLeavesNoRuns(t *testing.T) {
	store := newFakeStore()
	store.suites[internaleval.RouterSuiteID] = &evalv1.EvalSuite{SuiteId: internaleval.RouterSuiteID}
	store.batchErr = errors.New("simulated atomic batch failure")
	runner := &failingStrategyRunner{}
	logger, _ := connectxtest.NewLogger(t)
	path, h := evalconnect.NewEvalServiceHandler(handler.NewConnectHandler(handler.Deps{
		Store: store, Registry: &fakeRegistry{providers: map[string]*registryv1.ProviderDescriptor{}}, Federated: runner,
		ActiveStrategy: "lexical-cross-encoder",
		StrategyCatalog: []internalrouting.RetrievalStrategy{
			{Name: "lexical-cross-encoder", Stages: []internalrouting.RetrievalStage{{Kind: internalrouting.StageLexical}}},
			{Name: "lexical-fallback", Stages: []internalrouting.RetrievalStage{{Kind: internalrouting.StageLexical}}},
			{Name: "lexical-typo-cross-encoder", Stages: []internalrouting.RetrievalStage{{Kind: internalrouting.StageLexical}}},
		},
		Logger: logger,
	}))
	server := connectxtest.StartTestServer(t, connectx.ServiceMount{Path: path, Handler: h})
	client := evalconnect.NewEvalServiceClient(server.Client(), server.URL)

	_, err := client.CompareStrategies(context.Background(), connect.NewRequest(&evalv1.CompareStrategiesRequest{
		SuiteId:       internaleval.RouterSuiteID,
		StrategyNames: []string{"lexical-cross-encoder", "lexical-fallback", "lexical-typo-cross-encoder"},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	require.Equal(t, 1, store.batchCalls, "the comparison must use one required atomic batch operation")
	require.Empty(t, store.appended, "a failed atomic batch must not leave any persisted prefix")
	require.Empty(t, store.runs)
}

func TestRunSuiteUnknownSuiteNotFound(t *testing.T) {
	client := newClient(t, newFakeStore(), &fakeRunner{})
	_, err := client.RunSuite(context.Background(), connect.NewRequest(&evalv1.RunSuiteRequest{SuiteId: "ghost"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestCompareRunsBuildsDeltas(t *testing.T) {
	store := newFakeStore()
	store.runs["a"] = &evalv1.EvalRun{
		RunId: "a", SuiteId: "s", Tag: "rerank-off",
		Results: []*evalv1.CaseResult{
			{CaseId: "c1", Outcome: "below_expectation", ObservedTopScore: 0.55},
			{CaseId: "gib", Outcome: "unexpected_hit", ObservedTopScore: 0.52},
		},
	}
	store.runs["b"] = &evalv1.EvalRun{
		RunId: "b", SuiteId: "s", Tag: "cross-encoder",
		Results: []*evalv1.CaseResult{
			{CaseId: "c1", Outcome: "met", ObservedTopScore: 0.82},
			{CaseId: "gib", Outcome: "met", ObservedTopScore: 0.02},
		},
	}
	client := newClient(t, store, &fakeRunner{})

	resp, err := client.CompareRuns(context.Background(), connect.NewRequest(&evalv1.CompareRunsRequest{RunA: "a", RunB: "b"}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.GetDeltas(), 2)
	byCase := map[string]*evalv1.CaseDelta{}
	for _, d := range resp.Msg.GetDeltas() {
		byCase[d.GetCaseId()] = d
	}
	require.Equal(t, "below_expectation", byCase["c1"].GetOutcomeA())
	require.Equal(t, "met", byCase["c1"].GetOutcomeB())
	require.InDelta(t, 0.52, byCase["gib"].GetTopScoreA(), 1e-9)
	require.InDelta(t, 0.02, byCase["gib"].GetTopScoreB(), 1e-9)
}

func TestCompareRunsMissingRunNotFound(t *testing.T) {
	store := newFakeStore()
	store.runs["a"] = &evalv1.EvalRun{RunId: "a"}
	client := newClient(t, store, &fakeRunner{})
	_, err := client.CompareRuns(context.Background(), connect.NewRequest(&evalv1.CompareRunsRequest{RunA: "a", RunB: "missing"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

// fakeSweeper is a hand-written handler.Sweeper. The real optimization is covered
// by internal/sweep/*_test.go; here we assert the handler forwards and maps errors.
type fakeSweeper struct {
	out *evalv1.SweepResult
	err error
	got *evalv1.SweepRequest
}

func (f *fakeSweeper) Run(_ context.Context, req *evalv1.SweepRequest) (*evalv1.SweepResult, error) {
	f.got = req
	return f.out, f.err
}

func newClientWithSweeper(t *testing.T, store internaleval.Store, sweeper handler.Sweeper) evalconnect.EvalServiceClient {
	t.Helper()
	logger, _ := connectxtest.NewLogger(t)
	path, h := evalconnect.NewEvalServiceHandler(handler.NewConnectHandler(handler.Deps{Store: store, Runner: &fakeRunner{}, Sweeper: sweeper, Logger: logger}))
	server := connectxtest.StartTestServer(t, connectx.ServiceMount{Path: path, Handler: h})
	return evalconnect.NewEvalServiceClient(server.Client(), server.URL)
}

func TestSweepForwardsResult(t *testing.T) {
	sweeper := &fakeSweeper{out: &evalv1.SweepResult{
		SuiteId: "s", ProviderId: "p", WinnerTag: "sweep:query_time:win", Promoted: true,
		Stats: &evalv1.SweepStats{WinnerScore: 0.8, IncumbentScore: 0.5},
	}}
	client := newClientWithSweeper(t, newFakeStore(), sweeper)
	resp, err := client.Sweep(context.Background(), connect.NewRequest(&evalv1.SweepRequest{SuiteId: "s", Apply: true}))
	require.NoError(t, err)
	require.Equal(t, "sweep:query_time:win", resp.Msg.GetResult().GetWinnerTag())
	require.True(t, resp.Msg.GetResult().GetPromoted())
	require.True(t, sweeper.got.GetApply(), "handler must forward the apply flag")
}

func TestSweepSuiteNotFoundMapsToNotFound(t *testing.T) {
	sweeper := &fakeSweeper{err: internaleval.ErrSuiteNotFound{SuiteID: "missing"}}
	client := newClientWithSweeper(t, newFakeStore(), sweeper)
	_, err := client.Sweep(context.Background(), connect.NewRequest(&evalv1.SweepRequest{SuiteId: "missing"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestSweepPreconditionError(t *testing.T) {
	sweeper := &fakeSweeper{err: errors.New("provider declares no control plane")}
	client := newClientWithSweeper(t, newFakeStore(), sweeper)
	_, err := client.Sweep(context.Background(), connect.NewRequest(&evalv1.SweepRequest{SuiteId: "s"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

func TestSweepUnconfiguredUnimplemented(t *testing.T) {
	// newClient leaves Sweeper nil → the handler must report Unimplemented, not panic.
	client := newClient(t, newFakeStore(), &fakeRunner{})
	_, err := client.Sweep(context.Background(), connect.NewRequest(&evalv1.SweepRequest{SuiteId: "s"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
}
