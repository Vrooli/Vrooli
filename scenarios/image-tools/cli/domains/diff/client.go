// Package diff is the CLI's image-comparison command surface. `diff modes`
// mirrors the Connect DiffService.ListDiffModes discovery RPC; `diff compare`
// drives the REST multipart compare edge (POST /api/v1/diff/compare) — two image
// payloads can't ride a Connect call — and optionally writes the heat-map to
// --out.
package diff

import (
	"context"
	"net/http"

	"github.com/vrooli/cli-core/cliapp"
	diffv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/diff"

	"image-tools/cli/internal/media"
)

// GroupName is the manifest group name this package owns.
const GroupName = "diff"

// compare posts the base + compare images and DiffParams to the REST compare
// edge and returns the parsed result.
func compare(core *cliapp.ScenarioApp, basePath, comparePath string, params *diffv1.DiffParams) (*diffv1.DiffResult, error) {
	upload := media.Upload{Files: []media.File{{Field: "base", Path: basePath}, {Field: "compare", Path: comparePath}}}
	result := &diffv1.DiffResult{}
	if err := upload.Call(context.Background(), core, "/api/v1/diff/compare", params, result, http.StatusOK); err != nil {
		return nil, err
	}
	return result, nil
}
