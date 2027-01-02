package sessions

import (
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/vrooli/cli-core/agenttranscript"
	"web-console/internal/backend"
	"web-console/internal/sessionstore"
	"web-console/session"
)

// LineageResolver belongs to one immutable inventory snapshot. Reuse the
// end of each recovery chain when projecting its other rows.
type LineageResolver struct {
	byID     map[string]*sessionstore.Metadata
	resolved map[*sessionstore.Metadata]*sessionstore.Metadata
}

func NewLineageResolver(byID map[string]*sessionstore.Metadata) *LineageResolver {
	return &LineageResolver{byID: byID, resolved: make(map[*sessionstore.Metadata]*sessionstore.Metadata)}
}

func (r *LineageResolver) Resolve(start *sessionstore.Metadata) *sessionstore.Metadata {
	current := start
	var path []*sessionstore.Metadata
	for current.RecoveredInto != "" {
		if end, seen := r.resolved[current]; seen {
			if end == nil {
				// A nil entry is on this walk. Each cycle member stops at
				// its predecessor, immediately before it would repeat.
				for node := current; r.resolved[current] == nil; {
					next := r.byID[node.RecoveredInto]
					r.resolved[next] = node
					node = next
				}
				end = r.resolved[current]
			}
			current = end
			break
		}
		next := r.byID[current.RecoveredInto]
		if next == nil {
			break
		}
		r.resolved[current] = nil
		path = append(path, current)
		current = next
	}
	for _, node := range path {
		if r.resolved[node] != nil {
			break
		}
		r.resolved[node] = current
	}
	return current
}

// FromSession converts an internal Session to the cached Response shape.
func FromSession(s *session.Session) Response {
	return Response{
		ID:              s.ID,
		Shell:           s.Shell,
		CreatedAt:       s.CreatedAt.UTC().Format(time.RFC3339Nano),
		Cols:            int(s.Cols),
		Rows:            int(s.Rows),
		Backend:         s.Backend,
		SurvivesRestart: s.Backend == backend.Persistent || s.Backend == backend.Remote,
		Policy:          s.GetPolicy(),
		Recovered:       s.Recovered(),
	}
}

// NormalizeAgentType maps a free-form string to a closed-set Agent value.
// Unrecognized inputs return AgentNone so a future client that learns about
// a new agent kind can roll forward without breaking older API builds.
func NormalizeAgentType(s string) sessionstore.Agent {
	switch sessionstore.Agent(s) {
	case sessionstore.AgentCodex:
		return sessionstore.AgentCodex
	case sessionstore.AgentClaude:
		return sessionstore.AgentClaude
	case sessionstore.AgentOpenCode:
		return sessionstore.AgentOpenCode
	case sessionstore.AgentGrok:
		return sessionstore.AgentGrok
	case sessionstore.AgentNone:
		return sessionstore.AgentNone
	default:
		return sessionstore.AgentNone
	}
}

// NormalizeOrigin maps a free-form origin string to a closed-set Origin value.
// The empty string (an origin-less create) and any unrecognized input normalize
// to OriginProgrammatic: every first-party UI client sets 'ui' explicitly, so a
// create that arrives without an origin can only have come from a programmatic
// caller.
func NormalizeOrigin(s string) sessionstore.Origin {
	switch sessionstore.Origin(s) {
	case sessionstore.OriginUI:
		return sessionstore.OriginUI
	case sessionstore.OriginRemote:
		return sessionstore.OriginRemote
	case sessionstore.OriginProgrammatic:
		return sessionstore.OriginProgrammatic
	default:
		return sessionstore.OriginProgrammatic
	}
}

// CodexResumeID prefers the provider thread recorded by the native owner.
// Legacy terminal sessions only recorded the agent session ID.
func CodexResumeID(m sessionstore.Metadata) string {
	id := m.NativeThreadID
	if id == "" {
		id = m.AgentSessionID
	}
	return resumeID(id)
}

func resumeID(id string) string {
	// Quoting alone cannot prevent a CLI option such as --last.
	if strings.HasPrefix(id, "-") || strings.TrimSpace(id) != id || strings.IndexFunc(id, unicode.IsControl) >= 0 {
		return ""
	}
	return id
}

