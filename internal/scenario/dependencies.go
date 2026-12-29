package scenario

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/repocontractmeta"
)

func (deps *Dependencies) UnmarshalJSON(data []byte) error {
	var raw rawDependencies
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	resources, err := decodeDependencyCollection(raw.Resources, "resource")
	if err != nil {
		return fmt.Errorf("resources: %w", err)
	}
	scenarios, err := decodeDependencyCollection(raw.Scenarios, "scenario")
	if err != nil {
		return fmt.Errorf("scenarios: %w", err)
	}

	deps.Resources = resources
	deps.Scenarios = scenarios
	return nil
}

func (deps Dependencies) Validate() error {
	if err := validateDependencyCollection("resources", deps.Resources); err != nil {
		return err
	}
	if err := validateDependencyCollection(repocontractmeta.ScenarioDir, deps.Scenarios); err != nil {
		return err
	}
	return nil
}

func decodeDependencyCollection(data json.RawMessage, defaultType string) (map[string]Dependency, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}

	var direct map[string]Dependency
	if err := json.Unmarshal(data, &direct); err != nil {
		return nil, err
	}
	for name, dependency := range direct {
		if strings.TrimSpace(dependency.Type) == "" {
			dependency.Type = defaultType
			direct[name] = dependency
		}
	}
	return direct, nil
}

//nolint:gocyclo // dependency decoding maintains legacy aliases, validation, and unknown-field behavior.
func (dependency *Dependency) UnmarshalJSON(data []byte) error {
	raw := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	*dependency = Dependency{}

	takeString := func(key string, dest *string) error {
		v, ok := raw[key]
		if !ok {
			return nil
		}
		if err := json.Unmarshal(v, dest); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		delete(raw, key)
		return nil
	}
	takeBool := func(key string, dest *bool) (present bool, err error) {
		v, ok := raw[key]
		if !ok {
			return false, nil
		}
		if err := json.Unmarshal(v, dest); err != nil {
			return true, fmt.Errorf("%s: %w", key, err)
		}
		delete(raw, key)
		return true, nil
	}

	if err := takeString("type", &dependency.Type); err != nil {
		return err
	}
	enabledPresent, err := takeBool("enabled", &dependency.Enabled)
	if err != nil {
		return err
	}
	if !enabledPresent {
		dependency.Enabled = true
	}
	if _, err := takeBool("required", &dependency.Required); err != nil {
		return err
	}
	if err := takeString("startup_policy", &dependency.StartupPolicy); err != nil {
		return err
	}
	if err := takeString("supervision_precedence", &dependency.SupervisionPrecedence); err != nil {
		return err
	}
	if err := takeString("freshness_policy", &dependency.FreshnessPolicy); err != nil {
		return err
	}
	if err := takeString("degraded_behavior", &dependency.DegradedBehavior); err != nil {
		return err
	}
	if err := takeString("purpose", &dependency.Purpose); err != nil {
		return err
	}
	if err := takeString("description", &dependency.Description); err != nil {
		return err
	}
	legacyDatabase, hasLegacyDatabase := raw["database"]
	delete(raw, "database")
	if err := takeString("versionRange", &dependency.VersionRange); err != nil {
		return err
	}
	if _, err := takeBool("runtime_only", &dependency.RuntimeOnly); err != nil {
		return err
	}
	if err := takeString("runtime_only_rationale", &dependency.RuntimeOnlyRationale); err != nil {
		return err
	}
	if err := takeString("bundle_policy", &dependency.BundlePolicy); err != nil {
		return err
	}
	if _, err := takeBool("include_ui", &dependency.IncludeUI); err != nil {
		return err
	}
	if v, ok := raw["bindings"]; ok {
		return fmt.Errorf("bindings are no longer supported; resolve scenario addresses through discovery: %s", string(v))
	}
	if v, ok := raw["config"]; ok {
		var cfg map[string]json.RawMessage
		if err := json.Unmarshal(v, &cfg); err != nil {
			return fmt.Errorf("config: %w", err)
		}
		if cfg == nil {
			return fmt.Errorf("config: must be a JSON object")
		}
		dependency.Config = append(dependency.Config[:0], v...)
		delete(raw, "config")
	}

	dependency.Type = strings.TrimSpace(dependency.Type)
	dependency.StartupPolicy = strings.TrimSpace(dependency.StartupPolicy)
	dependency.SupervisionPrecedence = strings.TrimSpace(dependency.SupervisionPrecedence)
	dependency.FreshnessPolicy = strings.TrimSpace(dependency.FreshnessPolicy)
	dependency.DegradedBehavior = strings.TrimSpace(dependency.DegradedBehavior)
	dependency.Purpose = strings.TrimSpace(dependency.Purpose)
	dependency.Description = strings.TrimSpace(dependency.Description)
	dependency.VersionRange = strings.TrimSpace(dependency.VersionRange)
	dependency.RuntimeOnlyRationale = strings.TrimSpace(dependency.RuntimeOnlyRationale)
	dependency.BundlePolicy = strings.TrimSpace(dependency.BundlePolicy)

	if len(raw) > 0 {
		cfg := map[string]json.RawMessage{}
		if len(dependency.Config) > 0 {
			if err := json.Unmarshal(dependency.Config, &cfg); err != nil {
				return fmt.Errorf("config: %w", err)
			}
		}
		for key, value := range raw {
			cfg[key] = value
		}
		encoded, err := json.Marshal(cfg)
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}
		dependency.Config = encoded
	}
	if hasLegacyDatabase {
		var database string
		if err := json.Unmarshal(legacyDatabase, &database); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		if database = strings.TrimSpace(database); database != "" {
			cfg := map[string]json.RawMessage{}
			if len(dependency.Config) > 0 {
				if err := json.Unmarshal(dependency.Config, &cfg); err != nil {
					return fmt.Errorf("config: %w", err)
				}
			}
			encodedDatabase, err := json.Marshal(database)
			if err != nil {
				return fmt.Errorf("config.database: %w", err)
			}
			cfg["database"] = encodedDatabase
			dependency.Config, err = json.Marshal(cfg)
			if err != nil {
				return fmt.Errorf("config: %w", err)
			}
		}
	}
	return nil
}

