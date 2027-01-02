package setup

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/vrooli/envkit-go"
	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	onboardingapplyprivileges "github.com/vrooli/vrooli/internal/safeguards/onboarding-apply-privileges"
	"github.com/vrooli/vrooli/internal/shell"
)

const (
	bootstrapParameterA = 2
	setupDockerTool     = "docker"
	setupOwnerVrooli    = "vrooli"
	setupStageComplete  = "complete"
)

func bootstrapAwareRequirements(resolution hostreq.Resolution, bootstrapTools []string) hostreq.Resolution {
	byName := make(map[string]hostreqspec.ResolvedRequirement, len(resolution.Tools)+len(bootstrapTools))
	for _, requirement := range resolution.Tools {
		name := strings.ToLower(strings.TrimSpace(requirement.Name))
		if name == "" || name == setupDockerTool {
			continue
		}
		byName[name] = requirement
	}
	orderedTools := make([]string, 0, len(bootstrapTools))
	seenTools := make(map[string]struct{}, len(bootstrapTools))
	for _, raw := range bootstrapTools {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		if _, duplicate := seenTools[name]; duplicate {
			continue
		}
		seenTools[name] = struct{}{}
		orderedTools = append(orderedTools, name)
		if existing, ok := byName[name]; ok {
			existing.Required = true
			existing.Environments = EnvironmentNames()
			byName[name] = existing
			continue
		}
		byName[name] = hostreqspec.ResolvedRequirement{
			Name:         name,
			Kind:         hostreqspec.KindTool,
			Required:     true,
			Reasons:      []string{"Bootstrap source operations and subsequent source rebuilds"},
			When:         []string{"setup"},
			Environments: EnvironmentNames(),
			Provenance: []hostreqspec.Provenance{{
				Kind: "root", Name: "vrooli-bootstrap", Path: "internal/setup/setup.go", Source: "internal/setup/setup.go",
			}},
		}
	}
	ordered := make([]hostreqspec.ResolvedRequirement, 0, len(byName))
	for _, name := range orderedTools {
		ordered = append(ordered, byName[name])
		delete(byName, name)
	}
	if requirement, ok := byName["rasdaemon"]; ok {
		ordered = append(ordered, requirement)
		delete(byName, "rasdaemon")
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		ordered = append(ordered, byName[name])
	}
	resolution.Tools = ordered
	return resolution
}

// bootstrapOnlyRequirements retains only the host tools needed to replace a
// temporary cross-platform CLI with the host-native one. The bootstrap-only
// phase must not fail on unrelated setup requirements such as manual tools or
// resource-specific safeguards; those belong to the final setup invocation.
func bootstrapOnlyRequirements(resolution hostreq.Resolution) hostreq.Resolution {
	allowed := map[string]struct{}{}
	for _, profile := range Profiles() {
		for _, tool := range profile.BootstrapTools {
			if name := strings.ToLower(strings.TrimSpace(tool)); name != "" {
				allowed[name] = struct{}{}
			}
		}
	}
	tools := make([]hostreqspec.ResolvedRequirement, 0, len(allowed))
	for _, requirement := range resolution.Tools {
		if _, ok := allowed[strings.ToLower(strings.TrimSpace(requirement.Name))]; ok {
			requirement.Required = true
			tools = append(tools, requirement)
		}
	}
	return hostreq.Resolution{Tools: tools}
}

func addOnboardingApplyPrivilegeRequirement(resolution hostreq.Resolution, executable string) hostreq.Resolution {
	tools := make([]string, 0)
	for _, requirement := range resolution.Tools {
		if requirement.Privilege == hostreqspec.PrivilegeElevated {
			tools = append(tools, requirement.Name)
		}
	}
	safeguards := make([]string, 0)
	for _, requirement := range resolution.Safeguards {
		if requirement.Privilege == hostreqspec.PrivilegeElevated {
			safeguards = append(safeguards, requirement.Name)
		}
	}
	if len(tools) == 0 && len(safeguards) == 0 {
		return resolution
	}
	grant := hostreqspec.ResolvedRequirement{
		Name:       "onboarding_apply_privileges",
		Kind:       hostreqspec.KindSafeguard,
		Required:   true,
		Privilege:  hostreqspec.PrivilegeElevated,
		Platforms:  []string{string(hostreqspec.PlatformLinux), "macos"},
		Config:     onboardingapplyprivileges.ConfigForRequirements(executable, tools, safeguards),
		Reasons:    []string{"Allow onboarding apply to execute selected elevated host requirements without a second prompt"},
		Provenance: []hostreqspec.Provenance{{Kind: "root", Name: "vrooli-setup", Path: "internal/setup/setup.go", Source: "internal/setup/setup.go"}},
	}
	resolution.Safeguards = append([]hostreqspec.ResolvedRequirement{grant}, resolution.Safeguards...)
	return resolution
}

