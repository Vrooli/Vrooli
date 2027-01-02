package components

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// StoryRender is everything that determines what a story puts on screen. A
// story's identity, expectations, states, and prose are claims about a render,
// not part of it, so they are deliberately absent. A declared host is a claim
// too: the specimen is what renders the host, so the specimen (composition) is
// what the render depends on, and the story-grammar gate verifies the claim.
type StoryRender struct {
	Composition  StoryComposition   `json:"composition"`
	Args         map[string]any     `json:"args,omitempty"`
	Environment  map[string]string  `json:"environment,omitempty"`
	Interactions []StoryInteraction `json:"interactions,omitempty"`
	APIState     []StoryAPIResponse `json:"apiState,omitempty"`
	Route        string             `json:"route,omitempty"`
	Geometry     *StoryGeometry     `json:"geometry,omitempty"`
}

// Key digests the render. Two stories with the same key are the same render
// whatever they expect or are called.
func (r StoryRender) Key() string { return r.digest() }

// DiffersOutsideArgs reports whether the two renders differ in any input other
// than args: composition, environment, interactions, API state, route,
// or geometry. A difference there changes the render in ways the args
// cannot show.
func (r StoryRender) DiffersOutsideArgs(other StoryRender) bool {
	r.Args, other.Args = nil, nil
	return r.digest() != other.digest()
}

// ArgValue returns the resolved value at a dot-separated prop path and whether
// the render sets it at all.
func (r StoryRender) ArgValue(path string) (any, bool) { return valueAtStoryPath(r.Args, path) }

// DifferingInputs names the inputs other than args in which the two renders
// differ: composition (specimen, harness, frame, fixture), environment,
// interactions, apiState, route, geometry.
func (r StoryRender) DifferingInputs(other StoryRender) []string {
	var differing []string
	for _, input := range []struct {
		name        string
		left, right any
	}{
		{"composition", r.Composition, other.Composition},
		{"environment", r.Environment, other.Environment},
		{"interactions", r.Interactions, other.Interactions},
		{"apiState", r.APIState, other.APIState},
		{"route", r.Route, other.Route},
		{"geometry", r.Geometry, other.Geometry},
	} {
		if canonicalRenderJSON(input.left) != canonicalRenderJSON(input.right) {
			differing = append(differing, input.name)
		}
	}
	return differing
}

// ArgDiffers reports whether the resolved value at a dot-separated prop path
// differs between the two renders (an absent value differs from a present one).
func (r StoryRender) ArgDiffers(other StoryRender, path string) bool {
	left, leftOK := valueAtStoryPath(r.Args, path)
	right, rightOK := valueAtStoryPath(other.Args, path)
	if leftOK != rightOK {
		return true
	}
	return canonicalRenderJSON(left) != canonicalRenderJSON(right)
}

func (r StoryRender) digest() string {
	sum := sha256.Sum256([]byte(canonicalRenderJSON(r)))
	return hex.EncodeToString(sum[:])
}

// canonicalRenderJSON encodes a value with every object's keys sorted, so raw-JSON
// members (interaction targets) compare independently of key order, and with
// every string trimmed, because leading and trailing whitespace never changes
// what renders ("Hello " and "Hello" are the same story).
func canonicalRenderJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	var generic any
	if json.Unmarshal(encoded, &generic) != nil {
		return string(encoded)
	}
	canonical, err := json.Marshal(trimRenderStrings(generic))
	if err != nil {
		return string(encoded)
	}
	return string(canonical)
}

func trimRenderStrings(value any) any {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []any:
		for index, item := range typed {
			typed[index] = trimRenderStrings(item)
		}
	case map[string]any:
		for key, item := range typed {
			typed[key] = trimRenderStrings(item)
		}
	}
	return value
}

// modifierKeys are the keys that change nothing on their own.
var modifierKeys = []string{"shift", "control", "ctrl", "alt", "meta", "capslock", "os"}

// renderInteractions keeps the interactions that change the render. `settle`
// and `waitFor` let it finish, a lone modifier key presses nothing, and a focus
// immediately undone by a blur of the same target leaves the component as it was;
// click, type, other keys, and unpaired focus or blur change it.
func renderInteractions(interactions []StoryInteraction) []StoryInteraction {
	kept := make([]StoryInteraction, 0, len(interactions))
	for _, interaction := range interactions {
		switch {
		case interaction.Kind == "settle" || interaction.Kind == "waitFor":
		case interaction.Kind == "key" && slices.Contains(modifierKeys, strings.ToLower(strings.TrimSpace(interaction.Text))):
		case interaction.Kind == "blur" && len(kept) > 0 && kept[len(kept)-1].Kind == "focus" && canonicalRenderJSON(kept[len(kept)-1].Target) == canonicalRenderJSON(interaction.Target):
			kept = kept[:len(kept)-1]
		default:
			kept = append(kept, interaction)
		}
	}
	return kept
}

