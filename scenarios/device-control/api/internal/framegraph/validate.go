package framegraph

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
)

// DecodeNodeConfig strictly decodes one agentgraph node config.
func DecodeNodeConfig(node agentgraph.NodeSpec, target any) error {
	config := node.Config
	if config == nil {
		config = map[string]any{}
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("node %q config: %w", node.ID, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("node %q config: %w", node.ID, err)
	}
	return nil
}

// EmptyNodeConfig rejects any config key on a node that takes none.
func EmptyNodeConfig(node agentgraph.NodeSpec) error {
	return DecodeNodeConfig(node, &struct{}{})
}

func intInRange(value *int, name string, min, max int) error {
	if value == nil {
		return nil
	}
	if *value < min || *value > max {
		return fmt.Errorf("%s must be between %d and %d", name, min, max)
	}
	return nil
}

// ValidLogicalPoint reports whether x,y is finite and inside 800x600.
func ValidLogicalPoint(x, y float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0) && !math.IsNaN(y) && !math.IsInf(y, 0) &&
		x >= 0 && x <= LogicalWidth && y >= 0 && y <= LogicalHeight
}

func validateColorOffset(offset []float64) error {
	if len(offset) != 2 {
		return fmt.Errorf("offset must contain [x, y]")
	}
	if math.IsNaN(offset[0]) || math.IsInf(offset[0], 0) || math.IsNaN(offset[1]) || math.IsInf(offset[1], 0) {
		return fmt.Errorf("offset coordinates must be finite")
	}
	return nil
}

// ValidateColorPredicate validates a bounded color predicate.
func ValidateColorPredicate(predicate ColorPredicate) error {
	if predicate.MinRed == nil && predicate.MaxRed == nil &&
		predicate.MinGreen == nil && predicate.MaxGreen == nil &&
		predicate.MinBlue == nil && predicate.MaxBlue == nil &&
		predicate.MinRedOverGreen == 0 && predicate.MinRedOverBlue == 0 && predicate.MinGreenOverRed == 0 && predicate.MinGreenOverBlue == 0 &&
		predicate.MinBlueOverRed == 0 && predicate.MinBlueOverGreen == 0 {
		return fmt.Errorf("color detector predicate requires at least one threshold")
	}
	for name, value := range map[string]*int{
		"min_red": predicate.MinRed, "max_red": predicate.MaxRed,
		"min_green": predicate.MinGreen, "max_green": predicate.MaxGreen,
		"min_blue": predicate.MinBlue, "max_blue": predicate.MaxBlue,
	} {
		if err := intInRange(value, name, 0, 255); err != nil {
			return err
		}
	}
	for name, pair := range map[string][2]*int{
		"red":   {predicate.MinRed, predicate.MaxRed},
		"green": {predicate.MinGreen, predicate.MaxGreen},
		"blue":  {predicate.MinBlue, predicate.MaxBlue},
	} {
		if pair[0] != nil && pair[1] != nil && *pair[0] > *pair[1] {
			return fmt.Errorf("%s min threshold exceeds max threshold", name)
		}
	}
	for name, value := range map[string]int{
		"min_red_over_green":  predicate.MinRedOverGreen,
		"min_green_over_red":  predicate.MinGreenOverRed,
		"min_green_over_blue": predicate.MinGreenOverBlue,
		"min_blue_over_red":   predicate.MinBlueOverRed,
		"min_blue_over_green": predicate.MinBlueOverGreen,
	} {
		if value < 0 || value > 255 {
			return fmt.Errorf("%s must be between 0 and 255", name)
		}
	}
	return nil
}

