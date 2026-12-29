package capability

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"image-tools/internal/paramschema"
)

// Setting describes an editable value and, when needed, its typed binding.
// Scale marks pixel distances that should follow the photo in a saved tool.
type Setting struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Type      string          `json:"type"`
	Default   json.RawMessage `json:"default"`
	Min       *float64        `json:"min,omitempty"`
	Max       *float64        `json:"max,omitempty"`
	Step      *float64        `json:"step,omitempty"`
	Unit      string          `json:"unit,omitempty"`
	Options   []string        `json:"options,omitempty"`
	More      bool            `json:"more,omitempty"`
	Scale     bool            `json:"scale,omitempty"`
	Wire      string          `json:"wire,omitempty"`
	Parameter bool            `json:"parameter,omitempty"`
}

type Idea struct {
	When     string         `json:"when,omitempty"`
	Name     string         `json:"name"`
	Settings map[string]any `json:"settings"`
}

type Technique struct {
	Provider string `json:"provider"`
	Runner   string `json:"runner"`
	Name     string `json:"name"`
	Order    int    `json:"order"`
	Adapters bool   `json:"adapters,omitempty"`
	GPU      bool   `json:"gpu,omitempty"`
}

type Suggestion struct {
	Class          string `json:"class"`
	Order          int    `json:"order"`
	ID             string `json:"id"`
	Label          string `json:"label"`
	Description    string `json:"description"`
	Prompt         string `json:"prompt"`
	RequiresPrompt bool   `json:"requires_prompt"`
	RequiresMask   bool   `json:"requires_mask"`
}

type CardFields struct {
	Aliases  []string  `json:"aliases,omitempty"`
	Preview  string    `json:"preview,omitempty"`
	Name     string    `json:"name"`
	Line     string    `json:"line"`
	Group    string    `json:"group"`
	Icon     string    `json:"icon"`
	Where    string    `json:"where"`
	Act      string    `json:"act"`
	Made     string    `json:"made"`
	Likeness string    `json:"likeness"`
	Settings []Setting `json:"settings"`
	Ideas    []Idea    `json:"ideas,omitempty"`
}

type Card struct {
	CardFields
	Runs             string              `json:"runs,omitempty"`
	Model            string              `json:"model,omitempty"`
	Adapters         []string            `json:"adapters,omitempty"`
	OptionalAdapters map[string][]string `json:"optional_adapters,omitempty"`
	ID               string              `json:"id"`
	Engine           Engine              `json:"engine"`
	Summary          string              `json:"summary"`
	MakesWith        string              `json:"makes_with"`
	Takes            []PortSpec          `json:"takes"`
	Gives            string              `json:"gives"`
	CLI              string              `json:"cli"`
}

type Catalog struct {
	Tools   []Card            `json:"tools"`
	Groups  map[string]string `json:"groups"`
	Retired map[string]string `json:"retired"`
}

// Catalog supplies both the offline TypeScript cards and GET /api/v1/tools.
func (r *Registry) Catalog() Catalog {
	c := Catalog{Groups: r.doc.Groups, Retired: r.doc.Retired}
	for _, m := range r.doc.Manifests {
		method := "arithmetic"
		if m.Mechanism == MechanismInfer {
			method = "model"
		}
		card := Card{
			CardFields: m.CardFields, ID: m.ID, Engine: m.Engine, Summary: m.Summary,
			MakesWith: method, Takes: m.IO.Inputs, Gives: m.IO.Output.Kind, CLI: m.CLI.Group + " " + m.CLI.Verb,
		}
		if p := m.Preset; p != nil {
			card.Runs, card.Model = p.Runs, p.Model
			card.OptionalAdapters = map[string][]string{}
			for _, a := range p.Adapters {
				port, _ := m.IO.input(a.Input)
				if port.Required {
					card.Adapters = append(card.Adapters, a.ID)
				} else {
					card.OptionalAdapters[a.Input] = append(card.OptionalAdapters[a.Input], a.ID)
				}
			}
		}
		c.Tools = append(c.Tools, card)
	}
	return c
}

func (r *Registry) Retired(id string) bool { return r.doc.Retired[id] != "" }

var identifier = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

func missing(fields ...string) bool { return slices.Contains(fields, "") }

func (io IO) input(name string) (PortSpec, bool) {
	for _, in := range io.Inputs {
		if in.Name == name {
			return in, true
		}
	}
	return PortSpec{}, false
}

func (r *Registry) validateCard(m Manifest) error {
	if !identifier.MatchString(m.ID) || r.Retired(m.ID) || missing(m.Name, m.Line, m.Icon, r.doc.Groups[m.Group], m.Where, m.Summary) || m.Settings == nil {
		return fmt.Errorf("incomplete or retired card")
	}
	if err := m.checkFacts(); err != nil {
		return err
	}
	if m.IO.joinsImages() && (m.Act == "mend" || m.Act == "adjust") && r.doc.JoinsNothing[m.ID] == "" {
		return fmt.Errorf("inconsistent action and input ports")
	}
	return r.compileSettings(m)
}

