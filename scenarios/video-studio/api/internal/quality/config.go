// Package quality owns Video Studio's production snapshots, structured review
// findings, propagation flags, trust summaries and guidance postures.
package quality

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Facet struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type RootCauseClass struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Owner string `json:"owner,omitempty"`
}

type ResearchMode struct {
	Label     string `json:"label"`
	Directive string `json:"directive"`
}

type Posture struct {
	Label                 string `json:"label"`
	Summary               string `json:"summary"`
	UseWhen               string `json:"use_when"`
	Directive             string `json:"directive"`
	PromptTemplate        string `json:"prompt_template"`
	AllowApproachOverride bool   `json:"allow_approach_override"`
}

type PropagationRule struct {
	Feature string  `json:"feature"`
	Label   string  `json:"label"`
	Weight  float64 `json:"weight"`
	Anchor  bool    `json:"anchor"`
}

type PropagationConfig struct {
	MinScore float64                      `json:"min_score"`
	Note     string                       `json:"note,omitempty"`
	Rules    map[string][]PropagationRule `json:"rules"`
}

type AutoFlagConfig struct {
	Enabled               bool     `json:"enabled"`
	MinSeverities         []string `json:"min_severities"`
	MinScore              float64  `json:"min_score"`
	TargetStages          []string `json:"target_stages"`
	TargetVersionStatuses []string `json:"target_version_statuses"`
	Note                  string   `json:"note,omitempty"`
}

type GuidanceDefaults struct {
	CoreSkills              []string `json:"core_skills"`
	IncludeCapabilitySkills bool     `json:"include_capability_skills"`
	IncludeFormatSkill      bool     `json:"include_format_skill"`
	FormatSkillPrefix       string   `json:"format_skill_prefix"`
}

type Config struct {
	SchemaVersion    int                     `json:"schema_version"`
	Owner            string                  `json:"owner"`
	Note             string                  `json:"note,omitempty"`
	DefaultResearch  string                  `json:"default_research"`
	ResearchModes    map[string]ResearchMode `json:"research_modes"`
	DefaultPosture   string                  `json:"default_posture"`
	Facets           []Facet                 `json:"facets"`
	FindingKinds     []Option                `json:"finding_kinds"`
	Severities       []Option                `json:"severities"`
	Decisions        []Option                `json:"decisions"`
	Statuses         []Option                `json:"statuses"`
	FlagStatuses     []Option                `json:"flag_statuses"`
	RootCauseClasses []RootCauseClass        `json:"root_cause_classes"`
	Postures         map[string]Posture      `json:"postures"`
	GuidanceDefaults GuidanceDefaults        `json:"guidance_defaults"`
	Invariants       []string                `json:"invariants"`
	TrustStates      []Option                `json:"trust_states"`
	Propagation      PropagationConfig       `json:"propagation"`
	AutoFlag         AutoFlagConfig          `json:"auto_flag"`
	raw              map[string]any          `json:"-"`
	FacetIDs         map[string]bool         `json:"-"`
	FindingKindIDs   map[string]bool         `json:"-"`
	SeverityIDs      map[string]bool         `json:"-"`
	DecisionIDs      map[string]bool         `json:"-"`
	StatusIDs        map[string]bool         `json:"-"`
	FlagStatusIDs    map[string]bool         `json:"-"`
	RootCauseIDs     map[string]bool         `json:"-"`
	TrustStateIDs    map[string]bool         `json:"-"`
}

func (c *Config) UnmarshalJSON(data []byte) error {
	type alias Config
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*c = Config(a)
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err == nil {
		c.raw = raw
	}
	return nil
}

func (c *Config) initialise() {
	c.FacetIDs = setFacet(c.Facets)
	c.FindingKindIDs = setOption(c.FindingKinds)
	c.SeverityIDs = setOption(c.Severities)
	c.DecisionIDs = setOption(c.Decisions)
	c.StatusIDs = setOption(c.Statuses)
	c.FlagStatusIDs = setOption(c.FlagStatuses)
	c.TrustStateIDs = setOption(c.TrustStates)
	c.RootCauseIDs = map[string]bool{}
	for _, item := range c.RootCauseClasses {
		if item.ID != "" {
			c.RootCauseIDs[item.ID] = true
		}
	}
}

func setFacet(items []Facet) map[string]bool {
	out := map[string]bool{}
	for _, item := range items {
		if item.ID != "" {
			out[item.ID] = true
		}
	}
	return out
}

