package page

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/vrooli/api-core/browsercapture"

	"connectrpc.com/connect"

	"react-component-library/cli/internal/runtimeenv"

	"github.com/vrooli/cli-core/cliapp"
	pagev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/page"
	pageconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/page/page_v1connect"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	client := pageconnect.NewPageServiceClient(httpClient, baseURL)
	deps := runtimeenv.System()
	call := func(ctx cliapp.OperationContext) (*pagev1.InspectResponse, error) {
		result, err := client.Inspect(context.Background(), connect.NewRequest(&pagev1.InspectRequest{Scenario: ctx.Positional("scenario"), Route: ctx.Positional("route"), WaitSelector: ctx.Flag("wait-selector")}))
		if err != nil {
			return nil, cliapp.WrapAPIError("inspect page", err, nil)
		}
		if err := materializeInspection(context.Background(), browsercapture.Owner(30*time.Second), captureRoot(deps.Environment), result.Msg); err != nil {
			return nil, fmt.Errorf("retrieve page screenshot: %w", err)
		}
		return result.Msg, nil
	}

	captures := captureHandlers{
		bas:  func(ctx context.Context) (basClient, error) { return newBASClient(ctx, deps.Environment) },
		deps: deps,
	}
	return cliapp.LoadFromManifestPrimitives(manifest, "page", map[string]cliapp.PrimitiveHandler{
		"PageService.Inspect": cliapp.ProtoList(call, inspectReport),
		"capture":             {Run: captures.capture},
		"render":              {Run: captures.render},
	})
}

func inspectReport(_ cliapp.OperationContext, result *pagev1.InspectResponse) cliapp.ListReport {
	rows := []string{}
	if result.ScreenshotPath != "" {
		rows = append(rows, "Screenshot: "+result.ScreenshotPath)
	}
	if result.ScreenshotUrl != "" {
		rows = append(rows, "Open: "+result.ScreenshotUrl)
	}
	seen := map[string]bool{}
	var walk func(*pagev1.PageNode)
	walk = func(node *pagev1.PageNode) {
		if node == nil {
			return
		}
		source := node.Source
		if source != nil && source.Status != "unstamped" {
			key := source.StampedAsset + "@" + source.StampedVersion
			if !seen[key] {
				seen[key] = true
				detail := source.Reason
				if source.Status == "resolved" {
					detail = source.SourcePath + " (" + source.ResolutionRule + ")"
				}
				rows = append(rows, key+" → "+detail)
			}
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(result.Tree)
	rows = append(rows, result.Warnings...)
	return cliapp.ListReport{Summary: []string{result.Url, fmt.Sprintf("%d nodes; %d stamped; %d sources resolved; %d unstamped.", result.NodeCount, result.StampedCount, result.ResolvedCount, result.NodeCount-result.StampedCount)}, ResultsHeading: "Observation", Results: rows}
}

// The owner socket is private to local processes. Give CLI users a verified
// image they can open, without exposing a loopback route or service token.
func materializeInspection(ctx context.Context, archive browsercapture.Client, root string, result *pagev1.InspectResponse) error {
	resource, ok := strings.CutPrefix(result.ScreenshotUrl, archive.BaseURL+browsercapture.Path+"bundles/")
	if !ok {
		return nil
	}
	if root == "" || !strings.HasPrefix(resource, result.ExecutionId+"/artifacts/pixels/") {
		return errors.New("invalid screenshot reference")
	}
	data, png, err := archive.Published(ctx, resource)
	if err != nil {
		return err
	}
	if !png {
		return errors.New("invalid screenshot format")
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(root, "inspect-*.png")
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	if err = errors.Join(writeErr, file.Close()); err != nil {
		os.Remove(file.Name())
		return err
	}
	result.ScreenshotPath = file.Name()
	result.ScreenshotUrl = ""
	return nil
}