func (m Manifest) checkFacts() error {
	if !slices.Contains([]string{"make", "mend", "look", "adjust"}, m.Act) || !slices.Contains([]string{"taken", "mended", "made", "changed", "joined"}, m.Made) || !slices.Contains([]string{"yes", "no", "if-brought"}, m.Likeness) {
		return fmt.Errorf("missing or unknown decision facts")
	}
	if m.Act == "adjust" && m.Mechanism == MechanismInfer && m.IO.Output.Kind == "image" {
		return fmt.Errorf("inconsistent action and input ports")
	}
	if !slices.Contains([]string{"", "edit", "generate"}, m.Cloud) {
		return fmt.Errorf("unknown cloud route %q", m.Cloud)
	}
	for _, suggestion := range m.Suggestions {
		if missing(suggestion.Class, suggestion.ID, suggestion.Label, suggestion.Description) {
			return fmt.Errorf("incomplete suggestion %q", suggestion.ID)
		}
	}
	return nil
}

func (io IO) checkPorts() error {
	if len(io.Inputs) == 0 || io.Output.Kind == "" {
		return fmt.Errorf("missing input or output")
	}
	seen := map[string]bool{}
	for _, in := range io.Inputs {
		if missing(in.Name, in.Kind) || seen[in.Name] {
			return fmt.Errorf("invalid port %q", in.Name)
		}
		seen[in.Name] = true
	}
	return nil
}

func (io IO) joinsImages() bool {
	images := 0
	for _, in := range io.Inputs {
		if in.Kind == "image" || in.Kind == "video" {
			images++
		}
	}
	return images > 1
}

func (r *Registry) compileSettings(m Manifest) error {
	controls := map[string]bool{}
	defaults := map[string]any{}
	for _, s := range m.Settings {
		if controls[s.ID] || !identifier.MatchString(s.ID) || strings.TrimSpace(s.Name) == "" || s.Name == s.ID {
			return fmt.Errorf("missing or duplicate setting %q", s.ID)
		}
		controls[s.ID] = true
		if err := s.addDefault(defaults); err != nil {
			return fmt.Errorf("%s: %w", s.ID, err)
		}
	}
	schema, err := paramschema.Compile(m.SettingsSchema())
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	r.settings[m.ID] = schema
	if err := schema.Validate(defaults); err != nil {
		return fmt.Errorf("defaults: %w", err)
	}
	return m.checkIdeas(controls, schema)
}

func (m Manifest) checkIdeas(controls map[string]bool, schema *paramschema.Schema) error {
	for _, idea := range m.Ideas {
		if !slices.Contains([]string{"", "photo", "dark", "light"}, idea.When) {
			return fmt.Errorf("unknown condition for idea %q", idea.Name)
		}
		if idea.Name == "" || len(idea.Settings) == 0 {
			return fmt.Errorf("empty idea")
		}
		for name := range idea.Settings {
			if !controls[name] {
				return fmt.Errorf("%s: unknown suggested control %q", idea.Name, name)
			}
		}
		if err := schema.Validate(idea.Settings); err != nil {
			return fmt.Errorf("idea %s: %w", idea.Name, err)
		}
	}
	return nil
}

// Drawing and list controls store editor text before the user supplies the
// structured value. Scalar defaults travel through the same schema as runs.
func (s Setting) addDefault(defaults map[string]any) error {
	var value any
	if err := json.Unmarshal(s.Default, &value); err != nil {
		return err
	}
	if err := s.checkControl(value); err != nil {
		return err
	}
	if s.Type == "draw" || listItems[s.Wire] != "" {
		if _, ok := value.(string); !ok {
			return fmt.Errorf("expected text placeholder")
		}
		return nil
	}
	defaults[s.ID] = value
	return nil
}

func (s Setting) checkControl(value any) error {
	switch s.Type {
	case "number", "slider":
		if !s.inRange(value) {
			return fmt.Errorf("invalid control range")
		}
	case "pick":
		if kind, _ := s.choices(); kind == "" || !slices.Contains(s.Options, fmt.Sprint(value)) {
			return fmt.Errorf("invalid default choice %v", value)
		}
	case "switch", "text", "colour", "draw", "pos":
	default:
		return fmt.Errorf("unknown control type %q", s.Type)
	}
	return nil
}

// The editor can offer a narrower range than the underlying model.
func (s Setting) inRange(value any) bool {
	n, ok := value.(float64)
	return ok && s.Min != nil && s.Max != nil && s.Step != nil && *s.Step > 0 && *s.Min < *s.Max && n >= *s.Min && n <= *s.Max
}
