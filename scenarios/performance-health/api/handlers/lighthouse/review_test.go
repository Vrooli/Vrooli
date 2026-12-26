package lighthouse

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	lighthousev1 "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse"
	lighthouseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse/lighthouse_v1connect"

	internallh "performance-health/internal/lighthouse"
)

type reviewRunner struct{ fakeRunner }

func (r *reviewRunner) RunRoute(_ context.Context, scenario string, selection internallh.Selection) (internallh.Result, error) {
	route, loads := selection.Path, selection.ColdLoads
	ms := int64(932)
	return internallh.Result{
		Scenario: scenario, RoutePath: route, ColdLoads: loads, Outcome: internallh.OutcomeScored,
		Pages: []internallh.PageScore{{URL: "http://127.0.0.1:9000" + route, Performance: 0.7, LCPMs: &ms, Violations: []string{"performance 0.70 < error 0.80"}, ErrorViolations: []string{"performance 0.70 < error 0.80"}}},
	}, nil
}

func TestReviewedLighthouseOwnerOnly(t *testing.T) {
	runner := &reviewRunner{}
	handler := NewHandler(internallh.NewService(runner), nil)
	router := http.NewServeMux()
	router.Handle(lighthouseconnect.NewLighthouseServiceHandler(handler))
	request := func() *connect.Request[lighthousev1.RunLighthouseRequest] {
		return connect.NewRequest(&lighthousev1.RunLighthouseRequest{Scenario: "sample@review", RoutePath: "/ui", ColdLoads: 3})
	}
	reviewed := func() *connect.Request[lighthousev1.RunLighthouseRequest] {
		return connect.NewRequest(&lighthousev1.RunLighthouseRequest{Scenario: "sample@review", ReviewedUrl: "http://127.0.0.1:9000/ui", ColdLoads: 1})
	}
	tcp := httptest.NewServer(router)
	defer tcp.Close()
	public := lighthouseconnect.NewLighthouseServiceClient(tcp.Client(), tcp.URL)
	forged := request()
	forged.Header().Set("X-Vrooli-Local-HTTP-Role", "owner")
	_, err := public.RunLighthouse(t.Context(), forged)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	forged = reviewed()
	forged.Header().Set("X-Vrooli-Local-HTTP-Role", "owner")
	_, err = public.RunLighthouse(t.Context(), forged)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	namespace := "review-lh-" + rand.Text()
	listener, err := localhttp.Listen(namespace)
	if errors.Is(err, localhttp.ErrUnsupported) {
		t.Skip(err)
	}
	require.NoError(t, err)
	server := &http.Server{Handler: router}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	defer func() { require.NoError(t, server.Close()); require.ErrorIs(t, <-done, http.ErrServerClosed) }()
	ownerHTTP := &http.Client{Transport: localhttp.NewTransport(namespace, false), Timeout: 5 * time.Second}
	defer ownerHTTP.CloseIdleConnections()
	owner := lighthouseconnect.NewLighthouseServiceClient(ownerHTTP, localhttp.BaseURL)
	for _, change := range []func(*lighthousev1.RunLighthouseRequest){
		func(s *lighthousev1.RunLighthouseRequest) { s.Path = "/tmp" },
		func(s *lighthousev1.RunLighthouseRequest) { s.RoutePath = "" },
		func(s *lighthousev1.RunLighthouseRequest) { s.ColdLoads = 0 },
		func(s *lighthousev1.RunLighthouseRequest) { s.RoutePath = "/ui?q=private" },
	} {
		input := request()
		change(input.Msg)
		_, err := owner.RunLighthouse(t.Context(), input)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
	for _, change := range []func(*lighthousev1.RunLighthouseRequest){
		func(s *lighthousev1.RunLighthouseRequest) { s.ColdLoads = 0 },
		func(s *lighthousev1.RunLighthouseRequest) { s.ColdLoads = 3 },
		func(s *lighthousev1.RunLighthouseRequest) { s.Path = "/tmp" },
		func(s *lighthousev1.RunLighthouseRequest) { s.RoutePath = "/ui" },
		func(s *lighthousev1.RunLighthouseRequest) { s.ReviewedUrl += "?key=private" },
		// An older owner receives this shape when it ignores reviewed_url.
		func(s *lighthousev1.RunLighthouseRequest) { s.ReviewedUrl = "" },
	} {
		input := reviewed()
		change(input.Msg)
		_, err := owner.RunLighthouse(t.Context(), input)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		require.NotContains(t, err.Error(), "private")
	}
	personalHTTP := &http.Client{Transport: localhttp.NewScenarioBrowserTransport(namespace), Timeout: 5 * time.Second}
	defer personalHTTP.CloseIdleConnections()
	personal := lighthouseconnect.NewLighthouseServiceClient(personalHTTP, localhttp.BaseURL)
	_, err = personal.RunLighthouse(t.Context(), request())
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = personal.RunLighthouse(t.Context(), reviewed())
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	result, err := owner.RunLighthouse(t.Context(), request())
	require.NoError(t, err)
	require.Equal(t, lighthousev1.LighthouseScope_LIGHTHOUSE_SCOPE_ANONYMOUS_LANDING, result.Msg.Scope)
	require.Equal(t, "sample@review", result.Msg.Scenario)
	require.Equal(t, "/ui", result.Msg.RoutePath)
	require.Equal(t, uint32(3), result.Msg.ColdLoads)
	require.Len(t, result.Msg.Pages, 1)
	require.Equal(t, int64(932), result.Msg.Pages[0].GetLcpMs())
	require.Equal(t, []string{"performance 0.70 < error 0.80"}, result.Msg.Pages[0].ErrorViolations)
	result, err = owner.RunLighthouse(t.Context(), reviewed())
	require.NoError(t, err)
	require.Equal(t, lighthousev1.LighthouseScope_LIGHTHOUSE_SCOPE_ANONYMOUS_LANDING, result.Msg.Scope)
	require.Equal(t, "sample@review", result.Msg.Scenario)
	require.Equal(t, "/ui", result.Msg.RoutePath)
	require.Equal(t, uint32(1), result.Msg.ColdLoads)
	require.Len(t, result.Msg.Pages, 1)
	require.Equal(t, reviewed().Msg.ReviewedUrl, result.Msg.Pages[0].Url)
	require.False(t, runner.called)
}
