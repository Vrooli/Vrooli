package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	billinghttp "landing-page-business-suite-api/handlers/commerce"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/testutil"
)

// requestWithUserAuth creates a test request with user claims injected into the context.
// This simulates what the requireUserAuth middleware does.
func requestWithUserAuth(method, url string, body []byte, userEmail string) *http.Request {
	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, url, bytes.NewReader(body))
	} else {
		req = httptest.NewRequest(method, url, nil)
	}
	// Inject user claims into context (simulating authenticated user)
	claims := &administration.UserClaims{
		Email:  userEmail,
		UserID: "test-user-id",
	}
	ctx := context.WithValue(req.Context(), userClaimsKey, claims)
	return req.WithContext(ctx)
}

func usageReportHandler(svc *commerce.UsageService) http.HandlerFunc {
	deps := usageHTTPDependencies()
	deps.UserEmail = func(context.Context) string { return "user@example.com" }
	deps.SubscriptionTier = func(context.Context, string) (string, error) { return "solo", nil }
	return billinghttp.ReportUsage(svc, deps)
}

// The tier comes from the subscription authority, never from the request.
func usageCheckHandler(svc *commerce.UsageService, tier string) http.HandlerFunc {
	deps := usageHTTPDependencies()
	deps.SubscriptionTier = func(context.Context, string) (string, error) { return tier, nil }
	return billinghttp.CheckLimit(svc, deps)
}

func usageSummaryHandler(svc *commerce.UsageService) http.HandlerFunc {
	return billinghttp.GetUsageSummary(svc, nil, usageHTTPDependencies())
}

// ============================================================================
// POST /api/v1/usage/report Handler Tests
// ============================================================================

func TestHandleReportUsage_ValidRequest_Returns200(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	handler := usageReportHandler(svc)

	body := commerce.UsageReportRequest{
		UserIdentity: "user@example.com",
		LimitKey:     "compute_minutes",
		Amount:       100000,
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/usage/report", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-secret-token")

	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusOK)

	// Verify DB record was created
	var usageAmount int64
	err := db.QueryRow(`
		SELECT usage_amount FROM usage_records
		WHERE user_identity = ? AND limit_key = ?
	`, "user@example.com", "compute_minutes").Scan(&usageAmount)
	if err != nil {
		t.Fatalf("Failed to query usage record: %v", err)
	}
	if usageAmount != 100000 {
		t.Errorf("Expected usage_amount 100000, got %d", usageAmount)
	}
}

func TestHandleReportUsage_MissingVerifiedIdentity_Returns401(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	deps := usageHTTPDependencies()
	deps.UserEmail = func(context.Context) string { return "" }
	handler := billinghttp.ReportUsage(svc, deps)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/usage/report", bytes.NewReader([]byte(`[{"limit_key":"compute_minutes","amount":100000}]`)))
	w := httptest.NewRecorder()
	handler(w, req)
	testutil.RequireHTTPStatus(t, w, http.StatusUnauthorized)
}

func TestHandleReportUsage_MalformedJSON_Returns400(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	handler := usageReportHandler(svc)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/usage/report", bytes.NewReader([]byte("not valid json")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-secret-token")

	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusBadRequest)
}

func TestHandleReportUsage_MissingRequiredFields_Returns400(t *testing.T) {
	testCases := []struct {
		name string
		body commerce.UsageReportRequest
	}{
		{
			name: "missing limit_key",
			body: commerce.UsageReportRequest{
				UserIdentity: "user@example.com",
				LimitKey:     "",
				Amount:       100000,
			},
		},
		{
			name: "zero amount without BYOK",
			body: commerce.UsageReportRequest{
				UserIdentity: "user@example.com",
				LimitKey:     "compute_minutes",
				Amount:       0,
				IsBYOK:       false,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, db := createTestUsageService(t)
			defer db.Close()

			handler := usageReportHandler(svc)

			bodyBytes, _ := json.Marshal(tc.body)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/usage/report", bytes.NewReader(bodyBytes))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer test-secret-token")

			w := httptest.NewRecorder()
			handler(w, req)

			testutil.RequireHTTPStatus(t, w, http.StatusBadRequest)
		})
	}
}

