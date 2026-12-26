// Package browserdeclaration validates public scenario-owned browser profile
// references. Runtime credentials and account assignments live with their owners.
package browserdeclaration

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/vrooli/api-core/internal/jsondocument"
)

// SchemaVersion is the established declaration wire identifier. It does not
// identify a running scenario or select an executable.
const SchemaVersion = "browser-automation-studio.consumer-declaration/v1"

// MaxBytes bounds both the local declaration reader and Connect validation.
const MaxBytes = 1 << 20

var (
	profileKey = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	variable   = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
)

type Declaration struct {
	SchemaVersion string    `json:"schemaVersion"`
	Profiles      []Profile `json:"profiles"`
}

type Profile struct {
	Key              string         `json:"key"`
	WorkflowRef      string         `json:"workflowRef"`
	AllowedVariables []string       `json:"allowedVariables,omitempty"`
	Preferences      map[string]any `json:"preferences,omitempty"`
}

type Result struct{ Issues []string }

func (r Result) Valid() bool { return len(r.Issues) == 0 }

// Validate only returns profiles for valid declarations. Client-facing issues
// use fixed field names and indexes so malformed input cannot leak into logs.
func Validate(raw []byte) (Declaration, Result) {
	doc, err := jsondocument.ParseObject(raw, MaxBytes)
	if err != nil {
		return Declaration{}, Result{Issues: []string{"expected a bounded JSON object with unique fields"}}
	}
	var issues []string
	if doc["schemaVersion"] != SchemaVersion {
		issues = append(issues, "schemaVersion must be "+SchemaVersion)
	}
	if len(doc) != 2 {
		issues = append(issues, "expected only schemaVersion and profiles")
	}
	profiles, _ := doc["profiles"].([]any)
	if len(profiles) == 0 {
		issues = append(issues, "profiles must contain at least one entry")
	}
	declaration := Declaration{SchemaVersion: SchemaVersion}
	keys := map[string]bool{}
	for i, rawProfile := range profiles {
		p, ok := rawProfile.(map[string]any)
		prefix := fmt.Sprintf("profiles[%d]", i)
		if !ok {
			issues = append(issues, prefix+" must be an object")
			continue
		}
		for key := range p {
			switch key {
			case "key", "workflowRef", "allowedVariables", "preferences":
			default:
				issues = append(issues, prefix+" contains an unsupported field")
			}
		}
		profile := Profile{}
		profile.Key, _ = p["key"].(string)
		profile.WorkflowRef, _ = p["workflowRef"].(string)
		if !profileKey.MatchString(profile.Key) {
			issues = append(issues, prefix+".key is invalid")
		}
		if keys[profile.Key] {
			issues = append(issues, prefix+".key must be unique")
		}
		keys[profile.Key] = true
		if strings.TrimSpace(profile.WorkflowRef) == "" {
			issues = append(issues, prefix+".workflowRef is required")
		}
		if supplied, found := p["allowedVariables"]; found {
			names, ok := supplied.([]any)
			if !ok {
				issues = append(issues, prefix+".allowedVariables must be a list")
			}
			seen := map[string]bool{}
			for _, raw := range names {
				name, _ := raw.(string)
				if !variable.MatchString(name) || seen[name] {
					issues = append(issues, prefix+".allowedVariables must contain unique variable names")
					continue
				}
				seen[name] = true
				profile.AllowedVariables = append(profile.AllowedVariables, name)
			}
		}
		if supplied, found := p["preferences"]; found {
			prefs, ok := supplied.(map[string]any)
			if !ok {
				issues = append(issues, prefix+".preferences must be an object")
			}
			for key, value := range prefs {
				if !safePreference(key, value) {
					issues = append(issues, prefix+".preferences must contain only public scalar settings")
				}
			}
			profile.Preferences = prefs
		}
		declaration.Profiles = append(declaration.Profiles, profile)
	}
	if len(issues) > 0 {
		slices.Sort(issues)
		return Declaration{}, Result{Issues: slices.Compact(issues)}
	}
	return declaration, Result{}
}

func safePreference(key string, value any) bool {
	key = strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "", " ", "").Replace(key))
	for _, field := range []string{"cookie", "credential", "password", "secret", "token", "storagestate", "runtimestate", "runtimeprofile", "profileid", "proxy"} {
		if strings.Contains(key, field) {
			return false
		}
	}
	switch value.(type) {
	case string, bool, json.Number:
		return true
	}
	return false
}