// ValidateColorDetectorConfig validates detector.color config.
func ValidateColorDetectorConfig(cfg ColorDetectorConfig) error {
	if len(cfg.Regions) == 0 {
		return fmt.Errorf("color detector requires at least one region")
	}
	if len(cfg.Regions) > 64 {
		return fmt.Errorf("color detector has %d regions; the bound is 64", len(cfg.Regions))
	}
	if err := ValidateColorPredicate(cfg.Predicate); err != nil {
		return err
	}
	for index, region := range cfg.Regions {
		if len(region.Center) != 2 || !ValidLogicalPoint(region.Center[0], region.Center[1]) {
			return fmt.Errorf("region %d center must be [x,y] inside 800x600", index+1)
		}
		offsets := region.Offsets
		if len(offsets) == 0 {
			offsets = [][]float64{{0, 0}}
		}
		if len(offsets) > 64 {
			return fmt.Errorf("region %d has %d offsets; the bound is 64", index+1, len(offsets))
		}
		for offsetIndex, offset := range offsets {
			if err := validateColorOffset(offset); err != nil {
				return fmt.Errorf("region %d offset %d: %w", index+1, offsetIndex+1, err)
			}
		}
		minMatches := region.MinMatches
		if minMatches == 0 {
			minMatches = 1
		}
		if minMatches < 0 || minMatches > len(offsets) {
			return fmt.Errorf("region %d min_matches must be between 1 and %d", index+1, len(offsets))
		}
	}
	return nil
}

// ValidateReactivePolicyConfig validates policy.reactive config.
func ValidateReactivePolicyConfig(cfg ReactivePolicyConfig) error {
	if len(cfg.Click) != 0 {
		if len(cfg.Click) != 2 || !ValidLogicalPoint(cfg.Click[0], cfg.Click[1]) {
			return fmt.Errorf("policy.reactive click must be [x,y] inside 800x600")
		}
	}
	if cfg.CooldownMS < 0 || cfg.CooldownMS > 10000 {
		return fmt.Errorf("policy.reactive cooldown_ms must be between 0 and 10000")
	}
	return nil
}

func validateROI(roi []float64, name string) error {
	if len(roi) != 0 {
		if len(roi) != 4 {
			return fmt.Errorf("%s roi must be [x,y,width,height]", name)
		}
		for _, value := range roi {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return fmt.Errorf("%s roi values must be finite", name)
			}
		}
		if roi[0] < 0 || roi[1] < 0 || roi[2] <= 0 || roi[3] <= 0 || roi[0]+roi[2] > LogicalWidth || roi[1]+roi[3] > LogicalHeight {
			return fmt.Errorf("%s roi must fit inside 800x600", name)
		}
	}
	return nil
}

// ValidateBlobDetectorConfig validates detector.blob config.
func ValidateBlobDetectorConfig(cfg BlobDetectorConfig) error {
	if err := ValidateColorPredicate(cfg.Predicate); err != nil {
		return err
	}
	if cfg.Stride == 0 {
		cfg.Stride = 8
	}
	if cfg.Stride < 2 || cfg.Stride > 40 {
		return fmt.Errorf("blob detector stride must be between 2 and 40")
	}
	if err := validateROI(cfg.ROI, "blob detector"); err != nil {
		return err
	}
	if cfg.MinPixels == 0 {
		cfg.MinPixels = 4
	}
	if cfg.MinPixels < 1 || cfg.MinPixels > 10000 {
		return fmt.Errorf("blob detector min_pixels must be between 1 and 10000")
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Select)) {
	case "", "largest", "leftmost", "rightmost", "topmost", "bottommost":
	default:
		return fmt.Errorf("blob detector select must be largest, leftmost, rightmost, topmost or bottommost")
	}
	return nil
}

