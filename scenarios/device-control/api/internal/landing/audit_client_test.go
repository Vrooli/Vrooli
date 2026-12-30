package landing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	lh "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse"
)

type auditorDeadlineProbe struct {
	deadline  time.Time
	requested string
}

func (p *auditorDeadlineProbe) RoundTrip(req *http.Request) (*http.Response, error) {
	p.deadline, _ = req.Context().Deadline()
	p.requested = req.URL.String()
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}")), Request: req}, nil
}

func TestLocalAuditorClientIsBounded(t *testing.T) {
	client := localAuditorClient()
	require.Equal(t, anonymousLoadBudget, client.Timeout)
	require.NotNil(t, client.Transport)
	require.ErrorIs(t, client.CheckRedirect(&http.Request{}, nil), http.ErrUseLastResponse)

	probe := &auditorDeadlineProbe{}
	client.Transport = probe
	started := time.Now()
	resp, err := client.Post(localhttp.BaseURL+"/probe", "application/json", strings.NewReader("{}"))
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.WithinDuration(t, started.Add(anonymousLoadBudget), probe.deadline, 2*time.Second)

	parent, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(parent, http.MethodPost, localhttp.BaseURL+"/probe", strings.NewReader("{}"))
	require.NoError(t, err)
	resp, err = client.Do(req)
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.WithinDuration(t, started.Add(20*time.Second), probe.deadline, 2*time.Second)
}

type budgetAuditor struct {
	deadline time.Time
	calls    int
}

func (a *budgetAuditor) RunLighthouse(ctx context.Context, _ *connect.Request[lh.RunLighthouseRequest]) (*connect.Response[lh.RunLighthouseResponse], error) {
	a.calls++
	a.deadline, _ = ctx.Deadline()
	return nil, connect.NewError(connect.CodeUnavailable, io.EOF)
}

func TestMeasureUsesDomainBudgetsAndCallerDeadline(t *testing.T) {
	scenario := localhttp.ScenarioNamespace("bikes")
	anonymous, ok := OpeningRoute(scenario, "/start")
	require.True(t, ok)
	auditor := &budgetAuditor{}
	started := time.Now()
	_, _ = anonymous.Measure(context.Background(), auditor)
	require.Equal(t, 1, auditor.calls)
	require.WithinDuration(t, started.Add(anonymousLoadBudget), auditor.deadline, 2*time.Second)

	reviewed, ok := CurrentPage(scenario, "http://localhost:9045/start")
	require.True(t, ok)
	started = time.Now()
	_, _ = reviewed.Measure(context.Background(), auditor)
	require.Equal(t, 2, auditor.calls)
	require.WithinDuration(t, started.Add(reviewedPageBudget), auditor.deadline, 2*time.Second)

	parent, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	started = time.Now()
	_, _ = anonymous.Measure(parent, auditor)
	require.Equal(t, 3, auditor.calls)
	require.WithinDuration(t, started.Add(12*time.Second), auditor.deadline, 2*time.Second)
}
