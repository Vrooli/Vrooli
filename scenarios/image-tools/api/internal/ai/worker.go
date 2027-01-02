package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"image-tools/internal/adapters"
	aigateway "image-tools/internal/aigateway"
	"image-tools/internal/backends"
	"image-tools/internal/models"
	"image-tools/internal/opid"
	"image-tools/internal/posemap"
	"image-tools/internal/storage"

	"github.com/google/uuid"
	corestorage "github.com/vrooli/api-core/storage"
)

func removeVerifiedAITempDir(path string, removeAll func(string) error) error {
	if removeAll == nil {
		removeAll = os.RemoveAll
	}
	if err := removeAll(path); err != nil {
		return fmt.Errorf("%w: remove %s: %w", ErrDiskOutputCleanupUnverified, path, err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		if err == nil {
			err = errors.New("temporary directory still exists after removal")
		}
		return fmt.Errorf("%w: verify removal of %s: %w", ErrDiskOutputCleanupUnverified, path, err)
	}
	return nil
}

type inputFiles struct {
	image     string
	mask      string
	reference string
}

func (e *Engine) materializeInputs(ctx context.Context, tmpDir string, pl Payload) (inputFiles, error) {
	var in inputFiles

	for _, role := range pl.inputRoles(&in) {
		if role.key == "" {
			continue
		}
		path, err := e.fetchToFile(ctx, tmpDir, role.name, role.key)
		if err != nil {
			return in, err
		}
		*role.dest = path
	}
	return in, nil
}

type inputRole struct {
	name, key string
	dest      *string
}

func (pl Payload) inputRoles(in *inputFiles) []inputRole {
	return []inputRole{
		{"input", pl.InputKey, &in.image},
		{"mask", pl.MaskKey, &in.mask},
		{"reference", pl.ReferenceKey, &in.reference},
	}
}

// Resolve the conditioning stack on a copy. Hold one pose model for the
// entire batch, and reuse the primary image when it is the pose source.
func (e *Engine) materializeConditioningImages(ctx context.Context, tmpDir, jobID string, pl *Payload, inputImage string, emit func(int, string)) ([]adapters.ResolvedAdapter, error) {
	out := slices.Clone(pl.Adapters)
	poseReady := false
	for i, a := range out {
		pose := a.Kind == adapters.KindControlNet && a.Preprocessor == adapters.PreprocessorPose
		if pose && !poseReady {
			if a.ConditioningImageKey == "" {
				return nil, fmt.Errorf("ai: pose control %q requires a source image", a.ID)
			}
			if e.deps.PosePreprocessor == nil {
				return nil, errors.New("ai: pose preprocessor is unavailable; the pose reader needs the governed Python runtime")
			}
			release, err := e.holdModels(ctx, jobID, []string{posemap.ModelID}, "pose reading", pl.InstalledOnly, emit)
			if err != nil {
				return nil, err
			}
			defer release()
			poseReady = true
		}
		path, err := e.conditioningImage(ctx, tmpDir, i, a, pose, pl, inputImage)
		if err != nil {
			return nil, fmt.Errorf("ai: materialize conditioning image for adapter %q: %w", a.ID, err)
		}
		out[i].ConditioningImageKey = path
	}
	return out, nil
}

func (e *Engine) conditioningImage(ctx context.Context, tmpDir string, i int, a adapters.ResolvedAdapter, pose bool, pl *Payload, inputImage string) (string, error) {
	key := a.ConditioningImageKey
	if key == "" {
		if pose {
			return "", fmt.Errorf("ai: pose control %q requires a source image", a.ID)
		}
		return "", nil
	}
	if !pose {
		return e.fetchToFile(ctx, tmpDir, fmt.Sprintf("cond-%d", i), key)
	}
	source := inputImage
	if source == "" || key != pl.InputKey {
		var err error
		source, err = e.fetchToFile(ctx, tmpDir, fmt.Sprintf("pose-source-%d", i), key)
		if err != nil {
			return "", fmt.Errorf("pose source: %w", err)
		}
	}
	return e.derivePoseControl(ctx, tmpDir, i, a, source, pl.Params)
}

func (e *Engine) fetchToFile(ctx context.Context, dir, name, key string) (string, error) {
	rc, _, err := e.deps.Store.Get(ctx, key)
	if err != nil {
		return "", fmt.Errorf("ai: fetch %q: %w", key, err)
	}
	defer func() { _ = rc.Close() }()
	ext := filepath.Ext(key)
	if ext == "" {
		ext = ".png"
	}
	path := filepath.Join(dir, name+ext)
	f, err := corestorage.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("ai: create input file: %w", err)
	}
	if _, err := io.Copy(f, rc); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("ai: write input file: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("ai: close input file: %w", err)
	}
	return path, nil
}

