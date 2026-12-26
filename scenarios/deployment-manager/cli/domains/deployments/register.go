package deployments

import (
	bundlecmd "deployment-manager/cli/bundles"
	deploycmd "deployment-manager/cli/deployments"

	"github.com/vrooli/cli-core/cliapp"
	deploymentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/deployments/deploymentsv1connect"
)

func Register(app *cliapp.ScenarioApp) cliapp.CommandGroup {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(app)
	deployments := deploycmd.NewWithConnectClient(app.APIClient, deploymentsconnect.NewDeploymentsServiceClient(httpClient, baseURL))
	bundles := bundlecmd.New(app.APIClient)
	return cliapp.CommandGroup{
		Title: "Deployments",
		Commands: []cliapp.Command{
			{Name: "deploy-desktop", NeedsAPI: true, Description: "Orchestrate complete bundled desktop deployment",
				Usage:           "deploy-desktop --commit <sha> --profile <id> [--platforms win,mac,linux] [--distribution direct|apple-store|microsoft-store|google-play] [--bundle-tunnel-manager] [--dry-run]",
				LongDescription: "Direct Web Console bundles require Tunnel Manager. Use --bundle-tunnel-manager to require the embedded dependency in another direct bundle. Store channels omit phone setup and web checkout. Use --dry-run after the command to preview.",
				DryRun:          cliapp.DryRunCommandLocal, Run: deployments.DeployDesktop},
			{Name: "android-validate", NeedsAPI: true, Description: "Validate one immutable Android artifact on a physical device and record its verdict", Run: deployments.AndroidValidate},
			{Name: "bundle", NeedsAPI: true, Description: "Bundle export compatibility operation", Run: bundles.Run},
		},
	}
}
