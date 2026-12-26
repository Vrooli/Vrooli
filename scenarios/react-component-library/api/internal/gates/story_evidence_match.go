package gates

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"react-component-library/internal/components"
)

// storyEvidence is what the coverage gate knows about one contract's stories.
type storyEvidence struct {
	stories []components.StoryDefinition
	renders *components.StoryRenders
	// drawnHashes is the drawn fingerprint of each story from the version's
	// current component-test report; empty when no current report measured it.
	drawnHashes map[string]string
	// aliasReadings are the harness's direct tries of the declared aliases, by
	// aliasKey; measured says a current report measured the version at all, so a
	// claim it could not try is told from a version nobody measured.
	aliasReadings map[string]AliasReading
	measured      bool
	// trustUnmeasured makes a claim backed outside args count without a
	// measurement. Coverage uses it only to tell "unverified" from "missing".
	trustUnmeasured bool
}

// drawsDifferently reports whether the story's measured drawing differs from the
// anatomy's. measured is false when either has no current measurement.
func (e storyEvidence) drawsDifferently(story components.StoryDefinition) (differs, measured bool) {
	anatomy, found := e.anatomy()
	if !found {
		return false, false
	}
	mine, theirs := e.drawnHashes[story.ID], e.drawnHashes[anatomy.ID]
	if mine == "" || theirs == "" {
		return false, false
	}
	return mine != theirs, true
}

// anatomy returns the contract's default story, which every other story is
// compared against, or false when it declares none.
func (e storyEvidence) anatomy() (components.StoryDefinition, bool) {
	for _, story := range e.stories {
		if story.Role == "anatomy" {
			return story, true
		}
	}
	return components.StoryDefinition{}, false
}

// anatomyRender is the anatomy story's render; the zero render when there is none.
func (e storyEvidence) anatomyRender() components.StoryRender {
	if anatomy, found := e.anatomy(); found {
		return e.renders.Render(anatomy.ID)
	}
	return components.StoryRender{}
}

// candidates lists the stories that independently meet the requirement. A story
// that renders the same as a surviving sibling never counts.
func (r storyRequirement) candidates(evidence storyEvidence) []string {
	var ids []string
	for _, story := range evidence.stories {
		if evidence.renders.DuplicateOf(story.ID) == "" && r.met(story, evidence) {
			ids = append(ids, story.ID)
		}
	}
	return ids
}

// satisfiedByDuplicate names a story that would satisfy the requirement were it
// not a render duplicate, so the finding can explain why it does not count.
func (r storyRequirement) satisfiedByDuplicate(evidence storyEvidence) string {
	for _, story := range evidence.stories {
		if evidence.renders.DuplicateOf(story.ID) != "" && r.claims(story) {
			return story.ID
		}
	}
	return ""
}

// claims reports whether the story declares that it meets the requirement: the
// anatomy story for anatomy, the axis story for the prop, and for a state any
// story except the anatomy story that names it. The anatomy story is the default
// and cannot claim a state.
func (r storyRequirement) claims(story components.StoryDefinition) bool {
	switch r.Kind {
	case requireAnatomy:
		return story.Role == "anatomy"
	case requireAxis:
		return story.Role == "axis" && story.Axis == r.State
	}
	return story.Role != "anatomy" && storyNamesState(story, r.State)
}

// met reports whether the story satisfies the requirement on its own. What a
// story renders decides, not what it claims:
//
//   - an axis story must render the option it covers: without a specimen, the
//     prop is set to a value other than the anatomy's, and `covers` lists only
//     that value (a matrix of options needs the specimen that renders it);
//   - a state story must put a triggering prop into the state (an empty value,
//     one item, two or more, a long string, true, an enum option) or, when the
//     state is not reached by args, differ from the anatomy in an input that can
//     produce it: a different specimen, interactions or API state (geometry for
//     overflow). A specimen-backed claim also needs a content expectation.
func (r storyRequirement) met(story components.StoryDefinition, evidence storyEvidence) bool {
	switch r.Kind {
	case requireAnatomy:
		return r.claims(story)
	case requireAxis:
		return r.axisMet(story, evidence)
	}
	// An anatomy story is the default, and an inert story draws the same as another
	// story, so neither shows a state of its own.
	if story.Role == "anatomy" || story.Inert != nil {
		return false
	}
	render := evidence.renders.Render(story.ID)
	base := evidence.anatomyRender()
	for _, trigger := range r.Triggers {
		if trigger.Option != "" && argEqualsOption(render, trigger.Prop, trigger.Option) {
			return true
		}
	}
	if !r.claims(story) {
		return false
	}
	for _, trigger := range r.Triggers {
		if argReachesState(r.State, trigger, render, base) {
			return true
		}
	}
	return r.backedOutsideArgs(story, render, base, evidence)
}

func (r storyRequirement) axisMet(story components.StoryDefinition, evidence storyEvidence) bool {
	if !r.claims(story) {
		return false
	}
	render := evidence.renders.Render(story.ID)
	if render.Composition.Specimen != nil || render.Composition.Harness != nil {
		return true
	}
	value, set := render.ArgValue(r.State)
	if !set || (evidence.anatomyRender().Args != nil && !render.ArgDiffers(evidence.anatomyRender(), r.State)) {
		return false
	}
	encoded, _ := json.Marshal(value)
	for _, covered := range story.Covers[r.State] {
		if !jsonEqual(covered, encoded) {
			return false
		}
	}
	return true
}

