package gates

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"react-component-library/internal/components"
)

// aliasVerdict separates the alias findings that block from the declarations a
// reviewer should read.
type aliasVerdict struct {
	Blocking []keyedFinding
	// Unverified are the claims nothing held: staged, so they block an open draft.
	Unverified    []keyedFinding
	Informational []Finding
}

// aliasFindings judges every `aliases` declaration. An alias is a claim that the
// component draws some options exactly as another option, so no story is needed
// for them; the claim must be true of the component:
//
//   - invalid: the prop is not an enum of the component, or an option or the
//     target is not one of its options;
//   - contradicted: the harness tried the alias (the story re-rendered with the
//     prop at the option and at its target) and the two drew differently, or,
//     where it did not try, two stories that differ only in the prop were
//     measured drawing different things;
//   - unverified: a current report measured the version and nothing held the
//     claim: the harness could not try it and no pair of stories shows it. An
//     alias is a claim, not an exemption, so an unproven one blocks an open draft.
//
// Every alias is also reported with its reason, so a reviewer sees what was
// claimed without opening the contract. Only a surface the compiler read can
// refute a declaration; an unread one judges nothing (props-underived owns it).
func aliasFindings(root, storyPath, assetID string, contract *components.StoryContract, surface components.PropSurface, evidence storyEvidence) aliasVerdict {
	var verdict aliasVerdict
	surfaceRead := surface.Status == components.PropSurfaceResolved || surface.Status == components.PropSurfacePartial
	finding := func(code, message, remediation string) Finding {
		return Finding{Code: code, AssetID: assetID, File: repoRel(root, storyPath), Message: message, Remediation: remediation, DocsRef: "docs/concepts/STORY-CONTRACT.md#option-aliases-and-open-sets"}
	}
	block := func(key string, found Finding) {
		verdict.Blocking = append(verdict.Blocking, keyedFinding{Finding: found, Key: key})
	}
	for _, alias := range contract.Aliases {
		verdict.Informational = append(verdict.Informational, finding("catalog.story_alias",
			fmt.Sprintf("%q options %s draw as %q: %s", alias.Prop, strings.Join(quoteAll(alias.Options), ", "), alias.SameAs, alias.Reason),
			"A reviewer should confirm the component draws these options the same way."))
		if !surfaceRead {
			continue
		}
		var field *components.PropField
		for index := range surface.Fields {
			if surface.Fields[index].Path == alias.Prop && surface.Fields[index].Kind == components.StoryFieldEnum {
				field = &surface.Fields[index]
			}
		}
		key := "alias:" + alias.Prop
		if field == nil {
			block(key, finding("catalog.story_alias_invalid", fmt.Sprintf("alias names prop %q, which is not an enum prop of the component", alias.Prop), "Name an enum prop of the component, or delete the alias."))
			continue
		}
		for _, name := range append([]string{alias.SameAs}, alias.Options...) {
			if !slices.Contains(field.Options, name) {
				block(key+":"+name, finding("catalog.story_alias_invalid", fmt.Sprintf("alias of %q names %q, which is not one of its options (%s)", alias.Prop, name, strings.Join(field.Options, ", ")), "Name only options the component's props type declares."))
			}
		}
		for _, option := range alias.Options {
			held, refuted := judgeAlias(alias, option, evidence)
			switch {
			case refuted != "":
				block(key+":"+option, finding("catalog.story_alias_contradicted", refuted, "Delete the alias and add a story that renders the option, or correct the declaration."))
			case !held && evidence.measured:
				verdict.Unverified = append(verdict.Unverified, keyedFinding{Key: key + ":" + option, Finding: finding("catalog.story_alias_unverified",
					fmt.Sprintf("alias says %q=%q draws as %q, but nothing in the current report shows it: the harness could not try it and no two stories differ only in that prop", alias.Prop, option, alias.SameAs),
					"Add a story that renders the option (then the harness compares it with its target), or delete the alias.")})
			}
		}
	}
	return verdict
}

