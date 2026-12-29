package nodebootstrap

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	nodestate "github.com/vrooli/platform-go/nodestate"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

// NodePlanVersion is the schema version of `vrooli node plan` JSON output.
const NodePlanVersion = "v1"

// NodePlan is the read-only, machine- and human-queryable description of what
// `vrooli node join` will attempt for the resolved configuration. It shares the
// engine's canonical ordered step registry and static skip policy, performs no
// commands, and never mutates local node state.
type NodePlan struct {
	Version         string       `json:"version"`
	NodeName        string       `json:"node_name,omitempty"`
	ControlPlaneURL string       `json:"control_plane_url"`
	StateDir        string       `json:"state_dir"`
	WorkDir         string       `json:"work_dir,omitempty"`
	CheckoutDir     string       `json:"checkout_dir,omitempty"`
	Platform        PlanPlatform `json:"platform"`
	Profile         *PlanProfile `json:"profile,omitempty"`
	Posture         PlanPosture  `json:"posture"`
	Source          PlanSource   `json:"source"`
	Pairing         PlanPairing  `json:"pairing"`
	Service         PlanService  `json:"service"`
	Steps           []PlanStep   `json:"steps"`
	Prerequisites   []string     `json:"prerequisites,omitempty"`
	Artifacts       []string     `json:"artifacts,omitempty"`
	Warnings        []string     `json:"warnings,omitempty"`
}

type PlanPlatform struct {
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	Target            string `json:"target"`
	Supported         bool   `json:"supported"`
	RequiresElevation bool   `json:"requires_elevation"`
}

type PlanProfile struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Aliases     []string `json:"aliases,omitempty"`
}

type PlanPosture struct {
	Allows                string   `json:"allows"`
	Onboarding            string   `json:"onboarding"`
	Environment           string   `json:"environment,omitempty"`
	Resources             string   `json:"resources,omitempty"`
	Scenarios             string   `json:"scenarios,omitempty"`
	BootstrapTools        []string `json:"bootstrap_tools,omitempty"`
	SkipGeneratedPackages bool     `json:"skip_generated_packages"`
	SkipScenarioCLIs      bool     `json:"skip_scenario_clis"`
	SkipResourceArtifacts bool     `json:"skip_resource_artifacts"`
}

type PlanSource struct {
	Release        string `json:"release,omitempty"`
	ManifestSHA256 string `json:"manifest_sha256,omitempty"`
	Mode           string `json:"mode"`
	Prebuilt       bool   `json:"prebuilt"`
	CheckoutDir    string `json:"checkout_dir,omitempty"`
	SourceDir      string `json:"source_dir,omitempty"`
	Revision       string `json:"revision,omitempty"`
	SourceDigest   string `json:"source_digest,omitempty"`
}

type PlanPairing struct {
	Mode        string `json:"mode"`
	NodeID      string `json:"node_id,omitempty"`
	PinPresent  bool   `json:"pin_present"`
	CodeFromEnv bool   `json:"code_from_env"`
}

type PlanService struct {
	Manager   string `json:"manager"`
	Name      string `json:"name"`
	User      string `json:"user,omitempty"`
	AutoStart bool   `json:"auto_start"`
	Detail    string `json:"detail,omitempty"`
}

type PlanStep struct {
	ID         string `json:"id"`
	Phase      string `json:"phase"`
	Detail     string `json:"detail"`
	Action     string `json:"action"`
	SkipReason string `json:"skip_reason,omitempty"`
}

// PlanOptions parses join options and returns the read-only plan. It uses the
// same validation and saved join-intent resolution as `vrooli node join`.
func PlanOptions(args []string, rt Runtime) (NodePlan, error) {
	rt = rt.withDefaults()
	opts, err := ParseOptions(args, parseEnvFor(rt))
	if err != nil {
		return NodePlan{}, err
	}
	return New(opts, rt).Plan()
}