func TestHandleReportUsage_BYOK_RecordsZeroAmount(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	handler := usageReportHandler(svc)

	body := commerce.UsageReportRequest{
		UserIdentity: "user@example.com",
		LimitKey:     "compute_minutes",
		Amount:       100000, // Should be ignored
		IsBYOK:       true,
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/usage/report", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-secret-token")

	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusOK)

	// Verify DB record was created with 0 amount
	var usageAmount int64
	err := db.QueryRow(`
		SELECT usage_amount FROM usage_records
		WHERE user_identity = ? AND limit_key = ?
	`, "user@example.com", "compute_minutes").Scan(&usageAmount)
	if err != nil {
		t.Fatalf("Failed to query usage record: %v", err)
	}
	if usageAmount != 0 {
		t.Errorf("Expected usage_amount 0 for BYOK, got %d", usageAmount)
	}
}

// ============================================================================
// GET /api/v1/usage/check Handler Tests
// ============================================================================

func TestHandleCheckLimit_ValidCheck_ReturnsCanProceedAndRemaining(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	seedTestUsageTierLimits(t, db)

	// Seed some usage (below limit)
	currentPeriod := getCurrentBillingPeriodTest()
	_, err := db.Exec(`
		INSERT INTO usage_records (user_identity, billing_period, limit_key, usage_amount)
		VALUES (?, ?, ?, ?)
	`, "user@example.com", currentPeriod, "compute_minutes", 100000000) // 100 million (below solo's $5 = 500 million)
	if err != nil {
		t.Fatalf("Failed to seed usage: %v", err)
	}

	handler := usageCheckHandler(svc, "solo")

	req := requestWithUserAuth(http.MethodGet, "/api/v1/usage/check?limit_key=compute_minutes", nil, "user@example.com")
	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusOK)

	var resp map[string]interface{}
	decodeJSONResponse(t, w.Body.Bytes(), &resp)

	if resp["can_proceed"] != true {
		t.Errorf("Expected can_proceed=true, got %v", resp["can_proceed"])
	}
	// remaining should be 500000000 - 100000000 = 400000000
	if remaining, ok := resp["remaining"].(float64); !ok || int64(remaining) != 400000000 {
		t.Errorf("Expected remaining=400000000, got %v", resp["remaining"])
	}
}

func TestHandleCheckLimit_UserAtLimit_ReturnsCanProceedFalse(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	seedTestUsageTierLimits(t, db)

	// Seed usage at the limit
	currentPeriod := getCurrentBillingPeriodTest()
	_, err := db.Exec(`
		INSERT INTO usage_records (user_identity, billing_period, limit_key, usage_amount)
		VALUES (?, ?, ?, ?)
	`, "user@example.com", currentPeriod, "compute_minutes", 500000000) // At solo limit
	if err != nil {
		t.Fatalf("Failed to seed usage: %v", err)
	}

	handler := usageCheckHandler(svc, "solo")

	req := requestWithUserAuth(http.MethodGet, "/api/v1/usage/check?limit_key=compute_minutes", nil, "user@example.com")
	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusOK)

	var resp map[string]interface{}
	decodeJSONResponse(t, w.Body.Bytes(), &resp)

	if resp["can_proceed"] != false {
		t.Errorf("Expected can_proceed=false, got %v", resp["can_proceed"])
	}
	if remaining, ok := resp["remaining"].(float64); !ok || int64(remaining) != 0 {
		t.Errorf("Expected remaining=0, got %v", resp["remaining"])
	}
}

func TestHandleCheckLimit_MissingParams_Returns400(t *testing.T) {
	t.Run("missing limit_key", func(t *testing.T) {
		svc, _, db := createTestUsageService(t)
		defer db.Close()

		handler := usageCheckHandler(svc, "solo")

		req := requestWithUserAuth(http.MethodGet, "/api/v1/usage/check", nil, "user@example.com")
		w := httptest.NewRecorder()
		handler(w, req)

		testutil.RequireHTTPStatus(t, w, http.StatusBadRequest)
	})
}

func TestHandleCheckLimit_Unauthenticated_Returns401(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	handler := usageCheckHandler(svc, "solo")

	// Request without auth context
	req := httptest.NewRequest(http.MethodGet, "/api/v1/usage/check?limit_key=compute_minutes", nil)
	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusUnauthorized)
}

func TestHandleCheckLimit_UnlimitedTier_ReturnsNegativeOneRemaining(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	seedTestUsageTierLimits(t, db)

	handler := usageCheckHandler(svc, "business")

	req := requestWithUserAuth(http.MethodGet, "/api/v1/usage/check?limit_key=compute_minutes", nil, "user@example.com")
	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusOK)

	var resp map[string]interface{}
	decodeJSONResponse(t, w.Body.Bytes(), &resp)

	if resp["can_proceed"] != true {
		t.Errorf("Expected can_proceed=true for unlimited tier, got %v", resp["can_proceed"])
	}
	if remaining, ok := resp["remaining"].(float64); !ok || int64(remaining) != -1 {
		t.Errorf("Expected remaining=-1 (unlimited), got %v", resp["remaining"])
	}
}

