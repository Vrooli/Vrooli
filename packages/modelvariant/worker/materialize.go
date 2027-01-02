package worker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

// MaterializeSchema identifies a worker-side plan materialization.
const MaterializeSchema = "model-variant-worker-materialization/v1"

// BlobFetcher streams one plan input from the coordinator by digest. The worker
// never trusts a remote path: it asks for the exact pinned digest and verifies
// the bytes locally.
type BlobFetcher interface {
	FetchInput(ctx context.Context, jobID, sha string, bytes int64, dest string) error
}

// ToolFetcher streams a pinned executable from the coordinator's blob store.
// It is separate from BlobFetcher so a test or a caller that cannot provision
// tools still works; a missing tool then fails before the engine starts.
type ToolFetcher interface {
	FetchTool(ctx context.Context, sha string, bytes int64, dest string) error
}

// MaterializedFile records one input copied into the worker's own data root.
type MaterializedFile struct {
	Role       string `json:"role"`
	SHA256     string `json:"sha256"`
	Bytes      int64  `json:"bytes"`
	SourcePath string `json:"source_path"`
	LocalPath  string `json:"local_path"`
}

// MaterializedTool records how a pinned executable was resolved locally.
type MaterializedTool struct {
	Name       string `json:"name"`
	Source     string `json:"source"`
	Executable string `json:"executable"`
	SHA256     string `json:"sha256,omitempty"`
	Resolved   bool   `json:"resolved"`
}

// MaterializeReceipt is the durable mapping between the coordinator plan and
// the worker-local plan. The local plan digest differs because paths changed;
// the receipt preserves both identities.
type MaterializeReceipt struct {
	Schema           string                  `json:"schema"`
	JobID            string                  `json:"job_id"`
	SourcePlanSHA256 string                  `json:"source_plan_sha256"`
	LocalPlanSHA256  string                  `json:"local_plan_sha256"`
	LocalRoot        string                  `json:"local_root"`
	OutputPath       string                  `json:"output_path"`
	Files            []MaterializedFile      `json:"files"`
	Tools            []MaterializedTool      `json:"tools,omitempty"`
	DiskPaths        []modelvariant.DiskPath `json:"disk_paths"`
	Notes            []string                `json:"notes,omitempty"`
}

