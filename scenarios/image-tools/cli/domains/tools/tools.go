// Package tools is the file-free CLI and Program Runtime entry point.
// It binds standard RPCs. The server resolves every input in the caller's scope.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog"
	client "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog/catalog_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	return cliapp.LoadFromManifest(manifest, "tools", map[string]func(cliapp.RunContext) error{
		"CatalogService.GetOperationCatalog": func(ctx cliapp.RunContext) error {
			httpClient, base := cliapp.NewConnectHTTPClient(core)
			resp, err := client.NewCatalogServiceClient(httpClient, base).GetOperationCatalog(context.Background(), connect.NewRequest(&catalog.GetOperationCatalogRequest{Family: ctx.Flag("family")}))
			if err != nil {
				return cliapp.WrapAPIError("list tools", err, nil)
			}
			if ctx.JSON() {
				return cliapp.PrintProtoJSON(ctx.Stdout(), resp.Msg)
			}
			for _, tool := range resp.Msg.GetOperations() {
				if _, err := fmt.Fprintf(ctx.Stdout(), "%-28s %s\n", tool.Id, tool.Summary); err != nil {
					return err
				}
			}
			return nil
		},
		"ToolService.GetToolRun": func(ctx cliapp.RunContext) error {
			httpClient, base := cliapp.NewConnectHTTPClient(core)
			out, err := client.NewToolServiceClient(httpClient, base).GetToolRun(context.Background(), connect.NewRequest(&catalog.GetToolRunRequest{Id: ctx.Positional("id")}))
			if err != nil {
				return cliapp.WrapAPIError("get tool run", err, nil)
			}
			return cliapp.PrintProtoJSON(ctx.Stdout(), out.Msg)
		},
		"ToolService.RunTool": func(ctx cliapp.RunContext) error {
			req, err := runRequest(ctx)
			if err != nil {
				return err
			}
			httpClient, base := cliapp.NewConnectHTTPClient(core)
			resp, err := client.NewToolServiceClient(httpClient, base).RunTool(context.Background(), connect.NewRequest(req))
			if err != nil {
				return cliapp.WrapAPIError("run tool", err, nil)
			}
			return cliapp.PrintProtoJSON(ctx.Stdout(), resp.Msg)
		},
	})
}

func runRequest(ctx cliapp.RunContext) (*catalog.RunToolRequest, error) {
	var req catalog.RunToolRequest
	descriptor := req.ProtoReflect().Descriptor()
	args := map[string]any{"operation": ctx.Positional("operation")}
	for _, flag := range ctx.Schema().Flags {
		if !ctx.FlagProvided(flag.Name) {
			continue
		}
		binding, err := cliapp.ResolveArgField(descriptor, flag.Name, ctx.Schema())
		if err != nil {
			return nil, err
		}
		name := string(binding.Path[0].Name())
		raw := ctx.Flag(flag.Name)
		switch binding.Kind {
		case "json_inline":
			if !object([]byte(raw)) {
				return nil, fmt.Errorf("--%s requires a JSON object", flag.Name)
			}
			args[name] = json.RawMessage(raw)
		case "raw_string":
			args[name] = raw
		default:
			return nil, fmt.Errorf("--%s has unsupported binding %q", flag.Name, binding.Kind)
		}
	}
	data, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	if err := protojson.Unmarshal(data, &req); err != nil {
		return nil, fmt.Errorf("invalid tool request: %w", err)
	}
	return &req, nil
}

// protojson treats null as an absent field. A command that provides an
// explicit flag or document must instead provide a complete JSON object.
func object(data []byte) bool {
	data = bytes.TrimSpace(data)
	return len(data) > 0 && data[0] == '{' && json.Valid(data)
}
