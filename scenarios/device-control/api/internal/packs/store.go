package packs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNotFound means no pack folder with that id exists.
	ErrNotFound = errors.New("pack not found")
	// ErrInvalid means the pack failed declaration validation.
	ErrInvalid = errors.New("pack declaration is invalid")
	// ErrNotActive means the pack has not been activated by the operator.
	ErrNotActive = errors.New("pack is not active")
	// ErrCapabilityDisabled means the capability is not part of the activation.
	ErrCapabilityDisabled = errors.New("pack capability is not enabled")
	// ErrGrantRequired means the action is physical and the run grant did not
	// allow it (safety=ask).
	ErrGrantRequired = errors.New("physical action requires an explicit grant")
	// ErrRefused means the pack or action forbids the effect (safety=never).
	ErrRefused = errors.New("pack safety policy refuses this action")
	// ErrActionNotFound means the capability has no such action.
	ErrActionNotFound = errors.New("pack capability action not found")
)

const (
	stateFileName    = "state.json"
	packFileName     = "pack.json"
	evidenceFileName = "EVIDENCE.md"
)

// Store is the filesystem home of pack declarations and activation state.
// Every mutating path takes the store lock and writes atomically.
type Store struct {
	root string
	mu   sync.Mutex
}

// New returns a store rooted at dir. The directory is created on first write.
func New(root string) *Store {
	return &Store{root: strings.TrimSpace(root)}
}

// Root returns the resolved pack root.
func (s *Store) Root() string { return s.root }

// Activation is one pack's operator activation record.
type Activation struct {
	Active       bool       `json:"active"`
	Capabilities []string   `json:"capabilities,omitempty"`
	ActivatedAt  *time.Time `json:"activated_at,omitempty"`
	UpdatedAt    *time.Time `json:"updated_at,omitempty"`
}

type stateFile struct {
	Schema string                `json:"schema"`
	Packs  map[string]Activation `json:"packs"`
}

// Entry is the compact query view of one pack folder.
type Entry struct {
	ID                  string     `json:"id"`
	Title               string     `json:"title,omitempty"`
	Description         string     `json:"description,omitempty"`
	Version             string     `json:"version,omitempty"`
	DeviceClass         string     `json:"device_class,omitempty"`
	Transports          []string   `json:"transports,omitempty"`
	PhysicalPolicy      string     `json:"physical_policy,omitempty"`
	Capabilities        []string   `json:"capabilities,omitempty"`
	Tools               []string   `json:"tools,omitempty"`
	Active              bool       `json:"active"`
	EnabledCapabilities []string   `json:"enabled_capabilities,omitempty"`
	ActivatedAt         *time.Time `json:"activated_at,omitempty"`
	Valid               bool       `json:"valid"`
	Error               string     `json:"error,omitempty"`
}

// VerifyCheck is one named verification outcome.
type VerifyCheck struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// VerifyReport is the signed-off result of checking one pack without touching
// hardware unless fixture replay was explicitly requested.
type VerifyReport struct {
	PackID     string        `json:"pack_id"`
	OK         bool          `json:"ok"`
	Checks     []VerifyCheck `json:"checks"`
	Fixtures   int           `json:"fixtures_replayed,omitempty"`
	VerifiedAt time.Time     `json:"verified_at"`
	Recorded   string        `json:"recorded,omitempty"`
}

// VerifyOptions controls whether fixture replay executes pack tools.
type VerifyOptions struct {
	ReplayFixtures bool
	Record         bool
}

// ToolResult is one bounded tool invocation.
type ToolResult struct {
	ToolID     string `json:"tool_id"`
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout,omitempty"`
	Stderr     string `json:"stderr,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	Output     any    `json:"output,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// InvokeOptions carries the caller's explicit physical-action grant.
type InvokeOptions struct {
	AllowPhysical bool
}

// packDir returns the folder for a validated pack id.
func (s *Store) packDir(id string) (string, error) {
	if !packIDPattern.MatchString(id) {
		return "", fmt.Errorf("%w: id must match %s", ErrNotFound, packIDPattern.String())
	}
	if s.root == "" {
		return "", fmt.Errorf("%w: no pack root is configured", ErrNotFound)
	}
	return filepath.Join(s.root, id), nil
}

func (s *Store) load(dir string) (Pack, []string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, packFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return Pack{}, nil, fmt.Errorf("%w: missing %s", ErrInvalid, packFileName)
		}
		return Pack{}, nil, err
	}
	pack, err := Parse(raw)
	if err != nil {
		return Pack{}, nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	problems := Validate(pack, dir)
	return pack, problems, nil
}