// WindowsCommandShell recognizes native Windows shells even when an absolute path is persisted.
// The Windows default is PowerShell when a create request omits its shell.
func WindowsCommandShell(shell string) bool {
	if shell == "" {
		return runtime.GOOS == "windows"
	}
	name := strings.ToLower(shell[strings.LastIndexAny(shell, "/\\")+1:])
	switch strings.TrimSuffix(name, ".exe") {
	case "powershell", "pwsh", "cmd":
		return true
	}
	return false
}

// PowerShell and cmd do not interpret POSIX single-quote escapes. Only
// opaque identifiers that require no escaping are portable to both.
func portableResumeID(m sessionstore.Metadata) bool {
	if !WindowsCommandShell(m.Shell) {
		return true
	}
	id := m.AgentSessionID
	if m.AgentType == sessionstore.AgentCodex {
		id = CodexResumeID(m)
	}
	return id == "" || codexFlagValue.MatchString(id)
}

// Recoverability decides whether a stored session row can be recovered and,
// if not, why.
func Recoverability(m sessionstore.Metadata) (bool, string) {
	if !portableResumeID(m) {
		return false, "The stored conversation ID cannot be passed safely to this shell."
	}
	// The account ID survives archival, but the session credential and
	// spending authorization do not. A plain CLI resume uses local defaults.
	if strings.TrimSpace(m.BusinessAccountID) != "" {
		return false, "This conversation used Vrooli credits. Start a new session and select the account and spending limit to use credits again."
	}
	switch m.AgentType {
	case sessionstore.AgentNone:
		return false, "no agent identity recorded"
	case sessionstore.AgentClaude:
		if resumeID(m.AgentSessionID) == "" {
			return false, "claude session id is required (resuming the wrong project is unsafe)"
		}
		return true, ""
	case sessionstore.AgentCodex:
		if CodexResumeID(m) == "" {
			return false, "codex thread id is required to resume the original conversation"
		}
		return true, ""
	case sessionstore.AgentOpenCode:
		if resumeID(m.AgentSessionID) == "" {
			return false, "opencode session id is required (resuming the wrong project is unsafe)"
		}
		return true, ""
	case sessionstore.AgentGrok:
		if resumeID(m.AgentSessionID) == "" {
			return false, "grok session id is required (resuming the wrong project is unsafe)"
		}
		return true, ""
	default:
		return false, "unknown agent type"
	}
}

// BuildResumeCommand returns the literal string to paste into the new pane's
// stdin. Includes a trailing newline so it executes immediately. Never
// returns the empty string.
func BuildResumeCommand(m sessionstore.Metadata) string {
	if !portableResumeID(m) {
		return "echo Unsupported conversation ID for this shell\n"
	}
	switch m.AgentType {
	case sessionstore.AgentCodex:
		format, ok := agenttranscript.FormatFor(agenttranscript.HarnessCodex)
		if !ok {
			return "echo 'shared Codex resume format missing'\n"
		}
		prefix, flags := codexResumeFlags(m.LaunchCommand)
		if id := CodexResumeID(m); id != "" {
			return "codex " + prefix + format.ResumeCommand + " " + flags + shellArgument(id) + "\n"
		}
		return "echo 'codex thread id missing; nothing to resume'\n"
	case sessionstore.AgentClaude:
		format, ok := agenttranscript.FormatFor(agenttranscript.HarnessClaude)
		if !ok {
			return "echo 'shared Claude resume format missing'\n"
		}
		if resumeID(m.AgentSessionID) == "" {
			return "echo 'claude session id missing; nothing to resume'\n"
		}
		launch := strings.TrimSpace(m.LaunchCommand)
		prefix := ""
		if value, rest, ok := strings.Cut(launch, " "); ok {
			if limit, found := strings.CutPrefix(value, "CLAUDE_CODE_AUTO_COMPACT_WINDOW="); found && validCompactionLimit(limit) {
				prefix = value + " "
				launch = rest
			}
		}
		args := launchArgs(launch, "claude")
		suffix := ""
		if len(args) > 0 && args[0] == "--dangerously-skip-permissions" {
			suffix = " --dangerously-skip-permissions"
			args = args[1:]
		}
		return prefix + "claude " + format.ResumeFlag + " " + shellArgument(m.AgentSessionID) + suffix + modelOption(args, "--model") + "\n"
	case sessionstore.AgentOpenCode:
		format, ok := agenttranscript.FormatFor("opencode")
		if !ok {
			return "echo 'shared OpenCode resume format missing'\n"
		}
		if resumeID(m.AgentSessionID) != "" {
			return "opencode " + format.ResumeFlag + " " + shellArgument(m.AgentSessionID) + modelOption(launchArgs(m.LaunchCommand, "opencode"), "-m") + "\n"
		}
		return "echo 'opencode session id missing; nothing to resume'\n"
	case sessionstore.AgentGrok:
		format, ok := agenttranscript.FormatFor("grok")
		if !ok {
			return "echo 'shared Grok resume format missing'\n"
		}
		if resumeID(m.AgentSessionID) != "" {
			return "grok " + format.ResumeFlag + " " + shellArgument(m.AgentSessionID) + modelOption(launchArgs(m.LaunchCommand, "grok"), "--model") + "\n"
		}
		return "echo 'grok session id missing; nothing to resume'\n"
	}
	return "echo 'no agent identity recorded; nothing to resume'\n"
}

