package inspection

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestGPTZeroOversizedTextIsNotSent(t *testing.T) {
	called := false
	g := GPTZero{APIKey: "test", Client: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		called = true
		return nil, nil
	})}}
	result := g.Detect(context.Background(), strings.Repeat("a", 150001))
	if called || result.Status != "error" || !strings.Contains(result.Detail, "No text was sent") {
		t.Fatalf("unexpected result: called=%v result=%+v", called, result)
	}
}
