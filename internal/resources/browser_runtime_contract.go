package resources

import (
	"fmt"
	"strings"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	browserclosure "github.com/vrooli/vrooli/packages/browser-closure"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

const browserRuntimeContractSchemaVersion = 2

type BrowserRuntimeEngine string

const (
	BrowserRuntimeChromium BrowserRuntimeEngine = "chromium"
	BrowserRuntimeChrome   BrowserRuntimeEngine = "chrome"
	BrowserRuntimeCamoufox BrowserRuntimeEngine = "camoufox"
)

// BrowserRuntimeArtifact pins the browser and automation driver as one
// managed-service artifact. BundleVersion is encoded in the generic resource
// artifact version so the durable update ledger, serving state and rollback
// receipt all refer to the same pair and bytes.
type BrowserRuntimeArtifact struct {
	SchemaVersion int                            `json:"schema_version"`
	Resource      string                         `json:"resource"`
	Identity      browserclosure.RuntimeIdentity `json:"runtime_identity"`
}

func NewBrowserRuntimeArtifact(resource string, engine BrowserRuntimeEngine, browserVersion, driver, driverVersion, sha256 string) BrowserRuntimeArtifact {
	return BrowserRuntimeArtifact{
		SchemaVersion: browserRuntimeContractSchemaVersion,
		Resource:      strings.TrimSpace(resource),
		Identity:      browserclosure.NewRuntimeIdentity(string(engine), browserVersion, driver, driverVersion, sha256),
	}
}

func (a BrowserRuntimeArtifact) Validate() error {
	if a.SchemaVersion != browserRuntimeContractSchemaVersion || !managedUpdateResource.MatchString(a.Resource) {
		return fmt.Errorf("browser runtime artifact requires schema v2 and a resource name")
	}
	return a.Identity.Validate()
}

func (a BrowserRuntimeArtifact) ValidateManagedArtifact(artifact ManagedServiceArtifact) error {
	if err := a.Validate(); err != nil {
		return err
	}
	if artifact.Resource != a.Resource || artifact.Version != a.Identity.BundleVersion || artifact.SHA256 != a.Identity.SHA256 || strings.TrimSpace(artifact.Path) == "" {
		return fmt.Errorf("managed-service artifact does not match the pinned browser/driver pair")
	}
	return nil
}

// HealthPath returns a version-addressed readiness URL. A managed browser
// resource must return HTTP 200 only when its serving browser, driver and
// artifact digest all match this path.
func (a BrowserRuntimeArtifact) HealthPath() string {
	return "/health/browser-runtime/" + a.Identity.SchemaVersion + "/" + a.Identity.BundleVersion + "/" + a.Identity.SHA256
}

func (a BrowserRuntimeArtifact) ValidateManifest(m ResourceManifest) error {
	if err := a.Validate(); err != nil {
		return err
	}
	if m.Name != a.Resource || m.ManagedService == nil || m.ManagedService.UpdatePolicy == nil {
		return fmt.Errorf("browser runtime requires its exact managed-service update owner")
	}
	declared, err := m.ManagedService.Artifact.ForCurrentPlatform()
	if err != nil || declared.Version != a.Identity.BundleVersion || declared.SHA256 != a.Identity.SHA256 {
		return fmt.Errorf("resource manifest does not pin the browser runtime bundle")
	}
	policy := m.ManagedService.UpdatePolicy
	if policy.Strategy != resourcedeployment.UpdateStrategyRollingStateless && policy.Strategy != resourcedeployment.UpdateStrategyExclusiveStopStart {
		return fmt.Errorf("browser runtime requires a supported managed-service update strategy")
	}
	if strings.TrimSpace(policy.CandidatePort) == "" {
		return fmt.Errorf("browser runtime update strategy requires its declared service port")
	}
	portToken := "${" + resourcedeployment.ServicePortEnvironmentName(policy.CandidatePort) + "}"
	wantTarget := "http://127.0.0.1:" + portToken + a.HealthPath()
	for _, check := range m.HealthChecks {
		if check.Kind == manifestpkg.HealthCheckReadiness && check.Type == manifestpkg.HealthCheckHTTP && check.Target == wantTarget &&
			(len(check.ExpectedStatus) == 0 || (len(check.ExpectedStatus) == 1 && check.ExpectedStatus[0] == 200)) {
			return nil
		}
	}
	return fmt.Errorf("resource readiness must verify the exact browser runtime bundle before promotion")
}

// BrowserRuntimeHealth is the public readiness payload served by a managed
// browser resource. It is deliberately independent of the generic process
// status: callers can distinguish a healthy process from the exact runtime
// pair that process serves.
type BrowserRuntimeHealth struct {
	SchemaVersion int                            `json:"schema_version"`
	Resource      string                         `json:"resource"`
	Identity      browserclosure.RuntimeIdentity `json:"runtime_identity"`
	Ready         bool                           `json:"ready"`
	Serving       bool                           `json:"serving"`
}

func (a BrowserRuntimeArtifact) ValidateHealth(health BrowserRuntimeHealth) error {
	if err := a.Validate(); err != nil {
		return err
	}
	if health.SchemaVersion != browserRuntimeContractSchemaVersion || !health.Ready || !health.Serving ||
		health.Resource != a.Resource || health.Identity != a.Identity {
		return fmt.Errorf("browser runtime health is not ready for the exact serving browser/driver artifact")
	}
	return nil
}