func (e *Engine) runOnce(ctx context.Context, op string, model models.Model, bsel backends.Selection, tmpDir string, in inputFiles, pl Payload, variation int, progress func(frac float64, message string)) (string, map[string]string, error) {
	// A general editor cannot honour exact face picks, even after fallback.
	if op == opid.FaceSwap && bsel.Provider.Name() != "onnxruntime" && (pl.Params["target_point"] != "" || pl.Params["source_point"] != "") {
		return "", nil, fmt.Errorf("choose a dedicated face swap model to select faces")
	}
	rights, rightsErr := models.EvaluateCurrentModelRights(ctx, e.deps.RightsEvaluator, model, models.RightsUseLocalInference)
	if rightsErr != nil || rights.Status != "allowed" {
		return "", nil, fmt.Errorf("model %q rights are not allowed at execution: %s", model.ID, rights.Reason)
	}
	ext := ".png"
	if op == opid.SceneGeometry || op == opid.ImageToObject {
		ext = ".zip"
	}
	outPath := filepath.Join(tmpDir, fmt.Sprintf("out-%d%s", variation, ext))

	params := variationParams(pl, bsel.Provider, variation)
	sourceProfileDir := ""
	if op == opid.ImageToObject {
		var err error
		sourceProfileDir, err = triposrSource(ctx)
		if err != nil {
			return "", nil, err
		}
	}
	req := backends.Request{
		Operation:        op,
		Model:            model,
		ModelDir:         e.absModelDir(model.ID),
		SourceProfileDir: sourceProfileDir,
		GPU:              bsel.Tier == backends.TierLocalGPU,
		GPURequired:      pl.RequireGPU,
		GPUUUID:          pl.GPUUUID,
		CPUThreads:       admittedCPUThreads(ctx),
		InputKeys:        collectInputs(in),
		Output:           storage.OutputTarget{LocalPath: outPath},
		Params:           params,
		Adapters:         pl.Adapters,
		Progress:         progress,
	}
	res, err := bsel.Provider.Execute(ctx, req)
	if err != nil {
		return "", res.Meta, err
	}
	res.Meta = withExecutionDevice(res.Meta, bsel.Tier)

	if res.Meta == nil {
		res.Meta = map[string]string{}
	}
	key, err := e.publish(ctx, op, in.image, outPath, params, res.Meta)
	if err != nil {
		return "", aigateway.MarkAttemptFailed(res.Meta), err
	}
	return key, res.Meta, nil
}

func triposrSource(ctx context.Context) (string, error) {
	cli, err := exec.LookPath("vrooli")
	if err != nil {
		return "", fmt.Errorf("image_to_object requires the native TripoSR source profile command: %w", err)
	}
	cmd := exec.CommandContext(ctx, cli, "host", "triposr-source", "profile", "--json")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("resolve managed TripoSR source profile: %w", err)
	}
	var profile struct {
		SourceDir string `json:"source_dir"`
	}
	if err := json.Unmarshal(out, &profile); err != nil || strings.TrimSpace(profile.SourceDir) == "" {
		return "", errors.New("native TripoSR source profile returned invalid JSON")
	}

	return profile.SourceDir, nil
}

func variationParams(pl Payload, provider backends.Provider, variation int) map[string]string {
	params := cloneParams(pl.Params)
	if pl.Route != nil && pl.Route.MaxCostUSD > 0 && provider.IsCloud() {
		share := pl.Route.MaxCostUSD / float64(max(pl.Variations, 1))
		params[aigateway.ParamMaxCostUSD] = strconv.FormatFloat(share, 'f', -1, 64)
	}
	if seed, err := strconv.Atoi(params["seed"]); err == nil && variation > 0 {
		params["seed"] = strconv.Itoa(seed + variation)
	}
	return params
}

