// Package scholarly exposes public bibliographic and theorem retrieval.
package scholarly

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	scholarlyconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly/scholarly_v1connect"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, base := cliapp.NewConnectHTTPClient(core)
	h := handlers{client: scholarlyconnect.NewScholarlyServiceClient(httpClient, base)}
	group, err := cliapp.LoadFromManifest(manifest, "scholarly", map[string]func(cliapp.RunContext) error{
		"ScholarlyService.SearchPapers": h.papers,
		"ScholarlyService.LookupPaper":  h.paper,
		"ScholarlyService.SearchLemmas": h.lemmas,
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("scholarly: load from manifest: %w", err)
	}
	return group, nil
}
