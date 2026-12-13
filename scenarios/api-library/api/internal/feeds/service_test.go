package feeds

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type responseBody string

func (body responseBody) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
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
