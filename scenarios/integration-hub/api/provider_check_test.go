package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/keycatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/testutil"
)

type fixtureKeys struct {
	*fakeCredentials
	version string
}

func (f *fixtureKeys) Status(ctx context.Context, id, field string) (CredentialStatus, error) {
	s, err := f.fakeCredentials.Status(ctx, id, field)
	s.Version = f.version
	return s, err
}

func (f *fixtureKeys) readKey(ctx context.Context, id, version string) (string, error) {
	if version != f.version {
		return "", errNotFound
	}
	return f.values[id+":"+credentialField], nil
}

func TestOwnerProviderCheck(t *testing.T) {
	// [REQ:INTEGRATION-HUB-P0-002]
	h, credentials := testHub(t)
	keys := &fixtureKeys{credentials, "v1"}
	h.credentials = keys
	ctx := humanContext("owner")
	create := authed(&commonv1.ConnectionMutationRequest{ConnectionId: "one", ConnectorId: "firecrawl", CredentialValue: "synthetic-value"})
	if _, err := h.CreateConnection(ctx, create); err != nil {
		t.Fatal(err)
	}
	calls := 0
	v := providerVerifier{hub: h, reader: keys, transport: testutil.RoundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://api.firecrawl.dev/v2/team/credit-usage" || r.Header.Get("Authorization") != "Bearer synthetic-value" || r.Method != "GET" || r.Body != nil {
			t.Fatal("unexpected destination or metadata request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"data":{"remainingCredits":42,"private":"not-for-output"}}`))}, nil
	})}
	send := func(c context.Context, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/provider-checks", strings.NewReader(body)).WithContext(c)
		r.Header.Set("Content-Type", "application/json")
		v.ServeHTTP(w, r)
		return w
	}
	const body = `{"id":"one","connector":"firecrawl"}`
	for _, tc := range []struct {
		ctx     context.Context
		payload string
		code    int
	}{
		{context.Background(), body, 401},
		{humanContext("other"), body, 404},
		{ctx, `{"id":"one","connector":"openai"}`, 404},
		{ctx, `{"id":"one","connector":"firecrawl","url":"https://example.org"}`, 400},
		{ctx, `{"id":"one","connector":"unknown"}`, 400},
	} {
		if w := send(tc.ctx, tc.payload); w.Code != tc.code {
			t.Fatalf("expected %d, got %d", tc.code, w.Code)
		}
	}
	if calls != 0 {
		t.Fatal("provider contacted without matching authorized connection")
	}
	w := send(ctx, body)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"accepted"`) || calls != 1 {
		t.Fatalf("verification failed: %d %s", w.Code, w.Body.String())
	}
	raw, err := os.ReadFile(h.store.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"synthetic-value", "not-for-output", "remainingCredits"} {
		if strings.Contains(string(raw)+w.Body.String(), secret) {
			t.Fatal("private metadata leaked")
		}
	}
	restored, err := NewStore(h.store.path)
	if err != nil {
		t.Fatal(err)
	}
	h.store = restored
	assertAction := func(contains string) {
		t.Helper()
		got, err := h.GetConnection(ctx, authed(&commonv1.GetConnectionRequest{ConnectionId: "one"}))
		if err != nil || !strings.Contains(got.Msg.Connection.NextAction, contains) {
			t.Fatalf("expected %q, got %v, %v", contains, got, err)
		}
	}
	assertAction("Metadata request accepted")
	if _, err = h.ProbeConnection(ctx, create); err != nil {
		t.Fatal(err)
	}
	assertAction("Metadata request accepted")
	if calls != 1 {
		t.Fatal("local probe contacted provider")
	}
	then := h.now()
	h.now = func() time.Time { return then.Add(25 * time.Hour) }
	assertAction("stale")
	keys.version = "v2"
	if _, err = h.RefreshConnection(ctx, create); err != nil {
		t.Fatal(err)
	}
	assertAction("unchecked")
	v.transport = testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		keys.version = "v3"
		return &http.Response{StatusCode: 401, Body: http.NoBody}, nil
	})
	if w := send(ctx, body); w.Code != 409 {
		t.Fatalf("accepted superseded observation: %d", w.Code)
	}
	assertAction("unchecked")
	if _, err = h.RevokeConnection(ctx, create); err != nil {
		t.Fatal(err)
	}
	if w := send(ctx, body); w.Code != 409 {
		t.Fatal("probed revoked connection")
	}
}

func TestMetadataCheckResponses(t *testing.T) {
	spec, _ := keycatalog.CheckFor("firecrawl")
	for _, tc := range []struct {
		code       int
		body, want string
	}{
		{401, "", "rejected"},
		{403, "", "permission_denied"},
		{429, "", "rate_limited"},
		{402, "", "billing_required"},
		{503, "", "unavailable"},
		{302, "", "unavailable"},
		{200, "<html>", "unexpected_response"},
		{200, `{"success":false,"data":{"x":1}}`, "unexpected_response"},
		{200, `{"data":null}`, "unexpected_response"},
	} {
		calls := 0
		transport := testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: tc.code, Header: http.Header{"Location": {"https://example.org"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		if got := checkProvider(t.Context(), transport, spec, "firecrawl", "fixture"); got != tc.want || calls != 1 {
			t.Fatalf("status %d got %s, %d calls", tc.code, got, calls)
		}
	}
}

func TestReviewedChecks(t *testing.T) {
	for _, tc := range []struct{ id, header, credential, response, state string }{
		{"firecrawl", "Authorization", "Bearer fixture", `{"success":true,"data":{"remainingCredits":0}}`, "quota_exhausted"},
		{"openrouter", "Authorization", "Bearer fixture", `{"data":{"label":"owner","limit_remaining":null}}`, "accepted"},
		{"openrouter", "Authorization", "Bearer fixture", `{"data":{"label":"owner","limit_remaining":0}}`, "quota_exhausted"},
		{"tavily", "Authorization", "Bearer fixture", `{"key":{"usage":7,"limit":7}}`, "quota_exhausted"},
		{"tavily", "Authorization", "Bearer fixture", `{"key":{"usage":0,"limit":null}}`, "accepted"},
		{"openai", "Authorization", "Bearer fixture", `{"data":[{"id":"model"}]}`, "accepted"},
		{"anthropic", "x-api-key", "fixture", `{"data":[]}`, "accepted"},
		{"groq", "Authorization", "Bearer fixture", `{"data":[null]}`, "unexpected_response"},
		{"groq", "Authorization", "Bearer fixture", `{"data":[]}`, "accepted"},
		{"mistral", "Authorization", "Bearer fixture", `{"data":[]}`, "accepted"},
		{"cohere", "Authorization", "Bearer fixture", `{"models":[]}`, "accepted"},
		{"gemini", "x-goog-api-key", "fixture", `{"models":[]}`, "accepted"},
		{"replicate", "Authorization", "Bearer fixture", `{"username":"account"}`, "accepted"},
		{"elevenlabs", "xi-api-key", "fixture", `{"user_id":"account"}`, "accepted"},
		{"deepgram", "Authorization", "Token fixture", `{"projects":[]}`, "accepted"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			spec, ok := keycatalog.CheckFor(tc.id)
			if !ok {
				t.Fatal("missing reviewed check")
			}
			transport := testutil.RoundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get(tc.header) != tc.credential || r.URL.String() != spec.URL || r.Method != "GET" || r.Body != nil {
					t.Fatal("unexpected request")
				}
				if tc.id == "anthropic" && r.Header.Get("anthropic-version") == "" {
					t.Fatal("missing version")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			})
			if got := checkProvider(t.Context(), transport, spec, tc.id, "fixture"); got != tc.state {
				t.Fatalf("got %s, want %s", got, tc.state)
			}
		})
	}
}

// An overlapping check must not make an extra credentialed provider request.
// A canceled request is not evidence of an outage.
func TestProviderCheckOverlapAndCancellation(t *testing.T) {
	h, credentials := testHub(t)
	keys := &fixtureKeys{credentials, "v1"}
	h.credentials = keys
	owner := humanContext("owner")
	if _, err := h.CreateConnection(owner, authed(&commonv1.ConnectionMutationRequest{ConnectionId: "one", ConnectorId: "firecrawl", CredentialValue: "synthetic"})); err != nil {
		t.Fatal(err)
	}
	v := providerVerifier{hub: h, reader: keys}
	send := func(ctx context.Context) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/provider-checks", strings.NewReader(`{"id":"one","connector":"firecrawl"}`)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		v.ServeHTTP(w, r)
		return w
	}
	accepted := testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"data":{"remainingCredits":1}}`))}, nil
	})
	v.transport = accepted
	if w := send(owner); w.Code != 200 {
		t.Fatal(w.Code)
	}
	ctx, cancel := context.WithCancel(owner)
	defer cancel()
	calls := 0
	v.transport = testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		if calls > 1 {
			t.Fatal("duplicate reached provider")
		}
		if w := send(owner); w.Code != 429 || w.Header().Get("Retry-After") == "" {
			t.Fatal("overlap not rejected", w.Code)
		}
		if w := send(humanContext("other")); w.Code != 404 {
			t.Fatal("busy state leaked to another owner", w.Code)
		}
		cancel()
		return nil, context.Canceled
	})
	send(ctx)
	got, err := h.GetConnection(owner, authed(&commonv1.GetConnectionRequest{ConnectionId: "one"}))
	if err != nil || calls != 1 || got.Msg.Connection.ReasonCode != "provider_accepted" {
		t.Fatal("cancellation lost prior result", err)
	}
	v.transport = accepted
	if w := send(owner); w.Code != 200 {
		t.Fatal("reservation not released", w.Code)
	}
}
