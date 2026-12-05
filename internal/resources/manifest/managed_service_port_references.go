package manifest

import (
	"fmt"
	"os"
	"sort"
	"strings"

	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// validateManagedServicePortReferences refuses a launch argument or environment
// template that names a ${RESOURCE_PORT_<NAME>} the launcher will never set.
//
// The launcher exports one RESOURCE_PORT_<NAME> per declared port, using
// RuntimePortValue: the host port, except that an activity-network upstream
// exposes its container port. A port with no value in that sense is not
// exported, and an unset template is passed to the service as literal text
// (for example --prometheus-port=${RESOURCE_PORT_METRICS}). That fails only
// when the service starts, so it is caught here, when the manifest is loaded.
func validateManagedServicePortReferences(manifest ResourceManifest) error {
	service := manifest.ManagedService
	if service == nil {
		return nil
	}
	resolvable := make(map[string]struct{}, len(manifest.Ports))
	declared := make(map[string]ResourcePort, len(manifest.Ports))
	for _, port := range manifest.Ports {
		name := resourcedeployment.ServicePortEnvironmentName(port.Name)
		declared[name] = port
		if RuntimePortValue(manifest, port) > 0 {
			resolvable[name] = struct{}{}
		}
	}

	// Not a package constant: it is a template convention, not stored state.
	prefix := "RESOURCE_PORT_"
	var problems []string
	check := func(where, template string) {
		os.Expand(template, func(key string) string {
			if !strings.HasPrefix(key, prefix) {
				return ""
			}
			if _, ok := resolvable[key]; ok {
				return ""
			}
			if port, ok := declared[key]; ok {
				problems = append(problems, fmt.Sprintf("%s references ${%s}, but port %q has no runtime value (host %d, container %d) so the launcher never sets it", where, key, port.Name, port.Host, port.Container))
			} else {
				problems = append(problems, fmt.Sprintf("%s references ${%s}, but no declared port produces it", where, key))
			}
			return ""
		})
	}
	for i, argument := range service.Arguments {
		check(fmt.Sprintf("managed_service.arguments[%d]", i), argument)
	}
	platforms := make([]string, 0, len(service.ArgumentsByPlatform))
	for platform := range service.ArgumentsByPlatform {
		platforms = append(platforms, platform)
	}
	sort.Strings(platforms)
	for _, platform := range platforms {
		for i, argument := range service.ArgumentsByPlatform[platform] {
			check(fmt.Sprintf("managed_service.arguments_by_platform[%s][%d]", platform, i), argument)
		}
	}
	keys := make([]string, 0, len(service.Environment))
	for key := range service.Environment {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		check("managed_service.environment."+key, service.Environment[key])
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return nil
}