// MarshalJSON emits typed fields and the dependency-specific Config object.
// The `enabled` key is always emitted (default is true when absent on input).
//
//nolint:gocyclo // dependency encoding preserves canonical field names and compatibility projections.
func (dependency Dependency) MarshalJSON() ([]byte, error) {
	out := map[string]json.RawMessage{}
	if len(dependency.Config) > 0 {
		var cfg map[string]json.RawMessage
		if err := json.Unmarshal(dependency.Config, &cfg); err != nil {
			return nil, fmt.Errorf("dependency config: %w", err)
		}
		if cfg == nil {
			return nil, fmt.Errorf("dependency config: must be a JSON object")
		}
	}

	emit := func(key string, v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		out[key] = b
		return nil
	}
	emitIfNonEmpty := func(key string, s string) error {
		if s == "" {
			return nil
		}
		return emit(key, s)
	}
	emitIfTrue := func(key string, b bool) error {
		if !b {
			return nil
		}
		return emit(key, b)
	}

	if err := emitIfNonEmpty("type", dependency.Type); err != nil {
		return nil, err
	}

	if err := emitIfTrue("enabled", dependency.Enabled); err != nil {
		return nil, err
	}
	if err := emitIfTrue("required", dependency.Required); err != nil {
		return nil, err
	}
	if err := emitIfNonEmpty("startup_policy", dependency.StartupPolicy); err != nil {
		return nil, err
	}
	if err := emitIfNonEmpty("supervision_precedence", dependency.SupervisionPrecedence); err != nil {
		return nil, err
	}
	if err := emitIfNonEmpty("freshness_policy", dependency.FreshnessPolicy); err != nil {
		return nil, err
	}
	if err := emitIfNonEmpty("degraded_behavior", dependency.DegradedBehavior); err != nil {
		return nil, err
	}
	if err := emitIfNonEmpty("purpose", dependency.Purpose); err != nil {
		return nil, err
	}
	if err := emitIfNonEmpty("description", dependency.Description); err != nil {
		return nil, err
	}
	if err := emitIfNonEmpty("versionRange", dependency.VersionRange); err != nil {
		return nil, err
	}
	if err := emitIfTrue("runtime_only", dependency.RuntimeOnly); err != nil {
		return nil, err
	}
	if err := emitIfNonEmpty("runtime_only_rationale", dependency.RuntimeOnlyRationale); err != nil {
		return nil, err
	}
	if err := emitIfNonEmpty("bundle_policy", dependency.BundlePolicy); err != nil {
		return nil, err
	}
	if err := emitIfTrue("include_ui", dependency.IncludeUI); err != nil {
		return nil, err
	}
	if len(dependency.Config) > 0 {
		out["config"] = append([]byte(nil), dependency.Config...)
	}

	return json.Marshal(out)
}

