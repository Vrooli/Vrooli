package modelvariant

import (
	"fmt"
	"strings"
)

// EngineIssue is one typed reason an engine cannot run a recipe on this host.
// Codes are stable so an operator or automation can branch on them.
type EngineIssue struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	Remediation string `json:"remediation,omitempty"`
}

// Qualification is the host-and-toolchain answer for one recipe. It is a
// preflight, not a run: a ready result still needs admission and a real measured
// execution.
type Qualification struct {
	Engine            string        `json:"engine"`
	RecipeID          string        `json:"recipe_id"`
	Kind              RecipeKind    `json:"kind"`
	Platform          string        `json:"platform"`
	Platforms         []string      `json:"platforms,omitempty"`
	PlatformSupported bool          `json:"platform_supported"`
	GPURequired       bool          `json:"gpu_required"`
	GPUDetected       bool          `json:"gpu_detected"`
	Ready             bool          `json:"ready"`
	Issues            []EngineIssue `json:"issues"`
	Tools             []ToolStatus  `json:"tools,omitempty"`
	Notes             []string      `json:"notes,omitempty"`
}

// Qualify checks the recipe's engine, declared platforms, GPU requirement, and
// pinned toolchain. It never executes a recipe.
func Qualify(registry *Registry, recipe Recipe, env EngineEnv, platform string, gpuDetected bool) Qualification {
	platform = strings.TrimSpace(platform)
	qualification := Qualification{
		Engine: strings.TrimSpace(recipe.Engine), RecipeID: recipe.ID, Kind: recipe.Kind,
		Platform: platform, Platforms: append([]string(nil), recipe.Requirements.Platforms...),
		GPURequired: recipe.Inputs.RequiresGPU, GPUDetected: gpuDetected,
		PlatformSupported: platformAllowed(recipe.Requirements.Platforms, platform),
		Issues:            []EngineIssue{},
	}
	if registry == nil {
		qualification.Issues = append(qualification.Issues, EngineIssue{
			Code: "engine_registry_missing", Message: "no engine registry was supplied",
		})
		qualification.Ready = false
		return qualification
	}
	engine, err := registry.Resolve(recipe.Engine)
	if err != nil {
		qualification.Issues = append(qualification.Issues, EngineIssue{
			Code: "engine_unknown", Message: err.Error(),
			Remediation: "Choose a recipe whose engine is in the closed engine registry.",
		})
		qualification.Ready = false
		return qualification
	}
	if !engine.Supports(recipe.Kind) {
		qualification.Issues = append(qualification.Issues, EngineIssue{
			Code:        "engine_kind_mismatch",
			Message:     fmt.Sprintf("engine %q does not support recipe kind %q", recipe.Engine, recipe.Kind),
			Remediation: "Fix the recipe catalog; the engine declares a different operation vocabulary.",
		})
	}
	if !qualification.PlatformSupported {
		qualification.Issues = append(qualification.Issues, EngineIssue{
			Code:        "unsupported_platform",
			Message:     fmt.Sprintf("recipe %q declares no support for %s", recipe.ID, displayPlatform(platform)),
			Remediation: fmt.Sprintf("Run on one of: %s.", strings.Join(recipe.Requirements.Platforms, ", ")),
		})
	}
	if qualification.GPURequired && !gpuDetected {
		qualification.Issues = append(qualification.Issues, EngineIssue{
			Code:        "gpu_unavailable",
			Message:     "this recipe declares a GPU requirement and no GPU was detected",
			Remediation: "Run on a host with the recipe's declared GPU, or use a CPU-qualified recipe.",
		})
	}
	report := engine.Probe(env)
	qualification.Tools = report.Tools
	qualification.Notes = append(qualification.Notes, report.Notes...)
	if !report.Ready {
		missing := 0
		for _, tool := range report.Tools {
			if tool.Found {
				continue
			}
			missing++
			message := tool.Message
			if strings.TrimSpace(message) == "" {
				message = fmt.Sprintf("tool %q was not found", tool.Name)
			}
			qualification.Issues = append(qualification.Issues, EngineIssue{
				Code: "missing_tool", Message: message,
				Remediation: "Pin the exact owned executable through the engine's documented environment variable.",
			})
		}
		if missing == 0 {
			qualification.Issues = append(qualification.Issues, EngineIssue{
				Code: "toolchain_unavailable", Message: "the engine toolchain is not ready",
			})
		}
	}
	qualification.Ready = len(qualification.Issues) == 0
	return qualification
}

func platformAllowed(platforms []string, platform string) bool {
	if len(platforms) == 0 {
		return true
	}
	platform = strings.ToLower(strings.TrimSpace(platform))
	osName := strings.SplitN(platform, "/", 2)[0]
	for _, candidate := range platforms {
		candidate = strings.ToLower(strings.TrimSpace(candidate))
		if candidate == "" || candidate == "*" {
			return true
		}
		if candidate == platform || candidate == osName {
			return true
		}
	}
	return false
}

func displayPlatform(platform string) string {
	if strings.TrimSpace(platform) == "" {
		return "this host"
	}
	return platform
}