func ensureBootstrapHostTools(home string, opts hostreqkit.EnsureOptions, tools []string) error {
	host := vrooliruntime.Current()
	if err := ensureBootstrapPackageManager(host, home, opts, exec.LookPath, shell.Run); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(tools))
	for _, raw := range tools {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}
		if opts.OnOperation != nil {
			opts.OnOperation("Checking bootstrap tool " + name)
		}
		status, err := vrooliruntime.EnsureTool(name, opts)
		if err != nil {
			return fmt.Errorf("install bootstrap host tool %s: %w", name, err)
		}
		if !bootstrapToolSatisfied(status) {
			detail := strings.TrimSpace(strings.Join(status.Notes, "; "))
			if detail == "" {
				detail = string(status.ExecutionState)
			}
			return fmt.Errorf("bootstrap host tool %s is unavailable: %s", name, detail)
		}
		recoverHostToolPATH(home)
	}
	return nil
}

const homebrewInstallURL = "https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh"

// ensureBootstrapPackageManager is the Homebrew-specific bootstrap for macOS's
// only remaining chicken-and-egg:
// a fresh host has curl but no package manager capable of installing Go. Linux
// distributions already ship their package manager, and Windows needs no
// bootstrap because winget ships with supported Windows installations.
func ensureBootstrapPackageManager(
	host hostreqkit.Host,
	home string,
	opts hostreqkit.EnsureOptions,
	lookPath func(string) (string, error),
	run func(shell.Spec) error,
) error {
	if host.OS != string(hostreqspec.PlatformDarwin) || strings.TrimSpace(host.PackageManager) != "" {
		return nil
	}
	if _, err := lookPath("curl"); err != nil {
		return fmt.Errorf("bootstrap Homebrew: curl is required")
	}
	script, err := os.CreateTemp("", "vrooli-homebrew-install-*.sh")
	if err != nil {
		return fmt.Errorf("bootstrap Homebrew: create installer staging file: %w", err)
	}
	scriptPath := script.Name()
	if err := script.Close(); err != nil {
		_ = os.Remove(scriptPath)
		return fmt.Errorf("bootstrap Homebrew: close installer staging file: %w", err)
	}
	defer os.Remove(scriptPath)
	if err := run(shell.Spec{
		Name: "curl", Args: []string{"-fsSL", "--proto", "=https", "--tlsv1.2", "-o", scriptPath, homebrewInstallURL},
		Stdout: opts.Stdout, Stderr: opts.Stderr,
	}); err != nil {
		return fmt.Errorf("bootstrap Homebrew: download official installer: %w", err)
	}
	env := envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, envkit.Env{"NONINTERACTIVE=1", "HOME=" + home})
	if err := run(shell.Spec{
		Name: "/bin/bash", Args: []string{scriptPath}, Env: env,
		Stdout: opts.Stdout, Stderr: opts.Stderr, Stdin: os.Stdin,
	}); err != nil {
		return fmt.Errorf("bootstrap Homebrew: run official installer: %w", err)
	}
	recoverHostToolPATH(home)
	if _, err := lookPath("brew"); err != nil {
		return fmt.Errorf("bootstrap Homebrew: installer completed but brew is not available on PATH")
	}
	return nil
}

func bootstrapToolSatisfied(status hostreqkit.ItemStatus) bool {
	switch status.ExecutionState {
	case hostreqkit.ExecutionAlreadyPresent, hostreqkit.ExecutionInstalled:
		return true
	default:
		return false
	}
}

func recoverHostToolPATH(home string) {
	current := hostreqkit.RefreshProcessPath()
	_ = os.Setenv("PATH", hostreqkit.AugmentUserToolPath(home, current, os.Getenv("LOCALAPPDATA")))
}
