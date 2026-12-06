package serving

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

// ImageAdapterSchema is the image-tools handoff schema.
const ImageAdapterSchema = "model-variant-image-adapter-handoff/v1"

var imageArchitectures = map[string]bool{
	"sd15": true, "sdxl": true, "flux": true, "z-image": true,
	"wan21": true, "wan22": true, "ltx23": true, "instruct-pix2pix": true,
	"qwen-image-edit": true, "longcat-image-edit": true,
}

var imageAdapterID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

// ImageAdapterOptions controls an image-tools adapter handoff.
type ImageAdapterOptions struct {
	ID           string
	Name         string
	Architecture string
	ScaleMin     float64
	ScaleMax     float64
	ScaleDefault float64
	OutputDir    string
	Now          func() time.Time
}

// ImageAdapterHandoff is the exact import candidate image-tools owns.
type ImageAdapterHandoff struct {
	Schema     string                   `json:"schema"`
	VariantID  string                   `json:"variant_id"`
	JobID      string                   `json:"job_id"`
	PlanSHA256 string                   `json:"plan_sha256"`
	Artifact   modelvariant.ArtifactPin `json:"artifact"`
	Adapter    ImageAdapterEntry        `json:"adapter"`
	Rights     modelvariant.RightsPin   `json:"rights"`
	Import     ImageAdapterImport       `json:"import"`
	Notes      []string                 `json:"notes,omitempty"`
	CreatedAt  time.Time                `json:"created_at"`
}

// ImageAdapterEntry is the add-only adapter metadata image-tools would register.
type ImageAdapterEntry struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Kind         string     `json:"kind"`
	Architecture string     `json:"architecture"`
	ScaleRange   ScaleRange `json:"scale_range"`
	Ready        bool       `json:"ready"`
	Enabled      bool       `json:"enabled"`
	Pending      string     `json:"pending"`
}

// ScaleRange is the adapter's allowed conditioning strength.
type ScaleRange struct {
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Default float64 `json:"default"`
}

// ImageAdapterImport is the exact owner command and its evidence.
type ImageAdapterImport struct {
	Command []string `json:"command"`
	Path    string   `json:"path"`
	SHA256  string   `json:"sha256"`
	Bytes   int64    `json:"bytes"`
}

// PlanImageAdapter verifies the adapter file and produces the handoff image-tools
// imports. It never edits image-tools' catalog or marks an adapter ready.
func PlanImageAdapter(projection Projection, opts ImageAdapterOptions) (ImageAdapterHandoff, string, error) {
	if err := ValidateProjection(projection); err != nil {
		return ImageAdapterHandoff{}, "", err
	}
	architecture := strings.TrimSpace(opts.Architecture)
	if architecture == "" {
		return ImageAdapterHandoff{}, "", errors.New("image adapter handoff needs the compatible base architecture")
	}
	if !imageArchitectures[architecture] {
		return ImageAdapterHandoff{}, "", fmt.Errorf("unsupported image architecture %q", architecture)
	}
	if !hasRuntimeTarget(projection.RuntimeTargets, "image-tools") {
		return ImageAdapterHandoff{}, "", errors.New("variant is not qualified for the image-tools runtime")
	}
	pin, err := singleAdapterFile(projection.Artifact)
	if err != nil {
		return ImageAdapterHandoff{}, "", err
	}
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = safeName("model-forge-" + projection.VariantID)
	}
	if !imageAdapterID.MatchString(id) {
		return ImageAdapterHandoff{}, "", fmt.Errorf("image adapter id %q is invalid", id)
	}
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		name = "Model Forge " + projection.VariantID
	}
	scale := ScaleRange{Min: opts.ScaleMin, Max: opts.ScaleMax, Default: opts.ScaleDefault}
	if scale.Min == 0 && scale.Max == 0 && scale.Default == 0 {
		scale = ScaleRange{Min: 0, Max: 2, Default: 1}
	}
	if scale.Min < 0 || scale.Max < scale.Min || scale.Default < scale.Min || scale.Default > scale.Max {
		return ImageAdapterHandoff{}, "", errors.New("image adapter scale range must satisfy min <= default <= max and min >= 0")
	}
	outputDir := strings.TrimSpace(opts.OutputDir)
	if outputDir == "" {
		outputDir = filepath.Dir(pin.Path)
	}
	outputDir = filepath.Clean(outputDir)
	if !filepath.IsAbs(outputDir) {
		return ImageAdapterHandoff{}, "", errors.New("image adapter output directory must be absolute")
	}
	path := filepath.Join(outputDir, "image-adapter-handoff.json")
	command := []string{
		"image-tools", "adapters", "import-bundle", path,
	}
	now := time.Now().UTC()
	if opts.Now != nil {
		now = opts.Now().UTC()
	}
	handoff := ImageAdapterHandoff{
		Schema: ImageAdapterSchema, VariantID: projection.VariantID, JobID: projection.JobID,
		PlanSHA256: projection.PlanSHA256, Artifact: projection.Artifact,
		Adapter: ImageAdapterEntry{
			ID: id, Name: name, Kind: "lora", Architecture: architecture,
			ScaleRange: scale, Ready: false, Enabled: false,
			Pending: "image-tools must prove this LoRA on the declared architecture with an attended GPU run",
		},
		Rights: projection.Artifact.Rights,
		Import: ImageAdapterImport{Command: command, Path: pin.Path, SHA256: pin.SHA256, Bytes: pin.Bytes},
		Notes: []string{
			"image-tools owns import, architecture compatibility, consent weight, readiness, and composition.",
			"Run `image-tools adapters import-bundle " + path + "`; it verifies this bundle and writes an owner import receipt.",
			"This handoff does not attest commercial rights; only the operator may add --attest-commercial-rights.",
			"A LoRA can carry a real person's likeness; review the dataset consent evidence before import.",
		},
		CreatedAt: now,
	}
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return ImageAdapterHandoff{}, "", err
	}
	body, err := json.MarshalIndent(handoff, "", "  ")
	if err != nil {
		return ImageAdapterHandoff{}, "", err
	}
	body = append(body, '\n')
	if err := writeAtomic(path, body); err != nil {
		return ImageAdapterHandoff{}, "", err
	}
	return handoff, path, nil
}

