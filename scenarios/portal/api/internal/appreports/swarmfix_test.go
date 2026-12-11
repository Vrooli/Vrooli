package appreports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

const fixReportID = "123e4567-e89b-12d3-a456-426614174000"

func testFixSubmission() FixSubmission {
	return FixSubmission{ReportID: fixReportID, Scenario: "ai-gateway", OwnerURL: "https://ai-gateway.example/", Variant: "live", Severity: "high", Title: "Provider list does not load", Description: "The provider list remains empty after the app loads.", Logs: []LogEntry{{Level: "error", Message: "GET /providers returned 503", Timestamp: "2026-11-22T12:00:00Z"}}, Inspect: InspectElement{Selector: "main.providers", Tag: "main", Width: 640, Height: 480}}
}

func preparedFix(t *testing.T, svc *SwarmFixService, input FixSubmission) FixSubmission {
	t.Helper()
	digest, err := svc.Prepare(context.Background(), "human-token", input)
	if err != nil {
		t.Fatal(err)
	}
	input.IntentDigest = digest
	return input
}

// [REQ:OT-P0-007] Local owner contract only; does not prove live authorization or delivery.
func TestSwarmFixSubmissionUsesOwnerAuthAndManifestWithoutScreenshot(t *testing.T) {
	var gotItem map[string]any
	var gotAuth string
	var gotFiles []map[string]any
	var gotMultipart string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/backlog" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		gotMultipart = string(body)
		r.Body = io.NopCloser(strings.NewReader(gotMultipart))
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := json.Unmarshal([]byte(r.FormValue("item")), &gotItem); err != nil {
			t.Errorf("decode item: %v", err)
		}
		var manifest struct {
			Files []map[string]any `json:"files"`
		}
		if err := json.Unmarshal([]byte(r.FormValue("files_manifest")), &manifest); err != nil {
			t.Errorf("decode files manifest: %v", err)
		}
		gotFiles = manifest.Files
		for _, file := range r.MultipartForm.File {
			for _, header := range file {
				if strings.EqualFold(header.Filename, "screenshot.png") {
					t.Error("Portal sent a screenshot while its retention policy is pending")
				}
			}
		}
		name := gotItem["name"].(string)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"item":{"kind":"fix","name":"`+name+`"}}`)
	}))
	defer server.Close()
	svc := &SwarmFixService{ResolveSwarmURL: func(context.Context) (string, error) { return server.URL, nil }, ResolveOwnerURL: func(_ context.Context, scenario, variant string) (string, error) {
		if scenario != "ai-gateway" || variant != "live" {
			t.Fatalf("resolved unexpected owner %q/%q", scenario, variant)
		}
		return "https://ai-gateway.example/", nil
	}, Now: func() time.Time { return time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC) }}
	input := testFixSubmission()
	input.Logs = []LogEntry{
		{Level: "error", Message: "Authorization: Bearer secret-token"},
		{Level: "error", Message: "Cookie: session=private"},
		{Level: "error", Message: "X-Api-Key: key-secret"},
		{Level: "error", Message: "sk-proj-projtest1234567890"},
		{Level: "error", Message: "AIzaAIzaTest1234567890"},
		{Level: "error", Message: "sk-ant-api03-anthroTest1234567890"},
	}
	input.Inspect.Text = "Bearer inspect-secret\u0000 café"
	receipt, err := svc.Submit(context.Background(), "human-token", preparedFix(t, svc, input))
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer human-token" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	if receipt.Status != "created" || receipt.Kind != "fix" || receipt.Name != "portal-report-123e4567e89b12d3a456426614174000" {
		t.Fatalf("receipt = %+v", receipt)
	}
	if gotItem["kind"] != "fix" || gotItem["acceptance_allow"].([]any)[0] != "scenarios/ai-gateway/**" {
		t.Fatalf("item payload = %#v", gotItem)
	}
	if gotItem["tags"].([]any)[1] != "portal-report:"+fixReportID {
		t.Fatalf("dedup tag missing: %#v", gotItem["tags"])
	}
	if len(gotFiles) != 3 {
		t.Fatalf("files manifest = %#v", gotFiles)
	}
	for _, secret := range []string{"secret-token", "session=private", "key-secret", "inspect-secret", "sk-proj-projtest1234567890", "AIzaAIzaTest1234567890", "sk-ant-api03-anthroTest1234567890"} {
		if strings.Contains(gotMultipart, secret) {
			t.Fatal("credential fixture leaked into multipart output")
		}
	}
}

func TestSwarmFixSubmissionRecoversDeterministicItemAfterConflict(t *testing.T) {
	posts, reads := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
			w.WriteHeader(http.StatusConflict)
			return
		}
		reads++
		if r.URL.Path != "/api/v1/backlog/fix/portal-report-123e4567e89b12d3a456426614174000" || r.Header.Get("Authorization") != "Bearer human-token" {
			t.Errorf("reconcile request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		digest := fixIntentDigest(testFixSubmission())
		_, _ = io.WriteString(w, `{"item":{"kind":"fix","name":"portal-report-123e4567e89b12d3a456426614174000","tags":["portal-report:123e4567-e89b-12d3-a456-426614174000","portal-intent:`+digest+`"]}}`)
	}))
	defer server.Close()
	svc := &SwarmFixService{ResolveSwarmURL: func(context.Context) (string, error) { return server.URL, nil }, ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://ai-gateway.example/", nil }}
	receipt, err := svc.Submit(context.Background(), "human-token", preparedFix(t, svc, testFixSubmission()))
	if err != nil || receipt.Status != "existing" || posts != 1 || reads != 1 {
		t.Fatalf("receipt=%+v err=%v POSTs=%d GETs=%d", receipt, err, posts, reads)
	}
}

func TestSwarmFixSubmissionPreservesOwnerAuthorizationFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{{http.StatusUnauthorized, ErrFixUnauthorized}, {http.StatusForbidden, ErrFixForbidden}} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.status) }))
		svc := &SwarmFixService{ResolveSwarmURL: func(context.Context) (string, error) { return server.URL, nil }, ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://ai-gateway.example/", nil }}
		_, err := svc.Submit(context.Background(), "human-token", preparedFix(t, svc, testFixSubmission()))
		server.Close()
		if !errors.Is(err, tc.want) {
			t.Errorf("status %d error=%v, want %v", tc.status, err, tc.want)
		}
	}
}

func TestSwarmFixSubmissionRejectsMismatchedIdentityBeforeOwnerCall(t *testing.T) {
	called := false
	svc := &SwarmFixService{ResolveSwarmURL: func(context.Context) (string, error) { called = true; return "https://swarm.example", nil }, ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://different-owner.example/", nil }}
	input := testFixSubmission()
	input.IntentDigest = "sha256:preexisting"
	_, err := svc.Submit(context.Background(), "human-token", input)
	if !errors.Is(err, ErrInvalidFix) || called {
		t.Fatalf("error=%v swarm resolved=%v", err, called)
	}
}

func TestSwarmFixMultipartIsReadableByOwnerFormContract(t *testing.T) {
	body, contentType, err := swarmFixMultipart(testFixSubmission(), "portal-report-123e4567e89b12d3a456426614174000", time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	reader := multipart.NewReader(bytes.NewReader(body), strings.TrimPrefix(contentType, "multipart/form-data; boundary="))
	parts := map[string]string{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(part)
		parts[part.FormName()] = string(data)
	}
	if parts["item"] == "" || parts["files_manifest"] == "" {
		t.Fatalf("missing owner form fields: %v", parts)
	}
	if strings.Contains(parts["files_manifest"], "screenshot.png") {
		t.Fatal("screenshot manifest unexpectedly present")
	}
}

// [REQ:OT-P0-007] Sanitized evidence is a local Swarm adapter contract only.
func TestFixEvidenceSanitizerCapsAfterRedactionAndKeepsUTF8(t *testing.T) {
	value := "Authorization: Bearer top-secret\r\nCookie: session=hidden\nX-Api-Key: api-secret\x00" + strings.Repeat("界", 30)
	got := sanitizeFixEvidence(value, 37)
	if strings.Contains(got, "top-secret") || strings.Contains(got, "session=hidden") || strings.Contains(got, "api-secret") {
		t.Fatalf("credential retained: %q", got)
	}
	if len(got) > 37 || !utf8.ValidString(got) {
		t.Fatalf("invalid bounded UTF-8 result %d bytes: %q", len(got), got)
	}
	for _, r := range got {
		if unicode.IsControl(r) {
			t.Fatalf("control character retained: %U", r)
		}
	}
}

// [REQ:OT-P0-007] A persisted recovery ID cannot be reused with changed intent.
func TestSwarmFixIntentDigestRejectsChangedContentAfterLostReply(t *testing.T) {
	posts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { posts++; w.WriteHeader(http.StatusConflict) }))
	defer server.Close()
	svc := &SwarmFixService{ResolveSwarmURL: func(context.Context) (string, error) { return server.URL, nil }, ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://ai-gateway.example/", nil }}
	original := testFixSubmission()
	original = preparedFix(t, svc, original)
	changed := original
	changed.Description = "Changed after the ambiguous network reply."
	_, err := svc.Submit(context.Background(), "human-token", changed)
	if !errors.Is(err, ErrInvalidFix) || posts != 0 {
		t.Fatalf("changed intent err=%v owner posts=%d", err, posts)
	}
}

func TestSwarmFixConflictReadbackRequiresMatchingIntentDigest(t *testing.T) {
	svcInput := testFixSubmission()
	posts, reads := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
			w.WriteHeader(http.StatusConflict)
			return
		}
		reads++
		_, _ = io.WriteString(w, `{"item":{"kind":"fix","name":"portal-report-123e4567e89b12d3a456426614174000","tags":["portal-report:123e4567-e89b-12d3-a456-426614174000","portal-intent:sha256:wrong"]}}`)
	}))
	defer server.Close()
	svc := &SwarmFixService{ResolveSwarmURL: func(context.Context) (string, error) { return server.URL, nil }, ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://ai-gateway.example/", nil }}
	_, err := svc.Submit(context.Background(), "human-token", preparedFix(t, svc, svcInput))
	if !errors.Is(err, ErrFixConflict) || posts != 1 || reads != 1 {
		t.Fatalf("err=%v posts=%d reads=%d", err, posts, reads)
	}
}

// [REQ:OT-P0-007] Owner evidence bounds are checked after sanitization.
func TestFixEvidenceBoundsIncludeMaxLogCountAndPerFieldByteCaps(t *testing.T) {
	svc := &SwarmFixService{ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://ai-gateway.example/", nil }}
	input := testFixSubmission()
	input.Logs = make([]LogEntry, MaxLogEntries)
	for i := range input.Logs {
		input.Logs[i] = LogEntry{Level: strings.Repeat("L", 100), Message: "short", Timestamp: strings.Repeat("T", 100)}
	}
	prepared, err := svc.Prepare(context.Background(), "human-token", input)
	if err != nil {
		t.Fatal(err)
	}
	input.IntentDigest = prepared
	normalized, err := svc.normalize(context.Background(), "human-token", input)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range normalized.Logs {
		if len(entry.Level) > 32 || len(entry.Message) > MaxLogMessage || len(entry.Timestamp) > 64 {
			t.Fatalf("log bounds exceeded: %+v", entry)
		}
	}
	input.Inspect = InspectElement{Selector: strings.Repeat("s", 600), Tag: strings.Repeat("t", 50), Text: strings.Repeat("界", 150), FontFamily: strings.Repeat("f", 150), FontSize: strings.Repeat("z", 50), FontWeight: strings.Repeat("w", 50), Color: strings.Repeat("c", 80), BackgroundColor: strings.Repeat("b", 80)}
	inspectNorm, err := svc.normalize(context.Background(), "human-token", input)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"selector": inspectNorm.Inspect.Selector, "tag": inspectNorm.Inspect.Tag, "text": inspectNorm.Inspect.Text, "font family": inspectNorm.Inspect.FontFamily, "font size": inspectNorm.Inspect.FontSize, "font weight": inspectNorm.Inspect.FontWeight, "color": inspectNorm.Inspect.Color, "background": inspectNorm.Inspect.BackgroundColor} {
		limits := map[string]int{"selector": 512, "tag": 32, "text": 240, "font family": 120, "font size": 32, "font weight": 16, "color": 64, "background": 64}
		if len(value) > limits[name] || !utf8.ValidString(value) {
			t.Errorf("%s evidence cap=%d got=%d", name, limits[name], len(value))
		}
	}
	input.Logs[0].Message = strings.Repeat("界", 800)
	input.Logs = input.Logs[:1]
	bounded, err := svc.Prepare(context.Background(), "human-token", input)
	if err != nil {
		t.Fatal(err)
	}
	_ = bounded
	tooMuchEvidence := testFixSubmission()
	tooMuchEvidence.Logs = make([]LogEntry, MaxLogEntries)
	for i := range tooMuchEvidence.Logs {
		tooMuchEvidence.Logs[i] = LogEntry{Message: strings.Repeat("x", MaxLogMessage)}
	}
	if _, err := svc.Prepare(context.Background(), "human-token", tooMuchEvidence); !errors.Is(err, ErrInvalidFix) {
		t.Fatalf("aggregate evidence cap error=%v", err)
	}
	normalizedOne, err := svc.normalize(context.Background(), "human-token", input)
	if err != nil || len(normalizedOne.Logs[0].Message) > MaxLogMessage || !utf8.ValidString(normalizedOne.Logs[0].Message) {
		t.Fatalf("Unicode log cap result=%v err=%v", normalizedOne.Logs[0].Message, err)
	}
	tooMany := testFixSubmission()
	tooMany.Logs = make([]LogEntry, MaxLogEntries+1)
	if _, err := svc.Prepare(context.Background(), "human-token", tooMany); !errors.Is(err, ErrInvalidFix) {
		t.Fatalf("over max logs error=%v", err)
	}
}

// [REQ:OT-P0-007] Malformed or oversized owner responses never become receipts.
func TestSwarmFixRejectsOversizedMalformedTrailingAndRedirectResponses(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		status         int
		want           error
		redirect       bool
	}{
		{"oversized", `{"item":{"kind":"fix","name":"` + "portal-report-123e4567e89b12d3a456426614174000" + `"}}` + strings.Repeat(" ", 64<<10), http.StatusOK, ErrFixUncertain, false},
		{"malformed", `{"item":`, http.StatusOK, ErrFixUncertain, false},
		{"trailing", `{"item":{"kind":"fix","name":"portal-report-123e4567e89b12d3a456426614174000"}} {}`, http.StatusOK, ErrFixUncertain, false},
		{"redirect", "", http.StatusFound, ErrFixUncertain, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			followed := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/target" {
					followed = true
					_, _ = io.WriteString(w, `{"item":{"kind":"fix","name":"portal-report-123e4567e89b12d3a456426614174000"}}`)
					return
				}
				if tc.redirect {
					http.Redirect(w, r, "/target", http.StatusFound)
					return
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.response)
			}))
			defer server.Close()
			svc := &SwarmFixService{ResolveSwarmURL: func(context.Context) (string, error) { return server.URL, nil }, ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://ai-gateway.example/", nil }}
			_, err := svc.Submit(context.Background(), "human-token", preparedFix(t, svc, testFixSubmission()))
			if !errors.Is(err, tc.want) || followed {
				t.Fatalf("error=%v followed=%v", err, followed)
			}
		})
	}
}

func TestSwarmFixConflictReadbackRejectsOversizedMalformedAndTrailingOwnerBodies(t *testing.T) {
	for _, body := range []string{strings.Repeat("x", (64<<10)+1), `{"item":`, `{"item":{"kind":"fix","name":"portal-report-123e4567e89b12d3a456426614174000","tags":[]}} {}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusConflict)
				return
			}
			_, _ = io.WriteString(w, body)
		}))
		svc := &SwarmFixService{ResolveSwarmURL: func(context.Context) (string, error) { return server.URL, nil }, ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://ai-gateway.example/", nil }}
		_, err := svc.Submit(context.Background(), "human-token", preparedFix(t, svc, testFixSubmission()))
		server.Close()
		if !errors.Is(err, ErrFixConflict) {
			t.Errorf("body len=%d err=%v", len(body), err)
		}
	}
}

func TestSwarmFixReturnsGenericFailureForOwner5xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "private owner detail and bearer secret")
	}))
	defer server.Close()
	svc := &SwarmFixService{ResolveSwarmURL: func(context.Context) (string, error) { return server.URL, nil }, ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://ai-gateway.example/", nil }}
	_, err := svc.Submit(context.Background(), "human-token", preparedFix(t, svc, testFixSubmission()))
	if !errors.Is(err, ErrFixUncertain) || strings.Contains(err.Error(), "private owner") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error leaked owner body: %v", err)
	}
}
