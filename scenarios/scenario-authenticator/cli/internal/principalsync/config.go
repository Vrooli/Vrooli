package principalsync

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/api-core/serviceprincipal"
)

// The two operator-owned settings of scenario-authenticator this engine keeps in
// step with the declarations.
const (
	EnvAudiences = "VROOLI_AUTH_RESOURCE_AUDIENCES"
	EnvProfiles  = "VROOLI_AUTH_SERVICE_PRINCIPALS"
)

// Audience is one registered resource audience.
type Audience struct{ Resource, Audience string }

// Config is scenario-authenticator's service manifest as the engine reads it.
type Config struct {
	Path string
	// Text is the file as read; a rewrite changes only the two settings' values.
	Text         string
	Audiences    []Audience
	Profiles     []serviceprincipal.Profile
	rawAudiences string
	rawProfiles  string
}

// ReadConfig reads the manifest at path. Both settings must be present: the
// engine updates them in place and does not invent the keys.
func ReadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("scenario-authenticator manifest: %w", err)
	}
	return parseConfig(path, string(data))
}

func parseConfig(path, text string) (*Config, error) {
	var manifest struct {
		Environment map[string]string `json:"environment"`
	}
	if err := json.Unmarshal([]byte(text), &manifest); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", path, err)
	}
	cfg := &Config{Path: path, Text: text}
	var ok bool
	if cfg.rawAudiences, ok = manifest.Environment[EnvAudiences]; !ok {
		return nil, fmt.Errorf("%s must set %s (an empty value is fine); the sync updates it in place", path, EnvAudiences)
	}
	if cfg.rawProfiles, ok = manifest.Environment[EnvProfiles]; !ok {
		return nil, fmt.Errorf("%s must set %s (an empty value is fine); the sync updates it in place", path, EnvProfiles)
	}
	cfg.Audiences = parseAudiences(cfg.rawAudiences)
	profiles, err := serviceprincipal.ParseProfiles(cfg.rawProfiles)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", EnvProfiles, err)
	}
	cfg.Profiles = profiles
	return cfg, nil
}

// parseAudiences reads "resource=audience,..." the way the authenticator does:
// empty or malformed entries are ignored.
func parseAudiences(raw string) []Audience {
	var out []Audience
	for _, entry := range strings.Split(raw, ",") {
		resource, audience, ok := strings.Cut(strings.TrimSpace(entry), "=")
		resource, audience = strings.TrimSpace(resource), strings.TrimSpace(audience)
		if ok && resource != "" && audience != "" {
			out = append(out, Audience{Resource: resource, Audience: audience})
		}
	}
	return out
}

func formatAudiences(audiences []Audience) string {
	parts := make([]string, len(audiences))
	for i, a := range audiences {
		parts[i] = a.Resource + "=" + a.Audience
	}
	return strings.Join(parts, ",")
}

func formatProfiles(profiles []serviceprincipal.Profile) (string, error) {
	data, err := marshalCompact(profiles)
	return string(data), err
}

func marshalCompact(v any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buffer.Bytes(), "\n"), nil
}

// rewrite returns the manifest text with the two settings replaced and nothing
// else touched: layout, key order, comments-by-position and the other settings
// stay as they were. It re-reads its own result and refuses to return text that
// does not parse back to exactly the values asked for.
func (c *Config) rewrite(audiences, profiles string) (string, error) {
	text := c.Text
	var err error
	if audiences != c.rawAudiences {
		if text, err = replaceStringValue(text, EnvAudiences, audiences); err != nil {
			return "", err
		}
	}
	if profiles != c.rawProfiles {
		if text, err = replaceStringValue(text, EnvProfiles, profiles); err != nil {
			return "", err
		}
	}
	check, err := parseConfig(c.Path, text)
	if err != nil {
		return "", fmt.Errorf("the rewritten manifest does not parse: %w", err)
	}
	if check.rawAudiences != audiences || check.rawProfiles != profiles {
		return "", errors.New("the rewritten manifest does not hold the intended values; nothing was written")
	}
	return text, nil
}

// replaceStringValue replaces the JSON string value of key, which must appear
// exactly once as a key, leaving every other byte as it was. Locating the value
// by position, not by its text, keeps this independent of how the old value was
// escaped.
func replaceStringValue(text, key, value string) (string, error) {
	needle := `"` + key + `"`
	if strings.Count(text, needle) != 1 {
		return "", fmt.Errorf("could not find %s exactly once in the manifest", key)
	}
	i := strings.Index(text, needle) + len(needle)
	for i < len(text) && (text[i] == ' ' || text[i] == '\t' || text[i] == '\n' || text[i] == '\r') {
		i++
	}
	if i >= len(text) || text[i] != ':' {
		return "", fmt.Errorf("%s is not a key in the manifest", key)
	}
	i++
	for i < len(text) && (text[i] == ' ' || text[i] == '\t' || text[i] == '\n' || text[i] == '\r') {
		i++
	}
	if i >= len(text) || text[i] != '"' {
		return "", fmt.Errorf("%s is not a string in the manifest", key)
	}
	start := i
	for i++; i < len(text); i++ {
		if text[i] == '\\' {
			i++
			continue
		}
		if text[i] == '"' {
			break
		}
	}
	if i >= len(text) {
		return "", fmt.Errorf("the value of %s is not terminated", key)
	}
	literal, err := marshalCompact(value)
	if err != nil {
		return "", err
	}
	return text[:start] + string(literal) + text[i+1:], nil
}