// ============================================================================
// GET /api/v1/usage/summary Handler Tests
// ============================================================================

func TestHandleGetUsageSummary_ReturnsCorrectValues(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	seedTestUsageTierLimits(t, db)

	// Seed usage from multiple apps
	currentPeriod := getCurrentBillingPeriodTest()
	_, err := db.Exec(`
		INSERT INTO usage_records (user_identity, billing_period, limit_key, usage_amount, app_bundle_key)
		VALUES (?, ?, ?, ?, ?), (?, ?, ?, ?, ?)
	`,
		"user@example.com", currentPeriod, "compute_minutes", 100000000, "browser-automation-studio",
		"user@example.com", currentPeriod, "compute_minutes", 50000000, "other-app",
	)
	if err != nil {
		t.Fatalf("Failed to seed usage: %v", err)
	}

	handler := usageSummaryHandler(svc)

	req := requestWithUserAuth(http.MethodGet, "/api/v1/usage/summary?tier=solo", nil, "user@example.com")
	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusOK)

	var resp commerce.UsageSummary
	decodeJSONResponse(t, w.Body.Bytes(), &resp)

	// Total usage should be 100000000 + 50000000 = 150000000
	if resp.Usage["compute_minutes"] != 150000000 {
		t.Errorf("Expected usage 150000000, got %d", resp.Usage["compute_minutes"])
	}

	// Remaining should be 500000000 - 150000000 = 350000000
	if resp.Remaining["compute_minutes"] != 350000000 {
		t.Errorf("Expected remaining 350000000, got %d", resp.Remaining["compute_minutes"])
	}

	// By-app breakdown
	if resp.ByApp["browser-automation-studio"] != 100000000 {
		t.Errorf("Expected browser-automation-studio usage 100000000, got %d", resp.ByApp["browser-automation-studio"])
	}
	if resp.ByApp["other-app"] != 50000000 {
		t.Errorf("Expected other-app usage 50000000, got %d", resp.ByApp["other-app"])
	}
}

func TestHandleGetUsageSummary_NewUser_ReturnsEmptyUsage(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	seedTestUsageTierLimits(t, db)

	handler := usageSummaryHandler(svc)

	req := requestWithUserAuth(http.MethodGet, "/api/v1/usage/summary?tier=solo", nil, "newuser@example.com")
	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusOK)

	var resp commerce.UsageSummary
	decodeJSONResponse(t, w.Body.Bytes(), &resp)

	// New user should have 0 usage
	if resp.Usage["compute_minutes"] != 0 {
		t.Errorf("Expected usage 0 for new user, got %d", resp.Usage["compute_minutes"])
	}

	// Full remaining balance (solo tier = 500000000)
	if resp.Remaining["compute_minutes"] != 500000000 {
		t.Errorf("Expected remaining 500000000, got %d", resp.Remaining["compute_minutes"])
	}
}

// ============================================================================
// Trust-boundary and replay cases
// ============================================================================

func TestHandleReportUsage_BearerOnly_Returns401(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	deps := usageHTTPDependencies()
	deps.UserEmail = func(context.Context) string { return "" }
	handler := billinghttp.ReportUsage(svc, deps)

	body := commerce.UsageReportRequest{
		UserIdentity: "user@example.com",
		LimitKey:     "compute_minutes",
		Amount:       100000,
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/usage/report", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer service-secret")

	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusUnauthorized)
}

