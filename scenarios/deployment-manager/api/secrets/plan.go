package secrets

import (
	"context"
	"deployment-manager/internal/releasefiles"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/mux"
	repocontract "github.com/vrooli/repo-contract-go"
)

type manifest struct {
	Scenario      string                  `json:"scenario"`
	Tier          string                  `json:"tier"`
	GeneratedAt   time.Time               `json:"generated_at"`
	Resources     []string                `json:"resources"`
	Secrets       []DeploymentSecretEntry `json:"secrets"`
	BundleSecrets []BundleSecretPlan      `json:"bundle_secrets"`
	Summary       struct {
		Total       int            `json:"total_secrets"`
		Strategized int            `json:"strategized_secrets"`
		Missing     int            `json:"requires_action"`
		Counts      map[string]int `json:"strategy_breakdown"`
	} `json:"summary"`
}
type declaration struct {
	DeploymentSecretEntry
	Tiers map[string]struct {
		Strategy  string          `json:"handling_strategy"`
		Fallback  string          `json:"fallback_strategy"`
		Input     bool            `json:"requires_user_input"`
		Prompt    *PromptMetadata `json:"prompt"`
		Generator map[string]any  `json:"generator_template"`
		Hints     map[string]any  `json:"bundle_hints"`
	} `json:"tiers"`
}
type service struct {
	Dependencies struct {
		Resources map[string]struct {
			Enabled *bool `json:"enabled"`
		} `json:"resources"`
	} `json:"dependencies"`
	credentialManifest
}
type credentialManifest struct {
	Credentials struct {
		Descriptors []struct {
			Env       string `json:"env"`
			LogicalID string `json:"logical_id"`
			Field     string `json:"field"`
		} `json:"descriptors"`
	} `json:"credentials"`
}

var validName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)
var invalidName = errors.New("invalid scenario, tier or resource")

func readJSON(root, path string, out any) error {
	data, err := releasefiles.Read(root, path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func plan(ctx context.Context, scenario, tier string, requested []string, optional bool) (*manifest, error) {
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return nil, err
	}
	return buildPlan(ctx, root, scenario, tier, requested, optional)
}
func buildPlan(ctx context.Context, root, scenario, tier string, requested []string, optional bool) (*manifest, error) {
	if tier == "" {
		tier = "tier-2-desktop"
	}
	if !validName.MatchString(scenario) || !validName.MatchString(tier) {
		return nil, invalidName
	}
	dir := filepath.Join(root, "scenarios", scenario, ".vrooli")
	var app service
	if err := readJSON(root, filepath.Join(dir, "service.json"), &app); err != nil {
		return nil, err
	}
	resources := map[string]bool{}
	for name, dep := range app.Dependencies.Resources {
		if dep.Enabled == nil || *dep.Enabled {
			resources[name] = true
		}
	}
	for _, r := range requested {
		if name := strings.TrimSpace(r); name != "" {
			resources[name] = true
		}
	}
	result := &manifest{Scenario: scenario, Tier: tier, GeneratedAt: time.Now().UTC(), Resources: []string{}, Secrets: []DeploymentSecretEntry{}}
	result.Summary.Counts = map[string]int{}
	for r := range resources {
		if !validName.MatchString(r) {
			return nil, invalidName
		}
		result.Resources = append(result.Resources, r)
	}
	sort.Strings(result.Resources)
	ids := make(map[string]bool)
	for _, name := range append(result.Resources, "") {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := dir
		var owner credentialManifest
		if name != "" {
			path = filepath.Join(root, "resources", name)
			if err := readJSON(root, filepath.Join(path, "resource.json"), &owner); errors.Is(err, os.ErrNotExist) {
				path = filepath.Join(root, "scenarios", "deployment-manager", ".vrooli", "external-resources", name)
			} else if err != nil {
				return nil, err
			}
		} else {
			name = scenario
		}
		var rules []declaration
		if err := readJSON(root, filepath.Join(path, "deployment-secrets.json"), &rules); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		for _, rule := range rules {
			if !optional && !rule.Required {
				continue
			}
			e, err := rule.resolve(name, tier, &owner, &app.credentialManifest)
			if err != nil {
				return nil, err
			}
			if ids[e.ID] {
				return nil, errors.New("duplicate deployment secret identifier")
			}
			ids[e.ID] = true
			result.Summary.Total++
			if e.HandlingStrategy == "unspecified" {
				result.Summary.Missing++
			} else {
				result.Summary.Strategized++
				result.Summary.Counts[e.HandlingStrategy]++
			}
			result.Secrets = append(result.Secrets, e)
		}
	}
	result.BundleSecrets = NewBundlePlanBuilder().DeriveBundlePlans(result.Secrets)
	return result, nil
}

func (rule declaration) resolve(name, tier string, owner, app *credentialManifest) (DeploymentSecretEntry, error) {
	e := rule.DeploymentSecretEntry
	if strings.TrimSpace(e.SecretKey) == "" {
		return e, errors.New("empty deployment secret key")
	}
	e.ResourceName = name
	if e.ID == "" {
		e.ID = strings.ToLower(name + "_" + e.SecretKey)
	}
	for _, source := range []*credentialManifest{owner, app} {
		if e.LogicalID != "" {
			break
		}
		for _, d := range source.Credentials.Descriptors {
			if strings.EqualFold(e.SecretKey, d.Env) && d.LogicalID != "" {
				e.LogicalID = d.LogicalID
				e.Field = d.Field
				if e.Field == "" {
					e.Field = "value"
				}
				break
			}
		}
	}
	if rule.Tiers != nil {
		e.TierStrategies = map[string]string{}
		for k, v := range rule.Tiers {
			e.TierStrategies[k] = v.Strategy
		}
		if v, ok := rule.Tiers[tier]; ok {
			e.HandlingStrategy = v.Strategy
			e.FallbackStrategy = v.Fallback
			e.RequiresUserInput = v.Input
			e.Prompt = v.Prompt
			e.GeneratorTemplate = v.Generator
			e.BundleHints = v.Hints
		}
	}

	switch e.HandlingStrategy {
	case "":
		e.HandlingStrategy = "unspecified"
	case "unspecified", "generate", "strip", "prompt", "delegate":
	default:
		return e, errors.New("unknown deployment strategy")
	}
	return e, nil
}

// ServePlan returns declaration metadata only. No credential store is consulted.
func ServePlan(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	m, err := plan(r.Context(), mux.Vars(r)["scenario"], q.Get("tier"), strings.Split(q.Get("resources"), ","), q.Get("include_optional") == "true")
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, invalidName) {
			status = http.StatusBadRequest
		} else if errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
		}
		http.Error(w, "cannot read deployment declarations", status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(m)
}
