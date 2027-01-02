package generation

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	desktopManifestName    = "desktop.json"
	maxCustomization       = 8 << 10
	maxCustomerDisplayName = 64
)

var desktopColorKeys = [...]string{
	"splashBackgroundStart",
	"splashBackgroundEnd",
	"splashTextColor",
	"splashAccentColor",
}

// Shared presentation defaults. Scenario owners override these through
// ui/desktop/desktop.json; explicit config values still win when they are not
// the shared defaults.
var defaultDesktopStyling = map[string]string{
	"splashBackgroundStart": "#17162f",
	"splashBackgroundEnd":   "#242043",
	"splashTextColor":       "#f8f6ff",
	"splashAccentColor":     "#ffcf70",
}

type desktopManifest struct {
	SchemaVersion *int              `json:"schema_version"`
	DisplayName   *string           `json:"display_name"`
	Styling       map[string]string `json:"styling"`
}

type desktopPresentation struct {
	DisplayName    string
	Styling        map[string]string
	Overrides      map[string]string
	StylingSource  string
	ManifestSHA256 string
	Artwork        desktopArtwork
}

// normalizeCustomerDisplayName validates the optional customer-facing name.
// The value is substituted into template JSON, TS strings and NSIS text, so
// reject characters that those contexts cannot carry safely.
func normalizeCustomerDisplayName(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", fmt.Errorf("display_name must not be blank")
	}
	if utf8.RuneCountInString(trimmed) > maxCustomerDisplayName {
		return "", fmt.Errorf("display_name must be at most %d characters", maxCustomerDisplayName)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || strings.ContainsRune("\"\\{}", r) {
			return "", fmt.Errorf("display_name must be a single line without quotes, backslashes or braces")
		}
	}
	return trimmed, nil
}

