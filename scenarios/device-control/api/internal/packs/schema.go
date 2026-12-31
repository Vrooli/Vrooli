// Package packs owns the data-driven device capability format. A pack is a
// reviewed declaration of what a device type can do and the bounded tools that
// do it. The generic "pack" strategy projects an activated pack onto the
// ordinary strategy contract, so a new device type does not need a bespoke Go
// adapter. Packs are local data; they are queried, verified, activated and
// invoked through one store.
package packs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v5"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	// Schema is the only pack schema this version reads.
	Schema = "device-control.pack/v1"
	// StateSchema is the activation file written beside pack folders.
	StateSchema = "device-control.pack-state/v1"

	// MaxPackBytes bounds one pack.json document.
	MaxPackBytes = 1 << 20
	// DefaultToolTimeout applies when a tool declares no timeout.
	DefaultToolTimeout = 5 * time.Second
	// MaxToolTimeout bounds one tool invocation.
	MaxToolTimeout = 30 * time.Second
	// MaxToolOutput bounds captured stdout and stderr.
	MaxToolOutput = 1 << 20

	SafetyFree  = "free"
	SafetyAsk   = "ask"
	SafetyNever = "never"

	PolicyAsk           = "ask"
	PolicyFreeWhileIdle = "free-while-idle"
	PolicyNever         = "never"

	ModalityProperty   = "property"
	ModalitySensor     = "sensor"
	ModalityMedia      = "media"
	ModalityScreenshot = "screenshot"

	OutputText = "text"
	OutputJSON = "json"
)

var (
	packIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,63}$`)
	itemIDPattern = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,63}$`)
	toolIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
)

// Kinds returns the closed capability kind vocabulary.
func Kinds() []string {
	return []string{"media", "content", "property", "sensor", "observation", "input"}
}

// Modalities returns the strategy capability modalities a pack may declare.
func Modalities() []string {
	return []string{ModalityProperty, ModalitySensor, ModalityMedia, ModalityScreenshot}
}

// Safeties returns the closed safety vocabulary from least to most restrictive.
func Safeties() []string { return []string{SafetyFree, SafetyAsk, SafetyNever} }

// PhysicalPolicies returns the closed operator grant default vocabulary.
func PhysicalPolicies() []string { return []string{PolicyAsk, PolicyFreeWhileIdle, PolicyNever} }

// ToolOutputs returns the closed tool output vocabulary.
func ToolOutputs() []string { return []string{OutputText, OutputJSON} }

// Pack is one declared device capability pack.
type Pack struct {
	Schema         string       `json:"schema"`
	ID             string       `json:"id"`
	Title          string       `json:"title"`
	Description    string       `json:"description,omitempty"`
	DeviceClass    string       `json:"device_class,omitempty"`
	Transports     []string     `json:"transports,omitempty"`
	Version        string       `json:"version"`
	PhysicalPolicy string       `json:"physical_policy,omitempty"`
	Capabilities   []Capability `json:"capabilities"`
	Tools          []Tool       `json:"tools"`
	Fixtures       []Fixture    `json:"fixtures,omitempty"`
	Provenance     Provenance   `json:"provenance,omitempty"`
}

// Capability is one user-visible ability backed by one or more tool actions.
// Safety defaults to the pack's physical policy for physical capabilities and
// to free otherwise. An action may narrow it further; never is final.
type Capability struct {
	ID          string                        `json:"id"`
	Name        string                        `json:"name,omitempty"`
	Description string                        `json:"description,omitempty"`
	Kind        string                        `json:"kind"`
	Modality    string                        `json:"modality"`
	Safety      string                        `json:"safety,omitempty"`
	Physical    bool                          `json:"physical,omitempty"`
	Actions     []Action                      `json:"actions"`
	Properties  []strategy.PropertyDescriptor `json:"properties,omitempty"`
}

// Action binds one convention-named action to a declared tool. Args values may
// contain ${name} placeholders filled from the invocation's typed arguments.
type Action struct {
	Name   string         `json:"name"`
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args,omitempty"`
	Safety string         `json:"safety,omitempty"`
}

// Tool is one bounded executable inside the pack directory. Command is argv,
// never a shell string.
type Tool struct {
	ID          string         `json:"id"`
	Description string         `json:"description,omitempty"`
	Command     []string       `json:"command"`
	ArgsSchema  map[string]any `json:"args_schema,omitempty"`
	TimeoutMS   int            `json:"timeout_ms,omitempty"`
	Output      string         `json:"output,omitempty"`
	Safety      string         `json:"safety,omitempty"`
}

