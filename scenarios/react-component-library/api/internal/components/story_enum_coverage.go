package components

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// StoryCoverageGap is an enum option of a public prop that no story renders.
// Options are part of the public preview surface, so every one must be drawn by
// some story. This file is the one owner of that rule: the story-coverage gate,
// the version check and the draft-publish preflight all call it, over the prop
// surface the compiler reads, so they cannot disagree about what the options are.
type StoryCoverageGap struct {
	Path  string
	Value string
	// Open marks the gap of an open set (see PropField.OpenSet): no story renders
	// any option of the prop, and Value is only a suggestion.
	Open bool
}

func (g StoryCoverageGap) Error() string {
	if g.Open {
		return fmt.Sprintf("story coverage missing for prop %q: no story renders any of its options, such as %q", g.Path, g.Value)
	}
	return fmt.Sprintf("story coverage missing enum value %q for prop %q", g.Value, g.Path)
}

// ErrPropsUnderived fails a coverage check closed: when the compiler cannot read
// the component's props, "no gaps" would be an unfounded answer.
type ErrPropsUnderived struct {
	LibraryID string
	Version   string
	Reason    string
}

func (e ErrPropsUnderived) Error() string {
	return fmt.Sprintf("%s@%s: the component's props cannot be derived (%s), so enum coverage cannot be checked", e.LibraryID, e.Version, e.Reason)
}

// StoryCoverageGaps returns, deterministically, every option of every top-level
// enum prop of the surface that no story renders. A story renders an option when
// its resolved args set the prop to it, or, for a story that composes a specimen
// or harness (whose args do not reach the component), when it draws the option as
// described below. A story that leaves the prop out renders the component's code
// default, because the analysis fills absent args from the surface. Inert stories
// render what their args say, so they count.
//
// Two rules keep a contract from padding stories. An option the contract declares
// an alias of another (`aliases`) counts when its target does. An enum whose
// options are an open set (see PropField.OpenSet: icon names, CSS keywords) needs
// one rendered option, not each.
//
// A specimen story counts for the options its story.tsx, read from storyDir,
// shows it drawing: those its args set and the specimen receives, and those its
// `covers` lists that the specimen names or receives (see specimenDrawn). A
// harness story counts for what it lists in `covers`.
//
// renders is the caller's render analysis of the contract over this surface; nil
// analyses the contract here. The gate and the draft-publish preflight both come
// through here, so neither can accept a coverage claim the other rejects.
func StoryCoverageGaps(contract *StoryContract, surface PropSurface, renders *StoryRenders, storyDir string) ([]StoryCoverageGap, error) {
	if contract == nil {
		return nil, nil
	}
	if renders == nil {
		var err error
		if renders, err = AnalyzeStoryRenders(contract, RenderBasis{Identify: SpecimenIdentityOf(storyDir), Surface: &surface}); err != nil {
			return nil, err
		}
	}
	drawn := specimenDrawn(storyDir, contract, renders)
	var gaps []StoryCoverageGap
	for _, field := range surface.Fields {
		if field.Kind != StoryFieldEnum {
			continue
		}
		rendered := map[string]bool{}
		for _, story := range contract.Stories {
			render := renders.Render(story.ID)
			if render.Composition.Specimen != nil || render.Composition.Harness != nil {
				for option := range drawn[story.ID][field.Path] {
					rendered[option] = true
				}
				if render.Composition.Harness != nil {
					for _, covered := range story.Covers[field.Path] {
						rendered[strings.Trim(strings.TrimSpace(string(covered)), `"`)] = true
					}
				}
				continue
			}
			if value, set := render.ArgValue(field.Path); set {
				rendered[fmt.Sprint(value)] = true
			}
		}
		// An option the component draws as another counts when that one is drawn.
		for option, target := range contract.AliasTargets()[field.Path] {
			if rendered[target] && slices.Contains(field.Options, target) {
				rendered[option] = true
			}
		}
		if field.OpenSet != "" {
			// The options are a vocabulary: one rendered option shows the prop works.
			if len(field.Options) > 0 && !slices.ContainsFunc(field.Options, func(option string) bool { return rendered[option] }) {
				gaps = append(gaps, StoryCoverageGap{Path: field.Path, Value: field.Options[0], Open: true})
			}
			continue
		}
		for _, option := range field.Options {
			if !rendered[option] {
				gaps = append(gaps, StoryCoverageGap{Path: field.Path, Value: option})
			}
		}
	}
	sort.Slice(gaps, func(i, j int) bool {
		if gaps[i].Path == gaps[j].Path {
			return gaps[i].Value < gaps[j].Value
		}
		return gaps[i].Path < gaps[j].Path
	})
	return gaps, nil
}

// EnumCoverageGaps reads a version's props with the compiler and returns the
// enum options its story contract leaves unrendered. libraryRoot is the library
// directory (the one that holds components/, hooks/, ...). It fails closed with
// ErrPropsUnderived when the props cannot be read, and reports nothing for an
// asset that exports a hook or helper, which has no preview surface.
func EnumCoverageGaps(ctx context.Context, libraryRoot string, c Component, version string, contract *StoryContract) ([]StoryCoverageGap, error) {
	versionDir := filepath.Join(libraryRoot, componentAssetRoot(c), c.Slug, "versions", version)
	deriver, err := NewPropSurfaceDeriver(libraryRoot, libraryRoot)
	if err != nil {
		return nil, err
	}
	surfaces, err := deriver.Derive(ctx, versionDir)
	if err != nil {
		return nil, err
	}
	absolute, err := filepath.Abs(versionDir)
	if err != nil {
		return nil, err
	}
	surface, ok := surfaces[absolute]
	if !ok {
		return nil, errors.New("derive props: no surface returned for " + versionDir)
	}
	switch surface.Status {
	case PropSurfaceNotComponent, PropSurfaceMissing:
		return nil, nil
	case PropSurfaceUnderived:
		return nil, ErrPropsUnderived{LibraryID: c.LibraryID, Version: version, Reason: surface.Reason}
	}
	return StoryCoverageGaps(contract, surface, nil, versionDir)
}
