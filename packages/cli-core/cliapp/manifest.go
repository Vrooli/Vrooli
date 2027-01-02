package cliapp

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Manifest is the parsed in-memory shape of a scenario's cli/manifest.json.
// Mirrors .vrooli/schemas/cli-manifest.schema.json (id "cli-manifest/v1").
// LoadFromManifest builds a SubcommandGroup from this shape; tests use
// RequireProtoServiceCoverage to assert proto methods are bound or omitted.
type Manifest struct {
	Name        string              `json:"name"`
	Description string              `json:"description,omitempty"`
	Groups      []ManifestGroup     `json:"groups"`
	Omitted     []ManifestOmission  `json:"omitted,omitempty"`
	Exceptions  []ManifestException `json:"exceptions,omitempty"`
}

type ManifestGroup struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Flat        bool              `json:"flat,omitempty"`
	Commands    []ManifestCommand `json:"commands,omitempty"`
	Groups      []ManifestGroup   `json:"groups,omitempty"`
}

type ManifestCommand struct {
	Name string `json:"name"`
	// Aliases are owner-declared alternative names that dispatch to this
	// command (for example "show" for "get"). Declare one only when it means
	// exactly the same operation; cli-core suggests near verbs on its own.
	Aliases      []string              `json:"aliases,omitempty"`
	Description  string                `json:"description,omitempty"`
	NeedsAPI     *bool                 `json:"needs_api,omitempty"`
	LatencyBound bool                  `json:"latency_bound,omitempty"` // see Command.LatencyBound
	Positionals  []ManifestPositional  `json:"positionals,omitempty"`
	Flags        []ManifestFlag        `json:"flags,omitempty"`
	Binding      ManifestBinding       `json:"binding"`
	Governance   ManifestGovernance    `json:"governance"`
	Architecture *ManifestArchitecture `json:"architecture,omitempty"`
}

// ManifestArchitecture is the optional command-architecture classification a
// manifest command may declare. Mirrors the "Architecture" $def in
// cli-manifest.schema.json. Absent metadata means legacy/unknown maturity.
type ManifestArchitecture struct {
	Primitive string                      `json:"primitive,omitempty"`
	Exception *ManifestArchitectureExcept `json:"exception,omitempty"`
	// PrimaryField names the repeated response field that should become the
	// program-runtime Handle rows when a response declares multiple lists.
	// It is intentionally an architecture concern: the command contract, not
	// JSON field order, owns the meaning of a list-shaped result.
	PrimaryField string `json:"primary_field,omitempty"`
}

// ManifestArchitectureExcept is a special-case exception declared on an
// otherwise proto-bound command.
type ManifestArchitectureExcept struct {
	Class  string `json:"class"`
	Reason string `json:"reason"`
}

// ManifestException declares one legitimate special-case command that lives
// outside the manifest binding path (top-level exceptions[]). Command is the
// runtime command path ("execute", "runs follow").
type ManifestException struct {
	Command string `json:"command"`
	Class   string `json:"class"`
	Reason  string `json:"reason"`
}

// CommandArchitecture converts the manifest architecture block into the
// canonical CommandArchitecture used for validation and Command wiring.
func (a *ManifestArchitecture) CommandArchitecture() CommandArchitecture {
	if a == nil {
		return CommandArchitecture{}
	}
	out := CommandArchitecture{Primitive: PrimitiveClass(a.Primitive)}
	if a.Exception != nil {
		out.Exception = ExceptionClass(a.Exception.Class)
		out.ExceptionReason = a.Exception.Reason
	}
	return out
}

// CommandArchitecture converts a top-level exceptions[] entry into the canonical
// CommandArchitecture (exception class + reason).
func (e ManifestException) CommandArchitecture() CommandArchitecture {
	return CommandArchitecture{
		Exception:       ExceptionClass(e.Class),
		ExceptionReason: e.Reason,
	}
}

type ManifestPositional struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Required    bool              `json:"required,omitempty"`
	Repeated    bool              `json:"repeated,omitempty"`
	LocalOnly   bool              `json:"local_only,omitempty"`
	Bind        *ManifestFlagBind `json:"bind,omitempty"`
	BindWaiver  string            `json:"bind_waiver,omitempty"`
}

