// Package ops uses the generated command declarations and multipart handler
// family to upload local images and parameters to the execution service.
package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"

	"image-tools/cli/internal/media"
	"image-tools/cli/internal/opid"
)

// GroupName is the manifest group name this package owns.
const GroupName = "ops"

// runResult holds what the CLI needs from a run: the output bytes and the
// metadata headers the REST edge returns.
type runResult struct {
	body   []byte
	jobID  string
	format string
	width  string
	height string
}

// extToFormat maps a result filename extension to the codec format name so the
// CLI can request the right output encoding from any op via the `?format=`
// query — `--out result.webp` yields WebP even for ops without a format param.
func extToFormat(outPath string) string {
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(outPath), ".")) {
	case "png":
		return "png"
	case "jpg", "jpeg", "jpe":
		return "jpeg"
	case "gif":
		return "gif"
	case "webp":
		return "webp"
	case "tif", "tiff":
		return "tiff"
	case "bmp":
		return "bmp"
	case "avif":
		return "avif"
	default:
		return ""
	}
}

// runOp posts an image + protojson params to the REST run edge and returns the
// streamed result bytes (output=bytes). overlayPath, when non-empty, is sent as
// the `overlay` multipart part (image watermark). outFormat, when non-empty,
// requests that output encoding via the `?format=` query.
func runOp(core *cliapp.ScenarioApp, operation, inputPath, overlayPath, outFormat string, params []byte) (runResult, error) {
	return runOpWithPlates(core, operation, inputPath, overlayPath, outFormat, params, nil, "")
}

type importedImage struct {
	InputRef string `json:"input_ref"`
	Format   string `json:"format"`
	MIME     string `json:"mime_type"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

func importImageLink(core *cliapp.ScenarioApp, rawURL string) (importedImage, error) {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return importImageLinkWithClient(httpClient, baseURL, rawURL)
}

type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

func importImageLinkWithClient(httpClient httpDoer, baseURL, rawURL string) (importedImage, error) {
	body, err := json.Marshal(map[string]string{"url": rawURL})
	if err != nil {
		return importedImage{}, err
	}
	endpoint := strings.TrimRight(baseURL, "/") + "/api/v1/import/link"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return importedImage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return importedImage{}, fmt.Errorf("import image link: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	response, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return importedImage{}, err
	}
	if resp.StatusCode != http.StatusCreated {
		return importedImage{}, fmt.Errorf("import image link: API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(response)))
	}
	var result importedImage
	if err := json.Unmarshal(response, &result); err != nil {
		return importedImage{}, fmt.Errorf("decode import image link response: %w", err)
	}
	if result.InputRef == "" {
		return importedImage{}, fmt.Errorf("import image link: API returned no input reference")
	}
	return result, nil
}

func runOpWithPlates(core *cliapp.ScenarioApp, operation, inputPath, overlayPath, outFormat string, params []byte, plates []string, operationID string) (runResult, error) {
	upload := media.Upload{ID: operationID, Files: []media.File{{Field: "file", Path: inputPath}}}
	if overlayPath != "" {
		upload.Files = append(upload.Files, media.File{Field: opid.Overlay, Path: overlayPath})
	}
	for i, path := range plates {
		upload.Files = append(upload.Files, media.File{Field: fmt.Sprintf("plate%d", i), Path: path})
	}
	client, base := cliapp.NewConnectHTTPClient(core)
	endpoint := strings.TrimRight(base, "/") + "/api/v1/ops/" + operation + "?output=bytes"
	if outFormat != "" {
		endpoint += "&format=" + outFormat
	}
	resp, err := upload.Post(context.Background(), client, endpoint, params)
	if err != nil {
		return runResult{}, fmt.Errorf("call %s: %w", operation, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		return runResult{}, err
	}
	if resp.StatusCode == http.StatusAccepted {
		var accepted sharedv1.RunOpResponse
		if err := protojson.Unmarshal(out, &accepted); err != nil {
			return runResult{}, err
		}
		return runResult{jobID: accepted.GetJobId(), format: "queued"}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return runResult{}, fmt.Errorf("%s failed (%d): %s", operation, resp.StatusCode, strings.TrimSpace(string(out)))
	}
	return runResult{
		body:   out,
		jobID:  resp.Header.Get("X-Image-Tools-Job-Id"),
		format: resp.Header.Get("X-Image-Tools-Format"),
		width:  resp.Header.Get("X-Image-Tools-Width"),
		height: resp.Header.Get("X-Image-Tools-Height"),
	}, nil
}

// writeOutput writes a run result to --out (or a derived path) and reports it.
// For metadata reads (JSON), it prints to stdout when no --out is given.
func writeOutput(ctx cliapp.RunContext, res runResult, outPath string) error {
	if outPath == "" && res.format == "json" {
		_, _ = ctx.Stdout().Write(res.body)
		_, _ = ctx.Stdout().Write([]byte("\n"))
		return nil
	}
	if outPath == "" {
		return fmt.Errorf("--out is required (where should the result be written?)")
	}
	if err := os.WriteFile(outPath, res.body, 0o644); err != nil {
		return fmt.Errorf("write output %q: %w", outPath, err)
	}
	summary := fmt.Sprintf("Wrote %s (%d bytes)", outPath, len(res.body))
	if res.width != "" {
		summary += fmt.Sprintf(", %sx%s %s", res.width, res.height, res.format)
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{summary},
		Changes: []string{fmt.Sprintf("job=%s ref=%s", res.jobID, outPath)},
	})
}