func hasRuntimeTarget(targets []modelvariant.RuntimePin, name string) bool {
	for _, target := range targets {
		if strings.EqualFold(strings.TrimSpace(target.Name), name) {
			return true
		}
	}
	return false
}

func singleAdapterFile(artifact modelvariant.ArtifactPin) (modelvariant.FilePin, error) {
	candidates := make([]modelvariant.FilePin, 0, len(artifact.Files))
	for _, file := range artifact.Files {
		if strings.EqualFold(filepath.Ext(file.Path), ".safetensors") {
			candidates = append(candidates, file)
		}
	}
	if len(candidates) == 0 && len(artifact.Files) == 1 && strings.EqualFold(artifact.Format, "safetensors") {
		candidates = append(candidates, artifact.Files[0])
	}
	if len(candidates) > 1 {
		// A training job retains the PEFT copy, checkpoints, and the training
		// receipt. The diffusers-format weight is the import candidate; select
		// it by its canonical name rather than by directory order.
		preferred := make([]modelvariant.FilePin, 0, 2)
		for _, candidate := range candidates {
			switch filepath.Base(candidate.Path) {
			case "pytorch_lora_weights.safetensors":
				preferred = append(preferred, candidate)
			}
		}
		if len(preferred) != 1 {
			names := make([]string, 0, len(candidates))
			for _, candidate := range candidates {
				names = append(names, candidate.Path)
			}
			return modelvariant.FilePin{}, fmt.Errorf("image adapter handoff is ambiguous; expected one pytorch_lora_weights.safetensors among %s", strings.Join(names, ", "))
		}
		candidates = preferred
	}
	if len(candidates) != 1 {
		return modelvariant.FilePin{}, errors.New("image adapter handoff requires exactly one safetensors artifact file")
	}
	pin := candidates[0]
	info, err := os.Lstat(pin.Path)
	if err != nil {
		return modelvariant.FilePin{}, fmt.Errorf("inspect adapter artifact: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return modelvariant.FilePin{}, errors.New("adapter artifact must be a regular non-symlink file")
	}
	if info.Size() != pin.Bytes {
		return modelvariant.FilePin{}, fmt.Errorf("adapter artifact is %d bytes, expected %d", info.Size(), pin.Bytes)
	}
	file, err := os.Open(pin.Path)
	if err != nil {
		return modelvariant.FilePin{}, err
	}
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		_ = file.Close()
		return modelvariant.FilePin{}, err
	}
	if err := file.Close(); err != nil {
		return modelvariant.FilePin{}, err
	}
	if got := hex.EncodeToString(hasher.Sum(nil)); got != pin.SHA256 {
		return modelvariant.FilePin{}, fmt.Errorf("adapter artifact digest mismatch (got %s)", got)
	}
	return pin, nil
}
