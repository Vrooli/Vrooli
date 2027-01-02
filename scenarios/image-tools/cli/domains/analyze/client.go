// Package analyze discovers tools through AnalysisService. Each generated
// analysis command uploads the local file to its declared operation.
package analyze

import (
	"context"
	"net/http"

	"github.com/vrooli/cli-core/cliapp"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"

	"image-tools/cli/internal/media"
)

// GroupName is the manifest group name this package owns.
const GroupName = "analyze"

// analyze posts an image to the REST analyze edge and returns the parsed result.
func analyze(core *cliapp.ScenarioApp, operation, inputPath string) (*sharedv1.AnalyzeResponse, error) {
	upload := media.Upload{Files: []media.File{{Field: "file", Path: inputPath}}}
	result := &sharedv1.AnalyzeResponse{}
	if err := upload.Call(context.Background(), core, "/api/v1/analysis/"+operation, nil, result, http.StatusOK); err != nil {
		return nil, err
	}
	return result, nil
}