type ManifestFlag struct {
	Name        string   `json:"name"`
	Aliases     []string `json:"aliases,omitempty"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Repeatable  bool     `json:"repeatable,omitempty"`
	Repeated    bool     `json:"repeated,omitempty"`
	Default     string   `json:"default,omitempty"`
	Bool        bool     `json:"bool,omitempty"`
	Type        string   `json:"type,omitempty"`
	LocalOnly   bool     `json:"local_only,omitempty"`
	// Values, when non-empty, declares the closed vocabulary the flag
	// accepts; ValueAliases maps accepted synonyms to a declared value.
	// See Flag.Values / Flag.ValueAliases for the runtime contract.
	Values       []string          `json:"values,omitempty"`
	ValueAliases map[string]string `json:"value_aliases,omitempty"`
	Bind         *ManifestFlagBind `json:"bind,omitempty"`
	BindWaiver   string            `json:"bind_waiver,omitempty"`
}

// ManifestFlagBind, when set, declares how the flag's parsed value maps
// onto the RPC request message. See FlagBind for the runtime contract.
type ManifestFlagBind struct {
	Field string `json:"field"`
	Kind  string `json:"kind,omitempty"`
}

type ManifestBinding struct {
	Kind      string `json:"kind"`
	Service   string `json:"service,omitempty"`
	Method    string `json:"method,omitempty"`
	Handler   string `json:"handler,omitempty"`
	Family    string `json:"family,omitempty"`
	Operation string `json:"operation,omitempty"`
}

// ManifestHandlerFamily resolves one operation from a reusable handler family.
// The manifest owns the command shape and governance; the family owns the
// operation-specific implementation. Returning false leaves the command
// registered as unavailable, matching ordinary manifest bindings.
type ManifestHandlerFamily func(operation string) (handler func(RunContext) error, ok bool)

type ManifestGovernance struct {
	Effect               string   `json:"effect"`
	RunEligible          bool     `json:"run_eligible"`
	RequiresConfirmation *bool    `json:"requires_confirmation,omitempty"`
	Permissions          []string `json:"permissions,omitempty"`
}

type ManifestOmission struct {
	Service     string               `json:"service"`
	Method      string               `json:"method"`
	Reason      string               `json:"reason"`
	Effect      string               `json:"effect,omitempty"`
	ProgramOnly *ManifestProgramOnly `json:"program_only,omitempty"`
}

// ManifestProgramOnly grants a private Connect operation to one exact pinned
// Program Runtime contract. It does not add a CLI command or a public binding.
type ManifestProgramOnly struct {
	BindingID   string   `json:"binding_id"`
	Program     string   `json:"program"`
	Digest      string   `json:"digest"`
	Effect      string   `json:"effect"`
	Permissions []string `json:"permissions"`
}

// ParseManifest decodes raw JSON manifest bytes into a *Manifest and
// performs basic structural validation (required fields, known binding kinds).
// Full JSON-Schema validation is intentionally deferred to test-time via
// RequireProtoServiceCoverage; at runtime, scenarios that have shipped a
// broken manifest will fail loudly here.
func ParseManifest(raw []byte) (*Manifest, error) {
	var m Manifest
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		// Retry permissively for forward-compat with $schema and other
		// editor-only top-level fields. Schema validation in tests catches
		// genuinely unknown structural fields.
		if jerr := json.Unmarshal(raw, &m); jerr != nil {
			return nil, fmt.Errorf("parse cli manifest: %w", jerr)
		}
	}
	if strings.TrimSpace(m.Name) == "" {
		return nil, fmt.Errorf("cli manifest: name is required")
	}
	if len(m.Groups) == 0 {
		return nil, fmt.Errorf("cli manifest %q: at least one group is required", m.Name)
	}
	if err := validateManifestGroups(m.Name, m.Groups, nil); err != nil {
		return nil, err
	}
	for i, e := range m.Exceptions {
		if strings.TrimSpace(e.Command) == "" {
			return nil, fmt.Errorf("cli manifest %q: exceptions[%d] missing command path", m.Name, i)
		}
		arch := e.CommandArchitecture()
		if arch.Exception == "" {
			return nil, fmt.Errorf("cli manifest %q: exception for %q missing class", m.Name, e.Command)
		}
		if err := arch.Validate(); err != nil {
			return nil, fmt.Errorf("cli manifest %q: exception for %q: %w", m.Name, e.Command, err)
		}
	}
	return &m, nil
}

func validateManifestGroups(manifestName string, groups []ManifestGroup, parentPath []string) error {
	for gi, g := range groups {
		if strings.TrimSpace(g.Name) == "" {
			return fmt.Errorf("cli manifest %q: group[%d] missing name", manifestName, gi)
		}
		path := append(append([]string(nil), parentPath...), g.Name)
		groupPath := strings.Join(path, "/")
		if len(g.Commands) == 0 && len(g.Groups) == 0 {
			return fmt.Errorf("cli manifest %q: group %q must declare at least one command or nested group", manifestName, groupPath)
		}
		for ci, c := range g.Commands {
			if strings.TrimSpace(c.Name) == "" {
				return fmt.Errorf("cli manifest %q: group %q command[%d] missing name", manifestName, groupPath, ci)
			}
			switch c.Binding.Kind {
			case "connect-rpc":
				if strings.TrimSpace(c.Binding.Service) == "" || strings.TrimSpace(c.Binding.Method) == "" {
					return fmt.Errorf("cli manifest %q: command %s/%s connect-rpc binding requires service+method", manifestName, groupPath, c.Name)
				}
			case "local":
				if strings.TrimSpace(c.Binding.Service) != "" || strings.TrimSpace(c.Binding.Method) != "" {
					return fmt.Errorf("cli manifest %q: command %s/%s local binding must not declare service or method", manifestName, groupPath, c.Name)
				}
			case "handler-family":
				if strings.TrimSpace(c.Binding.Family) == "" || strings.TrimSpace(c.Binding.Operation) == "" {
					return fmt.Errorf("cli manifest %q: command %s/%s handler-family binding requires family+operation", manifestName, groupPath, c.Name)
				}
			default:
				return fmt.Errorf("cli manifest %q: command %s/%s binding.kind %q is not supported", manifestName, groupPath, c.Name, c.Binding.Kind)
			}
			switch c.Governance.Effect {
			case "read", "write", "destructive":
			default:
				return fmt.Errorf("cli manifest %q: command %s/%s governance.effect %q not in {read,write,destructive}", manifestName, groupPath, c.Name, c.Governance.Effect)
			}
			if err := c.Architecture.CommandArchitecture().Validate(); err != nil {
				return fmt.Errorf("cli manifest %q: command %s/%s architecture: %w", manifestName, groupPath, c.Name, err)
			}
		}
		if err := validateManifestGroups(manifestName, g.Groups, path); err != nil {
			return err
		}
	}
	return nil
}

// FindGroup returns the named group, or nil if absent.
func (m *Manifest) FindGroup(name string) *ManifestGroup {
	if strings.Contains(name, "/") {
		return findManifestGroupPath(m.Groups, strings.Split(strings.Trim(name, "/"), "/"))
	}
	return findManifestGroup(m.Groups, name)
}

func findManifestGroupPath(groups []ManifestGroup, path []string) *ManifestGroup {
	if len(path) == 0 {
		return nil
	}
	for i := range groups {
		if groups[i].Name != path[0] {
			continue
		}
		if len(path) == 1 {
			return &groups[i]
		}
		return findManifestGroupPath(groups[i].Groups, path[1:])
	}
	return nil
}

func findManifestGroup(groups []ManifestGroup, name string) *ManifestGroup {
	for i := range groups {
		if groups[i].Name == name {
			return &groups[i]
		}
		if found := findManifestGroup(groups[i].Groups, name); found != nil {
			return found
		}
	}
	return nil
}

// BindingKey returns the canonical "Service.Method" lookup key for a binding.
func (b ManifestBinding) BindingKey() string {
	return b.Service + "." + b.Method
}

// LoadFromManifest parses raw cli/manifest.json bytes, selects the named
// group, and assembles a SubcommandGroup whose Subcommands wire each
// command's binding ("<Service>.<Method>") to a handler in `bindings`.
//
// Errors on:
//   - manifest parse / structural validation failure
//   - groupName not present in the manifest
//
// A command whose binding has no handler, and a handler no command binds, are
// not startup errors: one verb in flight must not take down the whole CLI
// (a manifest entry can land before its handler, or the reverse, and the
// installed binary cannot rebuild itself once it fails at startup). The
// command registers as unavailable (Command.Unavailable) and fails with an
// UnavailableCommandError only when used; an orphan handler is listed on
// SubcommandGroup.OrphanBindings. Both are rejected at test time by
// cliapptest.RequireAllHandlers, which RequirePrimitiveEvidence calls, and are
// recorded in the committed primitive evidence.
//
// Schema validation against cli-manifest.schema.json is a test-time concern
// (see RequireProtoServiceCoverage); broken manifests still fail loudly at
// startup via ParseManifest.
func LoadFromManifest(raw []byte, groupName string, bindings map[string]func(RunContext) error) (SubcommandGroup, error) {
	m, err := ParseManifest(raw)
	if err != nil {
		return SubcommandGroup{}, err
	}
	return m.BindGroup(groupName, bindings)
}

// BindGroup binds one group from an already parsed manifest. Multi-group
// callers can reuse the manifest across registrations. Each binding creates
// a separate command tree scoped to its caller.
func (m *Manifest) BindGroup(groupName string, bindings map[string]func(RunContext) error) (SubcommandGroup, error) {
	return m.bindGroup(groupName, runHandlers(bindings), nil, nil)
}

func runHandlers(bindings map[string]func(RunContext) error) map[string]boundHandler {
	bound := make(map[string]boundHandler, len(bindings))
	for k, h := range bindings {
		bound[k] = boundHandler{run: h}
	}
	return bound
}

// LoadFromManifestWithHandlerFamilies is LoadFromManifest with reusable
// generated-handler families. A manifest command names its family and
// operation; its arguments and governance still come from the manifest.
func LoadFromManifestWithHandlerFamilies(raw []byte, groupName string, bindings map[string]func(RunContext) error, families map[string]ManifestHandlerFamily) (SubcommandGroup, error) {
	m, err := ParseManifest(raw)
	if err != nil {
		return SubcommandGroup{}, err
	}
	return m.bindGroup(groupName, runHandlers(bindings), families, nil)
}

// LoadFromManifestPrimitives is the evidence-carrying variant of LoadFromManifest:
// each binding is a PrimitiveHandler built by a cli-core primitive, so the
// observed primitive class travels onto the resulting Command.PrimitiveEvidence.
// This is how a command reaches verified primitive maturity — the manifest
// declares architecture.primitive and the handler proves it structurally.
//
// It fails fast on a contradiction: if a command declares one primitive class in
// the manifest but its handler was built from a different one, that is malformed
// architecture (EvidenceContradiction), not advisory debt. A missing declaration
// (handler has evidence, manifest declares nothing) is allowed and left for CLI
// Health to classify as observed-only.
func LoadFromManifestPrimitives(raw []byte, groupName string, bindings map[string]PrimitiveHandler) (SubcommandGroup, error) {
	m, err := ParseManifest(raw)
	if err != nil {
		return SubcommandGroup{}, err
	}
	return m.BindPrimitiveGroup(groupName, bindings)
}

// BindPrimitiveGroup retains primitive evidence when reusing a parsed manifest.
func (m *Manifest) BindPrimitiveGroup(groupName string, bindings map[string]PrimitiveHandler) (SubcommandGroup, error) {
	bound := make(map[string]boundHandler, len(bindings))
	for k, h := range bindings {
		if h.Run == nil {
			return SubcommandGroup{}, fmt.Errorf("cli manifest: primitive handler for binding %q has a nil Run", k)
		}
		bound[k] = boundHandler{run: h.Run, evidence: h.primitive}
	}
	return m.bindGroup(groupName, bound, nil, nil)
}

// boundHandler is the internal binding shape shared by LoadFromManifest (no
// evidence) and LoadFromManifestPrimitives (with observed primitive evidence).
type boundHandler struct {
	run      func(RunContext) error
	evidence PrimitiveClass
}

// LoadFromManifestByName binds an existing command registry in one pass.
// Unlike partial binding maps, this requires a handler for every command.
// Parsing, binding validation and command construction stay with the loader.
func LoadFromManifestByName(raw []byte, groupName string, resolve func(name string) func(RunContext) error) (SubcommandGroup, error) {
	if resolve == nil {
		return SubcommandGroup{}, fmt.Errorf("cli manifest: missing command resolver for %q", groupName)
	}
	m, err := ParseManifest(raw)
	if err != nil {
		return SubcommandGroup{}, err
	}
	return m.bindGroup(groupName, nil, nil, resolve)
}

func (m *Manifest) bindGroup(groupName string, bindings map[string]boundHandler, families map[string]ManifestHandlerFamily, resolve func(name string) func(RunContext) error) (SubcommandGroup, error) {
	group := m.FindGroup(groupName)
	if group == nil {
		return SubcommandGroup{}, fmt.Errorf("cli manifest %q: group %q not found (have: %s)", m.Name, groupName, listGroupNames(m))
	}

	if err := checkManifestCommandNames(group); err != nil {
		return SubcommandGroup{}, fmt.Errorf("cli manifest %q: %w", m.Name, err)
	}
	used := make(map[string]struct{}, len(bindings)+len(families))
	subs := make([]Command, 0, len(group.Commands))
	needsAPI := false
	for _, c := range group.Commands {
		key := c.Binding.BindingKey()
		switch c.Binding.Kind {
		case "connect-rpc":
			needsAPI = true
		case "local":
			key = strings.TrimSpace(c.Binding.Handler)
			if key == "" {
				// The manifest schema deliberately keeps local bindings free of
				// implementation names. Use the command name as the stable
				// registration key, while retaining explicit handler support for
				// older manifests that need one handler behind several commands.
				key = c.Name
			}
		case "handler-family":
			key = "family:" + c.Binding.Family
		default:
			return SubcommandGroup{}, fmt.Errorf("cli manifest %q: command %s/%s has unsupported binding kind %q", m.Name, group.Name, c.Name, c.Binding.Kind)
		}
		handler, ok := bindings[key]
		if resolve != nil {
			handler.run = resolve(c.Name)
			if handler.run == nil {
				return SubcommandGroup{}, fmt.Errorf("cli manifest: %s command %q has no registered handler", group.Name, c.Name)
			}
			ok = true
		} else if c.Binding.Kind == "handler-family" {
			family, familyOK := families[c.Binding.Family]
			if familyOK {
				if run, operationOK := family(c.Binding.Operation); operationOK && run != nil {
					handler = boundHandler{run: run}
					ok = true
				}
			}
		}
		unavailable := ""
		if !ok {
			unavailable = key
			handler = boundHandler{run: unavailableHandler(&UnavailableCommandError{Group: group.Name, Command: c.Name, Binding: key})}
		}
		used[key] = struct{}{}

		declared := c.Architecture.CommandArchitecture()
		if ClassifyPrimitiveEvidence(declared.Primitive, handler.evidence) == EvidenceContradiction {
			return SubcommandGroup{}, fmt.Errorf("cli manifest %q: command %s/%s declares architecture.primitive %q but the handler was built with the %q primitive", m.Name, group.Name, c.Name, declared.Primitive, handler.evidence)
		}

		args, err := ManifestArgs(c)
		if err != nil {
			return SubcommandGroup{}, fmt.Errorf("cli manifest %q: command %s/%s: %w", m.Name, group.Name, c.Name, err)
		}
		commandNeedsAPI := needsAPI
		needsAPIOverride := c.NeedsAPI
		if c.NeedsAPI != nil {
			commandNeedsAPI = *c.NeedsAPI
		}
		if unavailable != "" {
			// There is nothing to call, so do not start the API for it.
			commandNeedsAPI = false
			noAPI := false
			needsAPIOverride = &noAPI
		}
		subs = append(subs, Command{
			Name:              c.Name,
			Aliases:           append([]string(nil), c.Aliases...),
			Description:       c.Description,
			NeedsAPI:          commandNeedsAPI,
			NeedsAPIOverride:  needsAPIOverride,
			LatencyBound:      c.LatencyBound,
			Args:              args,
			RunCtx:            handler.run,
			Architecture:      declared,
			primitiveEvidence: handler.evidence,
			unavailable:       unavailable,
		})
	}
	var unused []string
	for k := range bindings {
		if _, ok := used[k]; !ok {
			unused = append(unused, k)
		}
	}
	for k := range families {
		if _, ok := used["family:"+k]; !ok {
			unused = append(unused, "family:"+k)
		}
	}
	sort.Strings(unused)

	return SubcommandGroup{
		Name:           group.Name,
		Description:    group.Description,
		NeedsAPI:       needsAPI,
		Subcommands:    subs,
		OrphanBindings: unused,
	}, nil
}

// ManifestArgs converts a ManifestCommand's positionals/flags into an ArgSchema.
// Validates the resulting schema so contract bugs surface at startup, not on
// first invocation.
func ManifestArgs(c ManifestCommand) (ArgSchema, error) {
	args := ArgSchema{}
	for _, p := range c.Positionals {
		pos := Positional{Name: p.Name, Description: p.Description, Required: p.Required, Repeated: p.Repeated, LocalOnly: p.LocalOnly}
		if p.Bind != nil {
			pos.Bind = FlagBind{Field: p.Bind.Field, Kind: p.Bind.Kind}
		}
		args.Positionals = append(args.Positionals, pos)
	}
	for _, f := range c.Flags {
		flag := Flag{
			Name:         f.Name,
			Aliases:      f.Aliases,
			Description:  f.Description,
			Required:     f.Required,
			Repeated:     f.Repeated || f.Repeatable,
			Default:      f.Default,
			Bool:         f.Bool || f.Type == "bool",
			LocalOnly:    f.LocalOnly,
			Values:       f.Values,
			ValueAliases: f.ValueAliases,
		}
		if f.Bind != nil {
			flag.Bind = FlagBind{Field: f.Bind.Field, Kind: f.Bind.Kind}
		}
		args.Flags = append(args.Flags, flag)
	}
	if err := args.Validate(); err != nil {
		return ArgSchema{}, err
	}
	return args, nil
}

func listGroupNames(m *Manifest) string {
	names := make([]string, 0, len(m.Groups))
	for _, g := range m.Groups {
		names = append(names, g.Name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// checkManifestCommandNames rejects a group where two commands answer to the
// same name or alias, so an alias can never shadow a real command.
func checkManifestCommandNames(group *ManifestGroup) error {
	owner := make(map[string]string, len(group.Commands))
	for _, c := range group.Commands {
		for _, name := range append([]string{c.Name}, c.Aliases...) {
			if previous, taken := owner[name]; taken {
				return fmt.Errorf("group %s: %q names both %s and %s", group.Name, name, previous, c.Name)
			}
			owner[name] = c.Name
		}
	}
	return nil
}

// UnavailableCommandError is what a manifest command with no registered
// handler returns when it is used. The rest of the CLI is unaffected.
type UnavailableCommandError struct {
	Group   string
	Command string
	// Binding is the manifest binding key with no handler ("Service.Method",
	// or the local handler name).
	Binding string
}

func (e *UnavailableCommandError) Error() string {
	path := strings.TrimSpace(e.Group + " " + e.Command)
	return fmt.Sprintf("command %q is declared in the manifest but this binary has no handler for %s; rebuild the CLI", path, e.Binding)
}

func unavailableHandler(err *UnavailableCommandError) func(RunContext) error {
	return func(RunContext) error { return err }
}

// WalkCommands visits manifest commands in declaration order. A flat group
// contributes its commands to its parent, including inside a namespace.
func (m *Manifest) WalkCommands(visit func(path string, command ManifestCommand)) {
	var walk func(string, []ManifestGroup)
	walk = func(parent string, groups []ManifestGroup) {
		for _, g := range groups {
			prefix := parent
			if !g.Flat {
				prefix = normalizeEvidencePath(parent + " " + g.Name)
			}
			for _, c := range g.Commands {
				visit(normalizeEvidencePath(prefix+" "+c.Name), c)
			}
			walk(prefix, g.Groups)
		}
	}
	walk("", m.Groups)
}
