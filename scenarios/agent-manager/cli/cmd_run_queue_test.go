package main

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	clitest "agent-manager/cli/internal/testutil"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestRunQueueReplacesGroupedAndActiveRunDatabaseReads(t *testing.T) {
	// Exercise the public wire response and ensure one run-list query replaces
	// repeated direct database reads for counts and active records.
	server := clitest.NewRecordingServerForRequests(t, func(request clitest.Request) string {
		if strings.Contains(request.Query, "status=pending") {
			return richResponse(t, &apipb.ListRunsResponse{Total: 1, Runs: []*domainpb.Run{{Id: "pending-1", Status: domainpb.RunStatus_RUN_STATUS_PENDING, ExecutionMode: domainpb.ExecutionMode_EXECUTION_MODE_INTERACTIVE}}})
		}
		return richResponse(t, &apipb.ListRunsResponse{Total: 1, Runs: []*domainpb.Run{{Id: "running-1", Status: domainpb.RunStatus_RUN_STATUS_RUNNING, Phase: domainpb.RunPhase_RUN_PHASE_EXECUTING, ExecutionMode: domainpb.ExecutionMode_EXECUTION_MODE_ATTACHED, ProgressPercent: 40, UpdatedAt: timestamppb.Now()}}})
	})
	api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: server.URL()} }, nil)
	app := &App{services: NewServices(api)}

	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	commandErr := app.runQueue([]string{"--json"})
	_ = w.Close()
	os.Stdout = old
	output, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if commandErr != nil {
		t.Fatal(commandErr)
	}
	var got runQueueResult
	if err := json.Unmarshal(output, &got); err != nil {
		t.Fatalf("queue output %q: %v", output, err)
	}
	if got.Total != 2 || len(got.Groups) != 2 || len(got.Active) != 2 {
		t.Fatalf("queue summary = %+v", got)
	}
	if !strings.Contains(string(output), "pending") || strings.Contains(string(output), "session_id") {
		t.Fatalf("queue output should expose public status/mode counts only: %s", output)
	}
}

func TestRunQueueReadsEveryPage(t *testing.T) {
	server := clitest.NewRecordingServerForRequests(t, func(request clitest.Request) string {
		if strings.Contains(request.Query, "offset=1") {
			return richResponse(t, &apipb.ListRunsResponse{Total: 2, Runs: []*domainpb.Run{{Id: "run-2", Status: domainpb.RunStatus_RUN_STATUS_RUNNING, ExecutionMode: domainpb.ExecutionMode_EXECUTION_MODE_ATTACHED}}})
		}
		return richResponse(t, &apipb.ListRunsResponse{Total: 2, HasMore: true, Runs: []*domainpb.Run{{Id: "run-1", Status: domainpb.RunStatus_RUN_STATUS_PENDING, ExecutionMode: domainpb.ExecutionMode_EXECUTION_MODE_INTERACTIVE}}})
	})
	api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: server.URL()} }, nil)
	if err := (&App{services: NewServices(api)}).runQueue([]string{"--json"}); err != nil {
		t.Fatal(err)
	}
	requests := server.Requests()
	if len(requests) != 4 || !strings.Contains(requests[0].Query, "limit=5000") || !strings.Contains(requests[0].Query, "status=pending") || !strings.Contains(requests[1].Query, "offset=1") || !strings.Contains(requests[2].Query, "status=running") || !strings.Contains(requests[3].Query, "offset=1") {
		t.Fatalf("queue census requests = %+v", requests)
	}
}