// Load reads and validates one pack from its folder.
func (s *Store) Load(id string) (Pack, string, error) {
	dir, err := s.packDir(id)
	if err != nil {
		return Pack{}, "", err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return Pack{}, "", fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	pack, problems, err := s.load(dir)
	if err != nil {
		return Pack{}, dir, err
	}
	if len(problems) > 0 {
		return pack, dir, fmt.Errorf("%w: %s", ErrInvalid, strings.Join(problems, "; "))
	}
	return pack, dir, nil
}

// List reads every pack folder in stable id order. A broken pack is shown with
// Valid=false and its error instead of hiding the problem.
func (s *Store) List() ([]Entry, error) {
	if s.root == "" {
		return []Entry{}, nil
	}
	dirs, err := os.ReadDir(s.root)
	if err != nil {
		if os.IsNotExist(err) {
			return []Entry{}, nil
		}
		return nil, err
	}
	activation := s.state()
	entries := make([]Entry, 0, len(dirs))
	for _, dir := range dirs {
		if !dir.IsDir() || !packIDPattern.MatchString(dir.Name()) {
			continue
		}
		entry := Entry{ID: dir.Name()}
		pack, problems, err := s.load(filepath.Join(s.root, dir.Name()))
		if pack.ID != "" {
			entry.Title = pack.Title
			entry.Description = pack.Description
			entry.Version = pack.Version
			entry.DeviceClass = pack.DeviceClass
			entry.Transports = append([]string(nil), pack.Transports...)
			entry.PhysicalPolicy = pack.PhysicalPolicy
			for _, capability := range pack.Capabilities {
				entry.Capabilities = append(entry.Capabilities, capability.ID)
			}
			for _, tool := range pack.Tools {
				entry.Tools = append(entry.Tools, tool.ID)
			}
		}
		if err != nil {
			entry.Error = err.Error()
		} else if len(problems) > 0 {
			entry.Error = strings.Join(problems, "; ")
		} else {
			entry.Valid = true
		}
		if record, ok := activation[dir.Name()]; ok && record.Active {
			entry.Active = true
			entry.EnabledCapabilities = append([]string(nil), record.Capabilities...)
			entry.ActivatedAt = record.ActivatedAt
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries, nil
}

// Verify checks declaration invariants and, only when asked, replays fixtures
// and records EVIDENCE.md beside the pack.
func (s *Store) Verify(id string, opts VerifyOptions) (VerifyReport, error) {
	dir, err := s.packDir(id)
	if err != nil {
		return VerifyReport{}, err
	}
	report := VerifyReport{PackID: id, OK: true, Checks: []VerifyCheck{}, VerifiedAt: time.Now().UTC()}
	info, statErr := os.Stat(dir)
	if statErr != nil || !info.IsDir() {
		return report, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	pack, problems, loadErr := s.load(dir)
	if loadErr != nil {
		report.OK = false
		report.Checks = append(report.Checks, VerifyCheck{Name: "declaration", OK: false, Detail: loadErr.Error()})
		return report, nil
	}
	if len(problems) > 0 {
		report.OK = false
		for _, problem := range problems {
			report.Checks = append(report.Checks, VerifyCheck{Name: "declaration", OK: false, Detail: problem})
		}
	} else {
		report.Checks = append(report.Checks, VerifyCheck{Name: "declaration", OK: true, Detail: "schema, paths, tools and safety envelope are valid"})
	}
	if pack.ID != "" && pack.ID != id {
		report.OK = false
		report.Checks = append(report.Checks, VerifyCheck{Name: "identity", OK: false, Detail: fmt.Sprintf("pack id %q does not match folder %q", pack.ID, id)})
	}
	if len(pack.Fixtures) > 0 && !opts.ReplayFixtures {
		report.Checks = append(report.Checks, VerifyCheck{Name: "fixtures", OK: true, Skipped: true, Detail: fmt.Sprintf("%d fixtures declared; pass replay_fixtures to execute them", len(pack.Fixtures))})
	}
	if opts.ReplayFixtures && len(problems) == 0 && len(pack.Fixtures) > 0 {
		tools := map[string]Tool{}
		for _, tool := range pack.Tools {
			tools[tool.ID] = tool
		}
		for _, fixture := range pack.Fixtures {
			tool, ok := tools[fixture.Tool]
			if !ok {
				report.OK = false
				report.Checks = append(report.Checks, VerifyCheck{Name: "fixture:" + fixture.ID, OK: false, Detail: "tool is not declared"})
				continue
			}
			result, err := runTool(context.Background(), dir, id, tool, fixture.Args)
			if err != nil {
				report.OK = false
				report.Checks = append(report.Checks, VerifyCheck{Name: "fixture:" + fixture.ID, OK: false, Detail: err.Error()})
				continue
			}
			report.Fixtures++
			wantExit := 0
			if fixture.ExpectExitCode != nil {
				wantExit = *fixture.ExpectExitCode
			}
			detail := ""
			ok = true
			if result.ExitCode != wantExit {
				ok = false
				detail = fmt.Sprintf("exit code %d, want %d", result.ExitCode, wantExit)
			}
			if ok && fixture.ExpectStdoutContains != "" && !strings.Contains(result.Stdout, fixture.ExpectStdoutContains) {
				ok = false
				detail = fmt.Sprintf("stdout does not contain %q", fixture.ExpectStdoutContains)
			}
			if ok && fixture.ExpectStderrContains != "" && !strings.Contains(result.Stderr, fixture.ExpectStderrContains) {
				ok = false
				detail = fmt.Sprintf("stderr does not contain %q", fixture.ExpectStderrContains)
			}
			if !ok {
				report.OK = false
			} else {
				detail = "fixture matched"
			}
			report.Checks = append(report.Checks, VerifyCheck{Name: "fixture:" + fixture.ID, OK: ok, Detail: detail})
		}
	}
	if opts.Record {
		location, err := s.recordEvidence(dir, report)
		if err != nil {
			return report, err
		}
		report.Recorded = location
	}
	return report, nil
}

func (s *Store) recordEvidence(dir string, report VerifyReport) (string, error) {
	var body strings.Builder
	fmt.Fprintf(&body, "# Pack verification evidence\n\n")
	fmt.Fprintf(&body, "- Pack: `%s`\n- Verified: %s\n- Result: %s\n\n", report.PackID, report.VerifiedAt.Format(time.RFC3339), map[bool]string{true: "passed", false: "failed"}[report.OK])
	body.WriteString("| Check | Result | Detail |\n| --- | --- | --- |\n")
	for _, check := range report.Checks {
		status := "passed"
		if check.Skipped {
			status = "skipped"
		} else if !check.OK {
			status = "failed"
		}
		detail := strings.ReplaceAll(check.Detail, "|", "\\|")
		detail = strings.ReplaceAll(detail, "\n", " ")
		fmt.Fprintf(&body, "| %s | %s | %s |\n", check.Name, status, detail)
	}
	path := filepath.Join(dir, evidenceFileName)
	if err := os.WriteFile(path, []byte(body.String()), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func (s *Store) state() map[string]Activation {
	state := map[string]Activation{}
	if s.root == "" {
		return state
	}
	raw, err := os.ReadFile(filepath.Join(s.root, stateFileName))
	if err != nil {
		return state
	}
	var decoded stateFile
	if json.Unmarshal(raw, &decoded) != nil || decoded.Schema != StateSchema {
		return state
	}
	for id, record := range decoded.Packs {
		if record.Active {
			state[id] = record
		}
	}
	return state
}

// Activation reads one pack's activation record.
func (s *Store) Activation(id string) Activation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state()[id]
}

func (s *Store) writeActivation(id string, record *Activation) error {
	if s.root == "" {
		return fmt.Errorf("no pack root is configured")
	}
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return err
	}
	// Read all records, not only active ones, so a failed read cannot silently
	// drop unrelated activations.
	state := map[string]Activation{}
	path := filepath.Join(s.root, stateFileName)
	if raw, err := os.ReadFile(path); err == nil {
		var decoded stateFile
		if json.Unmarshal(raw, &decoded) == nil && decoded.Schema == StateSchema && decoded.Packs != nil {
			state = decoded.Packs
		}
	}
	if record == nil {
		delete(state, id)
	} else {
		state[id] = *record
	}
	raw, err := json.MarshalIndent(stateFile{Schema: StateSchema, Packs: state}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.root, ".state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// Activate marks a verified pack active and selects the capabilities the
// operator enabled. An empty capabilities argument enables every declared
// capability; an unknown capability refuses the activation.
func (s *Store) Activate(id string, capabilities []string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pack, _, err := s.Load(id)
	if err != nil {
		return Entry{}, err
	}
	declared := map[string]bool{}
	for _, capability := range pack.Capabilities {
		declared[capability.ID] = true
	}
	enabled := append([]string(nil), capabilities...)
	if len(enabled) == 0 {
		for _, capability := range pack.Capabilities {
			enabled = append(enabled, capability.ID)
		}
	}
	for _, capability := range enabled {
		if !declared[capability] {
			return Entry{}, fmt.Errorf("%w: capability %q is not declared", ErrInvalid, capability)
		}
	}
	sort.Strings(enabled)
	now := time.Now().UTC()
	record := &Activation{Active: true, Capabilities: enabled, ActivatedAt: &now, UpdatedAt: &now}
	if previous := s.state()[id]; previous.Active && previous.ActivatedAt != nil {
		record.ActivatedAt = previous.ActivatedAt
	}
	if err := s.writeActivation(id, record); err != nil {
		return Entry{}, err
	}
	return s.entryFor(pack), nil
}

// Deactivate removes a pack from the active set. It never touches any device.
func (s *Store) Deactivate(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !packIDPattern.MatchString(id) {
		return fmt.Errorf("%w: id must match %s", ErrNotFound, packIDPattern.String())
	}
	now := time.Now().UTC()
	return s.writeActivation(id, &Activation{Active: false, UpdatedAt: &now})
}

func (s *Store) entryFor(pack Pack) Entry {
	entry := Entry{
		ID: pack.ID, Title: pack.Title, Description: pack.Description, Version: pack.Version,
		DeviceClass: pack.DeviceClass, Transports: append([]string(nil), pack.Transports...),
		PhysicalPolicy: pack.PhysicalPolicy, Valid: true,
	}
	for _, capability := range pack.Capabilities {
		entry.Capabilities = append(entry.Capabilities, capability.ID)
	}
	for _, tool := range pack.Tools {
		entry.Tools = append(entry.Tools, tool.ID)
	}
	if record := s.state()[pack.ID]; record.Active {
		entry.Active = true
		entry.EnabledCapabilities = append([]string(nil), record.Capabilities...)
		entry.ActivatedAt = record.ActivatedAt
	}
	return entry
}

// Invoke runs one declared capability action with template variables and the
// full safety/activation check. Non-zero exits return a tool error.
func (s *Store) Invoke(ctx context.Context, id, capabilityID, actionName string, vars map[string]any, opts InvokeOptions) (ToolResult, error) {
	pack, dir, err := s.Load(id)
	if err != nil {
		return ToolResult{}, err
	}
	activation := s.Activation(id)
	if !activation.Active {
		return ToolResult{}, fmt.Errorf("%w: %s", ErrNotActive, id)
	}
	enabled := map[string]bool{}
	for _, capability := range activation.Capabilities {
		enabled[capability] = true
	}
	if !enabled[capabilityID] {
		return ToolResult{}, fmt.Errorf("%w: %s", ErrCapabilityDisabled, capabilityID)
	}
	var capability *Capability
	for index := range pack.Capabilities {
		if pack.Capabilities[index].ID == capabilityID {
			capability = &pack.Capabilities[index]
			break
		}
	}
	if capability == nil {
		return ToolResult{}, fmt.Errorf("%w: capability %q is not declared", ErrActionNotFound, capabilityID)
	}
	var action *Action
	for index := range capability.Actions {
		if capability.Actions[index].Name == actionName {
			action = &capability.Actions[index]
			break
		}
	}
	if action == nil {
		return ToolResult{}, fmt.Errorf("%w: %s.%s", ErrActionNotFound, capabilityID, actionName)
	}
	var tool *Tool
	for index := range pack.Tools {
		if pack.Tools[index].ID == action.Tool {
			tool = &pack.Tools[index]
			break
		}
	}
	if tool == nil {
		return ToolResult{}, fmt.Errorf("%w: tool %q is not declared", ErrInvalid, action.Tool)
	}
	safety := pack.EffectiveSafety(*capability, *action, *tool)
	switch safety {
	case SafetyNever:
		return ToolResult{}, fmt.Errorf("%w: %s.%s", ErrRefused, capabilityID, actionName)
	case SafetyAsk:
		if !opts.AllowPhysical {
			return ToolResult{}, fmt.Errorf("%w: %s.%s", ErrGrantRequired, capabilityID, actionName)
		}
	}
	args, err := RenderArgs(action.Args, vars)
	if err != nil {
		return ToolResult{}, fmt.Errorf("%s.%s: %v", capabilityID, actionName, err)
	}
	result, err := runTool(ctx, dir, id, *tool, args)
	if err != nil {
		return result, err
	}
	if result.ExitCode != 0 {
		detail := strings.TrimSpace(result.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(result.Stdout)
		}
		if detail == "" {
			detail = "no output"
		}
		return result, fmt.Errorf("tool %q exited with code %d: %s", tool.ID, result.ExitCode, detail)
	}
	return result, nil
}

// RenderArgs resolves ${name} placeholders in a declarative tool argument map.
// A whole-string placeholder preserves the value's JSON type.
func RenderArgs(template map[string]any, vars map[string]any) (map[string]any, error) {
	if len(template) == 0 {
		return map[string]any{}, nil
	}
	rendered, err := renderValue(template, vars)
	if err != nil {
		return nil, err
	}
	object, ok := rendered.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("rendered arguments must be an object")
	}
	return object, nil
}

var placeholderPattern = regexp.MustCompile(`\$\{([a-zA-Z_][a-zA-Z0-9_]*)\}`)

func renderValue(value any, vars map[string]any) (any, error) {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			rendered, err := renderValue(item, vars)
			if err != nil {
				return nil, err
			}
			out[key] = rendered
		}
		return out, nil
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			rendered, err := renderValue(item, vars)
			if err != nil {
				return nil, err
			}
			out[index] = rendered
		}
		return out, nil
	case string:
		if match := placeholderPattern.FindStringSubmatch(typed); len(match) == 2 && match[0] == typed {
			value, ok := vars[match[1]]
			if !ok {
				return nil, fmt.Errorf("argument placeholder ${%s} has no value", match[1])
			}
			return value, nil
		}
		var missing string
		rendered := placeholderPattern.ReplaceAllStringFunc(typed, func(placeholder string) string {
			name := placeholderPattern.FindStringSubmatch(placeholder)[1]
			value, ok := vars[name]
			if !ok {
				if missing == "" {
					missing = name
				}
				return placeholder
			}
			return fmt.Sprint(value)
		})
		if missing != "" {
			return nil, fmt.Errorf("argument placeholder ${%s} has no value", missing)
		}
		return rendered, nil
	default:
		return value, nil
	}
}

func runTool(ctx context.Context, dir, packID string, tool Tool, args map[string]any) (ToolResult, error) {
	if tool.ArgsSchema != nil {
		if err := validateSchema(tool.ArgsSchema, args); err != nil {
			return ToolResult{ToolID: tool.ID}, fmt.Errorf("tool %q: %v", tool.ID, err)
		}
	} else if len(args) > 0 {
		return ToolResult{ToolID: tool.ID}, fmt.Errorf("tool %q accepts no arguments but %d were supplied", tool.ID, len(args))
	}
	timeout := time.Duration(tool.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = DefaultToolTimeout
	}
	if timeout > MaxToolTimeout {
		timeout = MaxToolTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if len(tool.Command) == 0 {
		return ToolResult{ToolID: tool.ID}, fmt.Errorf("tool %q has no command", tool.ID)
	}
	input, err := json.Marshal(args)
	if err != nil {
		return ToolResult{ToolID: tool.ID}, fmt.Errorf("encode tool arguments: %w", err)
	}
	command := exec.CommandContext(runCtx, tool.Command[0], tool.Command[1:]...)
	command.Dir = dir
	command.Stdin = bytes.NewReader(input)
	command.Env = append(os.Environ(), "DEVICE_CONTROL_PACK_ID="+packID)
	stdout := &limitedBuffer{limit: MaxToolOutput}
	stderr := &limitedBuffer{limit: MaxToolOutput}
	command.Stdout = stdout
	command.Stderr = stderr
	started := time.Now()
	runErr := command.Run()
	result := ToolResult{ToolID: tool.ID, Stdout: stdout.String(), Stderr: stderr.String(), DurationMS: time.Since(started).Milliseconds(), Truncated: stdout.truncated || stderr.truncated}
	err = runErr
	if runCtx.Err() == context.DeadlineExceeded {
		return result, fmt.Errorf("tool %q timed out after %s", tool.ID, timeout)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			// A non-zero exit is a tool result, not a transport error; Invoke
			// decides whether it is an invocation failure.
			return result, nil
		}
		return result, fmt.Errorf("run tool %q: %w", tool.ID, err)
	}
	if tool.Output == OutputJSON && strings.TrimSpace(result.Stdout) != "" {
		decoder := json.NewDecoder(bytes.NewReader([]byte(result.Stdout)))
		decoder.UseNumber()
		var output any
		if err := decoder.Decode(&output); err != nil {
			return result, fmt.Errorf("tool %q returned invalid JSON: %v", tool.ID, err)
		}
		result.Output = output
	}
	return result, nil
}

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			b.buf.Write(p[:remaining])
			b.truncated = true
		} else {
			b.buf.Write(p)
		}
	} else if len(p) > 0 {
		b.truncated = true
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string { return b.buf.String() }
