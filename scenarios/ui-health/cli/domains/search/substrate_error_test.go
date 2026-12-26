package search

import (
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
)

func TestSubstrateSearchErrorKeepsMissingEndpointDistinctFromNoResults(t *testing.T) {
	cause := errors.New("not found")
	got := substrateSearchError(connect.NewError(connect.CodeNotFound, cause))
	for _, want := range []string{"UI substrate API unavailable", "UISubstrateService/SearchUISubstrate", "route/build parity is unverified", "not a zero-result response"} {
		if !strings.Contains(got.Error(), want) {
			t.Fatalf("missing-endpoint error omitted %q: %v", want, got)
		}
	}
	if !errors.Is(got, cause) {
		t.Fatalf("missing-endpoint error must preserve its cause: %v", got)
	}
}

func TestSubstrateSearchErrorDoesNotRelabelOtherTransportFailures(t *testing.T) {
	got := substrateSearchError(connect.NewError(connect.CodeUnavailable, errors.New("connection refused")))
	if strings.Contains(got.Error(), "not a zero-result response") || !strings.Contains(got.Error(), "search UI substrate anatomy") {
		t.Fatalf("non-404 transport failure was misclassified: %v", got)
	}
}
