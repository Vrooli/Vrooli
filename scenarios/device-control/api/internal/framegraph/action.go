package framegraph

import (
	"fmt"
	"strings"
)

// Point is one position in logical 800x600 frame coordinates.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Action is the typed form of a frame policy output. Policy nodes emit action
// maps; benchmark hosts and live session bridges consume the same canonical
// typed action so validation and coordinate semantics cannot drift apart.
type Action struct {
	Kind       string
	Found      bool
	X, Y       float64
	Key        string
	Text       string
	Focus      *Point
	Reason     string
	Source     string
	Confidence *float64
}

// ParseAction validates and canonicalizes one frame policy action map.
func ParseAction(value any) (Action, error) {
	mapped, ok := value.(map[string]any)
	if !ok || mapped == nil {
		return Action{}, fmt.Errorf("frame action must be a map")
	}
	rawKind, _ := mapped["action"].(string)
	kind := strings.ToLower(strings.TrimSpace(rawKind))
	found, _ := mapped["found"].(bool)
	reason, _ := mapped["reason"].(string)
	source, _ := mapped["source"].(string)
	switch kind {
	case "wait":
		return Action{Kind: "wait", Found: found, Reason: reason, Source: source}, nil
	case "click":
		x, xOK := NumericValue(mapped["x"])
		y, yOK := NumericValue(mapped["y"])
		if !xOK || !yOK || !ValidLogicalPoint(x, y) {
			return Action{}, fmt.Errorf("frame click requires finite x,y inside 800x600")
		}
		return Action{Kind: "click", Found: true, X: x, Y: y, Source: source}, nil
	case "key":
		rawKey, ok := mapped["key"].(string)
		if !ok || strings.TrimSpace(rawKey) == "" {
			return Action{}, fmt.Errorf("frame key action requires key")
		}
		key, err := NormalizeFrameKey(rawKey)
		if err != nil {
			return Action{}, err
		}
		return Action{Kind: "key", Found: true, Key: key, Source: source}, nil
	case "text":
		text, ok := mapped["text"].(string)
		if !ok || strings.TrimSpace(text) == "" {
			return Action{}, fmt.Errorf("frame text action requires non-empty text")
		}
		if len([]rune(text)) > 2000 {
			return Action{}, fmt.Errorf("frame text action exceeds 2000 characters")
		}
		action := Action{Kind: "text", Found: true, Text: text, Source: source}
		if raw, exists := mapped["focus"]; exists && raw != nil {
			var values []float64
			switch typed := raw.(type) {
			case []float64:
				values = append([]float64(nil), typed...)
			case []any:
				for _, item := range typed {
					number, ok := NumericValue(item)
					if !ok {
						return Action{}, fmt.Errorf("frame action focus must contain two numbers")
					}
					values = append(values, number)
				}
			default:
				return Action{}, fmt.Errorf("frame action focus must be [x,y]")
			}
			if len(values) != 2 || !ValidLogicalPoint(values[0], values[1]) {
				return Action{}, fmt.Errorf("frame action focus must be [x,y] inside 800x600")
			}
			action.Focus = &Point{X: values[0], Y: values[1]}
		}
		if confidence, ok := NumericValue(mapped["confidence"]); ok {
			action.Confidence = &confidence
		}
		return action, nil
	default:
		return Action{}, fmt.Errorf("frame action %q is not supported (use click, key, text or wait)", kind)
	}
}

// Map returns the canonical action map consumed by frame hosts.
func (a Action) Map() map[string]any {
	switch a.Kind {
	case "wait":
		return map[string]any{"action": "wait"}
	case "click":
		return map[string]any{"action": "click", "x": a.X, "y": a.Y}
	case "key":
		return map[string]any{"action": "key", "key": a.Key}
	default:
		out := map[string]any{"action": "text", "text": a.Text}
		if a.Focus != nil {
			out["focus"] = []float64{a.Focus.X, a.Focus.Y}
		}
		return out
	}
}
