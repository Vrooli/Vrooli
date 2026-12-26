package health_test

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/handlers/health"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/buildidentity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/server"

	"github.com/vrooli/api-core/apihttptest"
	"github.com/vrooli/api-core/databasetest"
	httpx "github.com/vrooli/api-core/servertest"

	"github.com/vrooli/api-core/schedule"

	"github.com/stretchr/testify/require"
	healthv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/shared"

	"github.com/gorilla/mux"
)

// TestHealthHandler exercises the production /health endpoint through
// the full middleware stack — exactly as a real HTTP client would hit
// it. Failure modes the test covers:
//
//   - happy path: ping succeeds → status="healthy", readiness=true,
//     HTTP 200, dependencies.database.connected=true
//   - critical dependency failure: ping errors → status="unhealthy",
//     readiness=false, HTTP 503, dependencies.database.connected=false,
//     error message surfaced verbatim
//   - the handler invokes the Pinger exactly once per request (no
//     accidental double-checks, no zero-checks)
//
// The pattern: spin up a *server.Server with mocked deps, wrap it in
// httpx.NewLiveServer (real httptest.Server over real socket), issue a
// real HTTP request, decode JSON straight into the generated proto
// type via apihttptest.MustUnmarshalProto, assert on typed fields. Same
// shape every future handler test in this scenario should follow —
// when the endpoint's wire shape lives in packages/proto/, decode
// through protojson; when it doesn't yet, MustDecodeJSON is the
// fallback (but adding the proto first is the right move).
func TestHealthHandler(t *testing.T) {
	cases := []struct {
		name           string
		pingErr        error
		wantStatusCode int
		wantStatus     string
		wantReadiness  bool
		wantConnected  bool
		wantErrSubstr  string
	}{
		{
			name:           "ok",
			pingErr:        nil,
			wantStatusCode: http.StatusOK,
			wantStatus:     "healthy",
			wantReadiness:  true,
			wantConnected:  true,
		},
		{
			name:           "db_unreachable",
			pingErr:        errors.New("connection refused"),
			wantStatusCode: http.StatusServiceUnavailable,
			wantStatus:     "unhealthy",
			wantReadiness:  false,
			wantConnected:  false,
			wantErrSubstr:  "connection refused",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pinger := &databasetest.FakePinger{PingErr: tc.pingErr}
			h := health.NewHandler(health.Deps{
				Pinger:  pinger,
				Service: "react-vite-test",
				Version: "1.0.0",
			})
			mod := module.Module{
				Name: "health",
				Mount: func(r *mux.Router) {
					r.HandleFunc("/health", h).Methods(http.MethodGet)
				},
			}
			srv := server.New(
				server.Deps{Clock: schedule.System(), Logger: log.New(io.Discard, "", 0)},
				mod,
			)
			live := httpx.NewLiveServer(t, srv)

			resp, body := live.Do(t, http.MethodGet, "/health", nil)
			apihttptest.AssertStatus(t, resp, tc.wantStatusCode)

			got := apihttptest.MustUnmarshalProto[healthv1.Response](t, body)
			require.Equal(t, tc.wantStatus, got.Status, "response.status")
			require.Equal(t, "react-vite-test", got.Service, "response.service")
			require.Equal(t, "1.0.0", got.Version, "response.version")
			require.Equal(t, tc.wantReadiness, got.Readiness, "response.readiness")

			dep, ok := got.Dependencies["database"]
			require.True(t, ok, "response.dependencies must include 'database'; got %v", got.Dependencies)
			require.Equal(t, tc.wantConnected, dep.Connected, "dependencies.database.connected")
			if tc.wantErrSubstr != "" {
				require.Contains(t, fmt.Sprint(dep.Error), tc.wantErrSubstr, "dependencies.database.error")
			}

			require.Equal(t, int64(1), pinger.Calls.Load(), "Pinger.PingContext call count")
		})
	}
}

func TestHealthHandlerReportsLifecycleSelectedIdentity(t *testing.T) {
	t.Setenv("VROOLI_BUILD_IDENTITY", "sha256:selected-source")
	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "release-17")
	t.Setenv("VROOLI_RUNTIME_RELEASE_OPERATION_ID", "select-23")
	t.Setenv("VROOLI_START_OPERATION_ID", "start-31")
	previousBuildIdentity := buildidentity.SourceIdentity
	buildidentity.SourceIdentity = "sha256:embedded-source"
	t.Cleanup(func() { buildidentity.SourceIdentity = previousBuildIdentity })
	for _, tc := range []struct {
		name      string
		pingErr   error
		wantCode  int
		wantReady bool
	}{
		{name: "ready", wantCode: http.StatusOK, wantReady: true},
		{name: "database-degraded", pingErr: errors.New("db unavailable"), wantCode: http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pinger := &databasetest.FakePinger{PingErr: tc.pingErr}
			mod := health.Module(pinger, "device-control-test", "1.0.0")
			srv := server.New(server.Deps{Clock: schedule.System(), Logger: log.New(io.Discard, "", 0)}, mod)
			live := httpx.NewLiveServer(t, srv)
			for _, path := range []string{"/health", "/api/v1/health"} {
				resp, body := live.Do(t, http.MethodGet, path, nil)
				apihttptest.AssertStatus(t, resp, tc.wantCode)
				got := apihttptest.MustUnmarshalProto[healthv1.Response](t, body)
				require.Equal(t, tc.wantReady, got.Readiness, path+" readiness")
				require.Equal(t, "sha256:selected-source", got.BuildIdentity, path+" lifecycle-selected identity")
				require.Equal(t, "sha256:embedded-source", got.ArtifactBuildIdentity, path+" immutable artifact identity")
				require.Equal(t, "release-17", got.RuntimeReleaseId, path+" runtime release")
				require.Equal(t, "select-23", got.RuntimeReleaseOperationId, path+" release operation")
				require.Equal(t, "start-31", got.StartOperationId, path+" start operation")
			}
			require.Equal(t, int64(2), pinger.Calls.Load(), "both aliases must invoke the same health check once")
		})
	}
}

func TestHealthHandlerDoesNotInventArtifactIdentityFromLifecycleEnvironment(t *testing.T) {
	t.Setenv("VROOLI_BUILD_IDENTITY", "sha256:spoofed-environment")
	previousBuildIdentity := buildidentity.SourceIdentity
	buildidentity.SourceIdentity = ""
	t.Cleanup(func() { buildidentity.SourceIdentity = previousBuildIdentity })

	pinger := &databasetest.FakePinger{}
	mod := health.Module(pinger, "device-control-test", "1.0.0")
	srv := server.New(server.Deps{Clock: schedule.System(), Logger: log.New(io.Discard, "", 0)}, mod)
	live := httpx.NewLiveServer(t, srv)
	resp, body := live.Do(t, http.MethodGet, "/health", nil)
	apihttptest.AssertStatus(t, resp, http.StatusOK)
	got := apihttptest.MustUnmarshalProto[healthv1.Response](t, body)
	require.Equal(t, "sha256:spoofed-environment", got.BuildIdentity, "lifecycle-selected identity remains a distinct response field")
	require.Empty(t, got.ArtifactBuildIdentity, "an unstamped artifact has no immutable source identity")
}
