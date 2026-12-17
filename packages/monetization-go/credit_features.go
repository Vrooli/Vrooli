package monetization

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const creditFeatureManifestPath = ".vrooli/monetization.json"

var gatewayRolePattern = regexp.MustCompile(`^[a-z][a-z0-9._-]*$`)

//go:embed credit-features.generated.json
var embeddedCreditFeatureOwners []byte

func EmbeddedCreditFeatureRegistry() (CreditFeatureRegistry, error) {
	return ParseCreditFeatureRegistry(embeddedCreditFeatureOwners)
}

// CreditFeature is a scenario-owned binding from exact AI Gateway roles to a
// stable LPBS feature identity. It carries no account, token, price, or limit.
type CreditFeature struct {
	ID           string   `json:"id"`
	GatewayRoles []string `json:"gateway_roles"`
}

type CreditFeatureOwner struct {
	Scenario string        `json:"scenario"`
	AppKey   string        `json:"app_key"`
	Feature  CreditFeature `json:"feature"`
}

type CreditFeatureRegistry struct {
	Version  int                  `json:"version"`
	Features []CreditFeatureOwner `json:"features"`
}

type creditFeatureManifest struct {
	AppKey         string          `json:"app_key"`
	CreditFeatures []CreditFeature `json:"credit_features"`
}

// BuildCreditFeatureRegistry compiles role ownership from scenario-authored
// monetization manifests. A role can have only one billing-feature owner.
func BuildCreditFeatureRegistry(root string) (CreditFeatureRegistry, error) {
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "" {
		return CreditFeatureRegistry{}, errors.New("repository root is required")
	}
	children, err := os.ReadDir(filepath.Join(root, "scenarios"))
	if err != nil {
		return CreditFeatureRegistry{}, fmt.Errorf("read scenarios directory: %w", err)
	}
	registry := CreditFeatureRegistry{Version: 1, Features: []CreditFeatureOwner{}}
	seenIDs, seenRoles := map[string]string{}, map[string]string{}
	for _, child := range children {
		if !child.IsDir() {
			continue
		}
		scenario := child.Name()
		if strings.HasPrefix(scenario, ".") {
			continue
		}
		path := filepath.Join(root, "scenarios", scenario, creditFeatureManifestPath)
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return CreditFeatureRegistry{}, fmt.Errorf("read %s: %w", path, err)
		}
		var manifest creditFeatureManifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			return CreditFeatureRegistry{}, fmt.Errorf("parse %s: %w", path, err)
		}
		if len(manifest.CreditFeatures) == 0 {
			continue
		}
		app := strings.TrimSpace(manifest.AppKey)
		if app == "" || app != strings.ToLower(app) || app != scenario {
			return CreditFeatureRegistry{}, fmt.Errorf("%s credit_features require app_key to equal canonical scenario %q", path, scenario)
		}
		for i, feature := range manifest.CreditFeatures {
			if !aiFeatureIDPattern.MatchString(feature.ID) || len(feature.GatewayRoles) == 0 {
				return CreditFeatureRegistry{}, fmt.Errorf("%s credit_features[%d] requires a canonical id and at least one Gateway role", path, i)
			}
			if previous, exists := seenIDs[feature.ID]; exists {
				return CreditFeatureRegistry{}, fmt.Errorf("credit feature %q has two owners: %s and %s", feature.ID, previous, path)
			}
			seenIDs[feature.ID] = path
			roles := append([]string(nil), feature.GatewayRoles...)
			sort.Strings(roles)
			for j, role := range roles {
				if !gatewayRolePattern.MatchString(role) || role != strings.TrimSpace(role) || j > 0 && roles[j-1] == role {
					return CreditFeatureRegistry{}, fmt.Errorf("%s credit feature %q has an invalid or duplicate Gateway role", path, feature.ID)
				}
				if previous, exists := seenRoles[role]; exists {
					return CreditFeatureRegistry{}, fmt.Errorf("Gateway role %q has two credit owners: %s and %s", role, previous, path)
				}
				seenRoles[role] = path
			}
			registry.Features = append(registry.Features, CreditFeatureOwner{Scenario: scenario, AppKey: app, Feature: CreditFeature{ID: feature.ID, GatewayRoles: roles}})
		}
	}
	sort.Slice(registry.Features, func(i, j int) bool {
		if registry.Features[i].Scenario != registry.Features[j].Scenario {
			return registry.Features[i].Scenario < registry.Features[j].Scenario
		}
		return registry.Features[i].Feature.ID < registry.Features[j].Feature.ID
	})
	return registry, nil
}

func ParseCreditFeatureRegistry(raw []byte) (CreditFeatureRegistry, error) {
	var registry CreditFeatureRegistry
	if err := json.Unmarshal(raw, &registry); err != nil || registry.Version != 1 {
		if err == nil {
			err = errors.New("unsupported credit feature registry version")
		}
		return CreditFeatureRegistry{}, fmt.Errorf("parse credit feature registry: %w", err)
	}
	seenIDs, seenRoles := map[string]bool{}, map[string]bool{}
	for _, owner := range registry.Features {
		if owner.Scenario == "" || owner.AppKey != owner.Scenario || owner.AppKey != strings.ToLower(owner.AppKey) || !aiFeatureIDPattern.MatchString(owner.Feature.ID) || len(owner.Feature.GatewayRoles) == 0 || seenIDs[owner.Feature.ID] {
			return CreditFeatureRegistry{}, errors.New("invalid credit feature owner registry entry")
		}
		seenIDs[owner.Feature.ID] = true
		for _, role := range owner.Feature.GatewayRoles {
			if !gatewayRolePattern.MatchString(role) || role != strings.TrimSpace(role) || seenRoles[role] {
				return CreditFeatureRegistry{}, errors.New("invalid or duplicate Gateway role in credit feature owner registry")
			}
			seenRoles[role] = true
		}
	}
	return registry, nil
}

func (r CreditFeatureRegistry) OwnerForRole(role string) (CreditFeatureOwner, bool) {
	role = strings.TrimSpace(role)
	for _, owner := range r.Features {
		for _, ownedRole := range owner.Feature.GatewayRoles {
			if ownedRole == role {
				return owner, true
			}
		}
	}
	return CreditFeatureOwner{}, false
}

func (r CreditFeatureRegistry) OwnerForFeature(id string) (CreditFeatureOwner, bool) {
	for _, owner := range r.Features {
		if owner.Feature.ID == strings.TrimSpace(id) {
			return owner, true
		}
	}
	return CreditFeatureOwner{}, false
}

func RenderCreditFeatureRegistry(registry CreditFeatureRegistry) ([]byte, error) {
	if _, err := ParseCreditFeatureRegistry(mustJSON(registry)); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(registry, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func mustJSON(value any) []byte {
	data, _ := json.Marshal(value)
	return data
}

func CheckCreditFeatureRegistry(root, artifactPath string) error {
	registry, err := BuildCreditFeatureRegistry(root)
	if err != nil {
		return err
	}
	expected, err := RenderCreditFeatureRegistry(registry)
	if err != nil {
		return err
	}
	actual, err := os.ReadFile(artifactPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return errors.New("generated credit feature registry is stale")
	}
	return nil
}
