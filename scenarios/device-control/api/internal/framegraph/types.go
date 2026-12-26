package framegraph

const (
	ObserverFrame  = "observer.frame"
	ObserverOCR    = "observer.ocr"
	DetectorColor  = "detector.color"
	DetectorBlob   = "detector.blob"
	DetectorGap    = "detector.gap"
	TrackerLinear  = "tracker.linear"
	PolicyReactive = "policy.reactive"
	PolicyTracker  = "policy.tracker"
	PolicyControl  = "policy.control"
	PolicyText     = "policy.text"

	LogicalWidth  = 800.0
	LogicalHeight = 600.0
)

// Package framegraph holds the domain-neutral, pixel-only graph components
// shared by benchmark frame graphs and live agent graphs. Components observe
// a normalized 800x600 logical frame, detect/track visual targets and produce
// typed action maps; callers decide how to execute those actions.

// ComponentInfo is one queryable component type in the shared frame vocabulary.
type ComponentInfo struct {
	Type        string `json:"type"`
	Family      string `json:"family"`
	Description string `json:"description"`
}

// Components returns the shared pixel-only component vocabulary.
func Components() []ComponentInfo {
	return []ComponentInfo{
		{Type: ObserverFrame, Family: "observation", Description: "Capture the current frame as an image observation with width and height."},
		{Type: ObserverOCR, Family: "perception", Description: "Run local tesseract OCR over a bounded frame ROI, returning normalized text, lines, word boxes and confidence; requires one observer.frame input and optional config roi, language, psm, scale, min_confidence, timeout_ms."},
		{Type: DetectorColor, Family: "perception", Description: "Scan declared regions/offsets in a frame for a color predicate and return the first matching center; requires one observer.frame input and config regions/predicate."},
		{Type: DetectorBlob, Family: "perception", Description: "Scan a bounded frame ROI for connected color-matching pixel components and return the selected blob centroid/bbox/area (select largest|leftmost|rightmost|topmost|bottommost, default largest); requires one observer.frame input and config predicate (optional stride, roi, min_pixels, select)."},
		{Type: DetectorGap, Family: "perception", Description: "Scan vertical columns in a bounded frame ROI for a vertical gap between two color-matching obstacle runs and return the nearest gap ahead (x,y center, gap_top, gap_bottom, gap_height, bbox); requires one observer.frame input and config predicate (optional stride, roi, min_pixels, after_x)."},
		{Type: TrackerLinear, Family: "tracking", Description: "Track a detector target across ticks with smoothed velocity, jump resets, staleness and bounded look-ahead prediction; requires one detector input and optional config smoothing, horizon_ms, reset_distance, stale_ms."},
		{Type: PolicyReactive, Family: "policy", Description: "Turn a detector result into a click or wait action; config optional fixed click [x,y] and cooldown_ms."},
		{Type: PolicyTracker, Family: "policy", Description: "Turn a tracker result into a click or wait action using observed or predicted coordinates; config optional target observed|predicted, min_samples and cooldown_ms."},
		{Type: PolicyText, Family: "policy", Description: "Turn an observer.ocr result into a text action after trim/collapse normalization, optionally focusing [x,y] first and bounding max_chars."},
		{Type: PolicyControl, Family: "policy", Description: "Compare target tracker coordinates (observed or predicted) with actuator tracker coordinates (observed or predicted via actuator) on an axis and emit bounded key actions with deadband, optional max_delta range, directional trigger (both|positive|negative) and cooldown; requires two tracker.linear inputs (target then actuator)."},
	}
}

// KnownTypes returns the shared component type set.
func KnownTypes() map[string]bool {
	out := map[string]bool{}
	for _, component := range Components() {
		out[component.Type] = true
	}
	return out
}

type ColorPredicate struct {
	MinRed           *int `json:"min_red,omitempty"`
	MaxRed           *int `json:"max_red,omitempty"`
	MinGreen         *int `json:"min_green,omitempty"`
	MaxGreen         *int `json:"max_green,omitempty"`
	MinBlue          *int `json:"min_blue,omitempty"`
	MaxBlue          *int `json:"max_blue,omitempty"`
	MinRedOverGreen  int  `json:"min_red_over_green,omitempty"`
	MinRedOverBlue   int  `json:"min_red_over_blue,omitempty"`
	MinGreenOverRed  int  `json:"min_green_over_red,omitempty"`
	MinGreenOverBlue int  `json:"min_green_over_blue,omitempty"`
	MinBlueOverRed   int  `json:"min_blue_over_red,omitempty"`
	MinBlueOverGreen int  `json:"min_blue_over_green,omitempty"`
}

type ColorRegion struct {
	Center     []float64   `json:"center"`
	Offsets    [][]float64 `json:"offsets,omitempty"`
	MinMatches int         `json:"min_matches,omitempty"`
}

type ColorDetectorConfig struct {
	Regions   []ColorRegion  `json:"regions"`
	Predicate ColorPredicate `json:"predicate"`
}

type ReactivePolicyConfig struct {
	Click      []float64 `json:"click,omitempty"`
	CooldownMS int       `json:"cooldown_ms,omitempty"`
}

type BlobDetectorConfig struct {
	Predicate ColorPredicate `json:"predicate"`
	Stride    int            `json:"stride,omitempty"`
	ROI       []float64      `json:"roi,omitempty"`
	MinPixels int            `json:"min_pixels,omitempty"`
	Select    string         `json:"select,omitempty"`
}

type GapDetectorConfig struct {
	Predicate ColorPredicate `json:"predicate"`
	Stride    int            `json:"stride,omitempty"`
	ROI       []float64      `json:"roi,omitempty"`
	MinPixels int            `json:"min_pixels,omitempty"`
	AfterX    float64        `json:"after_x,omitempty"`
}

type TrackerConfig struct {
	Smoothing     *float64 `json:"smoothing,omitempty"`
	HorizonMS     int      `json:"horizon_ms,omitempty"`
	ResetDistance float64  `json:"reset_distance,omitempty"`
	StaleMS       int      `json:"stale_ms,omitempty"`
}

type TrackerPolicyConfig struct {
	Target     string `json:"target,omitempty"`
	MinSamples int    `json:"min_samples,omitempty"`
	CooldownMS int    `json:"cooldown_ms,omitempty"`
}

type OCRConfig struct {
	ROI           []float64 `json:"roi,omitempty"`
	Language      string    `json:"language,omitempty"`
	PSM           int       `json:"psm,omitempty"`
	Scale         int       `json:"scale,omitempty"`
	MinConfidence float64   `json:"min_confidence,omitempty"`
	TimeoutMS     int       `json:"timeout_ms,omitempty"`
}

type TextPolicyConfig struct {
	Focus     []float64 `json:"focus,omitempty"`
	Normalize string    `json:"normalize,omitempty"`
	MaxChars  int       `json:"max_chars,omitempty"`
}

type ControlPolicyConfig struct {
	Axis        string  `json:"axis,omitempty"`
	Deadband    float64 `json:"deadband,omitempty"`
	MaxDelta    float64 `json:"max_delta,omitempty"`
	Trigger     string  `json:"trigger,omitempty"`
	Actuator    string  `json:"actuator,omitempty"`
	NegativeKey string  `json:"negative_key,omitempty"`
	PositiveKey string  `json:"positive_key,omitempty"`
	CooldownMS  int     `json:"cooldown_ms,omitempty"`
}
