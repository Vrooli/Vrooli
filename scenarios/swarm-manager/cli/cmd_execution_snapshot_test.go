package main

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	clitest "github.com/vrooli/cli-core/cliapptest"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/swarm-manager/v1/api"
	apiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/swarm-manager/v1/api/apiconnect"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/swarm-manager/v1/domain"
)

type executionSnapshotService struct {
	apiconnect.UnimplementedExecutionServiceHandler
	requests []*apipb.ListExecutionsRequest
}

func (s *executionSnapshotService) ListExecutions(_ context.Context, req *connect.Request[apipb.ListExecutionsRequest]) (*connect.Response[apipb.ListExecutionsResponse], error) {
	s.requests = append(s.requests, req.Msg)
	return connect.NewResponse(&apipb.ListExecutionsResponse{
		Items:      []*domainpb.ExecutionRecord{{ExecutionId: "exec-7", BacklogKind: "fix", BacklogName: "triage", Status: "needs_review"}},
		TotalCount: 19,
		Limit:      req.Msg.GetLimit(),
		Offset:     req.Msg.GetOffset(),
		HasMore:    true,
		ObservedAt: "2026-12-11T12:00:00Z",
	}), nil
}

func TestExecutionSnapshotUsesTypedPageAndRendersMetadata(t *testing.T) {
	service := &executionSnapshotService{}
	path, handler := apiconnect.NewExecutionServiceHandler(service)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	clitest.NewAPIServer(t, mux)
	app := newAppT(t)

	jsonOut := clitest.CaptureStdout(t, func() error {
		return app.Run([]string{"execution", "snapshot", "--limit", "5", "--offset", "7", "--json"})
	})
	if len(service.requests) != 1 || service.requests[0].GetLimit() != 5 || service.requests[0].GetOffset() != 7 {
		t.Fatalf("typed requests = %+v", service.requests)
	}
	for _, field := range []string{`"total_count": "19"`, `"offset": "7"`, `"has_more": true`, `"observed_at": "2026-12-11T12:00:00Z"`, `"execution_id": "exec-7"`} {
		if !strings.Contains(jsonOut, field) {
			t.Errorf("JSON output missing %s: %s", field, jsonOut)
		}
	}

	humanOut := clitest.CaptureStdout(t, func() error {
		return app.Run([]string{"execution", "snapshot"})
	})
	if len(service.requests) != 2 || service.requests[1].GetLimit() != 20 || service.requests[1].GetOffset() != 0 {
		t.Fatalf("default typed request = %+v", service.requests)
	}
	for _, fragment := range []string{"Execution snapshot: 1 of 19 records", "has_more true", "Observed at: 2026-12-11T12:00:00Z", "exec-7 (needs_review) — fix/triage"} {
		if !strings.Contains(humanOut, fragment) {
			t.Errorf("human output missing %q: %s", fragment, humanOut)
		}
	}
}

func TestExecutionSnapshotRejectsInvalidLimitBeforeRPC(t *testing.T) {
	service := &executionSnapshotService{}
	path, handler := apiconnect.NewExecutionServiceHandler(service)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	clitest.NewAPIServer(t, mux)
	app := newAppT(t)
	if err := app.Run([]string{"execution", "snapshot", "--limit", "101"}); err == nil {
		t.Fatal("limit above owner maximum was accepted")
	}
	if len(service.requests) != 0 {
		t.Fatalf("invalid limit issued %d RPCs", len(service.requests))
	}
}
