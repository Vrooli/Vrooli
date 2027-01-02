package agentcatalog

// This file defines the transport contract shared by coding-agent resources.
// Catalog content stays beside its owning resource; this package has no model
// inventory and deliberately knows nothing about Agent Manager.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

const CodingRolePolicySchemaVersion = "v1"

// OverrideFlag is the shared explicit-authorization spelling used by control
// plane commands that expose a mutating policy operation.
const OverrideFlag = "--i-was-explicitly-authorized"

// UsageTiers is a resource's usage-mode tier declaration.
type UsageTiers struct {
	ModelMap     map[string]string `json:"model_map"`
	SessionModel string            `json:"session_model"`
	ExemptRoles  []string          `json:"exempt_roles,omitempty"`
}

// InteractiveDefault is the model and effort a person gets when they start the
// harness without choosing one. It is not a role: restricted_models limits
// which roles may resolve to a model, so the default may name a restricted
// model (Sol is restricted to code.fallback yet is the interactive default),
// but never an excluded one. Native settings project it into the harness
// config (resources/<runner>/native-settings.json, value_from).
type InteractiveDefault struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
}

// Catalog vocabulary the policy readers branch on.
const (
	// LiveCatalogCurated marks a provider whose live marketplace is broader
	// than fleet policy on purpose.
	LiveCatalogCurated = "curated"
	// ModelSourceClaudeSubscription marks a role model served by the Claude
	// subscription, which the installed Claude Code must offer.
	ModelSourceClaudeSubscription = "claude-subscription"
)

type CodingRoleCatalog struct {
	SchemaVersion string                `json:"schema_version"`
	Runner        string                `json:"runner"`
	Roles         map[string]CodingRole `json:"roles"`
	// ExcludedModels is an operator-owned deny list applied to every role in
	// this resource catalog. The resource remains the authority for its model
	// vocabulary; consumers receive this list as admission evidence.
	ExcludedModels []string `json:"excluded_models,omitempty"`
	// RestrictedModels limits a model to named resource roles. Resolution adds
	// it to the existing exclusion response for every other role, including
	// roles added later. Global exclusions still win. This does not authorize
	// a caller to select a role; the execution owner controls that admission.
	RestrictedModels map[string][]string `json:"restricted_models,omitempty"`
	// ModelAliases is the resource-owned translation table from the runner's
	// model vocabulary to the canonical identity used by pricing providers.
	// Agent Manager consumes this through the resource CLI; it never owns this
	// vocabulary.
	ModelAliases map[string]ModelAlias `json:"model_aliases,omitempty"`
	// UsageTiers declares the lower-cost tier mapping used by usage modes
	// (docs/configuration/usage-modes.md). The resource owns concrete models;
	// package usagemode validates and applies it.
	UsageTiers *UsageTiers `json:"usage_tiers,omitempty"`
	// InteractiveDefault is the operator-chosen default for sessions that name
	// no model. Optional; see InteractiveDefault.
	InteractiveDefault  *InteractiveDefault `json:"interactive_default,omitempty"`
	Provenance          CatalogProvenance   `json:"provenance"`
	Billing             *Billing            `json:"billing,omitempty"`
	StalenessBudgetDays int                 `json:"staleness_budget_days,omitempty"`
	// LiveCatalogMode is "curated" when a provider exposes a large dynamic
	// marketplace that is intentionally broader than the fleet's policy.
	// In that mode role mappings remain validated, while every marketplace
	// listing is not treated as policy drift.
	LiveCatalogMode string `json:"live_catalog_mode,omitempty"`
}

type Billing struct {
	Mode        string `json:"mode"`
	Provider    string `json:"provider,omitempty"`
	AccountRef  string `json:"account_ref,omitempty"`
	PlanRef     string `json:"plan_ref,omitempty"`
	PlanLabel   string `json:"plan_label,omitempty"`
	QuotaWindow string `json:"quota_window,omitempty"`
	Source      string `json:"source,omitempty"`
	// Sources declares every billing source the runner can draw on (a
	// subscription, a metered gateway, a local daemon). Role entries in
	// CodingRole.Models refer to these by id. Resolution still reads
	// CodingRole.Model; this list is declarative evidence for operators and
	// for the resource's own model-source selection.
	Sources []BillingSource `json:"sources,omitempty"`
}

