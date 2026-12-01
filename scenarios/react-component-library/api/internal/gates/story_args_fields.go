package gates

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"react-component-library/internal/components"
)

// ValidateStoryArgsFields makes hand-authored args.fields visible while the
// index projection serves the source-derived fields to consumers.
func ValidateStoryArgsFields(scope Scope) (Result, error) {
	targets, err := authoredStoryVersions(scope)
	if err != nil {
		return Result{}, err
	}
	surfaces, err := derivePropSurfaces(scope, targets)
	if err != nil {
		return Result{}, err
	}
	debt, err := scope.storyDebt()
	if err != nil {
		return Result{}, err
	}
	result := Result{}
	stage := findingStager{result: &result, debt: debt}
	measured := map[string]bool{}
	for _, target := range targets {
		measured[target.AssetID] = true
		storyPath := filepath.Join(target.VersionDir, "story.json")
		storyData, readErr := os.ReadFile(storyPath)
		if os.IsNotExist(readErr) {
			continue
		}
		if readErr != nil {
			return Result{}, readErr
		}
		contract, diagnostics := components.ParseStoryContract(storyData)
		if contract == nil || len(components.StoryContractErrors(diagnostics)) > 0 {
			// Read, not measured: story-grammar reports the invalid contract once.
			result.Inspected++
			continue
		}
		surface := surfaces[target.VersionDir]
		derived := surface.StoryFields()
		result.Inspected++
		// A surface the compiler could not read leaves hand-authored fields as the
		// only description of the props; story-coverage reports the underived
		// props, so this gate does not call the copy redundant.
		if surface.Unread() || len(contract.Args.Fields) == 0 || storyFieldsEquivalent(contract.Args.Fields, derived) {
			continue
		}
		stage.place(storyPath, Finding{
			Code: "catalog.args_fields_hand_authored", AssetID: target.AssetID, File: repoRel(scope.Root, storyPath),
			Message:     fmt.Sprintf("%s: story.json declares %d args.fields but source derivation produced %d", filepath.Base(target.VersionDir), len(contract.Args.Fields), len(derived)),
			Remediation: "Remove the hand-authored args.fields copy; the indexed read model derives fields from the component props type.",
			DocsRef:     "docs/concepts/STORY-CONTRACT.md#derived-requirements",
		}, "args-fields")
	}
	result.InformationalFindings = append(result.InformationalFindings, debt.staleFindings("story-args-fields", func(asset string) bool { return measured[asset] })...)
	return nonEmpty(result, "story-args-fields"), nil
}

func storyFieldsEquivalent(left, right []components.StoryField) bool {
	type comparableField struct {
		Path     string                    `json:"path"`
		Kind     components.StoryFieldKind `json:"kind"`
		Required bool                      `json:"required"`
		Options  []json.RawMessage         `json:"options,omitempty"`
	}
	project := func(fields []components.StoryField) []comparableField {
		out := make([]comparableField, 0, len(fields))
		for _, field := range fields {
			// Option order is presentation, not contract.
			options := slices.Clone(field.Options)
			slices.SortFunc(options, func(left, right json.RawMessage) int { return strings.Compare(string(left), string(right)) })
			out = append(out, comparableField{Path: field.Path, Kind: field.Kind, Required: field.Required, Options: options})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
		return out
	}
	leftJSON, _ := json.Marshal(project(left))
	rightJSON, _ := json.Marshal(project(right))
	return string(leftJSON) == string(rightJSON)
}
