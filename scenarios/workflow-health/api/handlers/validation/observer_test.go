package validation

import (
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/workflows"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestReviewedSelectedCasesRequireOwnerAndPreservePin(t *testing.T) {
	h, root := selectedFixture(t)
	ctx := t.Context()
	router := http.NewServeMux()
	router.Handle(validationconnect.NewSelectedValidationRunServiceHandler(h))
	router.Handle(validationconnect.NewDurableValidationRunServiceHandler(h))
	namespace := "workflow-review-" + rand.Text()
	listener, err := localhttp.Listen(namespace)
	if errors.Is(err, localhttp.ErrUnsupported) {
		t.Skip(err)
	}
	require.NoError(t, err)
	server := &http.Server{Handler: router}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	t.Cleanup(func() {
		require.NoError(t, server.Close())
		require.ErrorIs(t, <-done, http.ErrServerClosed)
	})
	owner := &http.Client{Transport: localhttp.NewTransport(namespace, false), Timeout: 10 * time.Second}
	defer owner.CloseIdleConnections()
	starts := validationconnect.NewSelectedValidationRunServiceClient(owner, localhttp.BaseURL)
	runs := validationconnect.NewDurableValidationRunServiceClient(owner, localhttp.BaseURL)
	public := httptest.NewServer(router)
	defer public.Close()
	tcpStarts := validationconnect.NewSelectedValidationRunServiceClient(public.Client(), public.URL)
	tcpRuns := validationconnect.NewDurableValidationRunServiceClient(public.Client(), public.URL)
	paths := []string{"bas/cases/a.json", "bas/cases/b.json"}
	digest := func() string {
		c, err := workflows.ScanScenario(root)
		require.NoError(t, err)
		pin, err := workflows.ObserverSelectionDigest(c, paths)
		require.NoError(t, err)
		return pin
	}
	request := &validationv1.StartValidationRunRequest{
		Scenario: "selected", Path: root, IdempotencyKey: "review-one",
		CapabilitySubset:    []string{workflows.ObserverCapability},
		BrowserCaseSelector: &validationv1.BrowserCaseSelector{CasePaths: paths, ObserverDigest: digest()},
	}
	forged := connect.NewRequest(request)
	forged.Header().Set("X-Vrooli-Local-HTTP-Role", "owner")
	_, err = tcpStarts.StartSelectedValidationRun(ctx, forged)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	for _, alter := range []func(*validationv1.StartValidationRunRequest){
		func(r *validationv1.StartValidationRunRequest) { r.CapabilitySubset = nil },
		func(r *validationv1.StartValidationRunRequest) {
			r.CapabilitySubset = append(r.CapabilitySubset, "unrelated")
		},
		func(r *validationv1.StartValidationRunRequest) { r.BrowserCaseSelector.ObserverDigest = "" },
		func(r *validationv1.StartValidationRunRequest) {
			r.BrowserCaseSelector.CasePaths = append(r.BrowserCaseSelector.CasePaths, paths[0])
		},
		func(r *validationv1.StartValidationRunRequest) {
			r.DesktopBinding = &validationv1.DesktopValidationBinding{}
		},
	} {
		bad := proto.Clone(request).(*validationv1.StartValidationRunRequest)
		alter(bad)
		_, err := starts.StartSelectedValidationRun(ctx, connect.NewRequest(bad))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
	started, err := starts.StartSelectedValidationRun(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	id := started.Msg.GetRun().GetRunId()
	require.NotEmpty(t, id)
	require.True(t, proto.Equal(request.BrowserCaseSelector, started.Msg.Run.BrowserCaseSelector))
	wait := &validationv1.WaitValidationRunRequest{RunId: id, Timeout: durationpb.New(5 * time.Second)}
	terminal, err := runs.WaitValidationRun(ctx, connect.NewRequest(wait))
	require.NoError(t, err)
	require.True(t, proto.Equal(request.BrowserCaseSelector, terminal.Msg.Run.BrowserCaseSelector))
	read := &validationv1.GetValidationRunRequest{RunId: id}
	found, err := runs.GetValidationRun(ctx, connect.NewRequest(read))
	require.NoError(t, err)
	require.True(t, proto.Equal(request.BrowserCaseSelector, found.Msg.Run.BrowserCaseSelector))
	_, err = tcpRuns.GetValidationRun(ctx, connect.NewRequest(read))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = tcpRuns.WaitValidationRun(ctx, connect.NewRequest(wait))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = tcpRuns.AbortValidationRun(ctx, connect.NewRequest(&validationv1.AbortValidationRunRequest{RunId: id}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	// Retrying an admitted request reattaches even after a source edit. A new
	// run needs a fresh review and cannot reuse the original idempotency key.
	p := filepath.Join(root, paths[0])
	src, err := os.ReadFile(p)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(p, append(src, '\n'), 0600))
	replayed, err := starts.StartSelectedValidationRun(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, id, replayed.Msg.Run.RunId)
	changed := proto.Clone(request).(*validationv1.StartValidationRunRequest)
	changed.BrowserCaseSelector.ObserverDigest = digest()
	_, err = starts.StartSelectedValidationRun(ctx, connect.NewRequest(changed))
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	request.IdempotencyKey = "review-two"
	_, err = starts.StartSelectedValidationRun(ctx, connect.NewRequest(request))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
