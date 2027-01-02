// Package codesigning provides code signing configuration, validation,
// and generation for desktop bundle deployments.
package codesigning

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/shared"
	desktop "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain/domainconnect"
)

// ScenarioLookup provides the ability to get scenario name from profile ID.
type ScenarioLookup interface {
	// GetScenarioAndTier retrieves the scenario name for a profile.
	GetScenarioAndTier(ctx context.Context, idOrName string) (scenario string, tierCount int, err error)
}

// ProxyRepository implements Repository by proxying calls to scenario-to-desktop's signing API.
// This allows deployment-manager to delegate signing configuration storage to the
// scenario-to-desktop service where signing execution actually happens.
type ProxyRepository struct {
	scenarioLookup ScenarioLookup
	baseURL        string
	resolveBaseURL func(context.Context) (string, error)
	httpClient     *http.Client
}

// ProxyRepositoryOption configures a ProxyRepository.
type ProxyRepositoryOption func(*ProxyRepository)

// WithHTTPClient sets a custom HTTP client for the proxy.
func WithHTTPClient(client *http.Client) ProxyRepositoryOption {
	return func(r *ProxyRepository) {
		r.httpClient = client
	}
}

// WithBaseURL sets the base URL for scenario-to-desktop API.
func WithBaseURL(url string) ProxyRepositoryOption {
	return func(r *ProxyRepository) {
		r.baseURL = url
		r.resolveBaseURL = nil
	}
}

// WithBaseURLResolver resolves the scenario-to-desktop address for each call.
func WithBaseURLResolver(resolve func(context.Context) (string, error)) ProxyRepositoryOption {
	return func(r *ProxyRepository) {
		r.baseURL = ""
		r.resolveBaseURL = resolve
	}
}

// NewProxyRepository creates a new proxy repository.
// The scenarioLookup is used to translate profile IDs to scenario names.
func NewProxyRepository(scenarioLookup ScenarioLookup, opts ...ProxyRepositoryOption) *ProxyRepository {
	baseURL := strings.TrimSpace(os.Getenv("SCENARIO_TO_DESKTOP_URL"))
	var resolveBaseURL func(context.Context) (string, error)
	if baseURL != "" {
		if validated, err := shared.ValidateServiceURL(baseURL); err == nil {
			baseURL = validated
		}
	} else {
		resolveBaseURL = func(context.Context) (string, error) {
			return shared.NewEnvConfigResolver().ResolveDesktopPackagerURL()
		}
	}
	r := &ProxyRepository{
		scenarioLookup: scenarioLookup,
		baseURL:        baseURL,
		resolveBaseURL: resolveBaseURL,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}

	for _, opt := range opts {
		opt(r)
	}

	return r
}

func (r *ProxyRepository) endpoint(ctx context.Context, path string) (string, error) {
	base := r.baseURL
	if r.resolveBaseURL != nil {
		var err error
		base, err = r.resolveBaseURL(ctx)
		if err != nil {
			return "", fmt.Errorf("resolve scenario-to-desktop: %w", err)
		}
	}
	validated, err := shared.ValidateServiceURL(base)
	if err != nil {
		return "", fmt.Errorf("scenario-to-desktop URL: %w", err)
	}
	return validated + path, nil
}

// getScenarioName looks up the scenario name for a profile ID.
func (r *ProxyRepository) getScenarioName(ctx context.Context, profileID string) (string, error) {
	scenario, _, err := r.scenarioLookup.GetScenarioAndTier(ctx, profileID)
	if err != nil {
		return "", fmt.Errorf("failed to look up scenario for profile %s: %w", profileID, err)
	}
	if scenario == "" {
		return "", fmt.Errorf("profile %s has no scenario configured", profileID)
	}
	return scenario, nil
}

