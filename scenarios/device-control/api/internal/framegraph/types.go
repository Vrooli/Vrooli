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

// Field type vocabulary shared by graph-component config schemas. The same
// values are used by benchmark controller option metadata so Studio can render
// one schema-generated control family for both flat options and nested node
// config without component-specific branches. Object, array and map compose
// recursively through Fields and Item.
const (
	FieldString  = "string"
	FieldInteger = "integer"
	FieldNumber  = "number"
	FieldBoolean = "boolean"
	FieldEnum    = "enum"
	FieldJSON    = "json"
	FieldObject  = "object"
	FieldArray   = "array"
	FieldMap     = "map"
)

var conditionOperators = []string{
	"equals", "not_equals", "in", "exists", "not_exists", "gt", "gte", "lt", "lte",
}

// FieldInfo describes one config field of a graph component. It is metadata
// only: runtime validation remains with the component handler so a malformed
// graph document still fails closed before any trial or device action.
// Fields describes object properties; Item describes array elements or map
// values.
type FieldInfo struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Type        string      `json:"type"`
	Values      []string    `json:"values,omitempty"`
	Default     string      `json:"default,omitempty"`
	Multiline   bool        `json:"multiline,omitempty"`
	Fields      []FieldInfo `json:"fields,omitempty"`
	Item        *FieldInfo  `json:"item,omitempty"`
}

// ComponentInfo is one queryable component type in the shared frame vocabulary.
type ComponentInfo struct {
	Type        string      `json:"type"`
	Family      string      `json:"family"`
	Description string      `json:"description"`
	Fields      []FieldInfo `json:"fields,omitempty"`
}

// NumberArrayField describes a list of numeric values, such as a logical
// point or ROI.
func NumberArrayField(name, description string) FieldInfo {
	return FieldInfo{
		Name: name, Description: description, Type: FieldArray,
		Item: &FieldInfo{Description: "Numeric value.", Type: FieldNumber},
	}
}

// StringArrayField describes a list of strings.
func StringArrayField(name, description string) FieldInfo {
	return FieldInfo{
		Name: name, Description: description, Type: FieldArray,
		Item: &FieldInfo{Description: "Text value.", Type: FieldString},
	}
}

// ColorPredicateField describes the RGB and channel-ratio thresholds accepted
// by frame detectors and optional VLM point refinement.
func ColorPredicateField(name, description string) FieldInfo {
	return FieldInfo{
		Name: name, Description: description, Type: FieldObject,
		Fields: []FieldInfo{
			{Name: "min_red", Description: "Minimum red channel (0-255).", Type: FieldInteger},
			{Name: "max_red", Description: "Maximum red channel (0-255).", Type: FieldInteger},
			{Name: "min_green", Description: "Minimum green channel (0-255).", Type: FieldInteger},
			{Name: "max_green", Description: "Maximum green channel (0-255).", Type: FieldInteger},
			{Name: "min_blue", Description: "Minimum blue channel (0-255).", Type: FieldInteger},
			{Name: "max_blue", Description: "Maximum blue channel (0-255).", Type: FieldInteger},
			{Name: "min_red_over_green", Description: "Minimum red/green ratio threshold (0-255).", Type: FieldInteger},
			{Name: "min_red_over_blue", Description: "Minimum red/blue ratio threshold (0-255).", Type: FieldInteger},
			{Name: "min_green_over_red", Description: "Minimum green/red ratio threshold (0-255).", Type: FieldInteger},
			{Name: "min_green_over_blue", Description: "Minimum green/blue ratio threshold (0-255).", Type: FieldInteger},
			{Name: "min_blue_over_red", Description: "Minimum blue/red ratio threshold (0-255).", Type: FieldInteger},
			{Name: "min_blue_over_green", Description: "Minimum blue/green ratio threshold (0-255).", Type: FieldInteger},
		},
	}
}

// ConditionField describes the shared declarative predicate used by select and
// rule nodes.
func ConditionField(name, description string) FieldInfo {
	return FieldInfo{
		Name: name, Description: description, Type: FieldObject,
		Fields: []FieldInfo{
			{Name: "input", Description: "Input node id whose value is tested.", Type: FieldString},
			{Name: "field", Description: "Optional dot-separated field path inside the input value.", Type: FieldString},
			{Name: "op", Description: "Comparison operator.", Type: FieldEnum, Values: append([]string(nil), conditionOperators...), Default: "equals"},
			{Name: "value", Description: "Comparison value (scalar or list depending on the operator).", Type: FieldJSON},
		},
	}
}