func (e *Engine) publish(ctx context.Context, op, input, outPath string, params, meta map[string]string) (string, error) {
	// Read the provider's measured peak before frame correction rewrites the PNG.
	for key, value := range receiptMeta(outPath) {
		if _, set := meta[key]; !set {
			meta[key] = value
		}
	}
	policy, rewritten, err := matchSourceFrame(op, input, outPath, params)
	if err != nil {
		return "", err
	}
	if policy != framePolicyModel {
		meta["frame_policy"] = policy
		if rewritten {
			meta["media_type"] = "image/png"
		}
	}
	if op == opid.ImageToObject {
		if err := validateMeshArtifact(outPath); err != nil {
			return "", err
		}
	}
	return e.persistOutput(ctx, outPath, meta)
}

// Job meta keys that say where a local job actually ran. The tier a submit
// reports is the plan; admission can still move the job to the CPU when the GPU
// lease is denied, so the result states what happened.
const (
	MetaExecutionTier   = "execution_tier"
	MetaExecutionDevice = "execution_device"
)

// withExecutionDevice records the tier and device a local job ran on. Hosted and
// gateway-served routes carry their own provider evidence and are left alone.
func withExecutionDevice(meta map[string]string, tier backends.Tier) map[string]string {
	device := ""
	switch tier {
	case backends.TierLocalGPU:
		device = "gpu"
	case backends.TierLocalCPU:
		device = "cpu"
	default:
		return meta
	}
	if meta == nil {
		meta = map[string]string{}
	}
	if _, ran := meta[MetaExecutionDevice]; ran {
		// The provider already said where it ran (it moved the job to the CPU
		// after the GPU run failed); the planned tier must not overwrite that.
		return meta
	}
	meta[MetaExecutionTier] = tier.String()
	meta[MetaExecutionDevice] = device
	return meta
}

// collectInputs orders the operation inputs the way backends.Request.InputKeys
// documents them: image, mask, reference. A reference without a mask leaves the
// mask slot empty so a provider reads each role by position, never by guessing.
func collectInputs(in inputFiles) []string {
	if in.image == "" {
		return nil
	}
	switch {
	case in.reference != "":
		return []string{in.image, in.mask, in.reference}
	case in.mask != "":
		return []string{in.image, in.mask}
	}
	return []string{in.image}
}

func (e *Engine) absModelDir(modelID string) string {
	if e.deps.ModelsRoot == "" {
		return ""
	}
	return filepath.Join(e.deps.ModelsRoot, "models", modelID)
}

func (e *Engine) persistOutput(ctx context.Context, outPath string, meta map[string]string) (string, error) {
	data, err := os.ReadFile(outPath)
	if err != nil {
		return "", fmt.Errorf("ai: read backend output: %w", err)
	}
	mime, ext := outputFormat(data, meta)
	key := "out/" + uuid.NewString() + ext
	if err := e.deps.Store.Put(ctx, key, bytes.NewReader(data), mime); err != nil {
		return "", fmt.Errorf("ai: store output: %w", err)
	}
	return key, nil
}

func outputFormat(data []byte, meta map[string]string) (mime, ext string) {
	mime = strings.TrimSpace(meta["media_type"])
	if mime == "" {
		trimmed := strings.TrimSpace(string(data[:min(len(data), 256)]))
		if strings.HasPrefix(trimmed, "<svg") || strings.HasPrefix(trimmed, "<?xml") && strings.Contains(trimmed, "<svg") {
			mime = "image/svg+xml"
		} else if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Valid(data) {
			// Text and data outputs (a caption, detections, an embedding) are JSON
			// documents, not rasters: name them so.
			mime = "application/json"
		} else {
			mime = http.DetectContentType(data)
		}
	}
	media, _, _ := strings.Cut(strings.ToLower(mime), ";")
	ext = outputExtensions[media]
	if ext == "" {
		return "image/png", ".png"
	}
	return media, ext
}

var outputExtensions = map[string]string{
	"application/json": ".json", "application/zip": ".zip", "image/svg+xml": ".svg",
	"image/jpeg": ".jpg", "image/webp": ".webp", "image/png": ".png",
}