// Fixture is one saved input/expectation pair replayed by an explicit verify.
type Fixture struct {
	ID                   string         `json:"id"`
	Tool                 string         `json:"tool"`
	Args                 map[string]any `json:"args,omitempty"`
	ExpectExitCode       *int           `json:"expect_exit_code,omitempty"`
	ExpectStdoutContains string         `json:"expect_stdout_contains,omitempty"`
	ExpectStderrContains string         `json:"expect_stderr_contains,omitempty"`
}

// Provenance records where the pack came from and which evidence backs it.
type Provenance struct {
	AgentRun   string   `json:"agent_run,omitempty"`
	Sources    []string `json:"sources,omitempty"`
	Fixtures   []string `json:"fixtures,omitempty"`
	VerifiedAt string   `json:"verified_at,omitempty"`
	Notes      string   `json:"notes,omitempty"`
}

// DefaultDeviceClass is the class a pack gets when it names none.
const DefaultDeviceClass = strategy.ClassCustom

// Normalize fills defaults that do not change meaning so callers can compare
// effective declarations without re-implementing each rule.
func (p *Pack) Normalize() {
	if p.PhysicalPolicy == "" {
		p.PhysicalPolicy = PolicyAsk
	}
	if p.DeviceClass == "" {
		p.DeviceClass = DefaultDeviceClass
	}
	for index := range p.Tools {
		if p.Tools[index].Output == "" {
			p.Tools[index].Output = OutputJSON
		}
		if p.Tools[index].TimeoutMS == 0 {
			p.Tools[index].TimeoutMS = int(DefaultToolTimeout / time.Millisecond)
		}
	}
}

// EffectiveSafety returns the safety a capability action runs under. The most
// restrictive of capability, action and tool policy wins. A missing capability
// safety defaults to the pack physical policy for physical capabilities.
func (p Pack) EffectiveSafety(capability Capability, action Action, tool Tool) string {
	safety := capability.Safety
	if safety == "" {
		if capability.Physical {
			safety = p.PhysicalPolicy
			if safety == "" {
				safety = PolicyAsk
			}
		} else {
			safety = SafetyFree
		}
	}
	// The pack physical policy can only tighten the effective result, never
	// loosen it. A "never" grant refuses even a capability that forgot safety.
	if capability.Physical && p.PhysicalPolicy == PolicyNever && safety == SafetyFree {
		safety = SafetyNever
	}
	for _, narrower := range []string{action.Safety, tool.Safety} {
		if narrower != "" && safetyRank(narrower) > safetyRank(safety) {
			safety = narrower
		}
	}
	return safety
}

func safetyRank(safety string) int {
	switch safety {
	case SafetyNever:
		return 3
	case SafetyAsk:
		return 2
	case SafetyFree:
		return 1
	default:
		return 4
	}
}