// BillingSource is one declared origin of model capacity for a runner.
type BillingSource struct {
	ID            string `json:"id"`
	Label         string `json:"label,omitempty"`
	BillingMode   string `json:"billing_mode,omitempty"`
	CredentialKey string `json:"credential_key,omitempty"`
	Endpoint      string `json:"endpoint,omitempty"`
}

type CodingRole struct {
	Model          string      `json:"model"`
	CanonicalModel string      `json:"canonical_model,omitempty"`
	Fallbacks      []string    `json:"fallbacks,omitempty"`
	Description    string      `json:"description"`
	Capabilities   []string    `json:"capabilities"`
	Challenger     *Challenger `json:"challenger,omitempty"`
	// Models is the ordered multi-source preference list for the role. Each
	// entry names a model and the Billing.Sources id it is served through.
	// Model and Fallbacks remain the resolved answer; Models is declarative.
	Models []RoleModel `json:"models,omitempty"`
}

// RoleModel is one entry of a role's multi-source preference list.
type RoleModel struct {
	Model     string          `json:"model"`
	Source    string          `json:"source,omitempty"`
	Effort    *string         `json:"effort"`
	Economics *ModelEconomics `json:"economics,omitempty"`
}

// ModelEconomics keeps the three different meanings of "cost" separate. A
// resource may know one without knowing the others, so every value is
// optional and provenance travels with the fact instead of being inferred by
// consumers.
type ModelEconomics struct {
	InputPricePerMillionUSD         *float64 `json:"input_price_per_million_usd,omitempty"`
	OutputPricePerMillionUSD        *float64 `json:"output_price_per_million_usd,omitempty"`
	CacheReadPricePerMillionUSD     *float64 `json:"cache_read_price_per_million_usd,omitempty"`
	CacheWritePricePerMillionUSD    *float64 `json:"cache_write_price_per_million_usd,omitempty"`
	PriceSource                     string   `json:"price_source,omitempty"`
	PriceSourceURL                  string   `json:"price_source_url,omitempty"`
	PriceObservedAt                 string   `json:"price_observed_at,omitempty"`
	SubscriptionAllowanceFactor     *float64 `json:"subscription_allowance_factor,omitempty"`
	SubscriptionAllowanceUnit       string   `json:"subscription_allowance_unit,omitempty"`
	SubscriptionAllowanceBasis      string   `json:"subscription_allowance_basis,omitempty"`
	SubscriptionAllowanceSource     string   `json:"subscription_allowance_source,omitempty"`
	SubscriptionAllowanceSourceURL  string   `json:"subscription_allowance_source_url,omitempty"`
	SubscriptionAllowanceObservedAt string   `json:"subscription_allowance_observed_at,omitempty"`
	QualityStatus                   string   `json:"quality_status,omitempty"`
	QualitySummary                  string   `json:"quality_summary,omitempty"`
	QualitySource                   string   `json:"quality_source,omitempty"`
	QualityObservedAt               string   `json:"quality_observed_at,omitempty"`
	QualitySampleCount              int      `json:"quality_sample_count,omitempty"`
}

// ModelAlias is deliberately generic. Resources decide whether their
// canonical identity is a provider/model slug, a local model ID, or another
// pricing-provider key.
type ModelAlias struct {
	CanonicalModel string `json:"canonical_model"`
	Provider       string `json:"provider,omitempty"`
	// DisplayName is the provider's own model name when it publishes one.
	// Consumers fall back to a humanized canonical id only when it is absent.
	DisplayName string `json:"display_name,omitempty"`
}

type Challenger struct {
	Model      string  `json:"model"`
	SampleRate float64 `json:"sample_rate"`
}

type CatalogProvenance struct {
	Source     string `json:"source"`
	ObservedAt string `json:"observed_at"`
}