// Get reads the same signing configuration used by the desktop owner.
// The configuration is scenario-scoped. A profile never owns a copy of a key.
func (r *ProxyRepository) Get(ctx context.Context, profileID string) (*SigningConfig, error) {
	scenario, err := r.getScenarioName(ctx, profileID)
	if err != nil {
		return nil, ErrProfileNotFound
	}
	base, err := r.endpoint(ctx, "")
	if err != nil {
		return nil, err
	}
	client := domainconnect.NewSigningServiceClient(r.httpClient, base)
	response, err := client.GetSigningConfig(ctx, connect.NewRequest(&desktop.SigningScenarioRequest{ScenarioName: scenario}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read signing status: %w", err)
	}
	config := response.Msg.GetConfig()
	if config == nil {
		return nil, nil
	}
	result := &SigningConfig{Enabled: config.GetEnabled()}
	if linux := config.GetLinux(); linux != nil {
		result.Linux = &LinuxSigningConfig{Managed: strings.TrimSpace(linux.GetManagedKey().GetLogicalId()) != "", GPGKeyID: linux.GetGpgKeyId(), GPGPassphraseEnv: linux.GetPassphraseEnv(), GPGHomedir: linux.GetKeyringPath()}
	}
	if w := config.GetWindows(); w != nil {
		result.Windows = &WindowsSigningConfig{
			CertificateSource: strings.ToLower(strings.TrimPrefix(w.GetCertificateSource().String(), "CERTIFICATE_SOURCE_")),
			CertificateFile:   w.GetCertificatePath(), CertificatePasswordEnv: w.GetPasswordEnv(), CertificateThumbprint: w.GetCertificateThumbprint(), TimestampServer: w.GetTimestampServer(),
			SignAlgorithm: strings.ToLower(strings.TrimPrefix(w.GetSignAlgorithm().String(), "SIGN_ALGORITHM_")),
		}
	}
	if m := config.GetMacos(); m != nil {
		result.MacOS = &MacOSSigningConfig{Identity: m.GetIdentity(), TeamID: m.GetTeamId(), HardenedRuntime: m.GetHardenedRuntime(), Notarize: m.GetNotarize(), EntitlementsFile: m.GetEntitlementsPath(), ProvisioningProfile: m.GetProvisioningProfile()}
	}
	return result, nil
}

// Save stores the signing config for a profile by calling scenario-to-desktop's API.
func (r *ProxyRepository) Save(ctx context.Context, profileID string, config *SigningConfig) error {
	scenario, err := r.getScenarioName(ctx, profileID)
	if err != nil {
		return ErrProfileNotFound
	}

	configJSON, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("serialize config: %w", err)
	}

	endpoint, err := r.endpoint(ctx, fmt.Sprintf("/api/v1/signing/%s", scenario))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(configJSON)) //nolint:gosec // baseURL is validated at discovery/override boundaries
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.httpClient.Do(req) //nolint:gosec // request target was built from the validated service base URL
	if err != nil {
		return fmt.Errorf("call signing API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("signing API returned status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// Delete removes the signing config for a profile.
func (r *ProxyRepository) Delete(ctx context.Context, profileID string) error {
	scenario, err := r.getScenarioName(ctx, profileID)
	if err != nil {
		return ErrProfileNotFound
	}

	endpoint, err := r.endpoint(ctx, fmt.Sprintf("/api/v1/signing/%s", scenario))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil) //nolint:gosec // baseURL is validated at discovery/override boundaries
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	resp, err := r.httpClient.Do(req) //nolint:gosec // request target was built from the validated service base URL
	if err != nil {
		return fmt.Errorf("call signing API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return fmt.Errorf("read signing API error response: %w", err)
		}
		return fmt.Errorf("signing API returned status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// GetForPlatform retrieves config for a specific platform only.
func (r *ProxyRepository) GetForPlatform(ctx context.Context, profileID string, platform string) (interface{}, error) {
	config, err := r.Get(ctx, profileID)
	if err != nil {
		return nil, err
	}
	if config == nil {
		return nil, nil
	}

	switch platform {
	case PlatformWindows:
		return config.Windows, nil
	case PlatformMacOS:
		return config.MacOS, nil
	case PlatformLinux:
		return config.Linux, nil
	default:
		return nil, fmt.Errorf("unknown platform: %s", platform)
	}
}

// SaveForPlatform updates only a specific platform's config.
func (r *ProxyRepository) SaveForPlatform(ctx context.Context, profileID string, platform string, platformConfig interface{}) error {
	scenario, err := r.getScenarioName(ctx, profileID)
	if err != nil {
		return ErrProfileNotFound
	}

	configJSON, err := json.Marshal(platformConfig)
	if err != nil {
		return fmt.Errorf("serialize config: %w", err)
	}

	endpoint, err := r.endpoint(ctx, fmt.Sprintf("/api/v1/signing/%s/%s", scenario, platform))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, endpoint, bytes.NewReader(configJSON)) //nolint:gosec // baseURL is validated at discovery/override boundaries
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.httpClient.Do(req) //nolint:gosec // request target was built from the validated service base URL
	if err != nil {
		return fmt.Errorf("call signing API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("signing API returned status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// DeleteForPlatform removes the signing config for a specific platform.
func (r *ProxyRepository) DeleteForPlatform(ctx context.Context, profileID string, platform string) error {
	scenario, err := r.getScenarioName(ctx, profileID)
	if err != nil {
		return ErrProfileNotFound
	}

	endpoint, err := r.endpoint(ctx, fmt.Sprintf("/api/v1/signing/%s/%s", scenario, platform))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil) //nolint:gosec // baseURL is validated at discovery/override boundaries
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	resp, err := r.httpClient.Do(req) //nolint:gosec // request target was built from the validated service base URL
	if err != nil {
		return fmt.Errorf("call signing API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return fmt.Errorf("read signing API error response: %w", err)
		}
		return fmt.Errorf("signing API returned status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// --- Validation proxying ---

// Validate calls scenario-to-desktop's validation endpoint.
func (r *ProxyRepository) Validate(ctx context.Context, profileID string) (*ValidationResult, error) {
	scenario, err := r.getScenarioName(ctx, profileID)
	if err != nil {
		return nil, ErrProfileNotFound
	}

	endpoint, err := r.endpoint(ctx, fmt.Sprintf("/api/v1/signing/%s/validate", scenario))
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call signing API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("signing API returned status %d: %s", resp.StatusCode, string(body))
	}

	var result ValidationResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}

	return &result, nil
}

// CheckReady calls scenario-to-desktop's readiness endpoint.
func (r *ProxyRepository) CheckReady(ctx context.Context, profileID string) (bool, map[string]interface{}, error) {
	scenario, err := r.getScenarioName(ctx, profileID)
	if err != nil {
		return false, nil, ErrProfileNotFound
	}

	endpoint, err := r.endpoint(ctx, fmt.Sprintf("/api/v1/signing/%s/ready", scenario))
	if err != nil {
		return false, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return false, nil, fmt.Errorf("call signing API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return false, nil, fmt.Errorf("signing API returned status %d: %s", resp.StatusCode, string(body))
	}

	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return false, nil, fmt.Errorf("parse response: %w", err)
	}

	ready, _ := result["ready"].(bool)
	return ready, result, nil
}

// DetectPrerequisites calls scenario-to-desktop's prerequisites endpoint.
func (r *ProxyRepository) DetectPrerequisites(ctx context.Context) ([]ToolDetectionResult, error) {
	endpoint, err := r.endpoint(ctx, "/api/v1/signing/prerequisites")
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call signing API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("signing API returned status %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Tools []ToolDetectionResult `json:"tools"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}

	return result.Tools, nil
}

// DiscoverCertificates calls scenario-to-desktop's certificate discovery endpoint.
func (r *ProxyRepository) DiscoverCertificates(ctx context.Context, platform string) ([]DiscoveredCertificate, error) {
	endpoint, err := r.endpoint(ctx, fmt.Sprintf("/api/v1/signing/discover/%s", platform))
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call signing API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("signing API returned status %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Certificates []DiscoveredCertificate `json:"certificates"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}

	return result.Certificates, nil
}

// ManagedLinuxFingerprint is the same identity for store setup and release
// preparation. The desktop owner retains the key and its passphrase.
func ManagedLinuxFingerprint(signing *SigningConfig) (string, error) {
	if signing == nil || !signing.Enabled || signing.Linux == nil || strings.TrimSpace(signing.Linux.GPGKeyID) == "" {
		return "", fmt.Errorf("profile has no current enabled Linux signing identity")
	}

	if !signing.Linux.Managed {
		return "", fmt.Errorf("configure a managed Linux signing key in Scenario to Desktop before preparing a release")
	}
	// The signer verifies the exact VALIDSIG fingerprint after signing.
	// An abbreviated key ID cannot establish that identity.
	key := strings.TrimSpace(signing.Linux.GPGKeyID)
	if (len(key) != 40 && len(key) != 64) || strings.Trim(key, "0123456789abcdefABCDEF") != "" {
		return "", fmt.Errorf("configure the full managed Linux signing fingerprint in Scenario to Desktop")
	}
	return key, nil
}

// EnsureLinuxKey only requests the scenario's default managed identity. It
// cannot rotate a key or select an external keyring or credential path.
func (r *ProxyRepository) EnsureLinuxKey(ctx context.Context, profileID, app, name, email string) error {
	scenario, err := r.getScenarioName(ctx, profileID)
	if err != nil || scenario != app {
		return ErrProfileNotFound
	}
	base, err := r.endpoint(ctx, "")
	if err != nil {
		return err
	}
	client := domainconnect.NewSigningServiceClient(r.httpClient, base)
	_, err = client.GenerateLinuxSigningKey(ctx, connect.NewRequest(&desktop.GenerateLinuxSigningKeyRequest{ScenarioName: scenario, Name: name, Email: email}))
	return err
}
