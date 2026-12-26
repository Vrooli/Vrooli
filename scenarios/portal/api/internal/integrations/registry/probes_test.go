package registry

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type recordingHTTPDoer struct {
	statuses []int
	requests []*http.Request
}

func (d *recordingHTTPDoer) Do(request *http.Request) (*http.Response, error) {
	d.requests = append(d.requests, request.Clone(request.Context()))
	status := http.StatusOK
	if len(d.statuses) > 0 {
		status, d.statuses = d.statuses[0], d.statuses[1:]
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
}

func TestOpenRouterProbeSupportsConfiguredHTTPSProviderAndRecoversAfterLoss(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "test-only-key")
	t.Setenv("OPENROUTER_BASE_URL", "https://models.example.test/openai/v1/")
	doer := &recordingHTTPDoer{statuses: []int{http.StatusServiceUnavailable, http.StatusOK}}
	probe := OpenRouterProbe{Client: doer}

	down := probe.Probe(context.Background())
	require.False(t, down.OK)
	require.True(t, down.Degraded)
	require.Contains(t, down.Reason, "503")

	up := probe.Probe(context.Background())
	require.True(t, up.OK)
	require.False(t, up.Degraded)
	require.Len(t, doer.requests, 2)
	for _, request := range doer.requests {
		require.Equal(t, "https://models.example.test/openai/v1/models", request.URL.String())
		require.Equal(t, "Bearer test-only-key", request.Header.Get("Authorization"))
	}
}

func TestOpenRouterProbeNeverSendsKeyToUnsupportedEndpoint(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "test-only-key")
	t.Setenv("OPENROUTER_BASE_URL", "http://192.168.1.10:11434/v1")
	doer := &recordingHTTPDoer{}

	result := (OpenRouterProbe{Client: doer}).Probe(context.Background())
	require.False(t, result.OK)
	require.Contains(t, result.Reason, "OPENROUTER_BASE_URL")
	require.Empty(t, doer.requests)
}
