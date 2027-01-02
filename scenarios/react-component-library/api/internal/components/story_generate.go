package components

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

//go:embed fixtures/story-arg-templates.json
var storyArgTemplateJSON []byte

type storyArgTemplateCatalog struct {
	SchemaVersion int               `json:"schemaVersion"`
	Text          map[string]string `json:"text"`
	Number        float64           `json:"number"`
	Boolean       bool              `json:"boolean"`
	Arrays        map[string][]any  `json:"arrays"`
	Object        map[string]any    `json:"object"`
}

var storyArgTemplates = func() storyArgTemplateCatalog {
	var templates storyArgTemplateCatalog
	if err := json.Unmarshal(storyArgTemplateJSON, &templates); err != nil || templates.SchemaVersion != 1 {
		panic("invalid embedded story arg templates")
	}
	return templates
}()

// GenerateStoryContract adds the compiler-derived stories missing from a
// version. Existing authored stories are retained as argument templates; this
// makes generation safe to repeat and keeps hand-authored checks intact.
func GenerateStoryContract(ctx context.Context, libraryRoot, versionDir, asset string) ([]byte, error) {
	deriver, err := NewPropSurfaceDeriver(RepositoryRootFromLibrary(libraryRoot), libraryRoot)
	if err != nil {
		return nil, err
	}
	surfaces, err := deriver.Derive(ctx, versionDir)
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(versionDir)
	if err != nil {
		return nil, err
	}
	surface, ok := surfaces[abs]
	if !ok {
		return nil, fmt.Errorf("derive props: no surface returned for %s", versionDir)
	}
	if surface.Status != PropSurfaceResolved && surface.Status != PropSurfacePartial {
		return nil, fmt.Errorf("derive props for %s: %s (%s)", asset, surface.Status, surface.Reason)
	}
	path := filepath.Join(versionDir, "story.json")
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read story contract: %w", err)
	}
	return GenerateStoryContractFromSurface(raw, surface, asset, versionDir)
}

// GenerateStoryContractFromSurface is the deterministic core used by the API,
// scaffolder, and focused tests. Fixture templates are deliberately small and
// stable: typical text, empty/overflow text, and empty/one/many collections.
func GenerateStoryContractFromSurface(raw []byte, surface PropSurface, asset string, storyDirs ...string) ([]byte, error) {
	contract := &StoryContract{SchemaVersion: 5, Kind: StoryKindComponent, Environment: StoryEnvironment{Fixtures: []StoryFixture{}}}
	newContract := len(strings.TrimSpace(string(raw))) == 0
	if len(strings.TrimSpace(string(raw))) > 0 {
		parsed, _ := ParseStoryContract(raw)
		if parsed == nil {
			return nil, fmt.Errorf("existing story contract is not parseable")
		}
		contract = parsed
	}
	if contract.Kind == "" {
		contract.Kind = StoryKindComponent
	}
	if contract.SchemaVersion == 0 {
		contract.SchemaVersion = 5
	}
	if newContract && len(contract.Args.Fields) == 0 {
		contract.Args.Fields = surface.StoryFields()
		if surface.InheritsDisabled() {
			contract.Args.Fields = append(contract.Args.Fields, StoryField{Path: "disabled", Kind: StoryFieldBoolean, Default: rawValue(false)})
		}
	}
	if contract.Environment.Fixtures == nil {
		contract.Environment.Fixtures = []StoryFixture{}
	}
	if len(contract.Stories) == 0 {
		contract.Stories = append(contract.Stories, StoryDefinition{ID: "anatomy", Name: "Anatomy", Role: "anatomy", Args: rawArgs(templateArgs(surface, "typical"))})
	} else {
		ensureAnatomy(contract, surface)
	}
	template := completeStoryArgs(rawArgs(anatomyArgs(contract, surface)), surface, contract.Args.Fields)
	for i := range contract.Stories {
		if strings.EqualFold(contract.Stories[i].Role, "anatomy") || contract.Stories[i].ID == "anatomy" {
			contract.Stories[i].Args = rawArgs(completeStoryArgs(contract.Stories[i].Args, surface, contract.Args.Fields))
		}
	}
	storyDir := ""
	if len(storyDirs) > 0 {
		storyDir = storyDirs[0]
	}
	gaps, err := StoryCoverageGaps(contract, surface, nil, storyDir)
	if err != nil {
		return nil, err
	}
	fields := surface.Fields
	if surface.InheritsDisabled() {
		fields = append(append([]PropField(nil), surface.Fields...), PropField{Path: "disabled", Kind: StoryFieldBoolean, Default: "false"})
	}
	for _, field := range fields {
		if field.Kind == StoryFieldEnum {
			for _, option := range missingOptions(field, gaps) {
				args := cloneArgs(template)
				args[field.Path] = option
				upsertGeneratedStory(contract, StoryDefinition{ID: generatedStoryID(field.Path + "-" + option), Name: title(field.Path) + " " + title(option), Role: "axis", Axis: field.Path, Covers: map[string][]json.RawMessage{field.Path: {rawValue(option)}}, Args: rawArgs(args)})
			}
		}
		for _, story := range derivedStateStories(field, template) {
			if !contractHasState(contract, story.States[0]) {
				upsertGeneratedStory(contract, story)
			}
		}
	}
	if len(contract.Stories) == 0 {
		return nil, fmt.Errorf("no stories generated for %s", asset)
	}
	encoded, err := json.MarshalIndent(contract, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode generated story contract: %w", err)
	}
	encoded = append(encoded, '\n')
	parsed, diagnostics := ParseStoryContract(encoded)
	if parsed == nil || len(StoryContractErrors(diagnostics)) > 0 {
		return nil, fmt.Errorf("generated story contract is invalid: %v", StoryContractErrors(diagnostics))
	}
	return encoded, nil
}