func copyDesktopStyling(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

// readDesktopPresentation snapshots the scenario-owned presentation files in
// one directory. Links, unknown fields, invalid colors and unreadable contrast
// fail generation before any output is touched.
func readDesktopPresentation(root, scenario string) (*desktopPresentation, error) {
	presentation := &desktopPresentation{
		Styling:       copyDesktopStyling(defaultDesktopStyling),
		Overrides:     make(map[string]string),
		StylingSource: "default",
	}
	dir, err := openScenarioDesktopDir(root, scenario)
	if os.IsNotExist(err) {
		return presentation, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()

	artwork, err := readDesktopArtworkDir(dir)
	if err != nil {
		return nil, err
	}
	presentation.Artwork = artwork

	data, exists, err := readDesktopManifest(dir)
	if err != nil {
		return nil, err
	}
	if !exists {
		return presentation, nil
	}
	overrides, displayName, err := parseDesktopManifest(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", desktopManifestName, err)
	}
	presentation.DisplayName = displayName
	presentation.Overrides = copyDesktopStyling(overrides)
	for key, value := range overrides {
		presentation.Styling[key] = value
	}
	if err := validateDesktopPalette(presentation.Styling); err != nil {
		return nil, fmt.Errorf("%s: %w", desktopManifestName, err)
	}
	presentation.StylingSource = "custom"
	presentation.ManifestSHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	return presentation, nil
}

func readDesktopManifest(dir *os.Root) ([]byte, bool, error) {
	info, err := dir.Lstat(desktopManifestName)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxCustomization {
		return nil, false, fmt.Errorf("%s must be a regular file of at most %d KiB", desktopManifestName, maxCustomization>>10)
	}
	f, err := dir.Open(desktopManifestName)
	if err != nil {
		return nil, false, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCustomization+1))
	f.Close()
	if err != nil {
		return nil, false, err
	}
	if len(data) > maxCustomization {
		return nil, false, fmt.Errorf("%s exceeds %d KiB", desktopManifestName, maxCustomization>>10)
	}
	return data, true, nil
}

func parseDesktopManifest(data []byte) (map[string]string, string, error) {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var manifest desktopManifest
	if err := decoder.Decode(&manifest); err != nil {
		return nil, "", fmt.Errorf("invalid JSON: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return nil, "", fmt.Errorf("invalid JSON: unexpected trailing content")
	}
	if manifest.SchemaVersion == nil || *manifest.SchemaVersion != 1 {
		return nil, "", fmt.Errorf("schema_version must be 1")
	}
	if manifest.DisplayName == nil && len(manifest.Styling) == 0 {
		return nil, "", fmt.Errorf("styling must set at least one color")
	}
	displayName := ""
	if manifest.DisplayName != nil {
		normalized, err := normalizeCustomerDisplayName(*manifest.DisplayName)
		if err != nil {
			return nil, "", err
		}
		displayName = normalized
	}
	overrides := make(map[string]string, len(manifest.Styling))
	for key, value := range manifest.Styling {
		if !isDesktopColorKey(key) {
			return nil, "", fmt.Errorf("unknown styling field %q", key)
		}
		normalized, ok := normalizeHexColor(value)
		if !ok {
			return nil, "", fmt.Errorf("styling.%s must be a hex color such as #f8fafc", key)
		}
		overrides[key] = normalized
	}
	return overrides, displayName, nil
}

func isDesktopColorKey(key string) bool {
	for _, allowed := range desktopColorKeys {
		if key == allowed {
			return true
		}
	}
	return false
}

func normalizeHexColor(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if len(value) != 4 && len(value) != 7 || !strings.HasPrefix(value, "#") {
		return "", false
	}
	hex := value[1:]
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if _, err := strconv.ParseUint(hex, 16, 24); err != nil {
		return "", false
	}
	return "#" + strings.ToLower(hex), true
}

func parseDesktopColor(value string) (color.NRGBA, error) {
	normalized, ok := normalizeHexColor(value)
	if !ok {
		return color.NRGBA{}, fmt.Errorf("expected a hex color, got %q", value)
	}
	parsed, _ := strconv.ParseUint(normalized[1:], 16, 24)
	return color.NRGBA{R: uint8(parsed >> 16), G: uint8(parsed >> 8), B: uint8(parsed), A: 255}, nil
}

func relativeLuminance(c color.NRGBA) float64 {
	channel := func(value uint8) float64 {
		srgb := float64(value) / 255
		if srgb <= 0.04045 {
			return srgb / 12.92
		}
		return math.Pow((srgb+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
}

func contrastRatio(first, second color.NRGBA) float64 {
	left, right := relativeLuminance(first), relativeLuminance(second)
	if left < right {
		left, right = right, left
	}
	return (left + 0.05) / (right + 0.05)
}

func validateDesktopPalette(styling map[string]string) error {
	parsed := make(map[string]color.NRGBA, len(desktopColorKeys))
	for _, key := range desktopColorKeys {
		value, ok := styling[key]
		if !ok || strings.TrimSpace(value) == "" {
			return fmt.Errorf("styling.%s is required", key)
		}
		normalized, valid := normalizeHexColor(value)
		if !valid {
			return fmt.Errorf("styling.%s must be a hex color such as #f8fafc", key)
		}
		parsed[key] = mustParseDesktopColor(normalized)
	}
	for _, pair := range [][2]string{
		{"splashTextColor", "splashBackgroundStart"},
		{"splashTextColor", "splashBackgroundEnd"},
		{"splashAccentColor", "splashBackgroundStart"},
		{"splashAccentColor", "splashBackgroundEnd"},
	} {
		ratio := contrastRatio(parsed[pair[0]], parsed[pair[1]])
		if ratio < 4.5 {
			return fmt.Errorf("styling.%s must contrast with styling.%s by at least 4.5:1 (got %.1f:1)", pair[0], pair[1], ratio)
		}
	}
	return nil
}

func mustParseDesktopColor(value string) color.NRGBA {
	parsed, _ := parseDesktopColor(value)
	return parsed
}

// applyDesktopPresentation resolves explicit config values, scenario overrides
// and shared defaults into the template-facing configuration.
func applyDesktopPresentation(config *DesktopConfig, presentation *desktopPresentation) error {
	if config.CustomerDisplayName != "" {
		normalized, err := normalizeCustomerDisplayName(config.CustomerDisplayName)
		if err != nil {
			return fmt.Errorf("desktop display_name: %w", err)
		}
		config.CustomerDisplayName = normalized
	} else if presentation.DisplayName != "" {
		config.CustomerDisplayName = presentation.DisplayName
	}
	if config.Styling == nil {
		config.Styling = make(map[string]interface{})
	}
	effective := make(map[string]string, len(desktopColorKeys))
	for _, key := range desktopColorKeys {
		value := presentation.Styling[key]
		raw, exists := config.Styling[key]
		if exists && raw != nil {
			explicit, ok := raw.(string)
			if !ok {
				return fmt.Errorf("desktop styling: styling.%s must be a hex color", key)
			}
			if strings.TrimSpace(explicit) != "" {
				normalized, valid := normalizeHexColor(explicit)
				if !valid {
					return fmt.Errorf("desktop styling: styling.%s must be a hex color such as #f8fafc", key)
				}
				// Analyzer defaults seed config.Styling. They must not mask a
				// scenario override; any other explicit value wins.
				if normalized != defaultDesktopStyling[key] {
					value = normalized
				}
			}
		}
		effective[key] = value
	}
	if err := validateDesktopPalette(effective); err != nil {
		return fmt.Errorf("desktop styling: %w", err)
	}
	for key, value := range effective {
		config.Styling[key] = value
	}
	if config.Window == nil {
		config.Window = make(map[string]interface{})
	}
	background, _ := config.Window["background"].(string)
	if background == "" || background == defaultDesktopStyling["splashBackgroundStart"] {
		config.Window["background"] = effective["splashBackgroundStart"]
	}
	config.Styling["splashArtwork"] = presentation.Artwork[splashPNG] != nil
	return nil
}

func desktopStylingFromConfig(config *DesktopConfig) (map[string]string, error) {
	styling := copyDesktopStyling(defaultDesktopStyling)
	for _, key := range desktopColorKeys {
		if value, ok := config.Styling[key].(string); ok && strings.TrimSpace(value) != "" {
			normalized, valid := normalizeHexColor(value)
			if !valid {
				return nil, fmt.Errorf("styling.%s must be a hex color", key)
			}
			styling[key] = normalized
		}
	}
	if err := validateDesktopPalette(styling); err != nil {
		return nil, err
	}
	return styling, nil
}