// Plan builds the read-only plan for an engine's resolved options.
func (e *Engine) Plan() (NodePlan, error) {
	if err := e.resolveInstallation(context.Background()); err != nil {
		return NodePlan{}, err
	}
	if e.managed != nil {
		if err := e.checkManagedReservation(); err != nil {
			return NodePlan{}, err
		}
	}
	plan := NodePlan{
		Version:         NodePlanVersion,
		NodeName:        e.opts.NodeName,
		ControlPlaneURL: e.opts.ControlPlaneURL,
		StateDir:        e.stateDir,
		WorkDir:         e.opts.WorkDir,
		CheckoutDir:     e.opts.CheckoutDir,
		Platform: PlanPlatform{
			OS:                e.goos,
			Arch:              e.goarch,
			Target:            e.goos + "/" + e.goarch,
			Supported:         nodebundle.Supported(nodebundle.Target{OS: e.goos, Arch: e.goarch}),
			RequiresElevation: e.goos == platformWindows,
		},
		Posture: e.planPosture(),
		Source: PlanSource{
			Mode:         e.planSourceMode(),
			Prebuilt:     e.prebuilt,
			CheckoutDir:  e.opts.CheckoutDir,
			SourceDir:    e.opts.SourceDir,
			Revision:     e.opts.Revision,
			SourceDigest: e.opts.SourceDigest,
		},
		Pairing: PlanPairing{
			Mode:        e.pairingMode(),
			NodeID:      readTrim(nodestate.NodeIDPath(e.stateDir)),
			PinPresent:  fileNonEmpty(nodestate.ControlPlaneKeyPath(e.stateDir)),
			CodeFromEnv: strings.TrimSpace(e.rt.getenv("BRIDGE_PAIRING_CODE")) != "",
		},
		Service: PlanService{
			Manager:   e.planServiceManager(),
			Name:      nodestate.AgentServiceName,
			User:      e.opts.ServiceUser,
			AutoStart: true,
			Detail:    e.planAutoStartDetail(),
		},
	}
	if profile, err := projectsetup.ResolveProfile(e.opts.SetupProfile); err == nil && strings.TrimSpace(e.opts.SetupProfile) != "" {
		plan.Profile = &PlanProfile{
			Name:        profile.Name,
			Description: profile.Description,
		}
		for _, candidate := range projectsetup.Profiles() {
			if candidate.Name == profile.Name {
				plan.Profile.Aliases = append([]string(nil), candidate.Aliases...)
				break
			}
		}
		plan.Posture.BootstrapTools = append([]string(nil), profile.BootstrapTools...)
		plan.Posture.SkipGeneratedPackages = profile.SkipGeneratedPackages
		plan.Posture.SkipScenarioCLIs = profile.SkipScenarioCLIs
		plan.Posture.SkipResourceArtifacts = profile.SkipResourceArtifacts
	}
	if e.managed != nil {
		plan.Source.Release = e.managed.Version
		plan.Source.ManifestSHA256 = e.managed.Runtime.ManifestSHA256
		plan.Source.Revision = e.managed.Revision
		plan.Posture.BootstrapTools = nil
		plan.Profile.Description = "Look-only connection using the installed release. Pairing needs separate approval and installs the Bridge task for this account."
	}
	for _, item := range e.bootstrapSteps() {
		step := PlanStep{ID: item.ID, Phase: item.Phase, Detail: item.Detail, Action: "run"}
		if item.Skip != nil {
			if reason := strings.TrimSpace(item.Skip(e)); reason != "" {
				step.Action = "skip"
				step.SkipReason = reason
			}
		}
		plan.Steps = append(plan.Steps, step)
	}
	plan.Prerequisites = e.planPrerequisites()
	plan.Artifacts = e.planArtifacts()
	plan.Warnings = e.planWarnings(plan)
	return plan, nil
}

// allows is the level of this computer once the join is through.
func (e *Engine) allows() string {
	if e.opts.Limit != "" {
		return e.opts.Limit
	}
	level, _ := nodestate.AllowedLevel(e.stateDir)
	return level
}

