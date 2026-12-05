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
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/adaptercatalog"
)

// AdapterRecipeSchema is the durable recipe that turns a promoted adapter into a
// target-specific serving command.
const AdapterRecipeSchema = "model-variant-adapter-recipe/v1"

// AdapterProjectionError explains why an adapter cannot be planned as a model.
type AdapterProjectionError struct {
	VariantID string
	Target    string
	Support   adaptercatalog.Support
}

func (e *AdapterProjectionError) Error() string {
	reason := strings.TrimSpace(e.Support.Evidence)
	if reason == "" {
		reason = "the target cannot load this adapter format"
	}
	notes := strings.Join(e.Support.Notes, " ")
	message := fmt.Sprintf("variant %s is an adapter, not a servable model; on %s: %s", e.VariantID, e.Target, reason)
	if notes != "" {
		message += " " + notes
	}
	message += fmt.Sprintf(" Use `resource-model-forge adapters materialize --id %s --target %s --base-model ...` to produce the owner-specific recipe.", e.VariantID, e.Target)
	return message
}

// IsAdapterProjection reports whether a projection carries adapter weights.
func IsAdapterProjection(projection Projection) bool {
	return strings.EqualFold(strings.TrimSpace(projection.ArtifactKind), "adapter")
}

func refuseAdapterProjection(projection Projection, target adaptercatalog.Target) error {
	if !IsAdapterProjection(projection) {
		return nil
	}
	if hasRuntimeTarget(projection.RuntimeTargets, "image-tools") {
		return fmt.Errorf("variant %s is an image adapter, not a text model; image-tools owns import and readiness. Use `resource-model-forge variants adapter-manifest --role %s --architecture ...`", projection.VariantID, projection.Role)
	}
	support := adaptercatalog.SupportFor(adaptercatalog.KindLoRA, projection.Artifact.Format, target)
	return &AdapterProjectionError{VariantID: projection.VariantID, Target: string(target), Support: support}
}

// AdapterRecipeOptions controls target-specific adapter materialization.
type AdapterRecipeOptions struct {
	Target adaptercatalog.Target
	// BaseModel is the runtime base: an installed Ollama tag, an absolute base
	// GGUF path for llama.cpp, or a Hugging Face model id/path for vLLM.
	BaseModel string
	// ModelID is the derived or hot-loaded alias. It defaults from the adapter.
	ModelID   string
	OutputDir string
	Now       func() time.Time
}

// AdapterRecipe is the exact command and generated files an owner consumes. It
// does not run the command or prove readiness.
type AdapterRecipe struct {
	Schema        string              `json:"schema"`
	AdapterID     string              `json:"adapter_id"`
	VariantID     string              `json:"variant_id"`
	JobID         string              `json:"job_id"`
	Target        string              `json:"target"`
	Mode          adaptercatalog.Mode `json:"mode"`
	BaseModel     string              `json:"base_model"`
	BaseDigest    string              `json:"base_digest"`
	AdapterPath   string              `json:"adapter_path"`
	AdapterSHA256 string              `json:"adapter_sha256"`
	AdapterFormat string              `json:"adapter_format"`
	Files         []AdapterRecipeFile `json:"files,omitempty"`
	Command       []string            `json:"command"`
	Notes         []string            `json:"notes,omitempty"`
	CreatedAt     time.Time           `json:"created_at"`
}