// CatalogFreshness is the small, runner-neutral health record used by
// control-plane surfaces. It carries age and policy provenance without
// exposing the resource's role/model vocabulary.
type CatalogFreshness struct {
	Runner     string `json:"runner"`
	Source     string `json:"source,omitempty"`
	ObservedAt string `json:"observed_at,omitempty"`
	AgeDays    int    `json:"age_days"`
	BudgetDays int    `json:"budget_days"`
	Status     string `json:"status"`
	PolicyPath string `json:"policy_path,omitempty"`
	Error      string `json:"error,omitempty"`
}

const DefaultStalenessBudgetDays = 14

type PolicyValidationFinding struct {
	Type     string `json:"type"`
	Severity string `json:"severity"`
	Role     string `json:"role,omitempty"`
	Model    string `json:"model,omitempty"`
	Message  string `json:"message"`
}

type PolicyValidationError struct {
	Code string
	Err  error
}

func (e *PolicyValidationError) Error() string { return e.Code + ": " + e.Err.Error() }
func (e *PolicyValidationError) Unwrap() error { return e.Err }

func catalogStalenessFindings(c CodingRoleCatalog, now time.Time, againstLive bool) []PolicyValidationFinding {
	observed, err := parseObservedAt(c.Provenance.ObservedAt)
	if err != nil {
		return []PolicyValidationFinding{{Type: "invalid_observed_at", Severity: "error", Message: err.Error()}}
	}
	budget := c.StalenessBudgetDays
	if budget <= 0 {
		budget = DefaultStalenessBudgetDays
	}
	age := int(now.Sub(observed).Hours() / 24)
	if age <= budget {
		return nil
	}
	severity := "warning"
	if againstLive && age > budget*2 {
		severity = "error"
	}
	return []PolicyValidationFinding{{Type: "catalog_stale", Severity: severity, Message: fmt.Sprintf("catalog age is %d days; staleness budget is %d days", age, budget)}}
}

func catalogIsHardStale(c CodingRoleCatalog, now time.Time) bool {
	observed, err := parseObservedAt(c.Provenance.ObservedAt)
	if err != nil {
		return true
	}
	budget := c.StalenessBudgetDays
	if budget <= 0 {
		budget = DefaultStalenessBudgetDays
	}
	return now.Sub(observed) > time.Duration(budget*2)*24*time.Hour
}

func parseObservedAt(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, errors.New("provenance.observed_at is required")
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, nil
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, fmt.Errorf("provenance.observed_at must be YYYY-MM-DD or RFC3339: %w", err)
	}
	return parsed.UTC(), nil
}

// ParseObservedAt exposes the catalog timestamp grammar to resource command
// tests without exposing the catalog loader internals.
func ParseObservedAt(value string) (time.Time, error) { return parseObservedAt(value) }

