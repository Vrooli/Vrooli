package workbench

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
)

type visualDeadlineProbe struct {
	deadline time.Time
}

func (p *visualDeadlineProbe) RoundTrip(req *http.Request) (*http.Response, error) {
	p.deadline, _ = req.Context().Deadline()
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}")), Request: req}, nil
}

func TestLocalComparatorClientIsBounded(t *testing.T) {
	client := localComparatorClient()
	require.Equal(t, visualCompareBudget, client.Timeout)
	require.NotNil(t, client.Transport)
	require.ErrorIs(t, client.CheckRedirect(&http.Request{}, nil), http.ErrUseLastResponse)

	probe := &visualDeadlineProbe{}
	client.Transport = probe
	started := time.Now()
	resp, err := client.Post(localhttp.BaseURL+"/probe", "application/json", strings.NewReader("{}"))
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.WithinDuration(t, started.Add(visualCompareBudget), probe.deadline, 2*time.Second)

	parent, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(parent, http.MethodPost, localhttp.BaseURL+"/probe", strings.NewReader("{}"))
	require.NoError(t, err)
	resp, err = client.Do(req)
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.WithinDuration(t, started.Add(3*time.Second), probe.deadline, 2*time.Second)
}
