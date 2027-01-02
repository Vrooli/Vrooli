package modelvariant

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ToolchainSchema identifies the durable evidence that a plan's engines were
// resolved on a specific host.
const ToolchainSchema = "model-variant-toolchain-receipt/v1"

// ToolchainReceipt is the host evidence for one plan's engine toolchains. It
// binds the exact executable bytes, not just a tool name.
type ToolchainReceipt struct {
	Schema             string        `json:"schema"`
	OriginalPlanSHA256 string        `json:"original_plan_sha256"`
	PlanSHA256         string        `json:"plan_sha256"`
	RecipeID           string        `json:"recipe_id"`
	Engine             string        `json:"engine"`
	Platform           string        `json:"platform"`
	GPURequired        bool          `json:"gpu_required"`
	GPUDetected        bool          `json:"gpu_detected"`
	Ready              bool          `json:"ready"`
	Tools              []ToolReceipt `json:"tools"`
	Issues             []EngineIssue `json:"issues,omitempty"`
	CreatedAt          time.Time     `json:"created_at"`
	Digest             string        `json:"digest"`
}

// ToolReceipt is one plan step's resolved executable.
type ToolReceipt struct {
	StepID     string `json:"step_id"`
	Tool       string `json:"tool"`
	Engine     string `json:"engine"`
	Executable string `json:"executable,omitempty"`
	EnvVar     string `json:"env_var,omitempty"`
	Found      bool   `json:"found"`
	SHA256     string `json:"sha256,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
	Message    string `json:"message,omitempty"`
}

// BuildToolchainReceipt probes every engine a plan needs and hashes the exact
// executable bytes. It is read-only and never starts a transform.
func BuildToolchainReceipt(plan Plan, registry *Registry, env EngineEnv, platform string, gpuDetected bool, now time.Time) (ToolchainReceipt, error) {
	if registry == nil {
		return ToolchainReceipt{}, fmt.Errorf("%w: engine registry is required", ErrToolUnavailable)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	qualification := Qualify(registry, plan.Recipe, env, platform, gpuDetected)
	receipt := ToolchainReceipt{
		Schema: ToolchainSchema, OriginalPlanSHA256: plan.PlanSHA256, PlanSHA256: plan.PlanSHA256,
		RecipeID: plan.Recipe.ID, Engine: plan.Recipe.Engine, Platform: qualification.Platform,
		GPURequired: qualification.GPURequired, GPUDetected: qualification.GPUDetected,
		Issues: append([]EngineIssue(nil), qualification.Issues...), CreatedAt: now.UTC(),
	}
	ready := true
	for _, step := range plan.Steps {
		engine, err := registry.Resolve(step.Engine)
		if err != nil {
			receipt.Tools = append(receipt.Tools, ToolReceipt{StepID: step.ID, Tool: step.Tool, Engine: step.Engine, Found: false, Message: err.Error()})
			ready = false
			continue
		}
		report := engine.Probe(env)
		status := chooseToolStatus(report.Tools, step.Tool, step.Engine)
		entry := ToolReceipt{
			StepID: step.ID, Tool: step.Tool, Engine: step.Engine,
			Executable: status.Executable, EnvVar: status.EnvVar, Found: status.Found, Message: status.Message,
		}
		if status.Found && strings.TrimSpace(status.Executable) != "" {
			digest, bytes, hashErr := hashExecutable(status.Executable)
			if hashErr != nil {
				entry.Found = false
				entry.Message = hashErr.Error()
				ready = false
			} else {
				entry.SHA256 = digest
				entry.Bytes = bytes
			}
		} else {
			ready = false
		}
		receipt.Tools = append(receipt.Tools, entry)
	}
	receipt.Ready = ready && qualification.Ready
	digest, err := receiptDigest(receipt)
	if err != nil {
		return ToolchainReceipt{}, err
	}
	receipt.Digest = digest
	return receipt, nil
}

func chooseToolStatus(tools []ToolStatus, stepTool, engine string) ToolStatus {
	for _, tool := range tools {
		if tool.Name == stepTool {
			return tool
		}
	}
	for _, tool := range tools {
		if tool.Name == engine {
			return tool
		}
	}
	for _, tool := range tools {
		if tool.Found {
			return tool
		}
	}
	if len(tools) > 0 {
		return tools[0]
	}
	return ToolStatus{Name: stepTool}
}

func hashExecutable(path string) (string, int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, fmt.Errorf("%s is not a regular executable", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), info.Size(), nil
}

// PinPlanTools returns a new plan whose tool pins carry the exact executable
// path, digest, and size from a toolchain receipt. The plan digest is
// recomputed because pins are part of plan identity.
func PinPlanTools(plan Plan, receipt ToolchainReceipt) (Plan, ToolchainReceipt, error) {
	byStep := map[string]ToolReceipt{}
	for _, tool := range receipt.Tools {
		byStep[tool.StepID] = tool
	}
	byTool := map[string]ToolReceipt{}
	for _, step := range plan.Steps {
		if tool, ok := byStep[step.ID]; ok {
			byTool[step.Tool] = tool
		}
	}
	pins := make([]ToolPin, 0, len(plan.Tools))
	for _, pin := range plan.Tools {
		tool, ok := byTool[pin.Name]
		if !ok || !tool.Found || tool.SHA256 == "" {
			return Plan{}, ToolchainReceipt{}, fmt.Errorf("%w: cannot pin tool %q without a found executable digest", ErrToolUnavailable, pin.Name)
		}
		pins = append(pins, ToolPin{
			Name: pin.Name, Version: "sha256:" + shortDigestValue(tool.SHA256),
			Executable: tool.Executable, SourceRepo: "host", Revision: receipt.Platform,
			SHA256: tool.SHA256, Bytes: tool.Bytes,
			BuildOptions: pin.BuildOptions,
		})
	}
	updated := plan
	updated.Tools = pins
	digest, err := PlanDigest(updated)
	if err != nil {
		return Plan{}, ToolchainReceipt{}, err
	}
	updated.PlanSHA256 = digest
	if err := ValidatePlan(updated); err != nil {
		return Plan{}, ToolchainReceipt{}, err
	}
	receipt.PlanSHA256 = digest
	receipt.Digest, err = receiptDigest(receipt)
	if err != nil {
		return Plan{}, ToolchainReceipt{}, err
	}
	return updated, receipt, nil
}

// VerifyPinnedTools re-hashes every pinned executable. Unpinned tools are
// returned so the caller can decide whether to warn or refuse.
func VerifyPinnedTools(plan Plan) (pinned int, unpinned []string, err error) {
	for _, tool := range plan.Tools {
		if strings.TrimSpace(tool.SHA256) == "" {
			unpinned = append(unpinned, tool.Name)
			continue
		}
		path := strings.TrimSpace(tool.Executable)
		if path == "" {
			return pinned, unpinned, fmt.Errorf("tool %q has a digest but no executable path", tool.Name)
		}
		if !filepath.IsAbs(path) {
			resolved, lookupErr := exec.LookPath(path)
			if lookupErr != nil {
				return pinned, unpinned, fmt.Errorf("resolve tool %q: %w", tool.Name, lookupErr)
			}
			path = resolved
		}
		digest, bytes, hashErr := hashExecutable(path)
		if hashErr != nil {
			return pinned, unpinned, fmt.Errorf("hash tool %q: %w", tool.Name, hashErr)
		}
		if digest != tool.SHA256 {
			return pinned, unpinned, fmt.Errorf("tool %q executable changed: got %s, expected %s", tool.Name, digest, tool.SHA256)
		}
		if tool.Bytes > 0 && bytes != tool.Bytes {
			return pinned, unpinned, fmt.Errorf("tool %q size changed: got %d, expected %d", tool.Name, bytes, tool.Bytes)
		}
		pinned++
	}
	sort.Strings(unpinned)
	return pinned, unpinned, nil
}

func receiptDigest(receipt ToolchainReceipt) (string, error) {
	payload := struct {
		OriginalPlanSHA256 string        `json:"original_plan_sha256"`
		PlanSHA256         string        `json:"plan_sha256"`
		RecipeID           string        `json:"recipe_id"`
		Engine             string        `json:"engine"`
		Platform           string        `json:"platform"`
		GPURequired        bool          `json:"gpu_required"`
		GPUDetected        bool          `json:"gpu_detected"`
		Ready              bool          `json:"ready"`
		Tools              []ToolReceipt `json:"tools"`
		Issues             []EngineIssue `json:"issues,omitempty"`
	}{
		OriginalPlanSHA256: receipt.OriginalPlanSHA256, PlanSHA256: receipt.PlanSHA256,
		RecipeID: receipt.RecipeID, Engine: receipt.Engine, Platform: receipt.Platform,
		GPURequired: receipt.GPURequired, GPUDetected: receipt.GPUDetected, Ready: receipt.Ready,
		Tools: receipt.Tools, Issues: receipt.Issues,
	}
	body, err := MarshalCanonical(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

func shortDigestValue(value string) string {
	if len(value) <= 12 {
		return value
	}
	return value[:12]
}