// shellArgument preserves ordinary provider IDs while preventing stored IDs from
// being interpreted as shell syntax when pasted into the recovery terminal.
func shellArgument(value string) string {
	if codexFlagValue.MatchString(value) && !strings.HasPrefix(value, "-") {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// SafeNativeModelArg is shared by catalog admission and resume reconstruction.
// Never copy a raw prompt, shell expression, or additional flag into a model.
var SafeNativeModelArg = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/+-]{0,255}$`)

// NativeModelOption parses only a leading native model option. Callers
// adapting a whole command must also account for every remaining argument.
func NativeModelOption(args []string) (model string, consumed int) {
	if len(args) == 0 {
		return "", 0
	}
	token, value, inline := strings.Cut(args[0], "=")
	if token != "-m" && token != "--model" {
		return "", 0
	}
	consumed = 1
	if !inline && len(args) > 1 {
		value, consumed = args[1], 2
	}
	if !SafeNativeModelArg.MatchString(value) {
		return "", 0
	}
	return value, consumed
}

// Only strip a matched pair around one token. The model allowlist
// rejects remaining quotes, escapes, expansion and split arguments.
func unquoteModelToken(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// CodexModelOption also recognizes the attached short flag and config
// overrides. An explicit CLI model takes precedence over config.
func CodexModelOption(args []string) (model string, consumed int, config bool) {
	if len(args) == 0 {
		return "", 0, false
	}
	if model, n := NativeModelOption(args); n > 0 {
		return model, n, false
	}
	if value, ok := strings.CutPrefix(args[0], "-m"); ok && SafeNativeModelArg.MatchString(value) {
		return value, 1, false
	}
	flag, value, inline := strings.Cut(args[0], "=")
	if flag != "-c" && flag != "--config" {
		return "", 0, false
	}
	consumed = 1
	if !inline && len(args) > 1 {
		value, consumed = args[1], 2
	}
	if value, ok := strings.CutPrefix(unquoteModelToken(value), "model="); ok {
		if model := unquoteModelToken(value); SafeNativeModelArg.MatchString(model) {
			return model, consumed, true
		}
	}
	return "", 0, false
}

func modelOption(args []string, flag string) string {
	value, n := NativeModelOption(args)
	if n == 0 {
		return ""
	}
	return " " + flag + " " + value
}

func validCompactionLimit(raw string) bool {
	n, err := strconv.ParseUint(raw, 10, 63)
	return err == nil && n > 0
}

// codexFlagValue is a model, profile or reasoning-effort value safe to paste
// into a shell unquoted.
var codexFlagValue = regexp.MustCompile(`^[A-Za-z0-9._:/][A-Za-z0-9._:/-]*$`)

// launchArgs recognizes the direct CLI and Web Console shortcut wrappers.
// Never scan arbitrary shell text or a prompt for permission overrides.
func launchArgs(launch, agent string) []string {
	launch = strings.TrimSpace(launch)
	launch = strings.TrimPrefix(launch, "if command -v vrooli-agent-launcher >/dev/null 2>&1; then exec ")
	launch = strings.TrimPrefix(launch, "exec ")
	launch, _, _ = strings.Cut(launch, ";")
	launch, _, _ = strings.Cut(launch, "\n")
	fields := strings.Fields(launch)
	if len(fields) == 0 {
		return nil
	}
	if fields[0] == agent {
		return fields[1:]
	}
	if len(fields) >= 4 && fields[0] == "vrooli-agent-launcher" && fields[1] == "--agent" && fields[2] == agent && fields[3] == "--" {
		return fields[4:]
	}
	if len(fields) < 4 || fields[0] != "vrooli" || fields[1] != "agent" || fields[2] != "launch" {
		return nil
	}
	switch {
	case fields[3] == "--runner="+agent:
		fields = fields[4:]
	case len(fields) >= 5 && fields[3] == "--runner" && fields[4] == agent:
		fields = fields[5:]
	default:
		return nil
	}
	args := fields[:0]
	for len(fields) > 0 {
		switch {
		case fields[0] == "--arg" && len(fields) >= 2:
			args = append(args, fields[1])
			fields = fields[2:]
		case strings.HasPrefix(fields[0], "--arg="):
			args = append(args, strings.TrimPrefix(fields[0], "--arg="))
			fields = fields[1:]
		default:
			return args
		}
	}
	return args
}

// Carry only recognized leading options. An unknown token may begin a prompt.
func codexResumeFlags(launch string) (string, string) {
	fields := launchArgs(launch, "codex")
	var model, configuredModel, profile, effort, prefix, policy, limit string
parse:
	for len(fields) > 0 {
		if value, n, config := CodexModelOption(fields); n > 0 {
			if config {
				configuredModel = value
			} else {
				model = value
			}
			fields = fields[n:]
			continue
		}
		token, value, inline := strings.Cut(fields[0], "=")
		fields = fields[1:]
		if token == "--no-alt-screen" && !inline {
			continue
		}
		if token == "--yolo" && !inline {
			prefix = "--yolo "
			continue
		}
		if !inline {
			if len(fields) == 0 {
				break
			}
			value, fields = fields[0], fields[1:]
		}
		// Fields cannot distinguish options inside a quoted multiword value.
		// Stop before interpreting any further tokens in that case.
		if !codexFlagValue.MatchString(strings.ReplaceAll(value, "=", ".")) {
			break
		}
		switch token {
		case "-p", "--profile":
			profile = value
		case "-c", "--config":
			if v, ok := strings.CutPrefix(value, "model_auto_compact_token_limit="); ok && validCompactionLimit(v) {
				limit = v
			}
			if v, ok := strings.CutPrefix(value, "model_reasoning_effort="); ok {
				effort = v
			}
		case "-s", "--sandbox":
			switch value {
			case "read-only", "workspace-write", "danger-full-access":
				policy += "--sandbox " + value + " "
			default:
				break parse
			}
		case "-a", "--ask-for-approval":
			switch value {
			case "untrusted", "on-request", "never":
				policy += "--ask-for-approval " + value + " "
			default:
				break parse
			}
		default:
			break parse
		}
	}
	var out strings.Builder
	if limit != "" {
		out.WriteString("-c model_auto_compact_token_limit=" + limit + " ")
	}
	if model == "" {
		model = configuredModel
	}
	if model != "" {
		out.WriteString("-m " + model + " ")
	}
	if codexFlagValue.MatchString(profile) {
		out.WriteString("-p " + profile + " ")
	}
	if codexFlagValue.MatchString(effort) {
		out.WriteString("-c model_reasoning_effort=" + effort + " ")
	}
	return prefix, policy + out.String()
}
