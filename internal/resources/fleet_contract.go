package resources

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

const (
	fleetContractUnsupported       = "unsupported"
	fleetContractWindows           = string(hostreqspec.PlatformWindows)
	fleetContractExternalCLIDriver = "external-cli"
)

const fleetContractDir = "dir"

// externalAcquisitionGOOSDarwin is the GOOS spelling required by binary
// acquisition targets. It is intentionally distinct from the normalized
// host-platform spelling "macos" used by manifests.
const externalAcquisitionGOOSDarwin = string(hostreqspec.PlatformDarwin)

var digestPattern = regexp.MustCompile(`@sha256:[0-9a-fA-F]{64}$`)

// CheckFleetContract verifies the repository-wide resource migration boundary.
// It is intentionally independent of runtime state so CI cannot regress to a
// shell-backed resource between live scenario runs.
func CheckFleetContract(root string) error {
	resourceRoot := filepath.Join(root, "resources")
	entries, err := os.ReadDir(resourceRoot)
	if err != nil {
		return fmt.Errorf("read resources: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		manifestPath := filepath.Join(resourceRoot, name, "resource.json")
		if _, statErr := os.Stat(manifestPath); os.IsNotExist(statErr) {
			// Active resource discovery is manifest-backed. Resource-local
			// prototypes may live beside published resources without becoming
			// fleet-contract subjects before they have an honest manifest.
			continue
		} else if statErr != nil {
			return fmt.Errorf("inspect resource %s manifest: %w", name, statErr)
		}
		names = append(names, name)
	}
	// The shell policy runs across the whole fleet before any per-resource
	// check so one run reports every violating file. Reporting only the first
	// hides the rest behind it, which is how the second violation in this
	// repository stayed invisible.
	if err := checkResourceShellPolicy(resourceRoot, names); err != nil {
		return err
	}
	for _, name := range names {
		manifestPath := filepath.Join(resourceRoot, name, "resource.json")
		manifest, err := manifestpkg.Load(manifestPath)
		if err != nil {
			return fmt.Errorf("load resource %s: %w", name, err)
		}
		taskScoped := manifest.ManagedService != nil && manifest.ManagedService.TaskScopedContainer
		if err := checkHealthKinds(name, manifest.HealthChecks, taskScoped); err != nil {
			return err
		}
		if err := checkManifestImage(manifestPath, manifest.Runtime.Image); err != nil {
			return err
		}
		if err := checkManifestCommands(name, manifest.Install.Command, manifest.Install.Platforms); err != nil {
			return err
		}
		if err := checkExternalCLIAcquisition(name, manifest); err != nil {
			return err
		}
		if err := checkManagedArtifact(name, manifest); err != nil {
			return err
		}
		if err := checkLegacyAcceleratorSurfaces(name, manifestPath); err != nil {
			return err
		}
		if err := checkCapabilityContract(root, name); err != nil {
			return err
		}
		if err := checkPlatformProfileClaims(name, manifest); err != nil {
			return err
		}
	}
	if err := checkPlatformClaims(resourceRoot, names); err != nil {
		return err
	}
	if err := checkResourceImages(resourceRoot); err != nil {
		return err
	}
	return nil
}

func checkExternalCLIAcquisition(name string, manifest manifestpkg.ResourceManifest) error {
	if manifest.Driver != fleetContractExternalCLIDriver {
		return nil
	}
	hasDirect := false
	for _, command := range manifest.Install.Platforms {
		for _, part := range command {
			if part == "install-direct" {
				hasDirect = true
			}
		}
	}
	// Legacy host tools (k6, kopia, and android-sdk) have their own mature
	// installers and are outside this coding-agent migration boundary. New
	// external-cli resources, and the five capability-probe agents, must use
	// the manifest contract.
	legacy := map[string]bool{"k6": true, "kopia": true, "android-sdk": true}
	if hasDirect && manifest.Acquisition == nil && !legacy[manifest.Name] {
		return fmt.Errorf("external-cli resource %s uses install-direct without an acquisition contract", name)
	}
	return nil
}

// checkPlatformProfileClaims keeps the OS-level claim and the richer desktop
// profile in agreement. The profile is the artifact-level evidence: an OS
// marked unsupported there cannot be promoted to a supported or build-verified
// fleet claim, and an unsupported fleet claim cannot hide a usable profile.
func checkPlatformProfileClaims(name string, manifest manifestpkg.ResourceManifest) error {
	violations := make([]string, 0)
	for _, osName := range []string{string(hostreqspec.PlatformLinux), string(hostreqspec.PlatformMacOS), string(hostreqspec.PlatformWindows)} {
		claim := strings.ToLower(strings.TrimSpace(platformClaim(manifest.Platforms, osName)))
		target, found := manifest.Deployment.Target("desktop", osName, "")
		if !found || claim == "" {
			continue
		}
		if target.Support != fleetContractUnsupported && claim == fleetContractUnsupported {
			violations = append(violations, fmt.Sprintf("%s declares %s unsupported but its desktop profile is %s", name, osName, target.Support))
		}
		if target.Support != fleetContractUnsupported && len(target.Architectures) == 0 {
			violations = append(violations, fmt.Sprintf("%s declares %s %q but its desktop profile has no architectures", name, osName, claim))
		}
		if target.Support == fleetContractUnsupported && len(target.Limitations) == 0 && len(target.Evidence) == 0 {
			violations = append(violations, fmt.Sprintf("%s declares %s unsupported without limitations or evidence", name, osName))
		}
	}
	if len(violations) > 0 {
		return fmt.Errorf("resource platform/profile contradictions: %s", strings.Join(violations, "; "))
	}
	return nil
}

// checkPlatformClaims holds every resource's platforms map against its declared
// acquisition, in both directions: a resource may not claim a platform it has
// no route to, and may not deny a platform it demonstrably serves.
//
// This is the rule that keeps the fix done. Postgres and Redis drifted into
// claiming one thing in the manifest and another in the platform documentation
// precisely because nothing compared a claim against its evidence. Like the
// shell policy, it collects every violation so one run shows the whole picture.
func checkPlatformClaims(resourceRoot string, names []string) error {
	violations := make([]string, 0)
	for _, name := range names {
		manifest, err := manifestpkg.Load(filepath.Join(resourceRoot, name, "resource.json"))
		if err != nil {
			return fmt.Errorf("load resource %s: %w", name, err)
		}
		service := manifest.ManagedService
		if service == nil || service.Acquisition == nil {
			// Without a declared acquisition there is no evidence to compare a
			// claim against; other checks own that case.
			continue
		}
		for _, osName := range []string{string(hostreqspec.PlatformLinux), string(hostreqspec.PlatformMacOS), string(hostreqspec.PlatformWindows)} {
			claim := strings.ToLower(strings.TrimSpace(platformClaim(manifest.Platforms, osName)))
			if claim == "" {
				continue
			}
			reachable := acquisitionReaches(service.Acquisition, osName)
			switch {
			case claim != fleetContractUnsupported && !reachable:
				violations = append(violations, fmt.Sprintf(
					"%s declares %s %q but no acquisition target serves that platform", name, osName, claim))
			case claim == fleetContractUnsupported && reachable:
				violations = append(violations, fmt.Sprintf(
					"%s declares %s unsupported but an acquisition target serves that platform", name, osName))
			}
		}
	}
	if len(violations) == 0 {
		return nil
	}
	slices.Sort(violations)
	return fmt.Errorf("resource platform claims are unsupported by acquisition: %s", strings.Join(violations, "; "))
}

// acquisitionReaches reports whether the acquisition declares any usable target
// for the operating system.
//
// This reads the declaration rather than resolving against this host's facts,
// because the question is whether a route exists at all, not whether the
// machine running the check happens to satisfy it. Reranker is the case that
// makes the difference: its usable Linux target is gated on
// gpu.cuda_compute >= 8.9, so a bare os/arch resolution finds only the
// explicitly unsupported CPU fallback and would report a real route as missing.
func acquisitionReaches(acquisition *binaryfetch.Acquisition, osName string) bool {
	factsOS := osName
	if hostreqspec.PlatformFromGOOS(factsOS) == hostreqspec.PlatformMacOS {
		factsOS = externalAcquisitionGOOSDarwin
	}
	for _, target := range acquisition.Targets {
		if strings.TrimSpace(target.Unsupported) != "" {
			continue
		}
		declared := strings.ToLower(strings.TrimSpace(target.When["os"]))
		if declared == "" || declared == factsOS || declared == osName {
			return true
		}
	}
	return false
}

func platformClaim(platforms manifestpkg.ResourcePlatforms, osName string) string {
	switch osName {
	case string(hostreqspec.PlatformLinux):
		return platforms.Linux
	case string(hostreqspec.PlatformMacOS):
		return platforms.MacOS
	case fleetContractWindows:
		return platforms.Windows
	}
	return ""
}

func checkHealthKinds(name string, checks []manifestpkg.ResourceHealthCheck, taskScoped bool) error {
	if len(checks) == 0 {
		if taskScoped {
			// A task-scoped runtime owns its own health surface; the manifest
			// contract requires generic checks to be omitted for exactly this
			// case. Demanding one here would make the two contracts unsatisfiable.
			return nil
		}
		return fmt.Errorf("%s declares no health checks", name)
	}
	for index, check := range checks {
		if check.Kind != "readiness" && check.Kind != "liveness" {
			return fmt.Errorf("%s health_checks[%d] has invalid kind %q", name, index, check.Kind)
		}
	}
	return nil
}

//nolint:gocyclo // managed-artifact checks cover the contract state matrix without hiding diagnostics.
func checkManagedArtifact(name string, manifest manifestpkg.ResourceManifest) error {
	service := manifest.ManagedService
	if service == nil {
		return nil
	}
	for _, osName := range []string{string(hostreqspec.PlatformLinux), string(hostreqspec.PlatformMacOS), string(hostreqspec.PlatformWindows)} {
		target, found := manifest.Deployment.Target("desktop", osName, "")
		if !found {
			return fmt.Errorf("resource %s deployment profile does not declare %s", name, osName)
		}
		if target.Support == fleetContractUnsupported {
			if strings.TrimSpace(target.Reason) == "" {
				return fmt.Errorf("resource %s unsupported %s target has no reason", name, osName)
			}
			continue
		}
		if manifest.Bundling == "host-required" && strings.HasPrefix(target.Mode, "bundled-") {
			return fmt.Errorf("resource %s claims host-required bundling but desktop mode %s ships an artifact", name, target.Mode)
		}
		if service.Acquisition == nil {
			return fmt.Errorf("resource %s managed artifact has no acquisition contract for claimed %s", name, osName)
		}
		// Managed-service artifacts may be composed on the host from a
		// hardware-predicated target and still be bundled after acquisition.
		// Other vendorable surfaces must remain build-time deterministic.
		if manifest.Bundling == "vendorable" && manifest.Driver != accelBridgeManagedService {
			for index, candidate := range service.Acquisition.Targets {
				if !binaryfetch.UsesOnlyBuildTimeFacts(candidate) {
					return fmt.Errorf("resource %s vendorable acquisition target %d for %s uses runtime facts", name, index, osName)
				}
			}
		}
		for _, arch := range target.Architectures {
			platform, err := resourcedeployment.ParsePlatform(osName + "-" + arch)
			if err != nil {
				return err
			}
			factsOS := platform.OS
			if hostreqspec.PlatformFromGOOS(factsOS) == hostreqspec.PlatformMacOS {
				factsOS = externalAcquisitionGOOSDarwin
			}
			facts := binaryfetch.Facts{"os": factsOS, "arch": arch}
			acquired, err := service.Acquisition.Resolve(facts)
			if target.Support == "conditional" && manifest.Driver == accelBridgeManagedService && (err != nil || acquired.Unsupported != "") {
				acquired, err = conditionalPlatformAcquisition(service.Acquisition, facts)
			}
			if err != nil {
				return fmt.Errorf("resource %s acquisition does not cover %s: %w", name, platform, err)
			}
			if acquired.Unsupported != "" {
				return fmt.Errorf("resource %s claims %s but acquisition says unsupported: %s", name, platform, acquired.Unsupported)
			}
			if strings.EqualFold(strings.TrimSpace(service.Artifact.Verification), "host-tool") {
				if service.Acquisition.Kind != "none" || strings.TrimSpace(acquired.Executable) == "" || acquired.Executable != service.Artifact.Path {
					return fmt.Errorf("resource %s host-tool artifact for %s must adopt artifact path %q through acquisition kind none", name, platform, service.Artifact.Path)
				}
				continue
			}
			artifact, err := service.Artifact.ForPlatform(osName, arch)
			if err != nil {
				return fmt.Errorf("resource %s managed artifact %s: %w", name, platform, err)
			}
			if acquired.Layout != fleetContractDir && acquired.Archive == "none" && !strings.EqualFold(strings.TrimSpace(acquired.SHA256), strings.TrimSpace(artifact.SHA256)) {
				return fmt.Errorf("resource %s download/artifact digest mismatch for %s", name, platform)
			}
			if !binaryfetch.UsesOnlyBuildTimeFacts(acquired) && manifest.Bundling == "vendorable" && manifest.Driver != accelBridgeManagedService {
				return fmt.Errorf("resource %s vendorable acquisition for %s uses runtime facts", name, platform)
			}
		}
	}
	return nil
}

// A static platform check establishes a declared route, not hardware readiness.
// Conditional managed-service profiles may require runtime facts. Project only
// their build-time predicates for this check; actual acquisition always resolves
// the complete original target against measured host facts.
func conditionalPlatformAcquisition(acquisition *binaryfetch.Acquisition, facts binaryfetch.Facts) (binaryfetch.AcquisitionTarget, error) {
	for _, candidate := range acquisition.Targets {
		if candidate.Unsupported != "" {
			continue
		}
		declared := candidate
		declared.When = map[string]string{}
		for key, value := range candidate.When {
			if key == "os" || key == "arch" {
				declared.When[key] = value
			}
		}
		probe := *acquisition
		probe.Targets = []binaryfetch.AcquisitionTarget{declared}
		if _, err := probe.Resolve(facts); err == nil {
			return candidate, nil
		}
	}
	return binaryfetch.AcquisitionTarget{}, fmt.Errorf("no declared conditional acquisition target covers os/arch")
}

// legacyAcceleratorSurfaces are the three declarations the acceleration block
// replaced, with where each one's value now lives.
var legacyAcceleratorSurfaces = []struct {
	description string
	present     func(map[string]json.RawMessage) bool
	moveTo      string
}{
	{
		description: "gpu block",
		present:     func(raw map[string]json.RawMessage) bool { return hasJSONValue(raw["gpu"]) },
		moveTo:      "acceleration.<backend>",
	},
	{
		description: "top-level capacity block",
		present:     func(raw map[string]json.RawMessage) bool { return hasJSONValue(raw["capacity"]) },
		moveTo:      "acceleration.claim",
	},
	{
		description: "requirements.gpu block",
		present: func(raw map[string]json.RawMessage) bool {
			var requirements map[string]json.RawMessage
			if json.Unmarshal(raw["requirements"], &requirements) != nil {
				return false
			}
			return hasJSONValue(requirements["gpu"])
		},
		moveTo: "acceleration.cuda.min_compute",
	},
}

// checkLegacyAcceleratorSurfaces rejects a manifest still carrying any of the
// three surfaces the acceleration block replaced.
//
// It reads the manifest's raw JSON rather than the parsed struct, because the
// parsed struct no longer has fields for them: a manifest that still declares
// one would load cleanly and be silently ignored, which is worse than failing.
//
// The rejection used to fire only for `gpu` on a managed-service resource,
// while internal/capacity used that same block as its only test for "this
// resource uses the GPU". The two disagreed, so the resources that could not
// declare it were invisible to reconciliation and the ones that could raised
// findings forever. One declaration, one rejection, every driver.
func checkLegacyAcceleratorSurfaces(name, manifestPath string) error {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("read resource %s manifest: %w", name, err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("parse resource %s manifest: %w", name, err)
	}
	for _, surface := range legacyAcceleratorSurfaces {
		if surface.present(raw) {
			return fmt.Errorf("resource %s declares the deprecated %s; move it to %s", name, surface.description, surface.moveTo)
		}
	}
	return nil
}

// hasJSONValue reports whether a raw JSON field is present and not null.
func hasJSONValue(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed != "" && trimmed != "null"
}

func checkManifestCommands(name string, command []string, platformCommands map[string][]string) error {
	check := func(surface string, args []string) error {
		for _, arg := range args {
			lower := strings.ToLower(strings.TrimSpace(arg))
			if lower == "bash" || lower == "sh" || lower == "-lc" || strings.Contains(lower, ".sh") || strings.HasPrefix(lower, "source ") {
				return fmt.Errorf("resource %s %s invokes a shell: %q", name, surface, strings.Join(args, " "))
			}
		}
		return nil
	}
	if err := check("install", command); err != nil {
		return err
	}
	for platform, args := range platformCommands {
		if err := check("install."+platform, args); err != nil {
			return err
		}
	}
	return nil
}