// ValidateGapDetectorConfig validates detector.gap config.
func ValidateGapDetectorConfig(cfg GapDetectorConfig) error {
	if err := ValidateColorPredicate(cfg.Predicate); err != nil {
		return err
	}
	if cfg.Stride == 0 {
		cfg.Stride = 4
	}
	if cfg.Stride < 2 || cfg.Stride > 40 {
		return fmt.Errorf("gap detector stride must be between 2 and 40")
	}
	if err := validateROI(cfg.ROI, "gap detector"); err != nil {
		return err
	}
	if cfg.MinPixels == 0 {
		cfg.MinPixels = 4
	}
	if cfg.MinPixels < 1 || cfg.MinPixels > 10000 {
		return fmt.Errorf("gap detector min_pixels must be between 1 and 10000")
	}
	if math.IsNaN(cfg.AfterX) || math.IsInf(cfg.AfterX, 0) || cfg.AfterX < 0 || cfg.AfterX > LogicalWidth {
		return fmt.Errorf("gap detector after_x must be between 0 and 800")
	}
	if cfg.Skip < 0 || cfg.Skip > 3 {
		return fmt.Errorf("gap detector skip must be between 0 and 3")
	}
	return nil
}

// ValidateTrackerConfig validates tracker.linear config.
func ValidateTrackerConfig(cfg TrackerConfig) error {
	if cfg.Smoothing != nil && (math.IsNaN(*cfg.Smoothing) || math.IsInf(*cfg.Smoothing, 0) || *cfg.Smoothing < 0 || *cfg.Smoothing > 1) {
		return fmt.Errorf("tracker smoothing must be between 0 and 1")
	}
	if cfg.HorizonMS < 0 || cfg.HorizonMS > 1000 {
		return fmt.Errorf("tracker horizon_ms must be between 0 and 1000")
	}
	if cfg.ResetDistance < 0 || cfg.ResetDistance > 800 {
		return fmt.Errorf("tracker reset_distance must be between 0 and 800")
	}
	if cfg.StaleMS < 0 || cfg.StaleMS > 5000 {
		return fmt.Errorf("tracker stale_ms must be between 0 and 5000")
	}
	return nil
}

// ValidateTrackerPolicyConfig validates policy.tracker config.
func ValidateTrackerPolicyConfig(cfg TrackerPolicyConfig) error {
	target := strings.ToLower(strings.TrimSpace(cfg.Target))
	if target != "" && target != "observed" && target != "predicted" {
		return fmt.Errorf("policy.tracker target must be observed or predicted")
	}
	if cfg.MinSamples < 0 || cfg.MinSamples > 100 {
		return fmt.Errorf("policy.tracker min_samples must be between 0 and 100")
	}
	if cfg.CooldownMS < 0 || cfg.CooldownMS > 10000 {
		return fmt.Errorf("policy.tracker cooldown_ms must be between 0 and 10000")
	}
	return nil
}

// ValidateOCRConfig validates observer.ocr config.
func ValidateOCRConfig(cfg OCRConfig) error {
	if err := validateROI(cfg.ROI, "observer.ocr"); err != nil {
		return err
	}
	language := strings.TrimSpace(cfg.Language)
	if language == "" {
		language = "eng"
	}
	if len(language) > 32 {
		return fmt.Errorf("observer.ocr language must be at most 32 characters")
	}
	for _, char := range language {
		if !((char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '+' || char == '_' || char == '-') {
			return fmt.Errorf("observer.ocr language contains unsupported character %q", char)
		}
	}
	if cfg.PSM != 0 && (cfg.PSM < 0 || cfg.PSM > 13) {
		return fmt.Errorf("observer.ocr psm must be between 0 and 13")
	}
	if cfg.Scale != 0 && (cfg.Scale < 1 || cfg.Scale > 4) {
		return fmt.Errorf("observer.ocr scale must be between 1 and 4")
	}
	if math.IsNaN(cfg.MinConfidence) || math.IsInf(cfg.MinConfidence, 0) || cfg.MinConfidence < 0 || cfg.MinConfidence > 100 {
		return fmt.Errorf("observer.ocr min_confidence must be between 0 and 100")
	}
	if cfg.TimeoutMS != 0 && (cfg.TimeoutMS < 100 || cfg.TimeoutMS > 30000) {
		return fmt.Errorf("observer.ocr timeout_ms must be between 100 and 30000")
	}
	return nil
}

// ValidateTextPolicyConfig validates policy.text config.
func ValidateTextPolicyConfig(cfg TextPolicyConfig) error {
	if len(cfg.Focus) != 0 {
		if len(cfg.Focus) != 2 || !ValidLogicalPoint(cfg.Focus[0], cfg.Focus[1]) {
			return fmt.Errorf("policy.text focus must be [x,y] inside 800x600")
		}
	}
	normalize := strings.ToLower(strings.TrimSpace(cfg.Normalize))
	if normalize != "" && normalize != "trim" && normalize != "collapse" {
		return fmt.Errorf("policy.text normalize must be trim or collapse")
	}
	if cfg.MaxChars < 0 || cfg.MaxChars > 2000 {
		return fmt.Errorf("policy.text max_chars must be between 1 and 2000")
	}
	return nil
}

// NormalizeFrameKey canonicalizes a supported logical frame key.
func NormalizeFrameKey(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "arrowup", "up":
		return "ArrowUp", nil
	case "arrowdown", "down":
		return "ArrowDown", nil
	case "arrowleft", "left":
		return "ArrowLeft", nil
	case "arrowright", "right":
		return "ArrowRight", nil
	case "space", " ":
		return "Space", nil
	case "enter":
		return "Enter", nil
	case "escape", "esc":
		return "Escape", nil
	default:
		return "", fmt.Errorf("frame key %q is not supported", raw)
	}
}