// Validate checks one pack's schema and every path/tool/safety invariant. The
// caller supplies the directory the pack is stored in so file references can be
// proved to stay inside it.
func Validate(pack Pack, dir string) []string {
	pack.Normalize()
	var problems []string
	problem := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	if pack.Schema != Schema {
		problem("schema must be %q", Schema)
	}
	if !packIDPattern.MatchString(pack.ID) {
		problem("id must match %s", packIDPattern.String())
	}
	if strings.TrimSpace(pack.Title) == "" || len(pack.Title) > 160 {
		problem("title is required and must be at most 160 characters")
	}
	if strings.TrimSpace(pack.Version) == "" || len(pack.Version) > 32 {
		problem("version is required and must be at most 32 characters")
	}
	if !slices.Contains(PhysicalPolicies(), pack.PhysicalPolicy) {
		problem("physical_policy must be one of %v", PhysicalPolicies())
	}
	if !strategy.IsDeviceClass(pack.DeviceClass) {
		problem("device_class %q is not a declared device class", pack.DeviceClass)
	}
	seenTransports := map[string]bool{}
	for _, transport := range pack.Transports {
		name := strings.TrimSpace(transport)
		if name == "" || len(name) > 32 {
			problem("transport names must be non-empty and at most 32 characters")
		}
		if seenTransports[name] {
			problem("duplicate transport %q", name)
		}
		seenTransports[name] = true
	}
	if len(pack.Capabilities) == 0 {
		problem("at least one capability is required")
	}
	if len(pack.Tools) == 0 && len(pack.Capabilities) > 0 {
		problem("at least one tool is required")
	}
	tools := map[string]Tool{}
	for _, tool := range pack.Tools {
		if !toolIDPattern.MatchString(tool.ID) {
			problem("tool %q: id must match %s", tool.ID, toolIDPattern.String())
		}
		if _, duplicate := tools[tool.ID]; duplicate {
			problem("duplicate tool %q", tool.ID)
		}
		tools[tool.ID] = tool
		if len(tool.Command) == 0 {
			problem("tool %q: command is required", tool.ID)
			continue
		}
		if len(tool.Command) > 32 {
			problem("tool %q: command has too many arguments", tool.ID)
		}
		if tool.TimeoutMS < 0 || time.Duration(tool.TimeoutMS)*time.Millisecond > MaxToolTimeout {
			problem("tool %q: timeout_ms must be between 1 and %d", tool.ID, MaxToolTimeout/time.Millisecond)
		}
		if !slices.Contains(ToolOutputs(), tool.Output) {
			problem("tool %q: output must be one of %v", tool.ID, ToolOutputs())
		}
		if tool.Safety != "" && !slices.Contains(Safeties(), tool.Safety) {
			problem("tool %q: safety must be one of %v", tool.ID, Safeties())
		}
		if tool.ArgsSchema != nil {
			if _, err := compileSchema(tool.ArgsSchema); err != nil {
				problem("tool %q: args_schema is invalid: %v", tool.ID, err)
			}
		}
		for _, argument := range tool.Command {
			if argument == "" {
				problem("tool %q: command arguments must be non-empty", tool.ID)
				break
			}
			if strings.HasPrefix(argument, "/") || strings.Contains(argument, "..") {
				problem("tool %q: command argument %q must stay inside the pack", tool.ID, argument)
				continue
			}
			if strings.HasPrefix(argument, "-") {
				continue
			}
			if strings.Contains(argument, "/") || strings.HasPrefix(argument, "tools/") || strings.HasPrefix(argument, "fixtures/") {
				if err := requirePackFile(dir, argument); err != nil {
					problem("tool %q: %v", tool.ID, err)
				}
			}
		}
		if !strings.Contains(tool.Command[0], "/") {
			if !isSafeName(tool.Command[0]) {
				problem("tool %q: command executable %q is not a plain program name", tool.ID, tool.Command[0])
			}
		}
	}
	seenCaps := map[string]bool{}
	for _, capability := range pack.Capabilities {
		if !itemIDPattern.MatchString(capability.ID) {
			problem("capability %q: id must match %s", capability.ID, itemIDPattern.String())
		}
		if seenCaps[capability.ID] {
			problem("duplicate capability %q", capability.ID)
		}
		seenCaps[capability.ID] = true
		if !slices.Contains(Kinds(), capability.Kind) {
			problem("capability %q: kind must be one of %v", capability.ID, Kinds())
		}
		if !slices.Contains(Modalities(), capability.Modality) {
			problem("capability %q: modality must be one of %v", capability.ID, Modalities())
		}
		if capability.Safety != "" && !slices.Contains(Safeties(), capability.Safety) {
			problem("capability %q: safety must be one of %v", capability.ID, Safeties())
		}
		if len(capability.Actions) == 0 {
			problem("capability %q: at least one action is required", capability.ID)
		}
		actionNames := map[string]bool{}
		for _, action := range capability.Actions {
			if action.Name == "" {
				problem("capability %q: action name is required", capability.ID)
			}
			if actionNames[action.Name] {
				problem("capability %q: duplicate action %q", capability.ID, action.Name)
			}
			actionNames[action.Name] = true
			if _, ok := tools[action.Tool]; !ok {
				problem("capability %q action %q: tool %q is not declared", capability.ID, action.Name, action.Tool)
			}
			if action.Safety != "" && !slices.Contains(Safeties(), action.Safety) {
				problem("capability %q action %q: safety must be one of %v", capability.ID, action.Name, Safeties())
			}
			if err := validateActionArgs(action.Args); err != nil {
				problem("capability %q action %q: %v", capability.ID, action.Name, err)
			}
		}
		switch capability.Modality {
		case ModalityProperty:
			if len(capability.Properties) == 0 {
				problem("capability %q: property modality requires properties", capability.ID)
			}
			if !actionNames["get"] {
				problem("capability %q: property modality requires a get action", capability.ID)
			}
			for _, action := range capability.Actions {
				if action.Name != "get" && action.Name != "set" {
					problem("capability %q: property action %q is not get or set", capability.ID, action.Name)
				}
			}
			seenProps := map[string]bool{}
			for _, descriptor := range capability.Properties {
				if descriptor.Name == "" || descriptor.ValueType == "" {
					problem("capability %q: property descriptors need a name and value_type", capability.ID)
				}
				if descriptor.StateClass == "" {
					problem("capability %q property %q: state_class is required", capability.ID, descriptor.Name)
				}
				if seenProps[descriptor.Name] {
					problem("capability %q: duplicate property %q", capability.ID, descriptor.Name)
				}
				seenProps[descriptor.Name] = true
				if descriptor.Writable && !actionNames["set"] {
					problem("capability %q: writable property %q requires a set action", capability.ID, descriptor.Name)
				}
			}
		case ModalitySensor:
			if len(capability.Actions) != 1 || capability.Actions[0].Name != "read" {
				problem("capability %q: sensor modality requires exactly one read action", capability.ID)
			}
		case ModalityMedia:
			if len(capability.Actions) == 0 {
				problem("capability %q: media modality requires at least one media action", capability.ID)
			}
			for _, action := range capability.Actions {
				if !slices.Contains(MediaActions(), action.Name) {
					problem("capability %q: media action %q is not one of %v", capability.ID, action.Name, MediaActions())
				}
			}
		case ModalityScreenshot:
			if !actionNames["observe"] {
				problem("capability %q: screenshot modality requires an observe action", capability.ID)
			}
		}
	}
	seenFixtures := map[string]bool{}
	for _, fixture := range pack.Fixtures {
		if !itemIDPattern.MatchString(fixture.ID) {
			problem("fixture %q: id must match %s", fixture.ID, itemIDPattern.String())
		}
		if seenFixtures[fixture.ID] {
			problem("duplicate fixture %q", fixture.ID)
		}
		seenFixtures[fixture.ID] = true
		tool, ok := tools[fixture.Tool]
		if !ok {
			problem("fixture %q: tool %q is not declared", fixture.ID, fixture.Tool)
			continue
		}
		if tool.ArgsSchema != nil {
			if err := validateSchema(tool.ArgsSchema, fixture.Args); err != nil {
				problem("fixture %q: %v", fixture.ID, err)
			}
		}
	}
	for _, source := range pack.Provenance.Sources {
		if strings.TrimSpace(source) == "" {
			problem("provenance sources must be non-empty")
		}
	}
	return problems
}