func jsonEqual(left, right []byte) bool {
	var leftValue, rightValue any
	return json.Unmarshal(left, &leftValue) == nil && json.Unmarshal(right, &rightValue) == nil && canonical(leftValue) == canonical(rightValue)
}

func canonical(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

// backedOutsideArgs reports whether a claimed state is backed by an input other
// than args. Geometry can only produce overflow; a different specimen needs a
// content expectation, because the gate cannot judge what the specimen renders.
// An input that differs is only a claim: the state counts when the version's
// current component-test report shows the story drew something different from the
// anatomy, so an unrelated click or a specimen that renders the default cannot
// stand in for a state. Without a measurement the claim is unverified.
func (r storyRequirement) backedOutsideArgs(story components.StoryDefinition, render, base components.StoryRender, evidence storyEvidence) bool {
	differing := render.DifferingInputs(base)
	// A narrower container changes the layout of the same DOM, which the drawn
	// fingerprint of the natural-size reading does not capture; the harness applies the geometry itself.
	if r.State == components.StoryStateOverflow && slices.Contains(differing, "geometry") {
		return true
	}
	claimed := slices.Contains(differing, "interactions") || slices.Contains(differing, "apiState") ||
		(slices.Contains(differing, "composition") && hasContentExpectation(story))
	if !claimed {
		return false
	}
	if differs, measured := evidence.drawsDifferently(story); measured {
		return differs
	}
	return evidence.trustUnmeasured
}

// hasContentExpectation reports whether the story asserts something about what
// the component rendered: text, a count, an attribute value, or layout.
func hasContentExpectation(story components.StoryDefinition) bool {
	return slices.ContainsFunc(story.Expect, func(expectation components.StoryExpectation) bool {
		switch expectation.Kind {
		case "text", "count", "attribute", "layout":
			return true
		}
		return false
	})
}

// overflowMinimum is the shortest text that overflows: long enough to wrap in
// any reasonable container, and at least twice the anatomy's own text.
const overflowMinimum = 80

// argReachesState reports whether the story's resolved args put the triggering
// prop into the state, judged on the value and compared with the anatomy's.
func argReachesState(state string, trigger storyTrigger, render, base components.StoryRender) bool {
	if trigger.Option != "" || !render.ArgDiffers(base, trigger.Prop) {
		return false
	}
	value, set := render.ArgValue(trigger.Prop)
	baseValue, _ := base.ArgValue(trigger.Prop)
	switch state {
	case components.StoryStateEmpty:
		return !set || isEmptyArg(value)
	case components.StoryStateOne:
		items, ok := value.([]any)
		return ok && len(items) == 1
	case components.StoryStateMany:
		items, ok := value.([]any)
		return ok && len(items) >= 2
	case components.StoryStateOverflow:
		text, ok := value.(string)
		return ok && utf8.RuneCountInString(text) >= max(overflowMinimum, 2*argLength(baseValue))
	case components.StoryStateLoading, components.StoryStateDisabled:
		flag, ok := value.(bool)
		return ok && flag
	case components.StoryStateError:
		if flag, ok := value.(bool); ok {
			return flag
		}
		text, ok := value.(string)
		return ok && strings.TrimSpace(text) != ""
	}
	return false
}

func isEmptyArg(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	case []any:
		return len(typed) == 0
	}
	return false
}

func argLength(value any) int {
	if text, ok := value.(string); ok {
		return utf8.RuneCountInString(text)
	}
	return 0
}

// assignStories gives each state requirement at most one story and each story at
// most one state requirement (a maximum bipartite matching), so one story cannot
// stand for loading, error and empty at once. It returns, per requirement index,
// the story assigned to it; a requirement with candidates but no assignment lost
// them to another state.
func assignStories(requirements []storyRequirement, evidence storyEvidence) map[int]string {
	candidates := make([][]string, len(requirements))
	for index, requirement := range requirements {
		candidates[index] = requirement.candidates(evidence)
	}
	assigned := map[string]int{}
	var tryAssign func(index int, visited map[string]bool) bool
	tryAssign = func(index int, visited map[string]bool) bool {
		for _, story := range candidates[index] {
			if visited[story] {
				continue
			}
			visited[story] = true
			holder, taken := assigned[story]
			if !taken || (requirements[holder].Kind == requireState && tryAssign(holder, visited)) {
				assigned[story] = index
				return true
			}
		}
		return false
	}
	for index, requirement := range requirements {
		if requirement.Kind == requireState {
			tryAssign(index, map[string]bool{})
		}
	}
	satisfied := map[int]string{}
	for story, index := range assigned {
		satisfied[index] = story
	}
	// Anatomy and axis requirements do not compete: any candidate satisfies them.
	for index, requirement := range requirements {
		if requirement.Kind != requireState && len(candidates[index]) > 0 {
			satisfied[index] = candidates[index][0]
		}
	}
	return satisfied
}

// storyNamesState reports whether the story declares the state in `states` or
// as a whole hyphen-separated word of its id ("request-error" names "error").
func storyNamesState(story components.StoryDefinition, state string) bool {
	return slices.Contains(story.States, state) || slices.Contains(strings.Split(story.ID, "-"), state)
}

func argEqualsOption(render components.StoryRender, prop, option string) bool {
	value, ok := render.Args[prop].(string)
	return ok && strings.EqualFold(value, option)
}
