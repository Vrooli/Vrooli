//go:build linux || darwin

package certification

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	browserapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	browserconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	browsertimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
)

type executionService struct {
	browserconnect.UnimplementedExecutionsServiceHandler
	fixture *browserAssertionOwnerFake
}

func (s executionService) GetExecution(ctx context.Context, req *connect.Request[browserapi.GetExecutionRequest]) (*connect.Response[browserapi.GetExecutionResponse], error) {
	if !localhttp.IsOwner(ctx) || req.Header().Get("Authorization") != "" || req.Msg.ExecutionId != s.fixture.execution.ExecutionId {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("unverified execution lookup"))
	}
	return connect.NewResponse(&browserapi.GetExecutionResponse{Execution: s.fixture.execution}), nil
}
func (s executionService) GetExecutionTimeline(ctx context.Context, req *connect.Request[browserapi.GetExecutionTimelineRequest]) (*connect.Response[browsertimeline.ExecutionTimeline], error) {
	if !localhttp.IsOwner(ctx) || req.Header().Get("Authorization") != "" || req.Msg.ExecutionId != s.fixture.execution.ExecutionId {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("unverified timeline lookup"))
	}
	return connect.NewResponse(s.fixture.timeline), nil
}

func TestDeviceControlExecutionOwnerUsesOnlyPrivateTransport(t *testing.T) {
	variant := "certification-" + uuid.NewString()[:12]
	t.Setenv("VROOLI_VARIANT", variant)
	t.Setenv("VROOLI_VARIANT_DEPENDENCIES", "device-control")
	t.Setenv("VROOLI_API_TOKEN", "unused-fixture")
	namespace := localhttp.ScenarioNamespace("device-control")
	if namespace != "device-control@"+variant || cliutil.ResolveShadowTarget("device-control") != namespace {
		t.Fatal("fixture variant unavailable")
	}
	listener, err := localhttp.Listen(namespace)
	if err != nil {
		t.Fatal(err)
	}
	result, assertion, fixture := browserOwnerFixture(t)
	mux := http.NewServeMux()
	mux.Handle(browserconnect.NewExecutionsServiceHandler(executionService{fixture: fixture}))
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	defer srv.Close()
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(srv, listener) }()
	owner := NewDeviceControlAssertionOwner(2 * time.Second)
	proof, err := VerifyBrowserAssertionOwnerReceipt(t.Context(), owner, result, assertion)
	if err != nil || proof.Owner != "Device Control" || proof.ExecutionID != fixture.execution.ExecutionId {
		t.Fatalf("proof=%+v err=%v", proof, err)
	}
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
	if _, err := owner.GetExecution(t.Context(), proof.ExecutionID); err == nil {
		t.Fatal("accepted evidence after owner stopped")
	}
}
