package gates

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"react-component-library/internal/components"
)

type requirementKind int

const (
	requireAnatomy requirementKind = iota
	requireAxis
	requireState
)

// storyTrigger is one public prop that derives a requirement. Option is set when
// the prop is an enum and the requirement is met by rendering that option.
type storyTrigger struct {
	Prop   string
	Reason string
	Option string
	// Array marks a trigger that is an array prop placed in the render, which
	// can always hold zero, one or many items.
	Array bool
	// Heuristic marks a trigger inferred from a name or an inherited attribute (a
	// text prop the compiler could not follow to a render but that is called
	// `label`, an `error`-named prop, the HTML disabled attribute) rather than
	// from what the compiler read. Only a requirement with no confirmed trigger can
	// be waived: a declared flag, an enum option, a rendered array or text that
	// reaches a child makes the state reachable by construction.
	Heuristic bool
}

// storyRequirement is one condition a component's props say it can render. For
// an axis requirement State holds the enum prop path.
type storyRequirement struct {
	Kind     requirementKind
	State    string
	Triggers []storyTrigger
	// OpenSet is set on the axis requirement of an enum whose options are a
	// vocabulary (see components.PropField.OpenSet): a story that renders any one
	// option meets it, with or without an axis story.
	OpenSet string
}

// contentNameRE names the props that carry visible content by convention. It is
// only the fallback for a text prop whose value the compiler could not follow to
// a render (read for logic, or forwarded through a helper); a prop the compiler
// sees reach a JSX child is content whatever it is called, and one it sees only
// in aria-*, title, alt or ids is not content whatever it is called.
var contentNameRE = regexp.MustCompile(`(?i)^(children|label|title|description|message|content|text|placeholder|heading|caption|summary|subtitle|body|hint|detail|details|eyebrow|legend)$|(Label|Title|Text|Message|Description|Heading|Caption|Summary|Subtitle|Placeholder|Hint|Detail)$`)

// isContentProp reports whether a text prop holds visible content, which is what
// the empty and overflow states exercise.
func isContentProp(field components.PropField) bool {
	if field.Kind != components.StoryFieldText {
		return false
	}
	if field.ReachesText() {
		return true
	}
	placed := false
	for _, usage := range field.Usage {
		if usage != components.PropUsageLogic && usage != components.PropUsageDelegated {
			placed = true
		}
	}
	return !placed && contentNameRE.MatchString(field.Path)
}

var (
	loadingPropRE  = regexp.MustCompile(`(?i)^(?:is)?(?:loading|pending|busy)$`)
	errorPropRE    = regexp.MustCompile(`(?i)^(?:is|has)?error`)
	disabledPropRE = regexp.MustCompile(`(?i)^(?:is)?disabled$`)
)

