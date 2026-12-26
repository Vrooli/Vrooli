package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// -----------------------------------------------------------------------------
// CredentialAuthorityClient Interface
// -----------------------------------------------------------------------------

// CredentialAuthorityClient abstracts metadata-only authority operations for testability.
// This interface enables mocking native credential coverage responses in tests.
//
// seam: CredentialAuthorityClient isolates credential authority checks.
type CredentialAuthorityClient interface {
	// GetSecretsStatus retrieves credential coverage, optionally filtered by resource.
	GetSecretsStatus(ctx context.Context, resourceFilter string) (*CredentialCoverageStatus, error)
}

// DefaultCredentialAuthorityClient is the production authority seam. It checks
// the native credential authority through `vrooli credentials status`; it never
// asks Secrets Manager for a plaintext value.
type DefaultCredentialAuthorityClient struct{}

func determineResourceHealthStatus(missingRequiredSecrets int) string {
	switch {
	case missingRequiredSecrets == 0:
		return "healthy"
	case missingRequiredSecrets <= 2:
		return "degraded"
	default:
		return "critical"
	}
}

// NewDefaultCredentialAuthorityClient creates the production CredentialAuthorityClient implementation.
func NewDefaultCredentialAuthorityClient() *DefaultCredentialAuthorityClient {
	return &DefaultCredentialAuthorityClient{}
}

// GetSecretsStatus implements CredentialAuthorityClient using canonical resource descriptors.
func (v *DefaultCredentialAuthorityClient) GetSecretsStatus(ctx context.Context, resourceFilter string) (*CredentialCoverageStatus, error) {
	return getNativeCredentialCoverage(ctx, resourceFilter)
}

// defaultCredentialAuthorityClient is the package-level authority client.
// It can be replaced in tests via SetCredentialAuthorityClient.
var defaultCredentialAuthorityClient CredentialAuthorityClient = NewDefaultCredentialAuthorityClient()

var credentialStatusCommand = func(ctx context.Context, logicalID, field string) ([]byte, error) {
	return secretsStatusJSON(ctx, logicalID, field)
}

// SetCredentialAuthorityClient replaces the default authority client.
// This is primarily used for testing with mock implementations.
func SetCredentialAuthorityClient(cli CredentialAuthorityClient) {
	defaultCredentialAuthorityClient = cli
}

// -----------------------------------------------------------------------------
// Public API (uses CredentialAuthorityClient interface)
// -----------------------------------------------------------------------------

// Credential authority integration for status metadata.
func getCredentialCoverageStatus(resourceFilter string) (*CredentialCoverageStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	status, err := defaultCredentialAuthorityClient.GetSecretsStatus(ctx, resourceFilter)
	if err != nil {
		return nil, fmt.Errorf("credential authority coverage is unavailable: %w", err)
	}
	return status, nil
}

func getNativeCredentialCoverage(ctx context.Context, resourceFilter string) (*CredentialCoverageStatus, error) {
	status := &CredentialCoverageStatus{MissingSecrets: []MissingCredential{}, ResourceStatuses: []CredentialResourceStatus{}, LastUpdated: time.Now()}
	resources := listKnownResources()
	for _, resourceName := range resources {
		if resourceFilter != "" && resourceFilter != resourceName {
			continue
		}
		descriptors, err := credentialDescriptorsForResource(resourceName)
		if err != nil {
			continue
		}
		row := CredentialResourceStatus{ResourceName: resourceName, SecretsTotal: len(descriptors), LastChecked: time.Now()}
		for _, descriptor := range descriptors {
			configured, _ := credentialConfiguredDescriptor(ctx, descriptor)
			if configured {
				row.SecretsFound++
				continue
			}
			if descriptor.Required {
				row.SecretsMissing++
				status.MissingSecrets = append(status.MissingSecrets, MissingCredential{ResourceName: resourceName, SecretName: descriptor.Env, SecretPath: descriptor.LogicalID, Required: true, Description: descriptor.Description})
			} else {
				row.SecretsOptional++
			}
		}
		row.HealthStatus = determineResourceHealthStatus(row.SecretsMissing)
		status.ResourceStatuses = append(status.ResourceStatuses, row)
	}
	status.TotalResources = len(status.ResourceStatuses)
	for _, row := range status.ResourceStatuses {
		if row.SecretsMissing == 0 {
			status.ConfiguredResources++
		}
	}
	return status, nil
}

func credentialConfigured(ctx context.Context, resourceName, env string) (bool, error) {
	descriptor, err := credentialDescriptorForEnv(resourceName, env)
	if err != nil {
		return false, err
	}
	return credentialConfiguredDescriptor(ctx, descriptor)
}

func credentialConfiguredDescriptor(ctx context.Context, descriptor credentialDescriptor) (bool, error) {
	output, err := credentialStatusCommand(ctx, descriptor.LogicalID, descriptor.Field)
	if err != nil {
		return false, fmt.Errorf("credential authority unavailable: %w", err)
	}
	var result struct {
		Configured bool `json:"configured"`
	}
	if err := json.Unmarshal(output, &result); err != nil {
		return false, fmt.Errorf("credential authority returned invalid status metadata: %w", err)
	}
	return result.Configured, nil
}

func listKnownResources() []string {
	names := map[string]struct{}{}

	addDeclaredResources(names)
	// From resources directory (covers local resources without secrets)
	resourcesDir := filepath.Join(getVrooliRoot(), "resources")
	if entries, err := os.ReadDir(resourcesDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				names[entry.Name()] = struct{}{}
			}
		}
	}

	slice := make([]string, 0, len(names))
	for name := range names {
		slice = append(slice, name)
	}
	sort.Strings(slice)
	return slice
}

func resolveCredentialMapping(resourceName, key string) (secretMapping, bool) {
	key = strings.ToUpper(strings.TrimSpace(key))
	if key == "" {
		return secretMapping{}, false
	}
	resourceName = strings.TrimSpace(resourceName)
	if resourceName != "" {
		if descriptor, err := credentialDescriptorForEnv(resourceName, key); err == nil {
			return secretMapping{LogicalID: descriptor.LogicalID, Field: descriptor.Field}, true
		}
		return secretMapping{}, false
	}

	for _, resourceName := range listKnownResources() {
		if descriptor, err := credentialDescriptorForEnv(resourceName, key); err == nil {
			return secretMapping{LogicalID: descriptor.LogicalID, Field: descriptor.Field}, true
		}
	}

	return secretMapping{}, false
}

// secretMapping represents the canonical authority identity and field for a credential.
type secretMapping struct {
	LogicalID string
	Field     string
}

func addDeclaredResources(names map[string]struct{}) {
	// From .vrooli/service.json dependencies.resources
	servicePath := filepath.Join(getVrooliRoot(), ".vrooli", "service.json")
	if data, err := os.ReadFile(servicePath); err == nil {
		var cfg struct {
			Dependencies struct {
				Resources map[string]struct {
					Enabled *bool `json:"enabled"`
				} `json:"resources"`
			} `json:"dependencies"`
		}
		if err := json.Unmarshal(data, &cfg); err == nil {
			for name, res := range cfg.Dependencies.Resources {
				if res.Enabled != nil && !*res.Enabled {
					continue
				}
				if name != "" {
					names[name] = struct{}{}
				}
			}
		}
	}
}