// MaterializePlan copies every pinned input into localRoot and rewrites the
// plan so it can run without the coordinator's filesystem. The plan keeps every
// content digest; only paths change.
func MaterializePlan(ctx context.Context, fetcher BlobFetcher, plan modelvariant.Plan, localRoot, workRoot string) (modelvariant.Plan, MaterializeReceipt, error) {
	if fetcher == nil {
		return modelvariant.Plan{}, MaterializeReceipt{}, errors.New("materialize needs a blob fetcher")
	}
	if err := validateRoot(localRoot); err != nil {
		return modelvariant.Plan{}, MaterializeReceipt{}, err
	}
	if err := validateRoot(workRoot); err != nil {
		return modelvariant.Plan{}, MaterializeReceipt{}, err
	}
	receipt := MaterializeReceipt{
		Schema: MaterializeSchema, JobID: plan.JobID,
		SourcePlanSHA256: plan.PlanSHA256, LocalRoot: localRoot,
	}
	artifactDir := filepath.Join(localRoot, "artifacts", plan.JobID)
	if err := os.MkdirAll(artifactDir, 0o700); err != nil {
		return modelvariant.Plan{}, receipt, err
	}
	fetched := map[string]bool{}

	fetch := func(role string, pins []modelvariant.FilePin, dir string) ([]modelvariant.FilePin, error) {
		if len(pins) == 0 {
			return pins, nil
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		out := make([]modelvariant.FilePin, 0, len(pins))
		for _, pin := range pins {
			dest := filepath.Join(dir, filepath.Base(pin.Path))
			if !fetched[dest] {
				if err := fetcher.FetchInput(ctx, plan.JobID, pin.SHA256, pin.Bytes, dest); err != nil {
					return nil, fmt.Errorf("fetch %s %s: %w", role, pin.Path, err)
				}
				fetched[dest] = true
				receipt.Files = append(receipt.Files, MaterializedFile{
					Role: role, SHA256: pin.SHA256, Bytes: pin.Bytes, SourcePath: pin.Path, LocalPath: dest,
				})
			}
			updated := pin
			updated.Path = dest
			out = append(out, updated)
		}
		return out, nil
	}
	fetchRights := func(role string, rights *modelvariant.RightsPin, dir string) error {
		if rights == nil || strings.TrimSpace(rights.Ref) == "" {
			return nil
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		dest := filepath.Join(dir, filepath.Base(rights.Ref))
		if !fetched[dest] {
			if err := fetcher.FetchInput(ctx, plan.JobID, rights.SHA256, 0, dest); err != nil {
				return fmt.Errorf("fetch %s rights: %w", role, err)
			}
			fetched[dest] = true
			receipt.Files = append(receipt.Files, MaterializedFile{
				Role: role + "-rights", SHA256: rights.SHA256, SourcePath: rights.Ref, LocalPath: dest,
			})
		}
		rights.Ref = dest
		return nil
	}

	inputRoot := filepath.Join(workRoot, "inputs")
	baseFiles, err := fetch("base", plan.Base.Files, filepath.Join(inputRoot, "base"))
	if err != nil {
		return modelvariant.Plan{}, receipt, err
	}
	plan.Base.Files = baseFiles
	if err := fetchRights("base", &plan.Base.Rights, filepath.Join(inputRoot, "rights")); err != nil {
		return modelvariant.Plan{}, receipt, err
	}
	if plan.Dataset != nil {
		plan.Dataset.Files, err = fetch("dataset", plan.Dataset.Files, filepath.Join(inputRoot, "dataset"))
		if err != nil {
			return modelvariant.Plan{}, receipt, err
		}
		if strings.TrimSpace(plan.Dataset.RightsRef) != "" {
			dest := filepath.Join(inputRoot, "rights", filepath.Base(plan.Dataset.RightsRef))
			if err := fetcher.FetchInput(ctx, plan.JobID, plan.Dataset.RightsSHA256, 0, dest); err != nil {
				return modelvariant.Plan{}, receipt, fmt.Errorf("fetch dataset rights: %w", err)
			}
			receipt.Files = append(receipt.Files, MaterializedFile{
				Role: "dataset-rights", SHA256: plan.Dataset.RightsSHA256, SourcePath: plan.Dataset.RightsRef, LocalPath: dest,
			})
			plan.Dataset.RightsRef = dest
		}
	}
	if plan.Adapter != nil {
		plan.Adapter.Files, err = fetch("adapter", plan.Adapter.Files, filepath.Join(inputRoot, "adapter"))
		if err != nil {
			return modelvariant.Plan{}, receipt, err
		}
		if err := fetchRights("adapter", &plan.Adapter.Rights, filepath.Join(inputRoot, "rights")); err != nil {
			return modelvariant.Plan{}, receipt, err
		}
	}
	if plan.Teacher != nil {
		plan.Teacher.Files, err = fetch("teacher", plan.Teacher.Files, filepath.Join(inputRoot, "teacher"))
		if err != nil {
			return modelvariant.Plan{}, receipt, err
		}
		if err := fetchRights("teacher", &plan.Teacher.Rights, filepath.Join(inputRoot, "rights")); err != nil {
			return modelvariant.Plan{}, receipt, err
		}
	}
	if err := fetchRights("candidate", &plan.Rights, filepath.Join(inputRoot, "rights")); err != nil {
		return modelvariant.Plan{}, receipt, err
	}
	if err := fetchRights("base", &plan.BaseRights, filepath.Join(inputRoot, "rights")); err != nil {
		return modelvariant.Plan{}, receipt, err
	}
	if plan.DatasetRights != nil {
		if err := fetchRights("dataset", plan.DatasetRights, filepath.Join(inputRoot, "rights")); err != nil {
			return modelvariant.Plan{}, receipt, err
		}
	}

	// The output and declared disk paths must live inside the worker's root so
	// admission and cleanup operate on local storage only.
	plan.Output.Path = filepath.Join(artifactDir, filepath.Base(plan.Output.Path))
	plan.Capacity.DiskPaths = localDiskPaths(plan.Capacity.DiskPaths, artifactDir)
	receipt.OutputPath = plan.Output.Path
	receipt.DiskPaths = append([]modelvariant.DiskPath(nil), plan.Capacity.DiskPaths...)

	toolFetcher, _ := fetcher.(ToolFetcher)
	for index := range plan.Tools {
		resolved := resolveToolLocally(plan.Tools[index])
		if !resolved.Resolved && toolFetcher != nil && strings.TrimSpace(plan.Tools[index].SHA256) != "" {
			dest := filepath.Join(workRoot, "tools", safePathComponent(plan.Tools[index].Name))
			if err := toolFetcher.FetchTool(ctx, plan.Tools[index].SHA256, plan.Tools[index].Bytes, dest); err != nil {
				receipt.Notes = append(receipt.Notes, fmt.Sprintf("tool %s was not provisioned: %v", plan.Tools[index].Name, err))
			} else {
				// #nosec G302 -- the provisioned object is an executable.
				_ = os.Chmod(dest, 0o700)
				if digest, hashErr := hashExecutable(dest); hashErr == nil && digest == plan.Tools[index].SHA256 {
					resolved = MaterializedTool{Name: plan.Tools[index].Name, Source: "coordinator-blob", Executable: dest, SHA256: digest, Resolved: true}
				} else {
					receipt.Notes = append(receipt.Notes, fmt.Sprintf("tool %s was fetched but its digest did not match the plan", plan.Tools[index].Name))
				}
			}
		}
		receipt.Tools = append(receipt.Tools, resolved)
		if resolved.Resolved {
			plan.Tools[index].Executable = resolved.Executable
			if resolved.SHA256 != "" {
				plan.Tools[index].SHA256 = resolved.SHA256
			}
		}
	}

	digest, err := modelvariant.PlanDigest(plan)
	if err != nil {
		return modelvariant.Plan{}, receipt, err
	}
	plan.PlanSHA256 = digest
	if err := modelvariant.ValidatePlan(plan); err != nil {
		return modelvariant.Plan{}, receipt, err
	}
	receipt.LocalPlanSHA256 = digest
	receipt.Notes = append(receipt.Notes,
		"the local plan digest differs because input, output, and disk paths were rewritten; every content digest is unchanged",
		"pinned tools are resolved locally first, then fetched from the coordinator blob store by digest; a missing executable still fails the run before the engine starts",
	)
	return plan, receipt, nil
}

func localDiskPaths(paths []modelvariant.DiskPath, artifactDir string) []modelvariant.DiskPath {
	out := make([]modelvariant.DiskPath, 0, len(paths)+1)
	seenOutput := false
	for _, path := range paths {
		local := path
		if path.Role == "candidate-output" {
			local.Path = artifactDir
			seenOutput = true
		} else if strings.TrimSpace(path.Role) != "" {
			local.Path = filepath.Join(artifactDir, "work", safePathComponent(path.Role))
		} else {
			local.Path = filepath.Join(artifactDir, "work", "disk")
		}
		out = append(out, local)
	}
	if !seenOutput {
		out = append(out, modelvariant.DiskPath{Path: artifactDir, Role: "candidate-output", PeakBytes: 0})
	}
	return out
}

func safePathComponent(value string) string {
	var builder strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			builder.WriteRune(r)
		default:
			builder.WriteByte('-')
		}
	}
	if builder.Len() == 0 {
		return "disk"
	}
	return builder.String()
}