func contractHasState(contract *StoryContract, state string) bool {
	for _, story := range contract.Stories {
		if slices.Contains(story.States, state) || slices.Contains(strings.Split(story.ID, "-"), state) {
			return true
		}
	}
	return false
}

func completeStoryArgs(raw json.RawMessage, surface PropSurface, fields []StoryField) map[string]any {
	args := map[string]any{}
	for _, field := range surface.Fields {
		if field.Required {
			args[field.Path] = fixtureTemplate(field, "typical")
		}
	}
	for _, field := range fields {
		if field.Required {
			if _, exists := args[field.Path]; exists {
				continue
			}
			args[field.Path] = storyFieldTemplate(field)
		}
	}
	var authored map[string]any
	if json.Unmarshal(raw, &authored) == nil {
		for key, value := range authored {
			args[key] = value
		}
	}
	return args
}

func storyFieldTemplate(field StoryField) any {
	var value any
	if len(field.Default) > 0 && json.Unmarshal(field.Default, &value) == nil {
		return value
	}
	switch field.Kind {
	case StoryFieldEnum:
		if len(field.Options) > 0 && json.Unmarshal(field.Options[0], &value) == nil {
			return value
		}
	case StoryFieldText:
		return fixtureText(field.Path)
	case StoryFieldBoolean:
		return storyArgTemplates.Boolean
	case StoryFieldNumber:
		return storyArgTemplates.Number
	case StoryFieldArray:
		return append([]any(nil), storyArgTemplates.Arrays["empty"]...)
	case StoryFieldObject, StoryFieldStructured:
		return cloneArgs(storyArgTemplates.Object)
	}
	return nil
}

func missingOptions(field PropField, gaps []StoryCoverageGap) []string {
	var options []string
	for _, gap := range gaps {
		if gap.Path == field.Path && (gap.Open || gap.Value != "") {
			options = append(options, gap.Value)
			if gap.Open {
				break
			}
		}
	}
	return options
}

func ensureAnatomy(contract *StoryContract, surface PropSurface) {
	for _, story := range contract.Stories {
		if strings.EqualFold(story.Role, "anatomy") {
			return
		}
	}
	args := templateArgs(surface, "typical")
	contract.Stories = append([]StoryDefinition{{ID: "anatomy", Name: "Anatomy", Role: "anatomy", Args: rawArgs(args)}}, contract.Stories...)
}

