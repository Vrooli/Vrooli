// Package selection is the CLI's smart-select command surface. `select classes`
// and `select suggest` mirror the Connect SelectionService discovery + compiler
// RPCs; `select segment` drives the REST multipart segment edge
// (POST /api/v1/selection/segment) — image bytes can't ride a Connect call —
// and writes the produced mask to --out.
package selection

import (
	"context"
	"net/http"

	"github.com/vrooli/cli-core/cliapp"
	selectionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/selection"

	"image-tools/cli/internal/media"
)

// GroupName is the manifest group name this package owns.
const GroupName = "select"

// segment posts an image + SegmentParams to the REST segment edge and returns
// the parsed result.
func segment(core *cliapp.ScenarioApp, inputPath string, params *selectionv1.SegmentParams) (*selectionv1.SegmentResult, error) {
	upload := media.Upload{Files: []media.File{{Field: "file", Path: inputPath}}}
	result := &selectionv1.SegmentResult{}
	if err := upload.Call(context.Background(), core, "/api/v1/selection/segment", params, result, http.StatusOK); err != nil {
		return nil, err
	}
	return result, nil
}