func (e *Engine) planPosture() PlanPosture {
	posture := PlanPosture{
		Allows:      e.allows(),
		Onboarding:  setupcontract.OnboardingNone,
		Environment: e.opts.SetupEnvironment,
		Resources:   e.opts.joinResources(),
		Scenarios:   e.opts.SetupScenarios,
	}
	if e.opts.SetupProfile == "" {
		posture.BootstrapTools = setupcontract.FullToolFloor()
		return posture
	}
	profile, err := projectsetup.ResolveProfile(e.opts.SetupProfile)
	if err != nil {
		return posture
	}
	posture.Environment = firstNonEmpty(e.opts.SetupEnvironment, profile.Environment)
	posture.Resources = firstNonEmpty(posture.Resources, profile.Resources)
	posture.Scenarios = firstNonEmpty(e.opts.SetupScenarios, profile.Scenarios)
	posture.BootstrapTools = append([]string(nil), profile.BootstrapTools...)
	posture.SkipGeneratedPackages = profile.SkipGeneratedPackages
	posture.SkipScenarioCLIs = profile.SkipScenarioCLIs
	posture.SkipResourceArtifacts = profile.SkipResourceArtifacts
	return posture
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func (e *Engine) planSourceMode() string {
	if e.managed != nil {
		return "managed-runtime"
	}
	if e.opts.SourceDir != "" {
		if e.opts.Revision != "" {
			return "pinned-source"
		}
		if releaseSourceDigest(e.home, e.opts.SourceDir) != "" {
			return "release-source"
		}
		return "working-tree"
	}
	if e.opts.Revision != "" {
		return "pinned-checkout"
	}
	if e.opts.CheckoutExplicit {
		return "checkout"
	}
	return "clone"
}

func (e *Engine) planServiceManager() string {
	switch e.goos {
	case platformWindows:
		return "windows-task"
	case platformDarwin:
		return "launchd"
	case platformLinux:
		return "systemd"
	default:
		return "unknown"
	}
}

func (e *Engine) planAutoStartDetail() string {
	switch e.goos {
	case platformWindows:
		return "Task Scheduler S4U task with a boot trigger; runs as the user without a stored password"
	case platformDarwin:
		return "LaunchAgent/LaunchDaemon KeepAlive"
	case platformLinux:
		return "systemd user unit with linger enabled"
	default:
		return ""
	}
}

func (e *Engine) planPrerequisites() []string {
	items := []string{
		fmt.Sprintf("control plane reachable at %s (outbound access to its Bridge port)", e.opts.ControlPlaneURL),
	}
	if e.goos == platformWindows {
		items = append(items, "elevated Administrator PowerShell token (install\\bridge-node.ps1 requests one UAC prompt)")
	}
	switch e.pairingMode() {
	case pairingModeRequestApproval:
		items = append(items, "owner approval on the control plane after the node prints its request id and three confirmation words")
	case pairingModeRedeemCode:
		items = append(items, "BRIDGE_PAIRING_CODE supplied in the environment (single-use, never argv)")
	}
	switch e.planSourceMode() {
	case "clone", "pinned-checkout":
		items = append(items, "git on the node for source acquisition")
	}
	if !e.prebuilt {
		items = append(items, "Go build toolchain for node-side binaries (not installed by the minimal profile)")
	}
	if e.opts.SetupProfile == "" || e.opts.SetupProfile != projectsetup.ProfileMinimal {
		items = append(items, "vrooli setup bootstrap tools and selected host posture")
	}
	return items
}

func (e *Engine) planArtifacts() []string {
	vrooliName, bridgeName, agentName := e.bundlePaths()
	binDir := nodebundle.RuntimeBinDir(e.home)
	if e.managed != nil {
		binDir = e.managed.InstallDir
	}
	artifacts := []string{
		filepath.Join(binDir, vrooliName),
		filepath.Join(binDir, bridgeName),
		filepath.Join(binDir, agentName),
	}
	if e.opts.SourceDir != "" {
		artifacts = append(artifacts, e.opts.SourceDir)
	} else if e.opts.CheckoutDir != "" {
		artifacts = append(artifacts, e.opts.CheckoutDir)
	}
	artifacts = append(artifacts, e.stateDir)
	if path := BootstrapReportPath(e.stateDir); path != "" {
		artifacts = append(artifacts, path)
	}
	return compactStrings(artifacts)
}

func (e *Engine) planWarnings(plan NodePlan) []string {
	var warnings []string
	if !plan.Platform.Supported {
		warnings = append(warnings, fmt.Sprintf("unsupported target %s: node join will fail with exit code %d", plan.Platform.Target, ExitUnsupported))
	}
	if e.opts.SetupProfile == projectsetup.ProfileMinimal && !e.prebuilt {
		warnings = append(warnings, "minimal profile does not install Go; a source build needs a complete prebuilt node bundle (signed release or Bridge onboarding) or a development/production profile")
	}
	if plan.Pairing.Mode == pairingModeRedeemCode && plan.Pairing.PinPresent && plan.Pairing.NodeID != "" && e.opts.ReconcilePairing {
		warnings = append(warnings, "existing pairing will be re-paired because --reconcile-pairing is set")
	}
	return warnings
}

func compactStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// RenderNodePlan renders the human-readable plan query.
func RenderNodePlan(plan NodePlan) string {
	var b strings.Builder
	nodeName := plan.NodeName
	if nodeName == "" {
		nodeName = "unnamed"
	}
	fmt.Fprintf(&b, "Node: %s -> %s\n", nodeName, plan.ControlPlaneURL)
	support := "unsupported"
	if plan.Platform.Supported {
		support = "supported"
	}
	fmt.Fprintf(&b, "Platform: %s (%s)\n", plan.Platform.Target, support)
	if plan.Profile != nil {
		fmt.Fprintf(&b, "Setup profile: %s — %s\n", plan.Profile.Name, plan.Profile.Description)
	} else {
		fmt.Fprintln(&b, "Setup profile: host default (no --setup-profile named)")
	}
	fmt.Fprintf(&b, "Posture: first computer may=%s onboarding=%s", plan.Posture.Allows, plan.Posture.Onboarding)
	if plan.Posture.Resources != "" {
		fmt.Fprintf(&b, " resources=%s", plan.Posture.Resources)
	}
	if plan.Posture.Scenarios != "" {
		fmt.Fprintf(&b, " scenarios=%s", plan.Posture.Scenarios)
	}
	if plan.Posture.SkipGeneratedPackages {
		fmt.Fprint(&b, " generated-packages=skip")
	}
	if plan.Posture.SkipScenarioCLIs {
		fmt.Fprint(&b, " scenario-clis=skip")
	}
	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "Source: mode=%s prebuilt=%t", plan.Source.Mode, plan.Source.Prebuilt)
	if plan.Source.Release != "" {
		fmt.Fprintf(&b, " release=%s manifest=%s", plan.Source.Release, plan.Source.ManifestSHA256)
	}
	if plan.Source.SourceDir != "" {
		fmt.Fprintf(&b, " dir=%s", plan.Source.SourceDir)
	} else if plan.Source.CheckoutDir != "" {
		fmt.Fprintf(&b, " dir=%s", plan.Source.CheckoutDir)
	}
	if plan.Source.Revision != "" {
		fmt.Fprintf(&b, " revision=%s", plan.Source.Revision)
	}
	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "Pairing: mode=%s", plan.Pairing.Mode)
	if plan.Pairing.NodeID != "" {
		fmt.Fprintf(&b, " node_id=%s", plan.Pairing.NodeID)
	}
	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "Service: %s %s (%s)\n", plan.Service.Manager, plan.Service.Name, plan.Service.Detail)
	fmt.Fprintln(&b, "Steps:")
	for i, step := range plan.Steps {
		line := fmt.Sprintf("  %2d. [%s] %s: %s", i+1, step.Phase, step.ID, step.Detail)
		if step.Action == "skip" {
			line += " (skip: " + step.SkipReason + ")"
		}
		fmt.Fprintln(&b, line)
	}
	if len(plan.Prerequisites) > 0 {
		fmt.Fprintln(&b, "Prerequisites:")
		for _, item := range plan.Prerequisites {
			fmt.Fprintf(&b, "  - %s\n", item)
		}
	}
	if len(plan.Warnings) > 0 {
		fmt.Fprintln(&b, "Warnings:")
		for _, item := range plan.Warnings {
			fmt.Fprintf(&b, "  - %s\n", item)
		}
	}
	fmt.Fprintf(&b, "State dir: %s\n", plan.StateDir)
	return b.String()
}