// MediaActions returns the media action names the generic strategy maps from a
// strategy.MediaCommand.
func MediaActions() []string {
	return []string{"play", "pause", "stop", "next", "previous", "volume-up", "volume-down", "volume"}
}

func validateActionArgs(args map[string]any) error {
	var check func(any) error
	check = func(value any) error {
		switch typed := value.(type) {
		case map[string]any:
			for key, item := range typed {
				if strings.TrimSpace(key) == "" {
					return fmt.Errorf("argument names must be non-empty")
				}
				if err := check(item); err != nil {
					return err
				}
			}
		case []any:
			for _, item := range typed {
				if err := check(item); err != nil {
					return err
				}
			}
		case string:
			if len(typed) > 4096 {
				return fmt.Errorf("argument string is too long")
			}
		}
		return nil
	}
	return check(args)
}

func isSafeName(value string) bool {
	if value == "" || strings.ContainsAny(value, " \t\r\n;&|`$<>\"'\\") {
		return false
	}
	return true
}

func requirePackFile(dir, relative string) error {
	if dir == "" {
		return nil
	}
	cleaned := relative
	for strings.HasPrefix(cleaned, "./") {
		cleaned = strings.TrimPrefix(cleaned, "./")
	}
	if cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "..") || strings.Contains(cleaned, "/../") {
		return fmt.Errorf("path %q must stay inside the pack", relative)
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve pack directory: %v", err)
	}
	target := filepath.Join(root, filepath.FromSlash(cleaned))
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path %q must stay inside the pack", relative)
	}
	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("file %q is missing from the pack", relative)
	}
	if info.IsDir() {
		return fmt.Errorf("file %q must be a regular file", relative)
	}
	return nil
}

func compileSchema(schema map[string]any) (*jsonschema.Schema, error) {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	const root = "https://device-control.invalid/pack-args.json"
	compiler := jsonschema.NewCompiler()
	compiler.LoadURL = func(string) (io.ReadCloser, error) {
		return nil, fmt.Errorf("remote schema references are not allowed")
	}
	if err := compiler.AddResource(root, bytes.NewReader(raw)); err != nil {
		return nil, err
	}
	return compiler.Compile(root)
}

func validateSchema(schema map[string]any, value map[string]any) error {
	compiled, err := compileSchema(schema)
	if err != nil {
		return err
	}
	if value == nil {
		value = map[string]any{}
	}
	if err := compiled.Validate(value); err != nil {
		return fmt.Errorf("arguments do not match args_schema: %v", err)
	}
	return nil
}

// Parse decodes one pack document without validating file references. Use
// Store.Load or Validate for a complete check.
func Parse(raw []byte) (Pack, error) {
	if len(raw) > MaxPackBytes {
		return Pack{}, fmt.Errorf("pack.json is larger than %d bytes", MaxPackBytes)
	}
	var pack Pack
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&pack); err != nil {
		return Pack{}, fmt.Errorf("decode pack.json: %w", err)
	}
	if decoder.More() {
		return Pack{}, fmt.Errorf("pack.json must contain one JSON object")
	}
	pack.Normalize()
	return pack, nil
}