func quoteAll(values []string) []string {
	quoted := make([]string, len(values))
	for index, value := range values {
		quoted[index] = fmt.Sprintf("%q", value)
	}
	return quoted
}

func aliasKey(prop, option, sameAs string) string { return prop + "\x00" + option + "\x00" + sameAs }

// aliasReadingsOf indexes the harness's alias tries across a version's stories.
func aliasReadingsOf(measurements map[string]StoryMeasurement) map[string]AliasReading {
	readings := map[string]AliasReading{}
	for _, measurement := range measurements {
		for _, reading := range measurement.Aliases {
			readings[aliasKey(reading.Prop, reading.Option, reading.SameAs)] = reading
		}
	}
	return readings
}

// judgeAlias says whether the alias of one option is held by a measurement, or
// is refuted (the message says how). The harness's own try comes first: it drew
// both options of the real component. Where it could not try, or the report
// predates the probe, two stories that differ only in the prop stand in for it,
// as evidence either way. Neither proves nothing: held is false and refuted empty.
func judgeAlias(alias components.StoryAlias, option string, evidence storyEvidence) (held bool, refuted string) {
	if reading, tried := evidence.aliasReadings[aliasKey(alias.Prop, option, alias.SameAs)]; tried {
		switch reading.Verdict {
		case "pass":
			return true, ""
		case "fail":
			return false, fmt.Sprintf("alias says %q=%q draws as %q, but the harness drew both and they differ: %s", alias.Prop, option, alias.SameAs, reading.Detail)
		}
	}
	switch first, second, comparison := aliasPairComparison(alias.Prop, option, alias.SameAs, evidence); comparison {
	case pairDrawsSame:
		return true, ""
	case pairDrawsDifferently:
		return false, fmt.Sprintf("alias says %q=%q draws as %q, but stories %q and %q, which differ only in that prop, were measured drawing different things", alias.Prop, option, alias.SameAs, first, second)
	}
	return false, ""
}

type pairComparison int

const (
	pairUncompared pairComparison = iota
	pairDrawsSame
	pairDrawsDifferently
)

// aliasPairComparison finds a pair of stories that differ only in prop (one set
// to option, one to target) and compares their measured drawings. A pair that
// draws differently wins over one that draws the same.
func aliasPairComparison(prop, option, target string, evidence storyEvidence) (first, second string, result pairComparison) {
	for _, left := range evidence.stories {
		leftRender := evidence.renders.Render(left.ID)
		if !argIs(leftRender, prop, option) || evidence.drawnHashes[left.ID] == "" {
			continue
		}
		for _, right := range evidence.stories {
			rightRender := evidence.renders.Render(right.ID)
			if !argIs(rightRender, prop, target) || evidence.drawnHashes[right.ID] == "" || leftRender.DiffersOutsideArgs(rightRender) {
				continue
			}
			if len(otherStoryArgs(leftRender, rightRender, prop)) != 0 {
				continue
			}
			if evidence.drawnHashes[left.ID] != evidence.drawnHashes[right.ID] {
				return left.ID, right.ID, pairDrawsDifferently
			}
			result = pairDrawsSame
		}
	}
	return "", "", result
}

func argIs(render components.StoryRender, prop, option string) bool {
	value, set := render.ArgValue(prop)
	return set && fmt.Sprint(value) == option
}

// Compare resolved inputs so defaults and the absence of a prop are handled
// consistently for both alias checks and inert story diagnostics.
func otherStoryArgs(left, right components.StoryRender, axis string) []string {
	var changed []string
	for key, value := range left.Args {
		if other, ok := right.Args[key]; key != axis && (!ok || !reflect.DeepEqual(value, other)) {
			changed = append(changed, key)
		}
	}
	for key := range right.Args {
		if _, ok := left.Args[key]; key != axis && !ok {
			changed = append(changed, key)
		}
	}
	slices.Sort(changed)
	return changed
}
