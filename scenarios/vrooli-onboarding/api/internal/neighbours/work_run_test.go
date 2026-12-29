package neighbours

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/runs/runs_v1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/workbackup"
)

type stubRunAnswer struct {
	runsconnect.UnimplementedRunsServiceHandler
	run *runsv1.Run
	err error
}

func (s stubRunAnswer) GetRun(context.Context, *connect.Request[runsv1.GetRunRequest]) (*connect.Response[runsv1.GetRunResponse], error) {
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&runsv1.GetRunResponse{Run: s.run}), nil
}

func workBackupRunAt(t *testing.T, address func(context.Context, string) (string, error)) WorkBackup {
	t.Helper()
	return WorkBackup{App: App{ID: "data-backup-manager", Address: address}}
}

func TestWorkBackupGetRunTypedMissingBackend(t *testing.T) {
	service := workBackupRunAt(t, func(context.Context, string) (string, error) {
		return "", errors.New("data-backup-manager does not run")
	})
	if _, err := service.GetRun(context.Background(), "run-1"); !errors.Is(err, workbackup.ErrUnavailable) || strings.Contains(err.Error(), "does not run") {
		t.Fatalf("missing backend = %v", err)
	}
}

func TestWorkBackupGetRunDoesNotLeakUpstreamErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		upstream error
		want     error
	}{
		"not found":   {connect.NewError(connect.CodeNotFound, errors.New("private run table detail")), workbackup.ErrRunNotFound},
		"unavailable": {connect.NewError(connect.CodeUnavailable, errors.New("private upstream detail")), workbackup.ErrUnavailable},
		"failed":      {errors.New("private socket detail"), workbackup.ErrUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			_, handler := runsconnect.NewRunsServiceHandler(stubRunAnswer{err: tc.upstream})
			server := httptest.NewServer(handler)
			defer server.Close()
			service := workBackupRunAt(t, func(context.Context, string) (string, error) { return server.URL, nil })
			_, err := service.GetRun(context.Background(), "run-1")
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "private") {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestWorkBackupGetRunRejectsBackendWithoutRunRecord(t *testing.T) {
	_, handler := runsconnect.NewRunsServiceHandler(stubRunAnswer{})
	server := httptest.NewServer(handler)
	defer server.Close()
	service := workBackupRunAt(t, func(context.Context, string) (string, error) { return server.URL, nil })
	if _, err := service.GetRun(context.Background(), "run-1"); !errors.Is(err, workbackup.ErrRunNotFound) {
		t.Fatalf("empty run = %v", err)
	}
}