var toolEnvVars = map[string]string{
	"llama-quantize": "MODEL_FORGE_LLAMA_QUANTIZE",
	"peft-sft":       "MODEL_FORGE_PEFT_TRAINER",
	"heretic":        "MODEL_FORGE_HERETIC",
	"merge-export":   "MODEL_FORGE_MERGE_TOOL",
	"eval-chat":      "MODEL_FORGE_EVAL_CHAT",
	"gguf-converter": "MODEL_FORGE_GGUF_CONVERTER",
}

func resolveToolLocally(tool modelvariant.ToolPin) MaterializedTool {
	resolved := MaterializedTool{Name: tool.Name, Source: "plan", Executable: tool.Executable}
	if matchesExecutable(tool.Executable, tool.SHA256) {
		resolved.Resolved = true
		return resolved
	}
	if envVar, ok := toolEnvVars[tool.Name]; ok {
		if candidate := strings.TrimSpace(os.Getenv(envVar)); candidate != "" {
			resolved.Source = envVar
			resolved.Executable = candidate
			if digest, err := hashExecutable(candidate); err == nil {
				resolved.SHA256 = digest
				if tool.SHA256 == "" || digest == tool.SHA256 {
					resolved.Resolved = true
				}
			}
		}
	}
	return resolved
}

func matchesExecutable(path, expected string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	digest, err := hashExecutable(path)
	if err != nil {
		return false
	}
	return expected == "" || digest == expected
}

func hashExecutable(path string) (string, error) {
	// #nosec G703 G304 -- path is a pinned tool executable from the plan or
	// the documented MODEL_FORGE_* environment variable.
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// ToolEnvironment maps a materialized plan's pinned tools to the env vars the
// engines resolve. It lets a worker run a plan without a host-wide toolchain
// export while keeping the exact pinned executable.
func ToolEnvironment(tools []modelvariant.ToolPin) map[string]string {
	out := map[string]string{}
	for _, tool := range tools {
		envVar, ok := toolEnvVars[tool.Name]
		if !ok || strings.TrimSpace(tool.Executable) == "" {
			continue
		}
		out[envVar] = tool.Executable
	}
	return out
}
