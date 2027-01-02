package releases

import (
	releasecmd "deployment-manager/cli/releases"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	releasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases/releasesv1connect"
)

func Register(app *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(app)
	var api *cliutil.APIClient
	if app != nil {
		api = app.APIClient
	}
	return releasecmd.NewWithOperationClient(api, releasesconnect.NewReleasesServiceClient(httpClient, baseURL)).Group(manifest)
}
