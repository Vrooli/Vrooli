package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	credential "github.com/vrooli/vrooli/packages/credentialclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	timeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"google.golang.org/protobuf/proto"
)

type failureReader struct{ row *database.ExecutionIndex }

func (f failureReader) GetExecution(context.Context, uuid.UUID) (*database.ExecutionIndex, error) {
	return f.row, nil
}
func (f failureReader) GetExecutionTimelineProto(context.Context, uuid.UUID) (*timeline.ExecutionTimeline, error) {
	return &timeline.ExecutionTimeline{ExecutionId: f.row.ID.String(), Entries: []*timeline.TimelineEntry{
		{StepIndex: proto.Int32(0)},
		{StepIndex: proto.Int32(2), NodeId: proto.String("restricted-screen"), Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CLICK}, Aggregates: &timeline.TimelineEntryAggregates{Status: base.StepStatus_STEP_STATUS_FAILED}},
	}}, nil
}

type analysisFixture struct {
	inferenceconnect.UnimplementedInferenceServiceHandler
	t              *testing.T
	count          atomic.Int32
	interrupted    string
	first, release chan struct{}
}

func (g *analysisFixture) Run(ctx context.Context, req *connect.Request[inferencev1.RunRequest]) (*connect.Response[inferencev1.RunResponse], error) {
	m := req.Msg
	if strings.Contains(m.GetSource(), "restricted") || strings.Contains(m.GetSource(), "http") || m.GetRole() != analysisRole || m.GetMaxProviderCalls() != 1 || m.GetMaxOutputTokens() != analysisTokens || len(m.GetAttachments()) > 0 {
		g.t.Error("unreviewed facts or limits")
	}
	if g.count.Add(1) == 1 {
		close(g.first)
		select {
		case <-g.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	response := &inferencev1.RunResponse{ValueJson: `{"hypothesis":"The control may not be ready.","checks":["Inspect visibility at step 2."]}`, Validated: true, ProviderCallsMade: 1, Model: "test-model"}
	switch req.Header().Get("X-Vrooli-AI-Source") {
	case "local":
		if m.GetProfile() != sharedv1.Profile_PROFILE_LOCAL_ONLY || m.GetSpendLimit() != nil || req.Header().Get("Authorization") != "" {
			g.t.Error("local run leaked account or spend authority")
		}
	case "vrooli-credits":
		if m.GetProfile() != sharedv1.Profile_PROFILE_REMOTE_ONLY || m.GetSpendLimit().GetMaxCostMicros() != 41000 || m.GetSpendLimit().GetOperationId() != m.GetRootOperationId() ||
			req.Header().Get("Authorization") != "Bearer consumer" || req.Header().Get("X-Vrooli-AI-Consent-Grant") != "proof" {
			g.t.Error("credit operation is not authorized or bounded")
		}
		if m.GetRootOperationId() == g.interrupted {
			return nil, connect.NewError(connect.CodeUnavailable, context.DeadlineExceeded)
		}
		response.SpendAuthorization = &inferencev1.SpendAuthorization{Status: "authorized", AuthorizationId: "allow", Model: response.Model, OperationId: m.GetRootOperationId(), FundingRoute: "vrooli_credits", MaxCostMicros: 41000, OutputTokensBound: analysisTokens}
		response.Usage = &inferencev1.Usage{CostMicros: 273, CostProvenance: inferencev1.UsageProvenance_USAGE_PROVENANCE_PROVIDER_REPORTED, CreditsCharged: proto.Int64(1)}
	default:
		g.t.Error("unexpected source")
	}
	return connect.NewResponse(response), nil
}

func analysisHandler(t *testing.T, client *gatewayRolePromptClient, issuer ...string) (http.Handler, *database.ExecutionIndex) {
	t.Helper()
	completed := time.Now().UTC()
	run := &database.ExecutionIndex{ID: uuid.New(), Status: database.ExecutionStatusFailed, StartedAt: completed.Add(-time.Second), CompletedAt: &completed, UpdatedAt: completed, ErrorMessage: "step 2 failed: restricted-credential on https://restricted.example.test"}
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec("PRAGMA foreign_keys=ON")
	require.NoError(t, err)
	require.NoError(t, database.ApplySchemaRegistry(context.Background(), db))
	_, err = db.Exec("INSERT INTO workflows(id,name,folder_path) VALUES('triage','Release check','/')")
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO executions(id,workflow_id,status) VALUES(?,'triage','failed')", run.ID.String())
	require.NoError(t, err)
	handler := RunAnalysis{DB: db, Executions: failureReader{row: run}, Gateway: client}
	if len(issuer) > 0 {
		handler.Account = Account{Session: &monetization.SessionModule{Resolver: &credential.ConsumerSessionResolver{LPBSBaseURL: issuer[0]}}}
	}
	mux := http.NewServeMux()
	signed := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := monetization.WithAccessToken(r.Context(), "consumer")
			ctx = monetization.WithUserIdentity(ctx, "owner@example.test")
			ctx = monetization.WithSnapshot(ctx, &monetization.Snapshot{Status: monetization.StatusActive, Features: []string{"ai"}, ExpiresAt: time.Now().Add(time.Minute)})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	handler.Mount(mux, func(h http.Handler) http.Handler { return h }, signed)
	return mux, run
}

func analysisPost(h http.Handler, path, key, source string, input any) *httptest.ResponseRecorder {
	data, _ := json.Marshal(input)
	r := httptest.NewRequest("POST", analysisPath+path, strings.NewReader(string(data)))
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	if source != "" {
		r.Header.Set("X-Vrooli-AI-Consent-Source", source)
		r.Header.Set("X-Vrooli-AI-Consent-Grant", "proof")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func reviewQuery(t *testing.T, h http.Handler, run *database.ExecutionIndex) analysisRequest {
	t.Helper()
	q := analysisQuery{ID: run.ID.String(), Issue: "hidden", Locale: "en"}
	w := analysisPost(h, "/preview", "", "", q)
	require.Equal(t, 200, w.Code)
	require.NotContains(t, w.Body.String(), "restricted")
	var view analysisPreview
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &view))
	require.Equal(t, analysisFacts{Action: "click", Issue: q.Issue, Step: 2, Steps: 2, Elapsed: 1000, Locale: q.Locale}, view.Facts)
	return analysisRequest{analysisQuery: q, Fingerprint: view.Fingerprint, Source: "local"}
}

func TestRunAnalysisReservesOnlyTheApprovedSummary(t *testing.T) { // [REQ:DVC-ANALYSIS]
	g := &analysisFixture{t: t, first: make(chan struct{}), release: make(chan struct{}), interrupted: uuid.NewString()}
	path, handler := inferenceconnect.NewInferenceServiceHandler(g)
	routes := http.NewServeMux()
	routes.Handle(path, handler)
	server := httptest.NewServer(routes)
	defer server.Close()
	client := NewGatewayRolePromptClientWithResolver(func(context.Context) (string, error) { return server.URL, nil }, server.Client())
	client.resolveCreditCallerAuthorization = func(context.Context) (string, error) { return "caller", nil }
	h, run := analysisHandler(t, client)
	q := reviewQuery(t, h, run)
	key := uuid.NewString()
	changed := q
	changed.Issue = "https://unreviewed.invalid/"
	require.Equal(t, 400, analysisPost(h, "", key, "", changed).Code)
	changed.Issue = "timeout"
	require.Equal(t, 409, analysisPost(h, "", key, "", changed).Code)
	require.Zero(t, g.count.Load())
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- analysisPost(h, "", key, "", q) }()
	select {
	case <-g.first:
	case <-time.After(3 * time.Second):
		close(g.release)
		t.Fatal("no local dispatch")
	}
	duplicate := analysisPost(h, "", key, "", q)
	close(g.release)
	require.Equal(t, 502, duplicate.Code)
	result := <-first
	require.Equal(t, 200, result.Code)
	require.JSONEq(t, result.Body.String(), analysisPost(h, "", key, "", q).Body.String())
	require.Equal(t, int32(1), g.count.Load())

	q.Source = "vrooli-credits"
	q.Limit = 41000
	require.Equal(t, 403, analysisPost(h, "", uuid.NewString(), "", q).Code)
	require.Equal(t, 409, analysisPost(h, "", key, q.Source, q).Code)
	over := q
	over.Limit = analysisCeiling + 1
	require.Equal(t, 400, analysisPost(h, "", uuid.NewString(), q.Source, over).Code)
	require.Equal(t, int32(1), g.count.Load())
	paid := analysisPost(h, "", uuid.NewString(), q.Source, q)
	require.Equal(t, 200, paid.Code)
	require.Contains(t, paid.Body.String(), `"cost_micros":273`)
	require.Contains(t, paid.Body.String(), `"credits_charged":1`)
	for i := 0; i < 2; i++ {
		w := analysisPost(h, "", g.interrupted, q.Source, q)
		require.Equal(t, 502, w.Code)
		require.Contains(t, w.Body.String(), g.interrupted)
		require.NotContains(t, w.Body.String(), "consumer")
	}
	require.Equal(t, int32(3), g.count.Load())
	run.UpdatedAt = run.UpdatedAt.Add(time.Second)
	require.Equal(t, 409, analysisPost(h, "", uuid.NewString(), q.Source, q).Code)
	require.Equal(t, int32(3), g.count.Load())
}

func TestRunAnalysisRejectsUnsupportedOutput(t *testing.T) {
	for _, raw := range []string{`{"hypothesis":"See https://example.com","checks":["ok"]}`, `{"hypothesis":"A","checks":[]}`, `{"hypothesis":"<a>","checks":["look"]}`, `{"hypothesis":"A","checks":["a","b","c","d"]}`} {
		require.False(t, new(suggestion).decode(raw))
	}
}

func TestLocalRunAnalysisLive(t *testing.T) {
	if os.Getenv("DEVICE_CONTROL_TEST_LOCAL_REVIEW") != "1" {
		t.Skip("requires local AI Gateway")
	}
	h, run := analysisHandler(t, NewGatewayRolePromptClient())
	query := reviewQuery(t, h, run)
	start := time.Now()
	w := analysisPost(h, "", uuid.NewString(), "", query)
	require.Equal(t, 200, w.Code, w.Body.String())
	var result analysisResult
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	require.Equal(t, "local", result.Source)
	require.Nil(t, result.Credits)
	t.Logf("local summary in %s, %d checks, model %s", time.Since(start), len(result.Checks), result.Model)
}

func TestSelectedPayerApprovalAndReadOnlyRecovery(t *testing.T) {
	payer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer consumer" || r.URL.Path != "/api/v1/business-accounts" {
			t.Error("wrong issuer request")
		}
		_, _ = w.Write([]byte(`{"default_business_account_id":"selected","accounts":[{"id":"selected","role":"owner"},{"id":"other","role":"owner"}]}`))
	}))
	defer payer.Close()
	g := &analysisFixture{t: t, first: make(chan struct{}), release: make(chan struct{})}
	close(g.release)
	path, handler := inferenceconnect.NewInferenceServiceHandler(g)
	routes := http.NewServeMux()
	routes.Handle(path, handler)
	gateway := httptest.NewServer(routes)
	defer gateway.Close()
	client := NewGatewayRolePromptClientWithResolver(func(context.Context) (string, error) { return gateway.URL, nil }, gateway.Client())
	client.resolveCreditCallerAuthorization = func(context.Context) (string, error) { return "caller", nil }
	h, run := analysisHandler(t, client, payer.URL)
	q := reviewQuery(t, h, run)
	q.Source, q.Limit, q.Payer, q.Issuer = "vrooli-credits", 41000, "other", payer.URL
	key := uuid.NewString()
	require.Equal(t, 403, analysisPost(h, "", key, q.Source, q).Code)
	q.Payer = "selected"
	q.Issuer = "https://unknown.invalid"
	require.Equal(t, 403, analysisPost(h, "", key, q.Source, q).Code)
	q.Issuer = payer.URL
	require.Equal(t, 502, analysisPost(h, "/receipt", key, "", q).Code)
	require.Zero(t, g.count.Load())
	result := analysisPost(h, "", key, q.Source, q)
	require.Equal(t, 200, result.Code)
	require.JSONEq(t, result.Body.String(), analysisPost(h, "/receipt", key, "", q).Body.String())
	require.JSONEq(t, result.Body.String(), analysisPost(h, "", key, q.Source, q).Body.String())
	q.Payer = "other"
	require.Equal(t, 403, analysisPost(h, "/receipt", key, "", q).Code)
	require.Equal(t, int32(1), g.count.Load())
}
