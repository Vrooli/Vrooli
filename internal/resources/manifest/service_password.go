package manifest

import (
	"maps"
	"strings"

	"github.com/vrooli/vrooli/internal/credentialspec"
)

// GeneratedServicePassword reports the credential that holds the password a
// managed service's data is set up with, when Vrooli generates it.
func GeneratedServicePassword(resourceManifest ResourceManifest) (credentialspec.Descriptor, bool) {
	service := resourceManifest.ManagedService
	if service == nil || service.Bootstrap == nil || strings.TrimSpace(service.Bootstrap.PasswordEnv) == "" {
		return credentialspec.Descriptor{}, false
	}
	for _, descriptor := range resourceManifest.Credentials.All() {
		if strings.TrimSpace(descriptor.Env) == strings.TrimSpace(service.Bootstrap.PasswordEnv) &&
			strings.TrimSpace(descriptor.Provisioning) == credentialspec.ProvisioningGenerated {
			return descriptor, true
		}
	}
	return credentialspec.Descriptor{}, false
}

// PasswordBeforeGeneration is the password of data this service set up before
// Vrooli made one for each installation. For such a service that is what
// managed_service.environment says under the bootstrap password_env: it marks
// old data and is never given to new data.
func PasswordBeforeGeneration(resourceManifest ResourceManifest) string {
	if _, ok := GeneratedServicePassword(resourceManifest); !ok {
		return ""
	}
	return resourceManifest.ManagedService.Environment[strings.TrimSpace(resourceManifest.ManagedService.Bootstrap.PasswordEnv)]
}

// ServiceEnvironment is the declared environment a service, its CLI and its apps
// are given: managed_service.environment without the password of old data, which
// reaches them only through the credential resolution.
func ServiceEnvironment(resourceManifest ResourceManifest) map[string]string {
	service := resourceManifest.ManagedService
	if service == nil {
		return nil
	}
	if _, ok := GeneratedServicePassword(resourceManifest); !ok {
		return service.Environment
	}
	environment := maps.Clone(service.Environment)
	delete(environment, strings.TrimSpace(service.Bootstrap.PasswordEnv))
	return environment
}
