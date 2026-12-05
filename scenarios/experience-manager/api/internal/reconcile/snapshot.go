package reconcile

// Snapshot is the normalized BAS accessibility snapshot contract.
type Snapshot struct {
	Contract            string                         `json:"contract"`
	URL                 string                         `json:"url"`
	ScreenshotRef       string                         `json:"-"`
	Timing              CaptureTiming                  `json:"-"`
	Root                AXNode                         `json:"root"`
	CollectionLayouts   *[]CollectionLayoutObservation `json:"collectionLayouts,omitempty"`
	NavigationDiscovery *NavigationDiscovery           `json:"navigationDiscovery,omitempty"`
}

type NavigationDiscovery struct {
	Paths     []string `json:"paths"`
	Truncated bool     `json:"truncated"`
}

// CollectionLayoutObservation is geometry captured independently of the AX
// tree, whose ignored nodes do not preserve RCL collection boundaries.
type CollectionLayoutObservation struct {
	ComponentID            string   `json:"componentId,omitempty"`
	ComponentVersion       string   `json:"componentVersion,omitempty"`
	ResultTop              *float64 `json:"resultTop,omitempty"`
	ResultBottom           *float64 `json:"resultBottom,omitempty"`
	ViewportTop            float64  `json:"viewportTop"`
	ViewportBottom         float64  `json:"viewportBottom"`
	AtScrollStart          bool     `json:"atScrollStart"`
	TrailingForms          int      `json:"trailingForms"`
	TrailingActionSections *int     `json:"trailingActionSections"`
	ResultsOccluded        *bool    `json:"resultsOccluded,omitempty"`
}

// CaptureTiming is the timing reported by Browser Automation Studio for one
// target capture. It deliberately excludes artifact data so historical timing
// records remain small and queryable.
type CaptureTiming struct {
	TotalMilliseconds         int64
	NavigationMilliseconds    int64
	ReadinessWaitMilliseconds int64
	Strategy                  string
	Outcome                   string
}

// AXNode is the subset of bas-accessibility-snapshot/v1 used by structure
// reconciliation.
type AXNode struct {
	Role        string   `json:"role"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Value       string   `json:"value"`
	States      []string `json:"states"`
	Bounds      *Bounds  `json:"bounds"`
	DOM         DOMNode  `json:"dom"`
	// Appearance is optional because the original BAS accessibility contract
	// intentionally carried structure, not CSS. Newer capture producers may
	// attach computed colors for deterministic interaction-state claims.
	Appearance *Appearance `json:"appearance,omitempty"`
	// ComputedStyle is the normalized CSS evidence captured for this DOM node.
	// Keys use the CSS property names requested by the BAS capture producer.
	ComputedStyle map[string]string `json:"computedStyle,omitempty"`
	Children      []AXNode          `json:"children"`
}

type Bounds struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type DOMNode struct {
	TestID     string            `json:"testid"`
	Tag        string            `json:"tag"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// Appearance is the minimal computed-style evidence needed by state-contrast
// claims. The evaluator treats missing fields as unverifiable rather than
// inventing colors from class names.
type Appearance struct {
	Foreground  string                     `json:"foreground,omitempty"`
	Background  string                     `json:"background,omitempty"`
	FontSize    string                     `json:"fontSize,omitempty"`
	LineHeight  string                     `json:"lineHeight,omitempty"`
	Margin      string                     `json:"margin,omitempty"`
	Padding     string                     `json:"padding,omitempty"`
	BorderWidth string                     `json:"borderWidth,omitempty"`
	FontWeight  string                     `json:"fontWeight,omitempty"`
	States      map[string]AppearanceState `json:"states,omitempty"`
}

type AppearanceState struct {
	Foreground string `json:"foreground,omitempty"`
	Background string `json:"background,omitempty"`
}

// Flatten returns the accessibility tree in reading order.
func (s Snapshot) Flatten() []*AXNode {
	var out []*AXNode
	var walk func(*AXNode)
	walk = func(node *AXNode) {
		if node == nil {
			return
		}
		out = append(out, node)
		for i := range node.Children {
			walk(&node.Children[i])
		}
	}
	walk(&s.Root)
	return out
}

// KeyboardReachable is a conservative Tier 0 approximation from AX state/role.
func (n *AXNode) KeyboardReachable() bool {
	if n == nil {
		return false
	}
	for _, state := range n.States {
		if state == "focusable" || state == "focused" {
			return true
		}
	}
	switch n.Role {
	case "button", "textbox", "link", "tab", "checkbox", "combobox", "menuitem", "switch":
		return true
	default:
		return false
	}
}