// AdapterRecipeFile is a generated file the owner must keep with the recipe.
type AdapterRecipeFile struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// PlanAdapterRecipe writes the target-specific recipe for a promoted adapter.
// It refuses a merge-only or unsupported combination instead of emitting a
// command that cannot work.
func PlanAdapterRecipe(adapter adaptercatalog.Adapter, opts AdapterRecipeOptions) (AdapterRecipe, string, error) {
	if err := adaptercatalog.Validate(adapter); err != nil {
		return AdapterRecipe{}, "", err
	}
	target := opts.Target
	if !target.Valid() {
		return AdapterRecipe{}, "", fmt.Errorf("adapter target %q is invalid", target)
	}
	support := adaptercatalog.SupportFor(adapter.Kind, adapter.Format, target)
	switch support.Mode {
	case adaptercatalog.ModeHotLoad, adaptercatalog.ModeDerivedModel:
	default:
		message := fmt.Sprintf("adapter %s cannot be materialized for %s: %s", adapter.ID, target, support.Evidence)
		if len(support.Notes) > 0 {
			message += " " + strings.Join(support.Notes, " ")
		}
		return AdapterRecipe{}, "", errors.New(message)
	}
	baseModel := strings.TrimSpace(opts.BaseModel)
	if baseModel == "" {
		return AdapterRecipe{}, "", fmt.Errorf("adapter materialization for %s needs --base-model", target)
	}
	if target == adaptercatalog.TargetLlamaCPP {
		if !filepath.IsAbs(baseModel) {
			return AdapterRecipe{}, "", errors.New("llama.cpp base model must be an absolute GGUF path")
		}
		info, err := os.Stat(baseModel)
		if err != nil {
			return AdapterRecipe{}, "", fmt.Errorf("inspect llama.cpp base model: %w", err)
		}
		if !info.Mode().IsRegular() {
			return AdapterRecipe{}, "", errors.New("llama.cpp base model must be a regular file")
		}
	}
	pin, err := singleAdapterArtifact(adapter.Artifact, adapter.Format)
	if err != nil {
		return AdapterRecipe{}, "", err
	}
	outputDir := strings.TrimSpace(opts.OutputDir)
	if outputDir == "" {
		outputDir = filepath.Dir(pin.Path)
	}
	outputDir = filepath.Clean(outputDir)
	if !filepath.IsAbs(outputDir) {
		return AdapterRecipe{}, "", errors.New("adapter recipe output directory must be absolute")
	}
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return AdapterRecipe{}, "", err
	}
	now := time.Now().UTC()
	if opts.Now != nil {
		now = opts.Now().UTC()
	}
	modelID := strings.TrimSpace(opts.ModelID)
	if modelID == "" {
		modelID = "model-forge/" + adapter.ID
	}
	recipe := AdapterRecipe{
		Schema: AdapterRecipeSchema, AdapterID: adapter.ID, VariantID: adapter.VariantID, JobID: adapter.JobID,
		Target: string(target), Mode: support.Mode, BaseModel: baseModel, BaseDigest: adapter.BaseDigest,
		AdapterPath: pin.Path, AdapterSHA256: pin.SHA256, AdapterFormat: adapter.Format,
		Notes: []string{
			"Model Forge wrote this recipe but does not run the serving command or restart the runtime.",
			"This recipe proves a structural path, not output quality; use the held-out evaluation for that.",
		},
		CreatedAt: now,
	}
	switch target {
	case adaptercatalog.TargetOllama:
		modelfilePath := filepath.Join(outputDir, "Modelfile")
		modelfile := fmt.Sprintf("FROM %s\nADAPTER %s\n", baseModel, pin.Path)
		if err := writeAtomic(modelfilePath, []byte(modelfile)); err != nil {
			return AdapterRecipe{}, "", err
		}
		recipe.Files = append(recipe.Files, AdapterRecipeFile{
			Kind: "ollama-modelfile", Path: modelfilePath,
			SHA256: sha256Hex([]byte(modelfile)), Bytes: int64(len(modelfile)),
		})
		recipe.Command = []string{"ollama", "create", modelID, "-f", modelfilePath}
		recipe.Notes = append(recipe.Notes,
			"Ollama creates a new derived tag; it does not hot-load the adapter into the base tag.")
	case adaptercatalog.TargetLlamaCPP:
		recipe.Command = []string{"llama-server", "--model", baseModel, "--lora", pin.Path}
		recipe.Notes = append(recipe.Notes,
			"Add host, port, context, and slot flags from the llama.cpp serving owner's policy.",
			"The base GGUF and the adapter GGUF are separate inputs; do not copy the adapter over the base file.")
	case adaptercatalog.TargetVLLM:
		recipe.Command = []string{"vllm", "serve", baseModel, "--enable-lora", "--lora-modules", modelID + "=" + pin.Path}
		recipe.Notes = append(recipe.Notes,
			"vLLM expects the base model's Hugging Face layout and its own LoRA adapter format.")
	default:
		return AdapterRecipe{}, "", fmt.Errorf("adapter materialization does not support target %q", target)
	}
	path := filepath.Join(outputDir, "adapter-recipe.json")
	body, err := json.MarshalIndent(recipe, "", "  ")
	if err != nil {
		return AdapterRecipe{}, "", err
	}
	body = append(body, '\n')
	if err := writeAtomic(path, body); err != nil {
		return AdapterRecipe{}, "", err
	}
	return recipe, path, nil
}

func singleAdapterArtifact(artifact modelvariant.ArtifactPin, format string) (modelvariant.FilePin, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	extension := "." + format
	candidates := make([]modelvariant.FilePin, 0, len(artifact.Files))
	for _, file := range artifact.Files {
		if strings.EqualFold(filepath.Ext(file.Path), extension) {
			candidates = append(candidates, file)
		}
	}
	if len(candidates) != 1 {
		return modelvariant.FilePin{}, fmt.Errorf("adapter artifact must have exactly one %s file, found %d", extension, len(candidates))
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
