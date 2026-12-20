package feeds

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type responseBody string

func (body responseBody) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
}

type response struct {
	status  int
	body    string
	headers http.Header
}

func (r response) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: r.status, Header: r.headers, Body: io.NopCloser(strings.NewReader(r.body)), ContentLength: int64(len(r.body))}, nil
}

func TestFeedBoundAppliesBeforeProjection(t *testing.T) {
	calls := 0
	svc := Service{URL: "https://example.org", MaxBytes: 2, Transport: responseBody("{}"), Project: func(raw []byte) (any, error) {
		calls++
		return "projected", nil
	}}
	if data, err := svc.fetch(t.Context()); err != nil || string(data) != `"projected"` {
		t.Fatal(string(data), err)
	}
	svc.Transport = responseBody("{} ")
	if _, err := svc.fetch(t.Context()); err == nil || calls != 1 {
		t.Fatal("oversized response reached projection")
	}
}

func TestFeedRejectsInvalidConfigurationAndNonJSONResponses(t *testing.T) {
	validProject := func([]byte) (any, error) { return "ok", nil }
	for _, svc := range []Service{
		{URL: "https://example.org", MaxBytes: 10},
		{URL: "https://example.org", MaxBytes: 0, Project: validProject},
	} {
		if _, err := svc.fetch(t.Context()); err == nil {
			t.Fatal("invalid feed configuration was accepted")
		}
	}
	svc := Service{URL: "https://example.org", MaxBytes: 10, Project: validProject}
	svc.Transport = response{status: http.StatusOK, body: "<html>", headers: http.Header{"Content-Type": []string{"text/html"}}}
	if _, err := svc.fetch(t.Context()); err == nil || !strings.Contains(err.Error(), "content type") {
		t.Fatalf("HTML response accepted as JSON: %v", err)
	}
	svc.Transport = response{status: http.StatusOK, body: "{}", headers: http.Header{"Content-Type": []string{"application/json"}}}
	if data, err := svc.fetch(t.Context()); err != nil || string(data) != `"ok"` {
		t.Fatalf("valid JSON feed failed: %s %v", data, err)
	}
}

func TestValidateFeedContentTypeRequiresExactMediaType(t *testing.T) {
	for _, tc := range []struct {
		actual, expected string
		valid            bool
	}{
		{"application/json; charset=utf-8", "application/json", true},
		{"TEXT/PLAIN; charset=UTF-8", "text/plain", true},
		{"text/notjson", "application/json", false},
		{"application/jsonp", "application/json", false},
		{"", "application/json", false},
		{"application/json; broken", "application/json", false},
	} {
		err := validateFeedContentType(tc.actual, tc.expected)
		if (err == nil) != tc.valid {
			t.Errorf("validateFeedContentType(%q, %q) error = %v, valid = %t", tc.actual, tc.expected, err, tc.valid)
		}
	}
}

func TestFailureCodesAreStableAndNeverExposeUpstreamDetails(t *testing.T) {
	cases := []struct {
		name, want string
		response   response
	}{
		{"rate limited", "rate_limited", response{status: http.StatusTooManyRequests}},
		{"unavailable", "upstream_unavailable", response{status: http.StatusBadGateway}},
		{"rejected", "upstream_rejected", response{status: http.StatusForbidden}},
		{"oversize", "oversize_response", response{status: http.StatusOK, body: "12345"}},
		{"content type", "unexpected_content_type", response{status: http.StatusOK, body: "{}", headers: http.Header{"Content-Type": []string{"text/html"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := Service{URL: "https://example.org", MaxBytes: 4, Project: func([]byte) (any, error) { return nil, errors.New("private parser detail") }, Transport: tc.response}
			_, err := svc.fetch(t.Context())
			if err == nil || failureCode(err) != tc.want || strings.Contains(err.Error(), "private parser detail") {
				t.Fatalf("error classification = %q, want %q; err=%v", failureCode(err), tc.want, err)
			}
		})
	}
	projectErr := errors.New("private parser detail")
	if code := failureCode(failure{"invalid_payload", projectErr}); code != "invalid_payload" {
		t.Fatalf("parser failure code = %q", code)
	}
	if code := failureCode(errors.New("dial tcp secret-host")); code != "network_error" {
		t.Fatalf("network failure code = %q", code)
	}
}

func TestRetryTimeMatchesFailureClass(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		code string
		want time.Duration
	}{
		{"network_error", 5 * time.Minute},
		{"upstream_unavailable", 5 * time.Minute},
		{"rate_limited", time.Hour},
		{"upstream_rejected", 6 * time.Hour},
		{"unexpected_content_type", 6 * time.Hour},
		{"invalid_payload", 6 * time.Hour},
	} {
		if got := retryTime(now, tc.code); !got.Equal(now.Add(tc.want)) {
			t.Errorf("retryTime(%q) = %s, want %s", tc.code, got, now.Add(tc.want))
		}
	}
}

func TestRefreshAndReadFailClosedWhenDependenciesAreMissing(t *testing.T) {
	for _, svc := range []Service{
		{},
		{DB: nil, Now: func() time.Time { return time.Now() }, URL: "https://example.org", MaxBytes: 10, Project: func([]byte) (any, error) { return nil, nil }},
	} {
		if err := svc.RefreshIfDue(t.Context()); err == nil {
			t.Fatal("refresh accepted missing dependencies")
		}
		if _, err := svc.Read(t.Context(), new(any), new(any)); err == nil {
			t.Fatal("read accepted missing dependencies")
		}
	}
}