// deriveStoryRequirements reads the requirements off the component's public prop
// surface: loading from a boolean loading flag or an enum loading/pending option,
// error from an error prop or enum error option, empty and overflow from text
// props the compiler saw reach a render, empty/one/many from array props placed in
// the render, disabled from a boolean disabled prop (declared, or inherited from
// the element's attribute type), and an axis story for every enum prop.
//
// aliases are the contract's declared option aliases (components.StoryContract.AliasTargets):
// an aliased option draws as another, so it derives no state of its own.
func deriveStoryRequirements(surface components.PropSurface, aliases map[string]map[string]string) []storyRequirement {
	byKey := map[string]*storyRequirement{}
	var order []string
	add := func(kind requirementKind, state string, trigger storyTrigger) {
		key := fmt.Sprintf("%d:%s", kind, state)
		requirement, exists := byKey[key]
		if !exists {
			requirement = &storyRequirement{Kind: kind, State: state}
			byKey[key] = requirement
			order = append(order, key)
		}
		if !slices.ContainsFunc(requirement.Triggers, func(existing storyTrigger) bool {
			return existing.Prop == trigger.Prop && existing.Option == trigger.Option
		}) {
			requirement.Triggers = append(requirement.Triggers, trigger)
		}
	}
	add(requireAnatomy, "anatomy", storyTrigger{Reason: "every renderable asset needs one representative specimen"})
	for _, field := range surface.Fields {
		switch field.Kind {
		case components.StoryFieldEnum:
			add(requireAxis, field.Path, storyTrigger{Prop: field.Path, Reason: fmt.Sprintf("prop %q is an enum with %d options", field.Path, len(field.Options))})
			byKey[fmt.Sprintf("%d:%s", requireAxis, field.Path)].OpenSet = field.OpenSet
			for _, option := range field.Options {
				if _, aliased := aliases[field.Path][option]; aliased {
					continue
				}
				option = strings.ToLower(option)
				switch option {
				case "loading", "pending":
					add(requireState, components.StoryStateLoading, storyTrigger{Prop: field.Path, Option: option, Reason: fmt.Sprintf("prop %q has a %q option", field.Path, option)})
				case "error":
					add(requireState, components.StoryStateError, storyTrigger{Prop: field.Path, Option: option, Reason: fmt.Sprintf("prop %q has an %q option", field.Path, option)})
				}
			}
		case components.StoryFieldBoolean:
			switch {
			case loadingPropRE.MatchString(field.Path):
				add(requireState, components.StoryStateLoading, storyTrigger{Prop: field.Path, Reason: fmt.Sprintf("prop %q is a boolean loading flag", field.Path)})
			case disabledPropRE.MatchString(field.Path):
				add(requireState, components.StoryStateDisabled, storyTrigger{Prop: field.Path, Reason: fmt.Sprintf("prop %q is a boolean disabled flag", field.Path)})
			}
		case components.StoryFieldText:
			if isContentProp(field) {
				trigger := storyTrigger{Prop: field.Path, Heuristic: !field.ReachesText(), Reason: fmt.Sprintf("prop %q holds text or children content", field.Path)}
				add(requireState, components.StoryStateEmpty, trigger)
				add(requireState, components.StoryStateOverflow, trigger)
			}
		case components.StoryFieldArray:
			if field.RendersAsList() {
				trigger := storyTrigger{Prop: field.Path, Array: true, Reason: fmt.Sprintf("prop %q is an array placed in the render", field.Path)}
				add(requireState, components.StoryStateEmpty, trigger)
				add(requireState, components.StoryStateOne, trigger)
				add(requireState, components.StoryStateMany, trigger)
			}
		}
		if errorPropRE.MatchString(field.Path) && field.Kind != components.StoryFieldEnum {
			add(requireState, components.StoryStateError, storyTrigger{Prop: field.Path, Heuristic: true, Reason: fmt.Sprintf("prop %q carries an error", field.Path)})
		}
	}
	if surface.InheritsDisabled() {
		add(requireState, components.StoryStateDisabled, storyTrigger{Prop: "disabled", Heuristic: true, Reason: "the component takes the HTML disabled attribute from its element's props"})
	}
	requirements := make([]storyRequirement, 0, len(order))
	for _, key := range order {
		requirements = append(requirements, *byKey[key])
	}
	return requirements
}

// waivedBy reports whether the contract declares the requirement's state not
// applicable. Anatomy and axis requirements cannot be waived.
func (r storyRequirement) waivedBy(notApplicable map[string]string) bool {
	_, waived := notApplicable[r.State]
	return waived && r.Kind == requireState
}

// key is the requirement's stable identity within an asset: `anatomy`,
// `axis:<prop>`, or `state:<state>`.
func (r storyRequirement) key() string {
	switch r.Kind {
	case requireAnatomy:
		return "anatomy"
	case requireAxis:
		return "axis:" + r.State
	}
	return "state:" + r.State
}

func (r storyRequirement) missing() string {
	switch r.Kind {
	case requireAnatomy:
		return "no story has role anatomy"
	case requireAxis:
		return fmt.Sprintf("no distinct axis story covers prop %q", r.State)
	}
	return fmt.Sprintf("no distinct non-anatomy story renders the %q state", r.State)
}

// triggerText names the prop that derived the requirement, plus up to two more.
func (r storyRequirement) triggerText() string {
	text := r.Triggers[0].Reason
	others := r.Triggers[1:]
	if len(others) == 0 {
		return text
	}
	names := make([]string, 0, 3)
	for _, trigger := range others[:min(len(others), 2)] {
		names = append(names, fmt.Sprintf("%q", trigger.Prop))
	}
	if more := len(others) - len(names); more > 0 {
		names = append(names, fmt.Sprintf("%d more", more))
	}
	return fmt.Sprintf("%s (also %s)", text, strings.Join(names, ", "))
}

func (r storyRequirement) remediation() string {
	switch r.Kind {
	case requireAnatomy:
		return "Mark exactly one default rendered story with role=anatomy."
	case requireAxis:
		return fmt.Sprintf("Add one story with role=axis, axis=%q, and covers listing the rendered options.", r.State)
	}
	return fmt.Sprintf("Add a story with states [%q] whose args or specimen render the state, or waive it truthfully with \"notApplicable\": {%q: \"<why the component cannot be in this state>\"}.", r.State, r.State)
}
