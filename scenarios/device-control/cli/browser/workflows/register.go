package workflows

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/api-core/uimanifest"
	catalog "github.com/vrooli/api-core/workflows"
	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/encoding/protojson"
)

// GroupName is the manifest group this register package owns.
const GroupName = "workflows"

// Register builds the workflows subcommand group from the embedded
// manifest, binding every command to a generic protodispatch handler
// resolved against the generated WorkflowsService descriptor.
func Register(core *cliapp.ScenarioApp, manifest *cliapp.Manifest) (cliapp.SubcommandGroup, error) {
	svc := apiv1.File_browser_automation_studio_v1_api_service_proto.Services().ByName("WorkflowsService")
	if svc == nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("%s: WorkflowsService descriptor not found", GroupName)
	}
	bindings, err := cliapp.ProtoBindings(core, svc.FullName(), protoBindingOptions(string(svc.Name())))
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("%s: %w", GroupName, err)
	}
	group, err := manifest.BindGroup("browser/"+GroupName, bindings)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("%s: load from manifest: %w", GroupName, err)
	}
	for i := range group.Subcommands {
		if group.Subcommands[i].Name != "execute-adhoc" || group.Subcommands[i].RunCtx == nil {
			continue
		}
		group.Subcommands[i].RunCtx = runAdhoc
	}
	return group, nil
}

func protoBindingOptions(serviceName string) cliapp.ProtoBindingOptions {
	return cliapp.ProtoBindingOptions{Normalize: map[string]func([]byte) ([]byte, error){
		serviceName + ".ValidateWorkflow": func(body []byte) ([]byte, error) {
			flow, err := catalog.DecodeDefinitionJSON(body)
			if err != nil {
				return nil, err
			}
			return protojson.Marshal(flow)
		},
	}}
}

func runAdhoc(ctx cliapp.RunContext) error {
	body, err := os.ReadFile(ctx.Flag("flow-file"))
	if err != nil {
		return fmt.Errorf("read --flow-file: %w", err)
	}
	flow, err := catalog.DecodeDefinitionJSON(body)
	if err != nil {
		return fmt.Errorf("decode --flow-file: %w", err)
	}
	req := &basexecution.ExecuteAdhocRequest{
		FlowDefinition:    flow,
		WaitForCompletion: ctx.BoolFlag("wait"),
		Options: &basexecution.ExecuteWorkflowOptions{
			RequiresVideo:  ctx.BoolFlag("requires-video"),
			RequiresTrace:  ctx.BoolFlag("requires-trace"),
			RequiresHar:    ctx.BoolFlag("requires-har"),
			FrameStreaming: ctx.BoolFlag("frame-streaming"),
			SeedMode:       ctx.Flag("seed-mode"),
			SeedScenario:   ctx.Flag("seed-scenario"),
		},
	}
	if projectID := ctx.Flag("project-id"); projectID != "" {
		req.ProjectId = &projectID
	}
	name, description := ctx.Flag("name"), ctx.Flag("description")
	if name == "" {
		name = flow.GetMetadata().GetName()
	}
	if description == "" {
		description = flow.GetMetadata().GetDescription()
	}
	if name != "" || description != "" {
		req.Metadata = &basexecution.ExecutionMetadata{Name: name, Description: description}
	}
	if parametersFile := ctx.Flag("parameters-file"); parametersFile != "" {
		body, err := os.ReadFile(parametersFile)
		if err != nil {
			return fmt.Errorf("read --parameters-file: %w", err)
		}
		req.Parameters = &basexecution.ExecutionParameters{}
		if err := protojson.Unmarshal(body, req.Parameters); err != nil {
			return fmt.Errorf("decode --parameters-file: %w", err)
		}
	}
	if req.Parameters == nil {
		req.Parameters = &basexecution.ExecutionParameters{}
	}
	if req.Parameters.ProjectRoot == nil {
		if projectRoot := findAdhocProjectRoot(ctx.Flag("flow-file")); projectRoot != "" {
			req.Parameters.ProjectRoot = &projectRoot
		}
	}

	httpClient, baseURL := cliapp.NewConnectHTTPClientWithTimeout(ctx.Core(), 0)
	client := apiconnect.NewWorkflowsServiceClient(httpClient, baseURL)
	resp, err := client.ExecuteAdhocWorkflow(context.Background(), connect.NewRequest(req))
	if err != nil {
		return cliapp.WrapAPIError("WorkflowsService.ExecuteAdhocWorkflow", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("WorkflowsService.ExecuteAdhocWorkflow: server returned no response")
	}
	return cliapp.PrintProtoJSON(ctx.Stdout(), resp.Msg)
}

func findAdhocProjectRoot(flowFile string) string {
	current, err := filepath.Abs(filepath.Dir(flowFile))
	if err != nil {
		return ""
	}
	for {
		if layout, err := uimanifest.LoadAt(current); err == nil {
			if info, err := os.Stat(filepath.Join(current, layout.SelectorManifestPath())); err == nil && !info.IsDir() {
				return current
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			return ""
		}
		current = parent
	}
}
