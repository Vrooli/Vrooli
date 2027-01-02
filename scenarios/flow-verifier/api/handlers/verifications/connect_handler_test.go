package verifications_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/connectx"
	connectxtest "github.com/vrooli/api-core/connectxtest"

	verificationsH "flow-verifier/handlers/verifications"
	internalruns "flow-verifier/internal/runs"
	"flow-verifier/internal/testkit"

	verificationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/flow-verifier/v1/verifications"
	verificationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/flow-verifier/v1/verifications/verifications_v1connect"
)

type fakeRepo struct {
	beforeInsert func(context.Context) error
}

func (f *fakeRepo) Insert(ctx context.Context, r internalruns.Run) (internalruns.Run, error) {
	if f.beforeInsert != nil {
		if err := f.beforeInsert(ctx); err != nil {
			return internalruns.Run{}, err
		}
	}
	return r, nil
}

func (f *fakeRepo) Get(_ context.Context, id string) (internalruns.Run, error) {
	return internalruns.Run{}, internalruns.ErrNotFound{ID: id}
}

func (f *fakeRepo) List(_ context.Context, _ internalruns.ListQuery) ([]internalruns.Run, error) {
	return nil, nil
}

func newClient(t *testing.T, repo *fakeRepo) verificationsconnect.VerificationsServiceClient {
	t.Helper()
	logger, _ := connectxtest.NewLogger(t)
	svc := internalruns.NewService(repo)
	path, handler := verificationsconnect.NewVerificationsServiceHandler(verificationsH.NewConnectHandler(verificationsH.Deps{
		Runs:   svc,
		Logger: logger,
	}))
	server := connectxtest.StartTestServer(t, connectx.ServiceMount{Path: path, Handler: handler})
	return verificationsconnect.NewVerificationsServiceClient(server.Client(), server.URL)
}

func TestGetVerificationNotFound(t *testing.T) {
	client := newClient(t, &fakeRepo{})
	_, err := client.GetVerification(context.Background(), connect.NewRequest(&verificationsv1.GetVerificationRequest{RunId: "ghost"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestStartVerificationWithBogusRoot(t *testing.T) {
	client := newClient(t, &fakeRepo{})
	// A non-existent root makes pipeline.Verify return an error before
	// any per-flow rows get recorded — response.status is "failed" and
	// the error_message is non-empty.
	resp, err := client.StartVerification(context.Background(), connect.NewRequest(&verificationsv1.StartVerificationRequest{
		Root: filepath.Join(t.TempDir(), "missing"),
		Mode: verificationsv1.VerificationMode_VERIFICATION_MODE_CHECK,
	}))
	require.NoError(t, err)
	require.Equal(t, "failed", resp.Msg.Status)
	require.NotEmpty(t, resp.Msg.ErrorMessage)
}

func TestStartVerificationRejectsEmptyRoot(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	client := newClient(t, &fakeRepo{})
	response, err := client.StartVerification(t.Context(), connect.NewRequest(&verificationsv1.StartVerificationRequest{
		Root: t.TempDir(), Mode: verificationsv1.VerificationMode_VERIFICATION_MODE_CHECK,
	}))
	require.NoError(t, err)
	require.Equal(t, "failed", response.Msg.Status)
	require.Contains(t, response.Msg.ErrorMessage, "no flow contracts discovered")
	require.Empty(t, response.Msg.Runs)
}

func TestStartVerificationReportsUnrecordedEvidence(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	const flowID = "flow-verifier.app.ui"
	request := &verificationsv1.StartVerificationRequest{
		Root: root, FlowId: flowID, Mode: verificationsv1.VerificationMode_VERIFICATION_MODE_CHECK,
	}
	client := newClient(t, &fakeRepo{})
	response, err := client.StartVerification(t.Context(), connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, "passed", response.Msg.Status, response.Msg.ErrorMessage)
	require.Len(t, response.Msg.Runs, 1)

	client = newClient(t, &fakeRepo{beforeInsert: func(context.Context) error {
		return errors.New("fixture history unavailable")
	}})
	response, err = client.StartVerification(t.Context(), connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, "failed", response.Msg.Status)
	require.Empty(t, response.Msg.Runs)
	require.Contains(t, response.Msg.ErrorMessage, "record verification for "+flowID)
}

func TestStartVerificationReturnsReportAfterOrdinaryWriteDeadline(t *testing.T) {
	repo := &fakeRepo{beforeInsert: func(ctx context.Context) error {
		// An incomplete flow fails before launching Quint, then the
		// repository models a slow synchronous verification result.
		select {
		case <-time.After(120 * time.Millisecond):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	router := mux.NewRouter()
	verificationsH.ModuleWithService(internalruns.NewService(repo), nil).Mount(router)
	server := httptest.NewUnstartedServer(router)
	server.Config.WriteTimeout = 30 * time.Millisecond
	server.Start()
	t.Cleanup(server.Close)
	server.Client().Timeout = 2 * time.Second

	root := t.TempDir()
	raw := testkit.ValidRawContract()
	testkit.WriteFlowJSON(t, root, raw.ContractPath, raw)
	client := verificationsconnect.NewVerificationsServiceClient(server.Client(), server.URL)
	resp, err := client.StartVerification(t.Context(), connect.NewRequest(&verificationsv1.StartVerificationRequest{
		Root: root, Mode: verificationsv1.VerificationMode_VERIFICATION_MODE_CHECK,
	}))
	require.NoError(t, err)
	require.Equal(t, "failed", resp.Msg.Status)
	require.Len(t, resp.Msg.Runs, 1)
	require.Equal(t, raw.FlowID, resp.Msg.Runs[0].FlowId)
}
