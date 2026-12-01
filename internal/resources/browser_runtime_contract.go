package resources

import (
	"context"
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

// HealthPath returns a version-addressed readiness URL. The resource must
// return HTTP 200 only when its serving browser, driver and artifact digest all
// match this path; the existing update workflow uses that readiness check
// before draining the primary.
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

// AdmitBrowserRuntimeUpdate validates the browser-specific release and health
// declaration, then delegates staging, artifact verification and durable
// operation creation to the existing managed-service lifecycle owner.
func (c *Controller) AdmitBrowserRuntimeUpdate(ctx context.Context, target BrowserRuntimeArtifact, opts ManagedServiceUpdateAdmission) (ManagedServiceUpdate, bool, error) {
	if err := target.Validate(); err != nil {
		return ManagedServiceUpdate{}, false, err
	}
	if opts.ExpectedVersion != target.Identity.BundleVersion || opts.ExpectedSHA256 != target.Identity.SHA256 {
		return ManagedServiceUpdate{}, false, fmt.Errorf("update admission must select the exact browser runtime pair")
	}
	manifest, err := c.managedServiceArtifactManifest(target.Resource)
	if err != nil {
		return ManagedServiceUpdate{}, false, err
	}
	if err := target.ValidateManifest(manifest); err != nil {
		return ManagedServiceUpdate{}, false, err
	}
	return c.AdmitManagedServiceUpdate(ctx, target.Resource, opts)
}

// AdvanceBrowserRuntimeUpdate keeps stage/verify/drain/switch/rollback/recovery
// in the existing durable workflow while fencing its selected release to the
// browser/driver contract supplied at admission.
func (c *Controller) AdvanceBrowserRuntimeUpdate(ctx context.Context, target BrowserRuntimeArtifact, request string, abort bool) (ManagedServiceUpdate, error) {
	if err := target.Validate(); err != nil {
		return ManagedServiceUpdate{}, err
	}
	if c == nil || ctx == nil || !managedUpdateKey.MatchString(request) {
		return ManagedServiceUpdate{}, fmt.Errorf("browser runtime update requires a controller, context and request")
	}
	store, err := newManagedUpdateStore(target.Resource)
	if err != nil {
		return ManagedServiceUpdate{}, err
	}
	selected, err := store.Lookup(request)
	if err != nil {
		return ManagedServiceUpdate{}, err
	}
	if err := validateBrowserRuntimeUpdateSelection(target, selected); err != nil {
		return selected, err
	}
	return c.AdvanceManagedServiceUpdate(ctx, target.Resource, request, abort)
}

// validateBrowserRuntimeUpdateSelection is the browser-specific fence at the
// durable operation boundary. The generic update record is self-validating,
// but its target manifest must also continue to declare this exact runtime
// pair and a readiness check addressed to that pair before the generic runner
// is allowed to perform any effect.
func validateBrowserRuntimeUpdateSelection(target BrowserRuntimeArtifact, selected ManagedServiceUpdate) error {
	if err := target.Validate(); err != nil {
		return err
	}
	if err := selected.Validate(); err != nil {
		return fmt.Errorf("durable browser runtime update is invalid: %w", err)
	}
	if selected.Resource != target.Resource || selected.Target.Artifact.Resource != target.Resource {
		return fmt.Errorf("durable update request does not match the selected browser runtime resource")
	}
	if err := target.ValidateManagedArtifact(selected.Target.Artifact); err != nil {
		return err
	}
	if err := target.ValidateManifest(selected.Target.Manifest); err != nil {
		return fmt.Errorf("durable update request does not retain the pinned browser readiness contract: %w", err)
	}
	return nil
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