// RequiredCompanions names everything that must already be running before
// this app can start. Isolated packaging and desktop planning share the rule.
func (deps Dependencies) RequiredCompanions() []string {
	var names []string
	for _, group := range []map[string]Dependency{deps.Resources, deps.Scenarios} {
		for name, dep := range group {
			if dep.SupervisionIntent() == DependencyStartupPolicyMustStart {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return names
}

func (dependency Dependency) NormalizedStartupPolicy() string {
	return dependency.SupervisionIntent()
}

// SupervisionIntent derives the single lifecycle answer from the two legacy
// axes. It is computed, never stored as a third declaration. Disabled edges
// remain ignored regardless of their retained metadata.
func (dependency Dependency) SupervisionIntent() string {
	if !dependency.Enabled {
		return DependencyStartupPolicyIgnore
	}
	switch strings.TrimSpace(dependency.StartupPolicy) {
	case "":
		if dependency.Required {
			return DependencyStartupPolicyMustStart
		}
		return DependencyStartupPolicyTryStart
	case DependencyStartupPolicyTryStart:
		if dependency.Required {
			return DependencyStartupPolicyMustStart
		}
		return DependencyStartupPolicyTryStart
	case DependencyStartupPolicyMustStart, DependencyStartupPolicyIgnore:
		return strings.TrimSpace(dependency.StartupPolicy)
	default:
		return strings.TrimSpace(dependency.StartupPolicy)
	}
}

// NormalizedFreshnessPolicy returns the effective freshness policy, defaulting
// to reuse_running when unset. Unlike startup_policy it is never derived
// from another field — the two axes (availability vs disruption-tolerance) are
// kept orthogonal so editing one never silently changes the other.
func (dependency Dependency) NormalizedFreshnessPolicy() string {
	switch strings.TrimSpace(dependency.FreshnessPolicy) {
	case "":
		return DependencyFreshnessPolicyReuseRunning
	default:
		return strings.TrimSpace(dependency.FreshnessPolicy)
	}
}

func validateDependencyCollection(kind string, dependencies map[string]Dependency) error {
	for name, dependency := range dependencies {
		if err := dependency.Validate(kind, name); err != nil {
			return err
		}
	}
	return nil
}

func (dependency Dependency) Validate(kind, name string) error {
	if dependency.RuntimeOnly && strings.TrimSpace(dependency.RuntimeOnlyRationale) == "" {
		return fmt.Errorf("%s.%s.runtime_only requires runtime_only_rationale", kind, name)
	}
	policy := dependency.SupervisionIntent()
	if !dependency.Enabled {
		return nil
	}
	switch policy {
	case DependencyStartupPolicyMustStart, DependencyStartupPolicyTryStart, DependencyStartupPolicyIgnore:
	default:
		return fmt.Errorf("%s.%s.startup_policy must be one of %q, %q, or %q; got %q",
			kind, name,
			DependencyStartupPolicyMustStart,
			DependencyStartupPolicyTryStart,
			DependencyStartupPolicyIgnore,
			dependency.StartupPolicy,
		)
	}
	if err := dependency.validateSupervisionPrecedence(kind, name); err != nil {
		return err
	}
	if dependency.Required && policy == DependencyStartupPolicyIgnore {
		return fmt.Errorf("%s.%s is required but resolves to startup_policy=%q", kind, name, policy)
	}
	if dependency.Required && policy == DependencyStartupPolicyTryStart && dependency.DegradedBehavior == "" {
		return fmt.Errorf("%s.%s is required with startup_policy=%q and must declare degraded_behavior", kind, name, policy)
	}
	if raw := strings.TrimSpace(dependency.FreshnessPolicy); raw != "" {
		switch raw {
		case DependencyFreshnessPolicyRestartWhenStale, DependencyFreshnessPolicyReuseRunning, DependencyFreshnessPolicyRebuildOnly:
		default:
			return fmt.Errorf("%s.%s.freshness_policy must be one of %q, %q, or %q; got %q",
				kind, name,
				DependencyFreshnessPolicyRestartWhenStale,
				DependencyFreshnessPolicyReuseRunning,
				DependencyFreshnessPolicyRebuildOnly,
				dependency.FreshnessPolicy,
			)
		}

		if policy == DependencyStartupPolicyIgnore {
			return fmt.Errorf("%s.%s sets freshness_policy=%q but resolves to startup_policy=%q (an ignored dependency is never started or restarted)", kind, name, raw, policy)
		}
	}
	return nil
}

func (dependency Dependency) validateSupervisionPrecedence(kind, name string) error {
	rawPolicy := strings.TrimSpace(dependency.StartupPolicy)
	marker := strings.TrimSpace(dependency.SupervisionPrecedence)
	expected := ""
	switch {
	case dependency.Required && rawPolicy == DependencyStartupPolicyTryStart:
		expected = DependencySupervisionPrecedenceRequired
	case !dependency.Required && rawPolicy == DependencyStartupPolicyMustStart:
		expected = DependencySupervisionPrecedenceStartupPolicy
	}
	if expected == "" {
		if marker != "" {
			return fmt.Errorf("%s.%s.supervision_precedence is only valid when required and startup_policy disagree", kind, name)
		}
		return nil
	}
	if marker != expected {
		return fmt.Errorf("%s.%s required=%t and startup_policy=%q disagree; set supervision_precedence=%q to acknowledge the derived supervision intent", kind, name, dependency.Required, rawPolicy, expected)
	}
	return nil
}