func anatomyArgs(contract *StoryContract, surface PropSurface) map[string]any {
	for _, story := range contract.Stories {
		if !strings.EqualFold(story.Role, "anatomy") && story.ID != "anatomy" {
			continue
		}
		var args map[string]any
		if json.Unmarshal(story.Args, &args) == nil && args != nil {
			return args
		}
	}
	return templateArgs(surface, "typical")
}

func templateArgs(surface PropSurface, shape string) map[string]any {
	args := map[string]any{}
	surface.applyDefaults(args)
	for _, field := range surface.Fields {
		if _, exists := args[field.Path]; exists {
			continue
		}
		args[field.Path] = fixtureTemplate(field, shape)
	}
	return args
}

func fixtureTemplate(field PropField, shape string) any {
	switch field.Kind {
	case StoryFieldEnum:
		if field.Default != "" {
			return field.Default
		}
		if len(field.Options) > 0 {
			return field.Options[0]
		}
	case StoryFieldText:
		if shape == "overflow" {
			return storyArgTemplates.Text["overflow"]
		}
		if shape == "empty" {
			return ""
		}
		return fixtureText(field.Path)
	case StoryFieldBoolean:
		return storyArgTemplates.Boolean
	case StoryFieldNumber:
		return storyArgTemplates.Number
	case StoryFieldArray:
		if field.Item != nil && field.Item.Kind != StoryFieldText && (shape == "one" || shape == "many") {
			count := 1
			if shape == "many" {
				count = 3
			}
			values := make([]any, count)
			for i := range values {
				values[i] = fixtureItem(field.Item)
			}
			return values
		}
		if values, ok := storyArgTemplates.Arrays[shape]; ok {
			return append([]any(nil), values...)
		}
		return []any{}
	case StoryFieldObject, StoryFieldStructured:
		return cloneArgs(storyArgTemplates.Object)
	}
	return nil
}

func fixtureText(path string) string {
	name := strings.ToLower(path)
	switch {
	case strings.Contains(name, "label"):
		return storyArgTemplates.Text["label"]
	case strings.Contains(name, "children"):
		return storyArgTemplates.Text["children"]
	case strings.Contains(name, "title"):
		return storyArgTemplates.Text["title"]
	case strings.Contains(name, "description"), strings.Contains(name, "message"):
		if strings.Contains(name, "message") {
			return storyArgTemplates.Text["message"]
		}
		return storyArgTemplates.Text["description"]
	case strings.Contains(name, "placeholder"):
		return storyArgTemplates.Text["placeholder"]
	default:
		return storyArgTemplates.Text["default"]
	}
}

func fixtureItem(item *PropItem) any {
	if item == nil {
		return storyArgTemplates.Text["default"]
	}
	switch item.Kind {
	case StoryFieldText:
		return storyArgTemplates.Text["default"]
	case StoryFieldNumber:
		return storyArgTemplates.Number
	case StoryFieldBoolean:
		return !storyArgTemplates.Boolean
	case StoryFieldEnum:
		if len(item.Options) > 0 {
			return item.Options[0]
		}
	case StoryFieldObject, StoryFieldStructured:
		value := map[string]any{}
		for _, field := range item.Fields {
			value[field.Path] = fixtureTemplate(field, "typical")
		}
		return value
	}
	return storyArgTemplates.Text["default"]
}

