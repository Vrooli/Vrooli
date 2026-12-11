package forge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/serving"
	"github.com/vrooli/vrooli/resources/model-forge/cli/internal/catalog"
)

// Deps is the injectable command environment. Tests use it to avoid touching
// the real host or the process environment.
type Deps struct {
	Getenv   func(string) string
	Stdout   io.Writer
	Stderr   io.Writer
	Registry *modelvariant.Registry
	Env      modelvariant.EngineEnv
	Now      func() time.Time
	// Admission admits job capacity; nil opens the host broker.
	Admission *capacity.Broker
	// AdmissionHeartbeat overrides how often an admitted run renews its leases
	// (tests). Zero is the capacity package's cadence.
	AdmissionHeartbeat time.Duration
	// QueueHome selects the host queue's runtime home. Empty is the invoking
	// user's; tests always set it.
	QueueHome       string
	OllamaInventory serving.OllamaInventory
}

func defaultDeps(getenv func(string) string, stdout, stderr io.Writer) Deps {
	if getenv == nil {
		getenv = os.Getenv
	}
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	return Deps{
		Getenv:          getenv,
		Stdout:          stdout,
		Stderr:          stderr,
		Registry:        modelvariant.NewRegistry(),
		Env:             toolchainEngineEnv(getenv),
		Now:             func() time.Time { return time.Now().UTC() },
		OllamaInventory: cliOllamaInventory{getenv: getenv},
	}
}

// toolchainEngineEnv makes the provisioned toolchain usable without a shell
// export step. provision_toolchain.py writes toolchain.env; a process
// environment value still wins, so an operator can override one engine without
// editing the generated file.
func toolchainEngineEnv(getenv func(string) string) modelvariant.EngineEnv {
	env := modelvariant.DefaultEngineEnv()
	fileEnv := loadToolchainEnv(getenv)
	processGetenv := env.Getenv
	env.Getenv = func(key string) string {
		if value := strings.TrimSpace(processGetenv(key)); value != "" {
			return value
		}
		return fileEnv[key]
	}
	return env
}

func loadToolchainEnv(getenv func(string) string) map[string]string {
	path := strings.TrimSpace(getenv("MODEL_FORGE_TOOLCHAIN_ENV"))
	if path == "" {
		dataRoot := strings.TrimSpace(getenv("RESOURCE_DATA_DIR"))
		if dataRoot == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return map[string]string{}
			}
			dataRoot = filepath.Join(home, ".local", "share", "vrooli", "resources", "model-forge")
		}
		path = filepath.Join(dataRoot, "toolchain", "toolchain.env")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		value = strings.Trim(value, `"'`)
		if key = strings.TrimSpace(key); key != "" {
			out[key] = value
		}
	}
	return out
}

// stepToolEnvironment passes the owner-provisioned executable pin into the
// shared invocation builder, matching the toolchain used by Probe.
func stepToolEnvironment(deps Deps, step modelvariant.Step) []string {
	var key string
	switch step.Engine {
	case "audio-ctc-lora":
		key = "MODEL_FORGE_AUDIO_CTC_TRAINER"
	case "peft-sft":
		key = "MODEL_FORGE_PEFT_TRAINER"
	case "diffusers-lora":
		key = "MODEL_FORGE_IMAGE_LORA_TRAINER"
	case "heretic":
		key = "MODEL_FORGE_HERETIC"
	case "llama-quantize":
		key = "MODEL_FORGE_LLAMA_QUANTIZE"
	case "merge-export":
		key = "MODEL_FORGE_MERGE_TOOL"
	}
	if key == "" || deps.Env.Getenv == nil {
		return nil
	}
	value := strings.TrimSpace(deps.Env.Getenv(key))
	if value == "" {
		return nil
	}
	return []string{key + "=" + value}
}

// Commands returns every model-forge command group.
func Commands(getenv func(string) string, stdout, stderr io.Writer) []cliapp.SubcommandGroup {
	deps := defaultDeps(getenv, stdout, stderr)
	return []cliapp.SubcommandGroup{
		recipesCommands(deps),
		datasetsCommands(deps),
		plansCommands(deps),
		jobsCommands(deps),
		workersCommands(deps),
		enginesCommands(deps),
		evaluationCommands(deps),
		experimentsCommands(deps),
		variantsCommands(deps),
		adaptersCommands(deps),
		studioCommands(deps),
		storageCommands(deps),
	}
}

// TopLevelCommands returns commands that are not grouped.
func TopLevelCommands(getenv func(string) string, stdout, stderr io.Writer) []cliapp.Command {
	deps := defaultDeps(getenv, stdout, stderr)
	return []cliapp.Command{
		{Name: "doctor", Description: "Check the recipe catalog, data root, ledger, and engine toolchains", Usage: "resource-model-forge doctor [--root PATH] [--json]", Run: func(args []string) error { return runDoctor(deps, args) }},
		{Name: "health", Description: "Readiness probe for the model-forge control plane", Usage: "resource-model-forge health [--root PATH] [--json]", Run: func(args []string) error { return runHealth(deps, args) }},
	}
}