// RouterRulesField describes ordered router rule objects shared by benchmark
// and live graph vocabularies.
func RouterRulesField(name, description string) FieldInfo {
	return FieldInfo{
		Name: name, Description: description, Type: FieldArray,
		Item: &FieldInfo{Description: "Ordered route condition.", Type: FieldObject, Fields: []FieldInfo{
			{Name: "field", Description: "Dot-separated field path to evaluate.", Type: FieldString},
			{Name: "op", Description: "Comparison operator.", Type: FieldEnum, Values: append([]string(nil), conditionOperators...), Default: "equals"},
			{Name: "value", Description: "Value compared against the field (scalar or list).", Type: FieldJSON},
			{Name: "route", Description: "Route name returned when the condition matches.", Type: FieldString},
		}},
	}
}

// Components returns the shared pixel-only component vocabulary.
func Components() []ComponentInfo {
	return []ComponentInfo{
		{Type: ObserverFrame, Family: "observation", Description: "Capture the current frame as an image observation with width and height."},
		{Type: ObserverOCR, Family: "perception", Description: "Run local tesseract OCR over a bounded frame ROI, returning normalized text, lines, word boxes and confidence; requires one observer.frame input and optional config roi, language, psm, scale, min_confidence, timeout_ms.", Fields: []FieldInfo{
			NumberArrayField("roi", "Bounded [x, y, width, height] logical frame region; omit for the whole frame."),
			{Name: "language", Description: "Tesseract language pack list (letters, digits, +, _, -; max 32 chars).", Type: FieldString, Default: "eng"},
			{Name: "psm", Description: "Tesseract page segmentation mode (0-13; 0 uses the engine default).", Type: FieldInteger},
			{Name: "scale", Description: "Upscale factor before OCR (1-4; omitted uses 1).", Type: FieldInteger},
			{Name: "min_confidence", Description: "Minimum token confidence (0-100; omitted uses 0).", Type: FieldNumber, Default: "0"},
			{Name: "timeout_ms", Description: "OCR timeout in milliseconds (100-30000).", Type: FieldInteger},
		}},
		{Type: DetectorColor, Family: "perception", Description: "Scan declared regions/offsets in a frame for a color predicate and return the first matching center; requires one observer.frame input and config regions/predicate.", Fields: []FieldInfo{
			{Name: "regions", Description: "Array of {center:[x,y], offsets:[[dx,dy],...], min_matches} regions to scan (1-64).", Type: FieldArray, Item: &FieldInfo{
				Description: "Region centered at a logical point.", Type: FieldObject, Fields: []FieldInfo{
					NumberArrayField("center", "Region center [x, y] in logical coordinates."),
					{Name: "offsets", Description: "Offsets [[dx, dy], ...] checked around the center (default [0,0]).", Type: FieldArray, Item: &FieldInfo{
						Description: "Offset vector [dx, dy].", Type: FieldArray,
						Item: &FieldInfo{Description: "Offset coordinate.", Type: FieldNumber},
					}},
					{Name: "min_matches", Description: "Minimum matching offsets required (default 1).", Type: FieldInteger, Default: "1"},
				},
			}},
			ColorPredicateField("predicate", "Color predicate thresholds: min_/max_ red/green/blue and channel ratios."),
		}},
		{Type: DetectorBlob, Family: "perception", Description: "Scan a bounded frame ROI for connected color-matching pixel components and return the selected blob centroid/bbox/area (select largest|leftmost|rightmost|topmost|bottommost, default largest); requires one observer.frame input and config predicate (optional stride, roi, min_pixels, select).", Fields: []FieldInfo{
			ColorPredicateField("predicate", "Color predicate thresholds: min_/max_ red/green/blue and channel ratios."),
			{Name: "stride", Description: "Grid scan stride in pixels (2-40; default 8).", Type: FieldInteger, Default: "8"},
			NumberArrayField("roi", "Bounded [x, y, width, height] logical frame region; omit for the whole frame."),
			{Name: "min_pixels", Description: "Minimum connected matching pixels (1-10000; default 4).", Type: FieldInteger, Default: "4"},
			{Name: "select", Description: "Which matching blob to return.", Type: FieldEnum, Values: []string{"largest", "leftmost", "rightmost", "topmost", "bottommost"}, Default: "largest"},
		}},
		{Type: DetectorGap, Family: "perception", Description: "Scan vertical columns in a bounded frame ROI for vertical gaps between color-matching obstacle runs and return one gap ahead (x,y center, gap_top, gap_bottom, gap_height, bbox); requires one observer.frame input and config predicate (optional stride, roi, min_pixels, after_x, skip).", Fields: []FieldInfo{
			ColorPredicateField("predicate", "Color predicate thresholds: min_/max_ red/green/blue and channel ratios."),
			{Name: "stride", Description: "Grid scan stride in pixels (2-40; default 4).", Type: FieldInteger, Default: "4"},
			NumberArrayField("roi", "Bounded [x, y, width, height] logical frame region; omit for the whole frame."),
			{Name: "min_pixels", Description: "Minimum connected matching pixels (1-10000; default 4).", Type: FieldInteger, Default: "4"},
			{Name: "after_x", Description: "Only consider gaps starting at or after this logical x coordinate (0-800).", Type: FieldNumber, Default: "0"},
			{Name: "skip", Description: "Number of nearest gaps to skip before selecting the next one (0-3; default 0).", Type: FieldInteger, Default: "0"},
		}},
		{Type: TrackerLinear, Family: "tracking", Description: "Track a detector target across ticks with smoothed velocity, jump resets, staleness and bounded look-ahead prediction; requires one detector input and optional config smoothing, horizon_ms, reset_distance, stale_ms.", Fields: []FieldInfo{
			{Name: "smoothing", Description: "Velocity smoothing factor (0-1; omitted uses the default filter).", Type: FieldNumber},
			{Name: "horizon_ms", Description: "Look-ahead prediction window in milliseconds (0-1000).", Type: FieldInteger, Default: "0"},
			{Name: "reset_distance", Description: "Position jump that resets velocity tracking (0-800 logical pixels).", Type: FieldNumber, Default: "0"},
			{Name: "stale_ms", Description: "Observation staleness threshold in milliseconds (0-5000).", Type: FieldInteger, Default: "0"},
		}},
		{Type: PolicyReactive, Family: "policy", Description: "Turn a detector result into a click or wait action; config optional fixed click [x,y] and cooldown_ms.", Fields: []FieldInfo{
			NumberArrayField("click", "Optional fixed [x, y] logical click point instead of the detector output."),
			{Name: "cooldown_ms", Description: "Minimum milliseconds between clicks (0-10000).", Type: FieldInteger, Default: "0"},
		}},
		{Type: PolicyTracker, Family: "policy", Description: "Turn a tracker result into a click or wait action using observed or predicted coordinates; config optional target observed|predicted, min_samples and cooldown_ms.", Fields: []FieldInfo{
			{Name: "target", Description: "Click the observed or predicted tracker position.", Type: FieldEnum, Values: []string{"observed", "predicted"}, Default: "observed"},
			{Name: "min_samples", Description: "Minimum tracker samples required before clicking (0-100).", Type: FieldInteger, Default: "1"},
			{Name: "cooldown_ms", Description: "Minimum milliseconds between clicks (0-10000).", Type: FieldInteger, Default: "0"},
		}},
		{Type: PolicyText, Family: "policy", Description: "Turn an observer.ocr result into a text action after trim/collapse normalization, optionally focusing [x,y] first and bounding max_chars.", Fields: []FieldInfo{
			NumberArrayField("focus", "Optional [x, y] logical focus point clicked before typing."),
			{Name: "normalize", Description: "Text normalization policy: trim or collapse whitespace.", Type: FieldEnum, Values: []string{"trim", "collapse"}},
			{Name: "max_chars", Description: "Maximum characters typed (1-2000; omitted has no explicit cap).", Type: FieldInteger},
		}},
		{Type: PolicyControl, Family: "policy", Description: "Compare target tracker coordinates (observed or predicted) with actuator tracker coordinates (observed or predicted via actuator) on an axis and emit bounded key actions with deadband, optional max_delta range, directional trigger (both|positive|negative) and cooldown; requires two tracker.linear inputs (target then actuator) plus an optional third tracker.linear preview input that biases the target within preview_bias pixels toward the next target.", Fields: []FieldInfo{
			{Name: "axis", Description: "Controlled axis (x or y).", Type: FieldEnum, Values: []string{"x", "y"}, Default: "y"},
			{Name: "deadband", Description: "No-action deadband in logical pixels (0-400).", Type: FieldNumber, Default: "0"},
			{Name: "max_delta", Description: "Optional saturation distance for full key press (0-2000; 0 disables).", Type: FieldNumber, Default: "0"},
			{Name: "trigger", Description: "Which error direction emits a key.", Type: FieldEnum, Values: []string{"both", "positive", "negative"}, Default: "both"},
			{Name: "actuator", Description: "Use observed or predicted actuator coordinates.", Type: FieldEnum, Values: []string{"observed", "predicted"}, Default: "observed"},
			{Name: "preview_bias", Description: "Maximum logical-pixel target bias toward an optional preview tracker (0-400; default 0).", Type: FieldNumber, Default: "0"},
			{Name: "negative_key", Description: "Key sent for negative error (defaults by axis: ArrowLeft/ArrowUp).", Type: FieldString, Default: "ArrowUp"},
			{Name: "positive_key", Description: "Key sent for positive error (defaults by axis: ArrowRight/ArrowDown).", Type: FieldString, Default: "ArrowDown"},
			{Name: "cooldown_ms", Description: "Minimum milliseconds between key actions (0-1000).", Type: FieldInteger, Default: "0"},
		}},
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
	Skip      int            `json:"skip,omitempty"`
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
	PreviewBias float64 `json:"preview_bias,omitempty"`
	NegativeKey string  `json:"negative_key,omitempty"`
	PositiveKey string  `json:"positive_key,omitempty"`
	CooldownMS  int     `json:"cooldown_ms,omitempty"`
}