func derivedStateStories(field PropField, template map[string]any) []StoryDefinition {
	var states []string
	if field.Kind == StoryFieldBoolean {
		name := strings.ToLower(strings.TrimPrefix(field.Path, "is"))
		if name == "loading" || name == "pending" || name == "busy" {
			states = append(states, "loading")
		}
		if name == "disabled" {
			states = append(states, "disabled")
		}
	}
	if field.Kind == StoryFieldEnum {
		for _, option := range field.Options {
			lower := strings.ToLower(option)
			if lower == "loading" || lower == "pending" {
				states = append(states, "loading")
			}
			if lower == "error" {
				states = append(states, "error")
			}
		}
	}
	if field.Kind == StoryFieldText && field.ReachesText() {
		states = append(states, "empty", "overflow")
	}
	if field.Kind == StoryFieldArray && field.RendersAsList() {
		states = append(states, "empty", "one", "many")
	}
	if strings.HasPrefix(strings.ToLower(field.Path), "error") || strings.HasPrefix(strings.ToLower(field.Path), "iserror") || strings.HasPrefix(strings.ToLower(field.Path), "haserror") {
		if field.Kind != StoryFieldEnum {
			states = append(states, "error")
		}
	}
	seen := map[string]bool{}
	var stories []StoryDefinition
	for _, state := range states {
		if seen[state] {
			continue
		}
		seen[state] = true
		args := cloneArgs(template)
		shape := state
		switch field.Kind {
		case StoryFieldEnum:
			for _, option := range field.Options {
				if strings.EqualFold(option, state) || (state == "loading" && strings.EqualFold(option, "pending")) {
					args[field.Path] = option
					break
				}
			}
		case StoryFieldBoolean:
			args[field.Path] = true
		case StoryFieldText:
			if state == "error" {
				args[field.Path] = storyArgTemplates.Text["error"]
			} else {
				args[field.Path] = fixtureTemplate(field, shape)
			}
		default:
			args[field.Path] = fixtureTemplate(field, shape)
		}
		stories = append(stories, StoryDefinition{ID: generatedStoryID(field.Path + "-" + state), Name: title(state), Role: "boundary", States: []string{state}, Args: rawArgs(args)})
	}
	return stories
}

func upsertGeneratedStory(contract *StoryContract, generated StoryDefinition) {
	var target *StoryDefinition
	for i := range contract.Stories {
		existing := &contract.Stories[i]
		if existing.ID != generated.ID {
			continue
		}
		target = existing
		break
	}
	if target == nil && generated.Axis != "" && len(generated.Covers[generated.Axis]) == 1 {
		option := generated.Covers[generated.Axis][0]
		for i := range contract.Stories {
			if storyHasOnlyArg(contract.Stories[i], generated.Axis, option) {
				target = &contract.Stories[i]
				break
			}
		}
	}
	if target != nil {
		args := completeStoryArgs(generated.Args, PropSurface{}, nil)
		var authored map[string]any
		if json.Unmarshal(target.Args, &authored) == nil {
			for key, value := range authored {
				args[key] = value
			}
		}
		if generated.Axis != "" {
			args[generated.Axis] = mustRawValue(generated.Covers[generated.Axis][0])
		}
		if target.Name == "" {
			target.Name = generated.Name
		}
		target.Role = generated.Role
		target.Axis = generated.Axis
		target.Covers = generated.Covers
		target.States = generated.States
		target.Args = rawArgs(args)
		// A generated fixture mounts the asset itself. A specimen cannot count
		// an arg it never receives, so its story module must not shadow the args.
		target.Composition = nil
		return
	}
	contract.Stories = append(contract.Stories, generated)
}

func storyHasOnlyArg(story StoryDefinition, path string, expected json.RawMessage) bool {
	var args map[string]json.RawMessage
	if json.Unmarshal(story.Args, &args) != nil || len(args) != 1 {
		return false
	}
	value, ok := args[path]
	return ok && jsonValuesEqual(value, expected)
}

func mustRawValue(raw json.RawMessage) any {
	var value any
	if json.Unmarshal(raw, &value) == nil {
		return value
	}
	return nil
}

func cloneArgs(args map[string]any) map[string]any {
	clone := make(map[string]any, len(args))
	for key, value := range args {
		clone[key] = value
	}
	return clone
}

func rawArgs(args map[string]any) json.RawMessage {
	if args == nil {
		args = map[string]any{}
	}
	raw, _ := json.Marshal(args)
	return raw
}

func rawValue(value any) json.RawMessage { raw, _ := json.Marshal(value); return raw }

var storyIDPattern = regexp.MustCompile(`[^a-z0-9]+`)

func generatedStoryID(value string) string {
	return strings.Trim(storyIDPattern.ReplaceAllString(strings.ToLower(value), "-"), "-")
}
func title(value string) string {
	if value == "" {
		return ""
	}
	return strings.ToUpper(value[:1]) + value[1:]
}
