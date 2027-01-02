package capability

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

type flagArg struct {
	Control     string `json:"control,omitempty"`
	LocalOnly   bool   `json:"local_only,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Repeated    bool   `json:"repeated,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Bool        bool   `json:"bool,omitempty"`
	Default     string `json:"default,omitempty"`
}

func (s Setting) flag() flagArg {
	text := s.Name
	if s.Unit != "" {
		text += " (" + s.Unit + ")"
	}
	if len(s.Options) > 0 {
		text += " (" + strings.Join(s.Options, ", ") + ")"
	}
	return flagArg{Name: strings.ReplaceAll(s.ID, "_", "-"), Description: text, Bool: s.Type == "switch", Repeated: listItems[s.Wire] != ""}
}

func (r *Registry) command(m Manifest) (map[string]any, error) {
	args := map[string]any{}
	var flags []flagArg
	var err error
	if m.Engine != EngineVideo && m.IO.needsImage() {
		args["positionals"] = []flagArg{{Name: "input", Description: "Path to the input image", Required: true}}
	}
	binding := map[string]string{"kind": "handler-family", "operation": m.ID}
	effect := "write"
	switch m.Engine {
	case EngineAnalysis:
		binding["family"] = "analyze"
		effect = "read"
	case EngineVideo:
		binding["family"] = "video"
		binding["operation"] = m.CLI.Verb
		flags, err = m.videoArgs(args)
	case EngineAI:
		binding["family"] = "ai-submit"
		flags, err = r.aiFlags(m)
	case EngineCompute:
		binding["family"], flags = r.computeFlags(m)
	default:
		return nil, fmt.Errorf("no command for %s", m.ID)
	}
	if err != nil {
		return nil, err
	}
	if len(flags) > 0 {
		args["flags"] = flags
	}
	args["binding"] = binding
	args["name"] = m.CLI.Verb
	args["description"] = m.Name + ". " + m.Line
	args["needs_api"] = true
	args["governance"] = map[string]any{"effect": effect, "run_eligible": true, "permissions": []string{"network:internal"}}
	return args, nil
}

func (io IO) needsImage() bool {
	for _, p := range io.Inputs {
		if p.Required && (p.Kind == "image" || p.Kind == "vector") && p.Name != ReferencePort {
			return true
		}
	}
	return false
}

// The first video file is positional. Additional file paths stay local to
// the CLI even when a setting has the same name.
func (m Manifest) videoArgs(args map[string]any) ([]flagArg, error) {
	flags := []flagArg{{Name: "operation-id", Description: "Optional idempotency key for a safe retry"}}
	var files []flagArg
	for _, port := range m.IO.Inputs {
		if port.Kind != "text" {
			files = append(files, flagArg{Name: port.Name, Description: port.Description, Required: port.Required, LocalOnly: true})
		}
	}
	if len(files) > 2 {
		return nil, fmt.Errorf("%s: video upload accepts at most two files", m.ID)
	}
	if len(files) > 0 {
		files[0].Name = "input"
		args["positionals"] = files[:1]
		flags = append(flags, files[1:]...)
	}
	return append(flags, m.CLI.Options...), nil
}

func (r *Registry) aiFlags(m Manifest) ([]flagArg, error) {
	defined := map[string]flagArg{"prompt": {Name: "prompt", Description: "Describe the result or the change"}}
	for _, s := range m.Settings {
		f := s.flag()
		if s.Unit == "in" && m.Preset != nil && len(m.Preset.PostSteps) > 0 {
			f.Default = string(s.Default)
		}
		defined[f.Name] = f
	}
	for name, f := range r.doc.AIArguments {
		f.Control = ""
		defined[name] = f
	}
	var flags []flagArg
	for _, name := range m.CLI.Flags {
		f, ok := defined[name]
		if !ok {
			return nil, fmt.Errorf("%s: no control or port for --%s", m.ID, name)
		}
		flags = append(flags, f)
	}
	return append(flags, r.doc.AICommon...), nil
}

func (r *Registry) computeFlags(m Manifest) (string, []flagArg) {
	flags := []flagArg{{Name: "out", Description: "Output file for the result"}}
	if m.Layered {
		return "layers", append(flags, r.doc.LayerArguments...)
	}
	for _, s := range m.Settings {
		flags = append(flags, s.flag())
	}
	for _, p := range m.IO.Inputs {
		if p.Name == "overlay" {
			flags = append(flags, flagArg{Name: p.Name, Description: "Image to place over the source"})
		}
	}
	return "ops-run", flags
}

// CLIManifest publishes complete runtime declarations. The editable command
// file contains only non-tool commands. This output is also used by cli-core,
// Prompt Manager and Program Runtime without starting the app.
func (r *Registry) CLIManifest(base []byte) (string, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(base, &doc); err != nil {
		return "", err
	}
	var groups []map[string]json.RawMessage
	if err := json.Unmarshal(doc["groups"], &groups); err != nil {
		return "", err
	}
	index := map[string]int{}
	commands := make([][]json.RawMessage, len(groups))
	for i, g := range groups {
		var name string
		if err := json.Unmarshal(g["name"], &name); err != nil {
			return "", err
		}
		if _, exists := index[name]; exists {
			return "", fmt.Errorf("duplicate CLI group %q", name)
		}
		index[name] = i
		if err := json.Unmarshal(g["commands"], &commands[i]); err != nil {
			return "", err
		}
	}
	if err := r.appendCommands(index, commands); err != nil {
		return "", err
	}
	for i := range groups {
		groups[i]["commands"], _ = json.Marshal(commands[i])
	}
	doc["groups"], _ = json.Marshal(groups)
	data, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	// One generated command per line keeps diffs local without repeating
	// thousands of lines of common flags.
	data = bytes.ReplaceAll(data, []byte(`},{"binding":`), []byte("},\n{\"binding\":"))
	data = bytes.ReplaceAll(data, []byte(`},{"name":`), []byte("},\n{\"name\":"))
	return string(data) + "\n", nil
}

func (r *Registry) appendCommands(index map[string]int, commands [][]json.RawMessage) error {
	for _, m := range r.doc.Manifests {
		cmd, err := r.command(m)
		if err != nil {
			return err
		}
		i, ok := index[m.CLI.Group]
		if !ok {
			return fmt.Errorf("%s: CLI group %q not found", m.ID, m.CLI.Group)
		}
		data, err := json.Marshal(cmd)
		if err != nil {
			return err
		}
		commands[i] = append(commands[i], data)
	}
	return nil
}
