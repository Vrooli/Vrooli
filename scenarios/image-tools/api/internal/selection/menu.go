package selection

import (
	"image-tools/internal/ai"
	"image-tools/internal/capability"
	"sort"
)

// SuggestedEdit is one contextual edit for a region — a compiled, ready-to-submit
// AI request shape. The caller submits it to the AI edge with the segment mask
// as the `mask` part when RequiresMask.
type SuggestedEdit struct {
	ID             string
	Label          string
	Description    string
	Operation      string
	Prompt         string
	RequiresPrompt bool
	RequiresMask   bool
	Params         map[string]string
}

// RegionClass is one class and its contextual edit menu.
type RegionClass struct {
	Name    string
	Summary string
	Edits   []SuggestedEdit
}

// classOrder is the stable display order for ListClasses.
var classOrder = []string{ClassPerson, ClassSky, ClassFoliage, ClassBackground, ClassObject}

// A class describes a selection. Each applicable tool supplies the menu item,
// optional prompt, and its position among the other suggestions for that class.
var menus = buildMenus()

func buildMenus() map[string]RegionClass {
	classes := map[string]RegionClass{
		ClassPerson:     {Name: ClassPerson, Summary: "A skin-tone-dominant region (a person/subject). Never identity recognition."},
		ClassSky:        {Name: ClassSky, Summary: "An upper, bright, low-saturation or bluish region (the sky)."},
		ClassFoliage:    {Name: ClassFoliage, Summary: "A green-dominant region (plants/trees/grass)."},
		ClassBackground: {Name: ClassBackground, Summary: "A large region touching most of the frame (the background)."},
		ClassObject:     {Name: ClassObject, Summary: "A generic foreground object (the fallback class)."},
	}
	type item struct {
		op string
		capability.Suggestion
	}
	ordered := map[string][]item{}
	for _, m := range capability.ByEngine(capability.EngineAI) {
		for _, suggestion := range m.Suggestions {
			ordered[suggestion.Class] = append(ordered[suggestion.Class], item{m.ID, suggestion})
		}
	}
	for class, items := range ordered {
		sort.Slice(items, func(i, j int) bool { return items[i].Order < items[j].Order })
		region := classes[class]
		for _, s := range items {
			region.Edits = append(region.Edits, SuggestedEdit{ID: s.ID, Label: s.Label, Description: s.Description, Operation: s.op, Prompt: s.Prompt, RequiresPrompt: s.RequiresPrompt, RequiresMask: s.RequiresMask})
		}
		classes[class] = region
	}
	return classes
}

// ListClasses returns every region class + its contextual edit menu, in stable
// display order. Pure.
func ListClasses() []RegionClass {
	out := make([]RegionClass, 0, len(classOrder))
	for _, name := range classOrder {
		out = append(out, menus[name])
	}
	return out
}

// Suggest returns the resolved class name and its contextual edit menu. An
// unknown/empty class resolves to the generic "object" menu. Pure.
func Suggest(class string) (resolved string, edits []SuggestedEdit) {
	rc, ok := menus[class]
	if !ok {
		rc = menus[ClassObject]
	}
	return rc.Name, append([]SuggestedEdit(nil), rc.Edits...)
}

// menuOps reports the distinct AI operations referenced by the menus (for the
// catalog-consistency test).
func menuOps() map[string]bool {
	ops := map[string]bool{}
	for _, rc := range menus {
		for _, e := range rc.Edits {
			ops[e.Operation] = true
		}
	}
	return ops
}

// knownAIOp is the seam the catalog-consistency test asserts against (so the
// menu can never reference an op that does not exist).
var knownAIOp = ai.Has
