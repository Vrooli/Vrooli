package generation

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"scenario-to-desktop-api/shared/path"
	"scenario-to-desktop-api/shared/validation"

	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// ServiceJSONPortDef represents a port definition from service.json.
type ServiceJSONPortDef struct {
	EnvVar      string `json:"env_var"`
	Port        int    `json:"port"`
	Range       string `json:"range"`
	Description string `json:"description"`
}

// ServiceJSON represents the structure of .vrooli/service.json.
type ServiceJSON struct {
	Service struct {
		Name        string   `json:"name"`
		DisplayName string   `json:"displayName"`
		Description string   `json:"description"`
		Version     string   `json:"version"`
		Category    string   `json:"category"`
		Tags        []string `json:"tags"`
		License     string   `json:"license"`
		Maintainers []struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"maintainers"`
	} `json:"service"`
	// Ports is a map of port names to their definitions.
	// This supports dynamic port keys (api, ui, websocket, etc.)
	Ports        map[string]ServiceJSONPortDef `json:"ports"`
	Dependencies struct {
		Resources map[string]ResourceDependency `json:"resources"`
	} `json:"dependencies"`
}

// ResourceDependency describes a scenario's dependency on an external resource.
type ResourceDependency struct {
	Type        string `json:"type"`
	Enabled     bool   `json:"enabled"`
	Required    bool   `json:"required"`
	Description string `json:"description"`
}

// DeploymentResourceDependency extends ResourceDependency with platform support metadata.
// This is used when parsing the deployment.dependencies.resources section of service.json.
type DeploymentResourceDependency struct {
	ResourceType    string                         `json:"resource_type"`
	PlatformSupport map[string]PlatformTierSupport `json:"platform_support"`
	SwappableWith   []SwapOption                   `json:"swappable_with"`
	PackagingHints  []string                       `json:"packaging_hints"`
}

// PlatformTierSupport describes a resource's support status for a deployment tier.
type PlatformTierSupport struct {
	Supported    bool     `json:"supported"`
	FitnessScore float64  `json:"fitness_score"`
	Reason       string   `json:"reason"`
	Alternatives []string `json:"alternatives"`
	Notes        string   `json:"notes"`
}

// SwapOption describes an alternative resource that can replace the current one.
type SwapOption struct {
	ID           string `json:"id"`
	Relationship string `json:"relationship"`
	Notes        string `json:"notes"`
}

// DeploymentSection represents the deployment metadata in service.json.
type DeploymentSection struct {
	Dependencies struct {
		Resources map[string]DeploymentResourceDependency `json:"resources"`
	} `json:"dependencies"`
}

// FullServiceJSON extends ServiceJSON with deployment metadata for platform support.
type FullServiceJSON struct {
	ServiceJSON
	Deployment DeploymentSection `json:"deployment"`
}

// UIPackageJSON represents relevant fields from ui/package.json.
type UIPackageJSON struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Author      string `json:"author"`
	License     string `json:"license"`
}

// DefaultAnalyzer is the default implementation of ScenarioAnalyzer.
type DefaultAnalyzer struct {
	vrooliRoot string
}

// NewAnalyzer creates a new scenario analyzer.
// If vrooliRoot is empty, attempts to detect it using the canonical DetectVrooliRoot function.
func NewAnalyzer(vrooliRoot string) *DefaultAnalyzer {
	if vrooliRoot == "" {
		// Use canonical VROOLI_ROOT detection from shared/path package
		vrooliRoot = path.DetectVrooliRoot()
	}
	return &DefaultAnalyzer{
		vrooliRoot: vrooliRoot,
	}
}

// AnalyzeScenario analyzes a scenario and extracts all relevant metadata.
func (a *DefaultAnalyzer) AnalyzeScenario(scenarioName string) (*ScenarioMetadata, error) {
	if !validation.IsSafeScenarioName(scenarioName) || !filepath.IsLocal(scenarioName) {
		return nil, fmt.Errorf("invalid scenario name %q", scenarioName)
	}
	scenarioPath := filepath.Join(a.vrooliRoot, "scenarios", scenarioName)

	if _, err := os.Stat(scenarioPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("scenario '%s' not found at %s", scenarioName, scenarioPath)
	}

	metadata := &ScenarioMetadata{
		Name:         scenarioName,
		ScenarioPath: scenarioPath,
	}

	_ = a.readServiceJSON(metadata)
	_ = a.readUIPackageJSON(metadata)
	a.applyLicenseProvenance(metadata)
	a.checkUIBuild(metadata)
	a.setDefaults(metadata)

	return metadata, nil
}

// applyLicenseProvenance records the explicit owner declarations and the
// exact scenario-local notice without assuming a default license.
func (a *DefaultAnalyzer) applyLicenseProvenance(metadata *ScenarioMetadata) {
	declarations := make([]LicenseDeclaration, 0, 2)
	if metadata.serviceLicense != "" {
		declarations = append(declarations, LicenseDeclaration{Source: ".vrooli/service.json#service.license", Value: metadata.serviceLicense})
	}
	if metadata.uiPackageLicense != "" {
		declarations = append(declarations, LicenseDeclaration{Source: "ui/package.json#license", Value: metadata.uiPackageLicense})
	}
	provenance, _ := resolveLicenseProvenance(metadata, declarations)
	metadata.LicenseProvenance = provenance
	declared, distinct := uniqueLicenseDeclarations(declarations)
	if len(distinct) > 1 || declared == "" {
		metadata.License = ""
	} else {
		metadata.License = declared
	}
}

// ValidateScenarioForDesktop checks if a scenario is ready for desktop generation.
func (a *DefaultAnalyzer) ValidateScenarioForDesktop(scenarioName string) error {
	metadata, err := a.AnalyzeScenario(scenarioName)
	if err != nil {
		return err
	}

	if !metadata.HasUI {
		return fmt.Errorf("scenario '%s' does not have a built UI - build the UI first with: cd scenarios/%s/ui && pnpm run build",
			scenarioName, scenarioName)
	}

	return nil
}

// BundleabilityResult contains the result of checking if a scenario can be bundled.
type BundleabilityResult struct {
	Bundleable           bool
	UnbundleableReason   string
	RequiredResources    []string
	UnbundleableResource string
	Alternatives         []string      // Available swap alternatives for the unbundleable resource
	Warnings             []SwapWarning // Warnings about resources that require swaps
	Decisions            []ResourceDeploymentDecision
}

// ResourceDeploymentDecision is the operator-facing result of resolving one
// required resource against a requested desktop target.
type ResourceDeploymentDecision struct {
	Resource    string   `json:"resource"`
	Platform    string   `json:"platform"`
	Status      string   `json:"status"` // ready, warning, error
	Support     string   `json:"support"`
	Mode        string   `json:"mode"`
	Requires    []string `json:"requires,omitempty"`
	Limitations []string `json:"limitations,omitempty"`
	Evidence    []string `json:"evidence,omitempty"`
	Reason      string   `json:"reason,omitempty"`
}

// SwapWarning indicates a resource requires a swap for desktop bundling.
type SwapWarning struct {
	Resource     string   // The resource that requires a swap
	Alternatives []string // Available alternatives (e.g., ["sqlite"] for postgres)
	Message      string   // Human-readable warning message
}

// CheckBundleability checks if a scenario can be packaged in bundled mode.
// Returns a BundleabilityResult indicating whether bundled mode is possible
// and which resources prevent it if not.
//
// This method uses a data-driven approach:
//  1. Primary: Check scenario's deployment.dependencies.resources.<name>.platform_support.tier-2-desktop
//  2. Reject resources without declared platform support rather than relying on
//     a scenario-agnostic fallback list.
//
// If a resource is not supported but has alternatives/swaps declared, the method
// returns a warning but allows the build to proceed.
func (a *DefaultAnalyzer) CheckBundleability(scenarioName string) (*BundleabilityResult, error) {
	return a.CheckBundleabilityForPlatforms(scenarioName, []string{runtime.GOOS}, runtime.GOARCH)
}

// CheckBundleabilityForPlatforms resolves every required resource from its own
// resource.json deployment profile. A conditional/degraded route remains
// packageable but is surfaced as a warning; an unsupported or absent route
// rejects the bundle before runtime execution.
func (a *DefaultAnalyzer) CheckBundleabilityForPlatforms(scenarioName string, platforms []string, arch string) (*BundleabilityResult, error) {
	metadata, err := a.AnalyzeScenario(scenarioName)
	if err != nil {
		return nil, err
	}

	result := &BundleabilityResult{
		Bundleable:        true,
		RequiredResources: metadata.RequiredResources,
		Warnings:          []SwapWarning{},
		Decisions:         []ResourceDeploymentDecision{},
	}

	// Scenario metadata remains the authority for whether a fallback is allowed;
	// resource metadata is the authority for whether the normal route exists.
	fullServiceJSON, err := a.readFullServiceJSON(metadata.ScenarioPath)
	if err != nil {
		return nil, err
	}

	for _, resourceName := range metadata.RequiredResources {
		manifestPath := filepath.Join(a.vrooliRoot, "resources", resourceName, "resource.json")
		resourceManifest, loadErr := loadResourceDeployment(manifestPath)
		if loadErr != nil {
			return nil, fmt.Errorf("load deployment contract for resource %q: %w", resourceName, loadErr)
		}
		for _, platform := range platforms {
			resolvedPlatform, resolveErr := resourcedeployment.ParsePlatform(platform)
			if resolveErr != nil {
				effectiveArch := arch
				if effectiveArch == "" {
					effectiveArch = runtime.GOARCH
				}
				resolvedPlatform, resolveErr = resourcedeployment.CanonicalPlatform(platform, effectiveArch)
			}
			if resolveErr != nil {
				return nil, resolveErr
			}
			target, found := resourceManifest.ResolveTarget("desktop", resolvedPlatform)
			if !found {
				return a.rejectOrFallback(result, fullServiceJSON, resourceName, resolvedPlatform.String(), "no desktop deployment profile covers this OS/architecture")
			}
			decision := ResourceDeploymentDecision{Resource: resourceName, Platform: resolvedPlatform.String(), Support: target.Support, Mode: target.Mode, Requires: target.Requires, Limitations: target.Limitations, Evidence: target.Evidence, Reason: target.Reason}
			switch target.Support {
			case "supported":
				decision.Status = "ready"
			case "conditional", "degraded":
				decision.Status = "warning"
				result.Warnings = append(result.Warnings, SwapWarning{Resource: resourceName, Message: deploymentWarning(resourceName, resolvedPlatform.String(), target)})
			case "unsupported":
				decision.Status = "error"
				result.Decisions = append(result.Decisions, decision)
				return a.rejectOrFallback(result, fullServiceJSON, resourceName, resolvedPlatform.String(), target.Reason)
			default:
				return nil, fmt.Errorf("resource %q returned invalid deployment support %q", resourceName, target.Support)
			}
			result.Decisions = append(result.Decisions, decision)
		}
	}

	return result, nil
}

func deploymentWarning(resource, platform string, target resourcedeployment.Target) string {
	parts := []string{fmt.Sprintf("%s on %s uses %s (%s)", resource, platform, target.Mode, target.Support)}
	if len(target.Requires) > 0 {
		parts = append(parts, "requires "+strings.Join(target.Requires, ", "))
	}
	if len(target.Limitations) > 0 {
		parts = append(parts, strings.Join(target.Limitations, " "))
	}
	return strings.Join(parts, "; ")
}

func loadResourceDeployment(manifestPath string) (resourcedeployment.Deployment, error) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return resourcedeployment.Deployment{}, err
	}
	var resource struct {
		Deployment resourcedeployment.Deployment `json:"deployment"`
	}
	if err := json.Unmarshal(data, &resource); err != nil {
		return resourcedeployment.Deployment{}, err
	}
	return resource.Deployment, nil
}

func (a *DefaultAnalyzer) rejectOrFallback(result *BundleabilityResult, service *FullServiceJSON, resource, platform, reason string) (*BundleabilityResult, error) {
	dep, declared := service.Deployment.Dependencies.Resources[resource]
	var alternatives []string
	if declared {
		if support, ok := dep.PlatformSupport["tier-2-desktop"]; ok {
			alternatives = a.getAlternatives(dep, support)
		}
	}
	if len(alternatives) > 0 {
		result.Warnings = append(result.Warnings, SwapWarning{Resource: resource, Alternatives: alternatives, Message: fmt.Sprintf("%s on %s has no valid bundled route: %s. Scenario permits fallback to %s.", resource, platform, reason, strings.Join(alternatives, " or "))})
		return result, nil
	}
	result.Bundleable = false
	result.UnbundleableResource = resource
	result.UnbundleableReason = reason
	if strings.TrimSpace(reason) == "" {
		result.UnbundleableReason = fmt.Sprintf("resource %q has no valid desktop deployment route for %s", resource, platform)
	}
	return result, nil
}

// getAlternatives extracts alternative resources from deployment metadata.
func (a *DefaultAnalyzer) getAlternatives(dep DeploymentResourceDependency, tierSupport PlatformTierSupport) []string {
	alternatives := make([]string, 0)

	// First check tier-specific alternatives
	alternatives = append(alternatives, tierSupport.Alternatives...)

	// Then check swappable_with from the resource itself
	for _, swap := range dep.SwappableWith {
		// Avoid duplicates
		found := false
		for _, alt := range alternatives {
			if alt == swap.ID {
				found = true
				break
			}
		}
		if !found {
			alternatives = append(alternatives, swap.ID)
		}
	}

	return alternatives
}

// readFullServiceJSON reads and parses .vrooli/service.json with deployment metadata.
func (a *DefaultAnalyzer) readFullServiceJSON(scenarioPath string) (*FullServiceJSON, error) {
	servicePath := filepath.Join(scenarioPath, ".vrooli", "service.json")

	data, err := os.ReadFile(servicePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read service.json: %w", err)
	}

	var fullServiceJSON FullServiceJSON
	if err := json.Unmarshal(data, &fullServiceJSON); err != nil {
		return nil, fmt.Errorf("failed to parse service.json: %w", err)
	}

	return &fullServiceJSON, nil
}

// CreateDesktopConfigFromMetadata generates a DesktopConfig from analyzed metadata.
func (a *DefaultAnalyzer) CreateDesktopConfigFromMetadata(metadata *ScenarioMetadata, templateType string) (*DesktopConfig, error) {
	if !metadata.HasUI {
		return nil, fmt.Errorf("scenario '%s' does not have a built UI at %s/ui/dist - run 'cd %s/ui && pnpm run build' first",
			metadata.Name, metadata.ScenarioPath, metadata.ScenarioPath)
	}

	serverType := "static"
	apiEndpoint := "http://localhost:3000"
	serverPath := metadata.UIDistPath
	externalServerURL := ""
	externalAPIURL := ""

	// Extract UI and API ports from the Ports map
	uiPort := 3000
	apiPort := 4000
	if portCfg, ok := metadata.Ports["ui"]; ok && portCfg.Port > 0 {
		uiPort = portCfg.Port
	}
	if portCfg, ok := metadata.Ports["api"]; ok && portCfg.Port > 0 {
		apiPort = portCfg.Port
	}

	// Check if scenario has an API
	apiPath := filepath.Join(metadata.ScenarioPath, "api")
	if info, err := os.Stat(apiPath); err == nil && info.IsDir() {
		serverType = "external"
		externalServerURL = fmt.Sprintf("http://localhost:%d", uiPort)
		externalAPIURL = fmt.Sprintf("http://localhost:%d", apiPort)
		serverPath = externalServerURL
		apiEndpoint = externalAPIURL
	}

	// Bind the scenario's own installation notice to explicit declarations.
	// An SPDX identifier alone is insufficient to reconstruct its terms.
	declarations := licenseDeclarationsForMetadata(metadata)
	provenance, license := resolveLicenseProvenance(metadata, declarations)
	if prior := metadata.LicenseProvenance; prior != nil && prior.noticeSHA256() != provenance.noticeSHA256() {
		provenance.Status = LicenseProvenanceInvalid
		provenance.Reason = "scenario LICENSE bytes changed after analysis"
	}
	declared, distinct := uniqueLicenseDeclarations(declarations)
	effectiveLicense := declared
	if len(distinct) > 1 {
		effectiveLicense = ""
	}
	licenseText := ""
	if provenance.Matched() {
		licenseText = string(license)
	}
	config := &DesktopConfig{
		AppName:           metadata.Name,
		AppDisplayName:    metadata.DisplayName,
		AppDescription:    metadata.Description,
		Version:           metadata.Version,
		Author:            metadata.Author,
		License:           effectiveLicense,
		LicenseText:       licenseText,
		LicenseProvenance: provenance,
		AppID:             metadata.AppID,

		ServerType:        serverType,
		ServerPort:        uiPort,
		ServerPath:        serverPath,
		APIEndpoint:       apiEndpoint,
		ScenarioPath:      metadata.UIDistPath,
		ScenarioName:      metadata.Name,
		AutoManageVrooli:  false,
		VrooliBinaryPath:  "",
		DeploymentMode:    "external-server",
		ProxyURL:          externalServerURL,
		ExternalServerURL: externalServerURL,
		ExternalAPIURL:    externalAPIURL,

		Framework:    "electron",
		TemplateType: templateType,

		Features: map[string]interface{}{
			"splash":         true,
			"autoUpdater":    true,
			"devTools":       true,
			"singleInstance": true,
			"systemTray":     templateType == "advanced" || templateType == "multi_window",
		},

		Window: map[string]interface{}{
			"width":      1200,
			"height":     800,
			"background": "#17162f",
		},

		Platforms: []string{"win", "mac", "linux"},

		OutputPath: "",

		Styling: map[string]interface{}{
			"splashBackgroundStart": "#17162f",
			"splashBackgroundEnd":   "#242043",
			"splashTextColor":       "#f8f6ff",
			"splashAccentColor":     "#ffcf70",
		},

		// Copy ports configuration for template generation
		Ports: metadata.Ports,
	}

	return config, nil
}

// readServiceJSON reads and parses .vrooli/service.json.
func (a *DefaultAnalyzer) readServiceJSON(metadata *ScenarioMetadata) error {
	servicePath := filepath.Join(metadata.ScenarioPath, ".vrooli", "service.json")
	metadata.ServiceJSONPath = servicePath

	data, err := readScenarioRegularFile(metadata.ScenarioPath, filepath.Join(".vrooli", "service.json"), 4<<20)
	if err != nil {
		return fmt.Errorf("failed to read service.json: %w", err)
	}

	var serviceJSON ServiceJSON
	if err := json.Unmarshal(data, &serviceJSON); err != nil {
		return fmt.Errorf("failed to parse service.json: %w", err)
	}

	applyServiceFields(metadata, &serviceJSON)
	metadata.serviceLicense = serviceJSON.Service.License
	metadata.Ports = extractPorts(serviceJSON.Ports)
	metadata.RequiredResources = extractRequiredResources(serviceJSON.Dependencies.Resources)
	return nil
}

// applyServiceFields copies non-empty service fields from the ServiceJSON into metadata.
func applyServiceFields(metadata *ScenarioMetadata, sj *ServiceJSON) {
	svc := &sj.Service
	if svc.DisplayName != "" {
		metadata.DisplayName = svc.DisplayName
	}
	if svc.Description != "" {
		metadata.Description = svc.Description
	}
	if svc.Version != "" {
		metadata.Version = svc.Version
	}
	if svc.Category != "" {
		metadata.Category = svc.Category
	}
	if len(svc.Tags) > 0 {
		metadata.Tags = svc.Tags
	}
	if svc.License != "" {
		metadata.License = svc.License
	}
	if len(svc.Maintainers) > 0 {
		metadata.Author = svc.Maintainers[0].Name
	}
}

// extractPorts builds the port configuration map from service.json port definitions.
// DOC: docs/internal/SEAMS.md#port-environment-seam-feb-2026
func extractPorts(portDefs map[string]ServiceJSONPortDef) map[string]PortConfig {
	ports := make(map[string]PortConfig)
	for portKey, portDef := range portDefs {
		if portDef.EnvVar == "" {
			continue
		}
		ports[portKey] = PortConfig{
			EnvVar:      portDef.EnvVar,
			Port:        resolvePort(portDef),
			Description: portDef.Description,
		}
	}
	return ports
}

// resolvePort returns the explicit port, or the first port from the range if not set.
func resolvePort(portDef ServiceJSONPortDef) int {
	if portDef.Port != 0 {
		return portDef.Port
	}
	if portDef.Range == "" {
		return 0
	}
	parts := strings.Split(portDef.Range, "-")
	if len(parts) >= 1 {
		var rangePort int
		if _, err := fmt.Sscanf(parts[0], "%d", &rangePort); err == nil {
			return rangePort
		}
	}
	return 0
}

// extractRequiredResources returns the names of resources that are both required and enabled.
func extractRequiredResources(resources map[string]ResourceDependency) []string {
	var required []string
	for name, dep := range resources {
		if dep.Required && dep.Enabled {
			required = append(required, name)
		}
	}
	sort.Strings(required)
	return required
}

// readUIPackageJSON reads and parses ui/package.json.
func (a *DefaultAnalyzer) readUIPackageJSON(metadata *ScenarioMetadata) error {
	packagePath := filepath.Join(metadata.ScenarioPath, "ui", "package.json")
	metadata.PackageJSONPath = packagePath

	data, err := readScenarioRegularFile(metadata.ScenarioPath, filepath.Join("ui", "package.json"), 4<<20)
	if err != nil {
		return fmt.Errorf("failed to read ui/package.json: %w", err)
	}

	var pkgJSON UIPackageJSON
	if err := json.Unmarshal(data, &pkgJSON); err != nil {
		return fmt.Errorf("failed to parse ui/package.json: %w", err)
	}

	if pkgJSON.Description != "" && metadata.Description == "" {
		metadata.Description = pkgJSON.Description
	}
	if pkgJSON.Version != "" && metadata.Version == "" {
		metadata.Version = pkgJSON.Version
	}
	if pkgJSON.Author != "" && metadata.Author == "" {
		metadata.Author = pkgJSON.Author
	}
	metadata.uiPackageLicense = pkgJSON.License
	if pkgJSON.License != "" && metadata.serviceLicense == "" {
		metadata.License = pkgJSON.License
	}

	return nil
}

// checkUIBuild checks if the UI has been built.
func (a *DefaultAnalyzer) checkUIBuild(metadata *ScenarioMetadata) {
	uiDistPath := filepath.Join(metadata.ScenarioPath, "ui", "dist")

	if info, err := os.Stat(uiDistPath); err == nil && info.IsDir() {
		indexPath := filepath.Join(uiDistPath, "index.html")
		if _, err := os.Stat(indexPath); err == nil {
			metadata.HasUI = true
			metadata.UIDistPath = uiDistPath
		}
	}
}

// setDefaults sets smart defaults for missing fields.
func (a *DefaultAnalyzer) setDefaults(metadata *ScenarioMetadata) {
	if metadata.DisplayName == "" {
		metadata.DisplayName = FormatDisplayName(metadata.Name)
	}
	if metadata.Description == "" {
		metadata.Description = fmt.Sprintf("%s desktop application", metadata.DisplayName)
	}
	if metadata.Version == "" {
		metadata.Version = "1.0.0"
	}
	if metadata.Author == "" {
		metadata.Author = "Vrooli Team"
	}
	if metadata.AppID == "" {
		metadata.AppID = fmt.Sprintf("com.vrooli.%s", metadata.Name)
	}
	// Initialize Ports map if nil
	if metadata.Ports == nil {
		metadata.Ports = make(map[string]PortConfig)
	}
	// Set default API port if not defined
	if _, ok := metadata.Ports["api"]; !ok {
		metadata.Ports["api"] = PortConfig{
			EnvVar:      "API_PORT",
			Port:        3000,
			Description: "API port",
		}
	}
	// Set default UI port if not defined
	if _, ok := metadata.Ports["ui"]; !ok {
		metadata.Ports["ui"] = PortConfig{
			EnvVar:      "UI_PORT",
			Port:        5173,
			Description: "UI port",
		}
	}
}

// FormatDisplayName converts kebab-case to Title Case.
func FormatDisplayName(name string) string {
	parts := strings.Split(name, "-")
	for i, part := range parts {
		if len(part) > 0 {
			switch strings.ToLower(part) {
			case "qr", "api", "ui", "cli", "ai", "ml", "nlp":
				parts[i] = strings.ToUpper(part)
			case "prd":
				parts[i] = "PRD"
			default:
				parts[i] = strings.ToUpper(part[:1]) + part[1:]
			}
		}
	}
	return strings.Join(parts, " ")
}