func setOption(items []Option) map[string]bool {
	out := map[string]bool{}
	for _, item := range items {
		if item.ID != "" {
			out[item.ID] = true
		}
	}
	return out
}

// Raw returns the decoded config map for the quality API's config endpoint.
func (c *Config) Raw() map[string]any {
	if c.raw != nil {
		return c.raw
	}
	raw, _ := json.Marshal(c)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func Load(path string) (*Config, error) {
	resolved := strings.TrimSpace(path)
	if resolved == "" {
		resolved = os.Getenv("VIDEO_STUDIO_QUALITY_CONFIG")
	}
	if resolved == "" {
		found, err := findConfigPath()
		if err != nil {
			return nil, err
		}
		resolved = found
	}
	raw, err := os.ReadFile(resolved)
	if err != nil {
		return nil, fmt.Errorf("read quality config %s: %w", resolved, err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse quality config %s: %w", resolved, err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid quality config %s: %w", resolved, err)
	}
	cfg.initialise()
	return &cfg, nil
}

func (c *Config) Validate() error {
	if c.SchemaVersion != 1 {
		return fmt.Errorf("schema_version must be 1")
	}
	if _, ok := c.ResearchModes[c.DefaultResearch]; !ok {
		return fmt.Errorf("default_research %q is not defined in research_modes", c.DefaultResearch)
	}
	for key, mode := range c.ResearchModes {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(mode.Label) == "" || strings.TrimSpace(mode.Directive) == "" {
			return fmt.Errorf("invalid research mode %q", key)
		}
	}
	if len(c.Postures) == 0 {
		return fmt.Errorf("postures must not be empty")
	}
	if _, ok := c.Postures[c.DefaultPosture]; !ok {
		return fmt.Errorf("default_posture %q is not defined in postures", c.DefaultPosture)
	}
	checks := []struct {
		name  string
		count int
	}{
		{"facets", len(c.Facets)}, {"finding_kinds", len(c.FindingKinds)},
		{"severities", len(c.Severities)}, {"decisions", len(c.Decisions)},
		{"statuses", len(c.Statuses)}, {"flag_statuses", len(c.FlagStatuses)},
		{"root_cause_classes", len(c.RootCauseClasses)}, {"trust_states", len(c.TrustStates)},
	}
	for _, check := range checks {
		if check.count == 0 {
			return fmt.Errorf("%s must not be empty", check.name)
		}
	}
	if _, ok := c.Postures["unrecorded"]; !ok {
		return fmt.Errorf("postures must include unrecorded")
	}
	for _, posture := range []string{"strict", "adaptive", "open", "unrecorded"} {
		p, ok := c.Postures[posture]
		if !ok {
			return fmt.Errorf("postures must include %q", posture)
		}
		if strings.TrimSpace(p.Directive) == "" || strings.TrimSpace(p.PromptTemplate) == "" {
			return fmt.Errorf("posture %q requires directive and prompt_template", posture)
		}
	}
	if c.Propagation.MinScore <= 0 {
		return fmt.Errorf("propagation.min_score must be positive")
	}
	if len(c.Propagation.Rules) == 0 {
		return fmt.Errorf("propagation.rules must not be empty")
	}
	if _, ok := c.Propagation.Rules["default"]; !ok {
		return fmt.Errorf("propagation.rules must include a default rule set")
	}
	return nil
}

func (c *Config) RulesForFacet(facet string) []PropagationRule {
	if rules, ok := c.Propagation.Rules[facet]; ok && len(rules) > 0 {
		return rules
	}
	return c.Propagation.Rules["default"]
}

func (c *Config) PostureDirective(name string) string {
	if name == "" {
		return c.Postures["unrecorded"].Directive
	}
	if p, ok := c.Postures[name]; ok {
		return p.Directive
	}
	return c.Postures["unrecorded"].Directive
}

func findConfigPath() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := cwd
	for i := 0; i < 8; i++ {
		for _, candidate := range []string{
			filepath.Join(dir, "config", "quality.json"),
			filepath.Join(dir, "scenarios", "video-studio", "config", "quality.json"),
		} {
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				return candidate, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if exe, exeErr := os.Executable(); exeErr == nil {
		dir = filepath.Dir(exe)
		for i := 0; i < 8; i++ {
			candidate := filepath.Join(dir, "config", "quality.json")
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				return candidate, nil
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", fmt.Errorf("config/quality.json not found (set VIDEO_STUDIO_QUALITY_CONFIG)")
}