func liveCatalogFindings(c CodingRoleCatalog, live LiveModelCatalog) []PolicyValidationFinding {
	findings := make([]PolicyValidationFinding, 0)
	named := make(map[string]struct{})
	// Excluded models are deliberately named policy vocabulary too. They are
	// not selectable, but reporting them as unnamed live models creates a
	// false drift finding precisely when an operator has documented why a
	// provider model must not be used.
	for _, model := range c.ExcludedModels {
		named[model] = struct{}{}
	}
	for roleName, role := range c.Roles {
		named[role.Model] = struct{}{}
		if !live.Contains(role.Model) && !live.Aliases {
			severity := "warning"
			typ := "unconfirmed_primary_model"
			message := "primary model is not listed by the runner's non-exhaustive catalog; do not infer that it is unavailable"
			if live.Exhaustive {
				severity = "error"
				typ = "missing_primary_model"
				message = "primary model is absent from the runner exhaustive catalog"
			}
			findings = append(findings, PolicyValidationFinding{Type: typ, Severity: severity, Role: roleName, Model: role.Model, Message: message})
		}
		for _, fallback := range role.Fallbacks {
			named[fallback] = struct{}{}
			if !live.Contains(fallback) && !live.Aliases {
				findings = append(findings, PolicyValidationFinding{Type: "missing_fallback_model", Severity: "warning", Role: roleName, Model: fallback, Message: "fallback model is not listed by the runner's non-exhaustive catalog; do not infer that it is unavailable"})
			}
		}
		if role.Challenger != nil {
			named[role.Challenger.Model] = struct{}{}
			if !live.Contains(role.Challenger.Model) && !live.Aliases {
				severity := "warning"
				typ := "unconfirmed_challenger_model"
				message := "challenger model is not listed by the runner's non-exhaustive catalog; do not infer that it is unavailable"
				if live.Exhaustive {
					severity = "error"
					typ = "missing_challenger_model"
					message = "challenger model is absent from the runner exhaustive catalog"
				}
				findings = append(findings, PolicyValidationFinding{Type: typ, Severity: severity, Role: roleName, Model: role.Challenger.Model, Message: message})
			}
		}
	}
	// The interactive default and the usage-mode targets are models a launch
	// can land on without a role, so they get the same availability check. A
	// gap is a finding for the operator, never a reason to refuse a launch.
	unavailable := func(kind, label, model string) {
		if model == "" {
			return
		}
		named[model] = struct{}{}
		if live.Contains(model) || live.Aliases {
			return
		}
		finding := PolicyValidationFinding{Type: "unconfirmed_" + kind, Severity: "warning", Model: model, Message: label + " is not listed by the runner's non-exhaustive catalog; do not infer that it is unavailable"}
		if live.Exhaustive {
			finding.Type, finding.Severity, finding.Message = "missing_"+kind, "error", label+" is absent from the runner exhaustive catalog"
		}
		findings = append(findings, finding)
	}
	if d := c.InteractiveDefault; d != nil {
		unavailable("interactive_default_model", "interactive default model", d.Model)
	}
	if u := c.UsageTiers; u != nil {
		unavailable("usage_tier_model", "usage mode session model", u.SessionModel)
		for _, target := range u.ModelMap {
			unavailable("usage_tier_model", "usage mode target model", target)
		}
	}
	if c.LiveCatalogMode == LiveCatalogCurated {
		return findings
	}
	for _, model := range live.Models {
		if _, ok := named[model]; !ok {
			findings = append(findings, PolicyValidationFinding{Type: "unnamed_live_model", Severity: "warning", Model: model, Message: "runner offers a live model not named by this policy"})
		}
	}
	sort.Slice(findings, func(i, j int) bool {
		return findings[i].Type+findings[i].Role+findings[i].Model < findings[j].Type+findings[j].Role+findings[j].Model
	})
	return findings
}