// ValidateControlPolicyConfig validates policy.control config.
func ValidateControlPolicyConfig(cfg ControlPolicyConfig) error {
	axis := strings.ToLower(strings.TrimSpace(cfg.Axis))
	if axis == "" {
		axis = "y"
	}
	if axis != "x" && axis != "y" {
		return fmt.Errorf("policy.control axis must be x or y")
	}
	if math.IsNaN(cfg.Deadband) || math.IsInf(cfg.Deadband, 0) || cfg.Deadband < 0 || cfg.Deadband > 400 {
		return fmt.Errorf("policy.control deadband must be between 0 and 400")
	}
	if math.IsNaN(cfg.MaxDelta) || math.IsInf(cfg.MaxDelta, 0) || cfg.MaxDelta < 0 || cfg.MaxDelta > 2000 {
		return fmt.Errorf("policy.control max_delta must be between 0 and 2000")
	}
	if cfg.MaxDelta > 0 && cfg.MaxDelta <= cfg.Deadband {
		return fmt.Errorf("policy.control max_delta must be greater than deadband")
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Trigger)) {
	case "", "both", "positive", "negative":
	default:
		return fmt.Errorf("policy.control trigger must be both, positive or negative")
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Actuator)) {
	case "", "observed", "predicted":
	default:
		return fmt.Errorf("policy.control actuator must be observed or predicted")
	}
	if math.IsNaN(cfg.PreviewBias) || math.IsInf(cfg.PreviewBias, 0) || cfg.PreviewBias < 0 || cfg.PreviewBias > 400 {
		return fmt.Errorf("policy.control preview_bias must be between 0 and 400")
	}
	negative := strings.TrimSpace(cfg.NegativeKey)
	if negative == "" {
		if axis == "x" {
			negative = "ArrowLeft"
		} else {
			negative = "ArrowUp"
		}
	}
	positive := strings.TrimSpace(cfg.PositiveKey)
	if positive == "" {
		if axis == "x" {
			positive = "ArrowRight"
		} else {
			positive = "ArrowDown"
		}
	}
	normalizedNegative, err := NormalizeFrameKey(negative)
	if err != nil {
		return fmt.Errorf("policy.control negative_key: %w", err)
	}
	normalizedPositive, err := NormalizeFrameKey(positive)
	if err != nil {
		return fmt.Errorf("policy.control positive_key: %w", err)
	}
	if normalizedNegative == normalizedPositive {
		return fmt.Errorf("policy.control negative_key and positive_key must differ")
	}
	if cfg.CooldownMS < 0 || cfg.CooldownMS > 1000 {
		return fmt.Errorf("policy.control cooldown_ms must be between 0 and 1000")
	}
	return nil
}