func TestHandleReportUsage_BodyIdentityIsIgnored(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	handler := usageReportHandler(svc)

	body := commerce.UsageReportRequest{
		UserIdentity: "stranger@example.com",
		LimitKey:     "compute_minutes",
		Amount:       100000,
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/usage/report", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusOK)
	var user string
	if err := db.QueryRow(`SELECT user_identity FROM usage_records WHERE limit_key = ?`, "compute_minutes").Scan(&user); err != nil {
		t.Fatalf("query usage identity: %v", err)
	}
	if user != "user@example.com" {
		t.Fatalf("usage identity = %q, want verified identity", user)
	}
}

func TestHandleReportUsage_BatchReplayIsIdempotent(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()
	handler := usageReportHandler(svc)
	operationID := "11111111-1111-1111-1111-111111111111"
	body := []commerce.UsageReportRequest{{UserIdentity: "stranger@example.com", LimitKey: "compute_minutes", Amount: 100, OperationID: &operationID}}
	bodyBytes, _ := json.Marshal(body)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/usage/report", bytes.NewReader(bodyBytes))
		w := httptest.NewRecorder()
		handler(w, req)
		testutil.RequireHTTPStatus(t, w, http.StatusOK)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM usage_records WHERE operation_id = ?`, operationID).Scan(&count); err != nil {
		t.Fatalf("count usage records: %v", err)
	}
	if count != 1 {
		t.Fatalf("usage rows = %d, want 1 after replay", count)
	}
}

// ============================================================================
// UsageReportRequest Metadata Tests
// ============================================================================

func TestHandleReportUsage_WithMetadata(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	handler := usageReportHandler(svc)

	body := commerce.UsageReportRequest{
		UserIdentity: "user@example.com",
		LimitKey:     "compute_minutes",
		Amount:       100000,
		Operation:    "ai.workflow_generate",
		Metadata: map[string]string{
			"model":         "gpt-4",
			"prompt_tokens": "1500",
		},
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/usage/report", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-secret-token")

	w := httptest.NewRecorder()
	handler(w, req)

	testutil.RequireHTTPStatus(t, w, http.StatusOK)

	// Metadata is logged but not stored - just verify the request succeeded
	var resp map[string]interface{}
	decodeJSONResponse(t, w.Body.Bytes(), &resp)
	if resp["success"] != true {
		t.Errorf("Expected success=true, got %v", resp["success"])
	}
}

// ============================================================================
// Response Format Verification
// ============================================================================

func TestHandleReportUsage_ResponseFormat(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	handler := usageReportHandler(svc)

	body := commerce.UsageReportRequest{
		UserIdentity: "user@example.com",
		LimitKey:     "compute_minutes",
		Amount:       100000,
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/usage/report", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-secret-token")

	w := httptest.NewRecorder()
	handler(w, req)

	// Verify Content-Type header
	contentType := w.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("Expected Content-Type 'application/json', got '%s'", contentType)
	}

	// Verify response is valid JSON
	var resp map[string]interface{}
	assertJSONResponse(t, w.Body.Bytes(), &resp)
}

func TestHandleCheckLimit_ResponseFormat(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()

	seedTestUsageTierLimits(t, db)

	handler := usageCheckHandler(svc, "solo")

	req := requestWithUserAuth(http.MethodGet, "/api/v1/usage/check?limit_key=compute_minutes", nil, "user@example.com")
	w := httptest.NewRecorder()
	handler(w, req)

	// Verify Content-Type header
	contentType := w.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("Expected Content-Type 'application/json', got '%s'", contentType)
	}

	// Verify response structure
	var resp map[string]interface{}
	assertJSONResponse(t, w.Body.Bytes(), &resp)

	// Required fields
	if _, ok := resp["can_proceed"]; !ok {
		t.Error("Response missing 'can_proceed' field")
	}
	if _, ok := resp["remaining"]; !ok {
		t.Error("Response missing 'remaining' field")
	}
	if _, ok := resp["limit_key"]; !ok {
		t.Error("Response missing 'limit_key' field")
	}
}

func TestHandleReportUsage_AtomicReceiptsAcrossReorderedRetries(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()
	handler := usageReportHandler(svc)
	first := "11111111-1111-1111-1111-111111111111"
	second := "22222222-2222-2222-2222-222222222222"
	third := "33333333-3333-3333-3333-333333333333"
	request := func(id *string, n int64) commerce.UsageReportRequest {
		return commerce.UsageReportRequest{LimitKey: "compute_minutes", Amount: n, OperationID: id}
	}
	send := func(want int, events ...commerce.UsageReportRequest) {
		t.Helper()
		body, err := json.Marshal(events)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest(http.MethodPost, "/api/v1/usage/report", bytes.NewReader(body)))
		testutil.RequireHTTPStatus(t, w, want)
	}
	total := func(want int) {
		t.Helper()
		var got int
		if err := db.QueryRow("SELECT sum(usage_amount) FROM usage_records").Scan(&got); err != nil || got != want {
			t.Fatalf("recorded %d units, want %d, err=%v", got, want, err)
		}
	}
	send(200, request(&first, 2))
	send(200, request(&second, 3))
	send(200, request(&first, 2))
	total(5)
	send(409, request(&third, 4), request(&first, 3))
	total(5)
	send(200, request(&third, 4))
	total(9)
	send(200, request(&second, 3), request(&third, 4), request(&first, 2))
	total(9)
	var count int
	if err := db.QueryRow("SELECT count(*) FROM direct_usage_receipts").Scan(&count); err != nil || count != 3 {
		t.Fatalf("receipt count %d, err=%v", count, err)
	}
}