func loadCodingRoleCatalog(runner, path string) (CodingRoleCatalog, []byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return CodingRoleCatalog{}, nil, fmt.Errorf("read coding role policy %s: %w", path, err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var catalog CodingRoleCatalog
	if err := decoder.Decode(&catalog); err != nil {
		return CodingRoleCatalog{}, nil, fmt.Errorf("parse coding role policy %s: %w", path, err)
	}
	if err := validateCodingRoleCatalog(catalog, runner); err != nil {
		return CodingRoleCatalog{}, nil, fmt.Errorf("invalid coding role policy %s: %w", path, err)
	}
	return catalog, data, nil
}

func validateCodingRoleCatalog(c CodingRoleCatalog, expectedRunner string) error {
	var errs []error
	if c.SchemaVersion != CodingRolePolicySchemaVersion {
		errs = append(errs, fmt.Errorf("schema_version must be %q", CodingRolePolicySchemaVersion))
	}
	if c.Runner != expectedRunner {
		errs = append(errs, fmt.Errorf("runner must be %q", expectedRunner))
	}
	if strings.TrimSpace(c.Provenance.Source) == "" || strings.TrimSpace(c.Provenance.ObservedAt) == "" {
		errs = append(errs, errors.New("provenance.source and provenance.observed_at are required"))
	}
	if _, err := parseObservedAt(c.Provenance.ObservedAt); err != nil {
		errs = append(errs, err)
	}
	seenExcluded := make(map[string]struct{}, len(c.ExcludedModels))
	for _, model := range c.ExcludedModels {
		trimmed := strings.TrimSpace(model)
		if trimmed == "" || trimmed != model {
			errs = append(errs, errors.New("excluded_models must contain trimmed, non-empty values"))
			continue
		}
		key := strings.ToLower(trimmed)
		if _, exists := seenExcluded[key]; exists {
			errs = append(errs, fmt.Errorf("excluded_models contains duplicate %q", model))
		}
		seenExcluded[key] = struct{}{}
	}
	seenRestricted := make(map[string]bool, len(c.RestrictedModels))
	for model, roles := range c.RestrictedModels {
		if model == "" || strings.TrimSpace(model) != model || seenRestricted[strings.ToLower(model)] {
			errs = append(errs, fmt.Errorf("restricted_models requires distinct trimmed model names: %q", model))
		}
		seenRestricted[strings.ToLower(model)] = true
		if len(roles) == 0 {
			errs = append(errs, fmt.Errorf("restricted_models.%s requires at least one role; use excluded_models for a global denial", model))
		}
		seenRoles := make(map[string]bool, len(roles))
		for _, role := range roles {
			if _, exists := c.Roles[role]; !exists || seenRoles[role] {
				errs = append(errs, fmt.Errorf("restricted_models.%s references unknown or duplicate role %q", model, role))
			}
			seenRoles[role] = true
		}
	}
	if d := c.InteractiveDefault; d != nil {
		if _, known := c.ModelAliases[d.Model]; !known {
			errs = append(errs, fmt.Errorf("interactive_default.model %q is not in model_aliases", d.Model))
		}
		if _, excluded := seenExcluded[strings.ToLower(d.Model)]; excluded {
			errs = append(errs, fmt.Errorf("interactive_default.model %q is excluded", d.Model))
		}
		if d.Effort != strings.TrimSpace(d.Effort) {
			errs = append(errs, errors.New("interactive_default.effort must be trimmed"))
		}
	}
	for _, required := range []string{"code.default", "code.fast", "code.smart", "code.cheap"} {
		r, ok := c.Roles[required]
		if !ok {
			errs = append(errs, fmt.Errorf("missing required role %q", required))
			continue
		}
		if strings.TrimSpace(r.Model) == "" || strings.TrimSpace(r.Description) == "" || len(r.Capabilities) == 0 {
			errs = append(errs, fmt.Errorf("role %q requires model, description, and capabilities", required))
		}
	}
	for name, role := range c.Roles {
		if !hasAllowedCodingRoleNamespace(name) {
			errs = append(errs, fmt.Errorf("role %q must use an allowed namespace (code.*, write.*, judgment.*, or inspection.*)", name))
		}
		if strings.TrimSpace(role.Model) == "" {
			errs = append(errs, fmt.Errorf("role %q has an empty model", name))
		}
		if role.Challenger != nil && (strings.TrimSpace(role.Challenger.Model) == "" || role.Challenger.SampleRate < 0 || role.Challenger.SampleRate > 1) {
			errs = append(errs, fmt.Errorf("role %q challenger requires a model and sample_rate between 0 and 1", name))
		}
		for index, declared := range role.Models {
			if declared.Economics == nil {
				continue
			}
			for label, value := range map[string]*float64{
				"input_price_per_million_usd":       declared.Economics.InputPricePerMillionUSD,
				"output_price_per_million_usd":      declared.Economics.OutputPricePerMillionUSD,
				"cache_read_price_per_million_usd":  declared.Economics.CacheReadPricePerMillionUSD,
				"cache_write_price_per_million_usd": declared.Economics.CacheWritePricePerMillionUSD,
				"subscription_allowance_factor":     declared.Economics.SubscriptionAllowanceFactor,
			} {
				if value != nil && *value < 0 {
					errs = append(errs, fmt.Errorf("role %q model %d economics.%s must not be negative", name, index, label))
				}
			}
			for label, observed := range map[string]string{
				"price_observed_at":                  declared.Economics.PriceObservedAt,
				"subscription_allowance_observed_at": declared.Economics.SubscriptionAllowanceObservedAt,
				"quality_observed_at":                declared.Economics.QualityObservedAt,
			} {
				if strings.TrimSpace(observed) == "" {
					continue
				}
				if _, err := parseObservedAt(observed); err != nil {
					errs = append(errs, fmt.Errorf("role %q model %d economics.%s: %w", name, index, label, err))
				}
			}
			if status := strings.TrimSpace(declared.Economics.QualityStatus); status != "" && status != "measured" && status != "inferred" && status != "untested" && status != "unknown" {
				errs = append(errs, fmt.Errorf("role %q model %d economics.quality_status %q is invalid", name, index, status))
			}
		}
	}
	return errors.Join(errs...)
}

func hasAllowedCodingRoleNamespace(name string) bool {
	for _, prefix := range []string{"code.", "write.", "judgment.", "inspection."} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// LoadCodingRoleCatalog returns a validated catalog and its original bytes.
func LoadCodingRoleCatalog(runner, path string) (CodingRoleCatalog, []byte, error) {
	return loadCodingRoleCatalog(runner, path)
}

// CatalogStalenessFindings exposes the shared staleness evaluation to command surfaces.
func CatalogStalenessFindings(c CodingRoleCatalog, now time.Time, againstLive bool) []PolicyValidationFinding {
	return catalogStalenessFindings(c, now, againstLive)
}

// CatalogIsHardStale reports whether the catalog exceeds twice its declared budget.
func CatalogIsHardStale(c CodingRoleCatalog, now time.Time) bool {
	return catalogIsHardStale(c, now)
}

// LiveCatalogFindings exposes the shared live-catalog comparison to command surfaces.
func LiveCatalogFindings(c CodingRoleCatalog, live LiveModelCatalog) []PolicyValidationFinding {
	return liveCatalogFindings(c, live)
}

// ReadCodingRoleCatalog returns a validated resource-owned catalog for
// control-plane readers that need provenance or model resolution. Callers
// still receive the full resource contract; no Agent Manager vocabulary is
// introduced here.
func ReadCodingRoleCatalog(runner, path string) (CodingRoleCatalog, error) {
	catalog, _, err := loadCodingRoleCatalog(runner, path)
	return catalog, err
}

// ReadCatalogFreshness reads only catalog metadata for a health/status view.
// It intentionally uses the same strict loader as policy validation so a
// malformed catalog cannot appear healthy merely because its file exists.
func ReadCatalogFreshness(runner, path string, now time.Time) CatalogFreshness {
	result := CatalogFreshness{Runner: runner, PolicyPath: path, Status: "unknown"}
	catalog, _, err := loadCodingRoleCatalog(runner, path)
	if err != nil {
		result.Status = "invalid"
		result.Error = err.Error()
		return result
	}
	result.Source = catalog.Provenance.Source
	result.ObservedAt = catalog.Provenance.ObservedAt
	result.BudgetDays = catalog.StalenessBudgetDays
	if result.BudgetDays <= 0 {
		result.BudgetDays = DefaultStalenessBudgetDays
	}
	observed, parseErr := parseObservedAt(catalog.Provenance.ObservedAt)
	if parseErr != nil {
		result.Status = "invalid"
		result.Error = parseErr.Error()
		return result
	}
	result.AgeDays = max(0, int(now.Sub(observed).Hours()/24))
	result.Status = "fresh"
	if result.AgeDays > result.BudgetDays {
		result.Status = "stale"
	}
	if result.AgeDays > result.BudgetDays*2 {
		result.Status = "hard_stale"
	}
	return result
}

// ValidateCatalogAgainstLive exposes the same comparison used by
// `policy validate --against-live` to non-CLI safeguards. It returns findings
// as data so callers can preserve the distinction between a measured drift and
// an unavailable measurement.
func ValidateCatalogAgainstLive(ctx context.Context, runner, path string) ([]PolicyValidationFinding, LiveModelCatalog, error) {
	catalog, _, err := loadCodingRoleCatalog(runner, path)
	if err != nil {
		return nil, LiveModelCatalog{}, err
	}
	live, err := DiscoverModels(ctx, runner)
	if err != nil {
		return nil, LiveModelCatalog{}, err
	}
	if !live.IsAuthoritative() {
		return nil, live, fmt.Errorf("%w: source %q", ErrModelCatalogNonAuthoritative, live.Source)
	}
	findings := append([]PolicyValidationFinding{}, catalogStalenessFindings(catalog, time.Now().UTC(), true)...)
	findings = append(findings, liveCatalogFindings(catalog, live)...)
	return findings, live, nil
}