type planInput struct {
	JobID               string                         `json:"job_id"`
	ExperimentID        string                         `json:"experiment_id"`
	ArmID               string                         `json:"arm_id"`
	Role                string                         `json:"role"`
	RecipeID            string                         `json:"recipe_id"`
	Base                modelvariant.ArtifactPin       `json:"base"`
	BaseRuntimeIdentity *modelvariant.RuntimeIdentity  `json:"base_runtime_identity,omitempty"`
	Dataset             *modelvariant.DatasetManifest  `json:"dataset,omitempty"`
	DatasetSplit        string                         `json:"dataset_split,omitempty"`
	Teacher             *modelvariant.ArtifactPin      `json:"teacher,omitempty"`
	Adapter             *modelvariant.ArtifactPin      `json:"adapter,omitempty"`
	Evaluation          modelvariant.EvaluationPin     `json:"evaluation"`
	Output              modelvariant.ArtifactTarget    `json:"output"`
	Capacity            modelvariant.Capacity          `json:"capacity"`
	Rights              modelvariant.RightsPin         `json:"rights"`
	BaseRights          modelvariant.RightsPin         `json:"base_rights"`
	DatasetRights       *modelvariant.RightsPin        `json:"dataset_rights,omitempty"`
	Overrides           *modelvariant.RecipeParameters `json:"overrides,omitempty"`
	Seed                int64                          `json:"seed,omitempty"`
	RuntimeTargets      []modelvariant.RuntimePin      `json:"runtime_targets,omitempty"`
	WorkerRuntimeSHA256 string                         `json:"worker_runtime_sha256,omitempty"`
	ToolPins            []modelvariant.ToolPin         `json:"tool_pins,omitempty"`
}

func (in planInput) buildInput(cat modelvariant.Catalog) modelvariant.BuildInput {
	return modelvariant.BuildInput{
		JobID:               in.JobID,
		ExperimentID:        in.ExperimentID,
		ArmID:               in.ArmID,
		Role:                in.Role,
		RecipeID:            in.RecipeID,
		Catalog:             cat,
		Base:                in.Base,
		BaseRuntimeIdentity: in.BaseRuntimeIdentity,
		Dataset:             in.Dataset,
		DatasetSplit:        in.DatasetSplit,
		Teacher:             in.Teacher,
		Adapter:             in.Adapter,
		Evaluation:          in.Evaluation,
		Output:              in.Output,
		Capacity:            in.Capacity,
		Rights:              in.Rights,
		BaseRights:          in.BaseRights,
		DatasetRights:       in.DatasetRights,
		Overrides:           in.Overrides,
		Seed:                in.Seed,
		RuntimeTargets:      in.RuntimeTargets,
		WorkerRuntimeSHA256: in.WorkerRuntimeSHA256,
		ToolPins:            in.ToolPins,
	}
}

func resolveRoot(deps Deps, override string) (string, error) {
	root := strings.TrimSpace(override)
	if root == "" {
		root = strings.TrimSpace(deps.Getenv("RESOURCE_DATA_DIR"))
	}
	if root == "" {
		root = strings.TrimSpace(deps.Getenv("MODEL_FORGE_DATA_DIR"))
	}
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve model-forge data root: %w", err)
		}
		root = filepath.Join(home, ".local", "share", "vrooli", "resources", "model-forge")
	}
	if !filepath.IsAbs(root) {
		return "", errors.New("model-forge data root must be an absolute path")
	}
	return filepath.Clean(root), nil
}

func ledgerRoot(root string) string { return filepath.Join(root, "ledger") }

func openStore(deps Deps, root string) (*modelvariant.FileStore, error) {
	store, err := modelvariant.NewFileStore(ledgerRoot(root))
	if err != nil {
		return nil, err
	}
	store.Now = deps.Now
	return store, nil
}

func loadCatalog(path string) (modelvariant.Catalog, error) {
	if strings.TrimSpace(path) == "" {
		return catalog.LoadEmbedded()
	}
	return catalog.LoadFile(path)
}

func readJSON(path string, target any) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("path is required")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 8<<20 {
		return errors.New("input must be a bounded regular, non-symlink file")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode %s: %w", filepath.Base(path), err)
	}
	return nil
}

func readPlan(path string) (modelvariant.Plan, error) {
	var plan modelvariant.Plan
	if err := readJSON(path, &plan); err != nil {
		return modelvariant.Plan{}, err
	}
	if err := modelvariant.ValidatePlan(plan); err != nil {
		return modelvariant.Plan{}, err
	}
	return plan, nil
}

func writeJSONFile(path string, value any) error {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".model-forge-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
