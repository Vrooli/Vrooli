// Package ai is the CLI's model-backed AI command surface. `ai list` mirrors the
// Connect AIService discovery RPC; the per-operation submit commands (generate,
// img2img, inpaint, …) drive the REST multipart submit edge
// (POST /api/v1/ai/{operation}) — image bytes can't ride a Connect call, so
// these are hand-built commands rather than manifest connect-rpc bindings.
//
// AI ops run asynchronously: submit returns a job id + ETA + the resolved
// model/tier, and the caller blocks ONCE on JobsService.WaitJob (no polling),
// mirroring the test-genie run-lifecycle philosophy.
package ai

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	modelsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	modelsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"

	"image-tools/cli/internal/jobstate"
	"image-tools/cli/internal/media"
)

// GroupName is the manifest group name this package owns.
const GroupName = "ai"

// submitAI posts the optional input/mask images + protojson params to the REST
// submit edge and returns the parsed SubmitAIResponse. inputPath, maskPath and
// referencePath may each be empty (text_to_image needs none of them).
func submitAI(core *cliapp.ScenarioApp, operation, inputPath, maskPath, referencePath string, params *sharedv1.AIParams, operationID string) (*sharedv1.SubmitAIResponse, error) {
	upload := media.Upload{ID: operationID}
	for _, part := range []media.File{{Field: "file", Path: inputPath}, {Field: "mask", Path: maskPath}, {Field: "reference", Path: referencePath}} {
		if part.Path != "" {
			upload.Files = append(upload.Files, part)
		}
	}
	result := &sharedv1.SubmitAIResponse{}
	if err := upload.Call(context.Background(), core, "/api/v1/ai/"+operation, params, result, http.StatusAccepted); err != nil {
		return nil, err
	}
	return result, nil
}

// explainResolution calls ModelsService.ExplainResolution — the read-only
// dry-run behind `--explain`: it returns the Resolution (which model/technique
// would run, native-vs-derived, tier, safety weight) without submitting a job.
func explainResolution(core *cliapp.ScenarioApp, req *modelsv1.ExplainResolutionRequest) (*modelsv1.Resolution, error) {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	client := modelsconnect.NewModelsServiceClient(httpClient, baseURL)
	operation := req.GetOperation()
	resp, err := client.ExplainResolution(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError(fmt.Sprintf("explain resolution for %q", operation), err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetResolution() == nil {
		return nil, fmt.Errorf("server returned no resolution")
	}
	return resp.Msg.GetResolution(), nil
}

// waitAndDownload blocks once on JobsService.WaitJob, then downloads the result
// blob to outPath. It returns the terminal job and the path actually written,
// which differs from outPath when the result's format does not match its
// extension (for example an SVG from a vector model requested as out.png).
func waitAndDownload(core *cliapp.ScenarioApp, jobID, outPath string) (*jobsv1.Job, string, error) {
	job, err := jobstate.WaitSuccess(context.Background(), core, jobID)
	if err != nil {
		return job, "", err
	}
	written := ""
	if outPath != "" && job.GetResultRef() != "" {
		written, err = downloadBlob(core, job.GetResultRef(), outPath)
		if err != nil {
			return job, "", err
		}
	}
	return job, written, nil
}

// downloadBlob fetches a managed blob and writes it, correcting the extension
// when the bytes are a different format than outPath names.
func downloadBlob(core *cliapp.ScenarioApp, ref, outPath string) (string, error) {
	data, err := fetchBlob(core, ref)
	if err != nil {
		return "", err
	}
	target := pathForContent(outPath, data)
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return "", fmt.Errorf("write output %q: %w", target, err)
	}
	return target, nil
}

func fetchBlob(core *cliapp.ScenarioApp, ref string) ([]byte, error) {
	return media.Blob(context.Background(), core, ref, 0)
}

// imageExtensions maps a sniffed image format to its canonical extension and the
// extensions that already name it.
var imageExtensions = map[string][]string{
	"svg":  {".svg"},
	"png":  {".png"},
	"jpeg": {".jpg", ".jpeg"},
	"webp": {".webp"},
	"gif":  {".gif"},
}

// pathForContent returns outPath unchanged when its extension matches the
// sniffed format (or the format is unknown), else outPath with the extension
// replaced by the format's canonical one.
func pathForContent(outPath string, data []byte) string {
	format := sniffImageFormat(data)
	exts, ok := imageExtensions[format]
	if !ok {
		return outPath
	}
	ext := strings.ToLower(filepath.Ext(outPath))
	for _, e := range exts {
		if ext == e {
			return outPath
		}
	}
	return strings.TrimSuffix(outPath, filepath.Ext(outPath)) + exts[0]
}

func pathForCaption(outPath string) string {
	if strings.EqualFold(filepath.Ext(outPath), ".txt") {
		return outPath
	}
	return strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".txt"
}

// sniffImageFormat names the image format of data ("" when unknown).
func sniffImageFormat(data []byte) string {
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	trimmed := strings.TrimSpace(strings.ToLower(string(head)))
	if strings.HasPrefix(trimmed, "<svg") || (strings.HasPrefix(trimmed, "<?xml") && strings.Contains(trimmed, "<svg")) {
		return "svg"
	}
	switch http.DetectContentType(data) {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpeg"
	case "image/webp":
		return "webp"
	case "image/gif":
		return "gif"
	}
	return ""
}