// effectiveComposition applies the story-level composition over the file-level
// one role by role, as the contract documents.
func effectiveComposition(file, story *StoryComposition) StoryComposition {
	var effective StoryComposition
	if file != nil {
		effective = *file
	}
	if story == nil {
		return effective
	}
	if story.Specimen != nil {
		effective.Specimen = story.Specimen
	}
	if story.Harness != nil {
		effective.Harness = story.Harness
	}
	if story.Fixture != nil {
		effective.Fixture = story.Fixture
	}
	if story.Frame != nil {
		effective.Frame = story.Frame
	}
	return effective
}

// StoryRenders is the render analysis of one valid contract: each story's
// render, and which stories duplicate a sibling. The survivor of a group of
// identical renders is its anatomy story, else an axis story, else a boundary
// story, else the first declared; every other story in the group is a duplicate
// of it.
type StoryRenders struct {
	renders     map[string]StoryRender
	duplicateOf map[string]string
}

// SpecimenIdentity names what a specimen renders independently of what it is
// called, such as a digest of its source body, or "" when it cannot tell.
type SpecimenIdentity func(StorySpecimenRef) string

// RenderBasis is what a render analysis knows about the component beyond the
// contract; both parts are optional.
type RenderBasis struct {
	// Identify makes two specimens that resolve to the same identity count as the
	// same specimen, so renaming an export (`export const Empty = Default`) does
	// not make a duplicate distinct.
	Identify SpecimenIdentity
	// Surface is the component's compiler-read props. Its code defaults
	// (`({ tone = "quiet" })`) fill the args a story leaves out, so a story that
	// spells out the default renders the same as one that omits it.
	Surface *PropSurface
}

// AnalyzeStoryRenders resolves every story's render and groups the identical
// ones. The contract must be valid; an error means a story's args cannot
// resolve into props.
func AnalyzeStoryRenders(contract *StoryContract, basis RenderBasis) (*StoryRenders, error) {
	if failures := StoryContractErrors(ValidateStoryContract(contract)); len(failures) != 0 {
		return nil, fmt.Errorf("invalid story contract: %s", failures[0].Error())
	}
	analysis := &StoryRenders{renders: map[string]StoryRender{}, duplicateOf: map[string]string{}}
	groups := map[string][]StoryDefinition{}
	var order []string
	for _, story := range contract.Stories {
		args, err := resolveStoryArgs(contract, story)
		if err != nil {
			return nil, fmt.Errorf("story %q: %w", story.ID, err)
		}
		if basis.Surface != nil {
			basis.Surface.applyDefaults(args)
		}
		render := StoryRender{
			Composition:  effectiveComposition(contract.Composition, story.Composition),
			Args:         args,
			Environment:  story.Environment,
			Interactions: renderInteractions(story.Interactions),
			APIState:     story.APIState,
			Route:        contract.Route,
			Geometry:     story.Geometry,
		}
		if story.Route != "" {
			render.Route = story.Route
		}
		analysis.renders[story.ID] = render
		key := keyedRender(render, basis.Identify).Key()
		if _, seen := groups[key]; !seen {
			order = append(order, key)
		}
		groups[key] = append(groups[key], story)
	}
	for _, key := range order {
		group := groups[key]
		survivor := group[0]
		for _, candidate := range group[1:] {
			if storyRoleRank(candidate.Role) < storyRoleRank(survivor.Role) {
				survivor = candidate
			}
		}
		for _, story := range group {
			if story.ID != survivor.ID {
				analysis.duplicateOf[story.ID] = survivor.ID
			}
		}
	}
	return analysis, nil
}

// keyedRender is the render with its specimen replaced by the specimen's
// identity, when the caller can supply one; the story's own render is untouched.
func keyedRender(render StoryRender, identify SpecimenIdentity) StoryRender {
	specimen := render.Composition.Specimen
	if identify == nil || specimen == nil {
		return render
	}
	if identity := identify(*specimen); identity != "" {
		named := *specimen
		named.Export = identity
		render.Composition.Specimen = &named
	}
	return render
}

// Render returns the story's resolved render.
func (a *StoryRenders) Render(storyID string) StoryRender { return a.renders[storyID] }

// DuplicateOf returns the id of the story that survives this one, or "" when
// the story is its own survivor.
func (a *StoryRenders) DuplicateOf(storyID string) string { return a.duplicateOf[storyID] }

func storyRoleRank(role string) int {
	switch role {
	case "anatomy":
		return 0
	case "axis":
		return 1
	case "boundary":
		return 2
	default:
		return 3
	}
}

// StoryContractErrorSummary joins the blocking diagnostics, and only those, for
// an error message; warnings are not why a contract failed.
func StoryContractErrorSummary(diagnostics []StoryDiagnostic) string {
	errors := StoryContractErrors(diagnostics)
	messages := make([]string, 0, len(errors))
	for _, diagnostic := range errors {
		messages = append(messages, diagnostic.Error())
	}
	return strings.Join(messages, "; ")
}
