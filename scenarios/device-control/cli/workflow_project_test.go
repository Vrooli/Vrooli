package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

type projectClientFixture struct {
	apiconnect.UnimplementedWorkflowsServiceHandler
	seen chan string
}

func (f *projectClientFixture) ValidateWorkflow(_ context.Context, req *connect.Request[api.ValidateWorkflowRequest]) (*connect.Response[api.ValidateWorkflowResponse], error) {
	f.seen <- req.Msg.GetProjectId() + "/" + req.Msg.GetWorkflow().GetMetadata().GetExecutionMode().String()
	return connect.NewResponse(&api.ValidateWorkflowResponse{}), nil
}
func (f *projectClientFixture) ExecuteAdhocWorkflow(_ context.Context, req *connect.Request[execution.ExecuteAdhocRequest]) (*connect.Response[execution.ExecuteAdhocResponse], error) {
	f.seen <- req.Msg.GetProjectId() + "/" + req.Msg.GetFlowDefinition().GetMetadata().GetExecutionMode().String()
	return connect.NewResponse(&execution.ExecuteAdhocResponse{}), nil
}
func TestBrowserWorkflowProjectFlagsPreserveDefinition(t *testing.T) {
	f := &projectClientFixture{seen: make(chan string, 4)}
	_, handler := apiconnect.NewWorkflowsServiceHandler(f)
	server := httptest.NewServer(handler)
	defer server.Close()
	t.Setenv("VROOLI_CLI_CONFIG_DIR", t.TempDir())
	const project = "abcd1234-0000-4000-8000-000000000001"
	path := filepath.Join(t.TempDir(), "flow.json")
	if err := os.WriteFile(path, []byte(`{"metadata":{"execution_mode":"observer"},"flow_definition":{"nodes":[{"id":"wait","action":{"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":75}}}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"validate", "execute-adhoc"} {
		for _, id := range []string{project, ""} {
			app, err := NewApp()
			if err != nil {
				t.Fatal(err)
			}
			args := []string{"--api-base", server.URL, "browser", "workflows", cmd, "--flow-file", path, "--json"}
			if id != "" {
				args = append(args, "--project-id", id)
			}
			if err := app.Run(args); err != nil {
				t.Fatalf("%s: %v", cmd, err)
			}
			select {
			case value := <-f.seen:
				if value != id+"/"+workflows.ExecutionMode_EXECUTION_MODE_OBSERVER.String() {
					t.Fatalf("%s sent %q", cmd, value)
				}
			default:
				t.Fatalf("%s did not reach owner", cmd)
			}
		}
	}
}
