package opencodeversion

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// Web Console injects these into every pane it spawns: the pane identity and
// the root that holds per-pane agent state.
const (
	webConsoleSessionIDEnv = "WC_WEB_CONSOLE_SESSION_ID"
	webConsoleStateRootEnv = "WC_SESSION_STATE_ROOT"
)

// opencodeSubcommands are the invocations that are not the interactive TUI.
// The TUI is the default command, and only it rejects the V1 global model flag
// while requiring a private server for deterministic per-pane behavior.
var opencodeSubcommands = map[string]struct{}{
	"acp": {}, "api": {}, "auth": {}, "debug": {}, "mcp": {}, "mini": {},
	"models": {}, "pair": {}, "plugin": {}, "reload": {}, "run": {},
	"service": {}, "session": {}, "serve": {}, "stats": {}, "uninstall": {},
	"update": {}, "upgrade": {},
}

// AdaptInteractive translates the OpenCode 1 interactive contract to
// OpenCode 2:
//
//   - OpenCode 2's TUI rejects -m/--model; the same model is supplied through
//     OPENCODE_CONFIG_CONTENT, merged with any provider block a model source
//     already placed there. The selected model also applies to the effective
//     default agent, whose own model would otherwise override the top-level
//     model (the managed local agent does exactly that).
//   - The TUI defaults to a shared background service. A Web Console pane needs
//     a private server so panes cannot fight over one port.
//
// It is deliberately fail-open: an unreadable version or malformed content
// leaves the launch exactly as it was.
func AdaptInteractive(agent, path, dir string, args, environment []string) (outArgs, outEnvironment []string) {
	defer func() {
		if recover() != nil {
			outArgs, outEnvironment = args, environment
		}
	}()
	if agent != "opencode" || path == "" || !interactiveOpenCode(args) {
		return args, environment
	}
	caps := FromMajor(openCodeMajor(path))
	if !caps.IsV2() {
		return args, environment
	}
	model, rest := extractOpenCodeModel(args)
	if model != "" {
		agentName := ""
		if resolved, err := ResolveDefaultAgent(path, dir, rest, environment, true); err == nil {
			agentName = resolved
		}
		content, err := MergeInteractiveModelForAgent(environmentValue(environment, "OPENCODE_CONFIG_CONTENT"), model, agentName)
		if err != nil {
			return args, environment
		}
		environment = withEnvironmentValue(environment, "OPENCODE_CONFIG_CONTENT", content)
	}
	if !containsArg(rest, "--standalone") && !containsArg(rest, "--server") {
		rest = append(rest, "--standalone")
	}
	if caps.SessionPreselect {
		rest = bindOpenCodePaneSession(rest, environment, caps.Major, time.Now())
	}
	return rest, environment
}

// ResolveDefaultAgent reads the effective default agent for an interactive
// launch. An explicit --agent wins; otherwise the runner's own configuration
// sources decide, matching what the TUI will actually use.
func ResolveDefaultAgent(path, dir string, args, environment []string, standalone bool) (string, error) {
	for i := 0; i < len(args); i++ {
		if args[i] == "--agent" && i+1 < len(args) {
			if name := strings.TrimSpace(args[i+1]); name != "" {
				return name, nil
			}
		} else if strings.HasPrefix(args[i], "--agent=") {
			if name := strings.TrimSpace(strings.TrimPrefix(args[i], "--agent=")); name != "" {
				return name, nil
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	debugArgs := []string{"debug", "config"}
	if standalone {
		debugArgs = append(debugArgs, "--standalone")
	}
	cmd := exec.CommandContext(ctx, path, debugArgs...)
	cmd.Dir = dir
	if environment != nil {
		cmd.Env = environment
	}
	data, err := cmd.Output()
	if err != nil {
		return "", errors.New("could not resolve OpenCode default agent")
	}
	return openCodeDefaultAgent(data)
}

// MergeInteractiveModel selects the OpenCode 2 TUI model without replacing
// the caller's provider configuration. Config content can include credentials:
// never return parse diagnostics containing the input or put it in argv.
func MergeInteractiveModel(existing, model string) (string, error) {
	return MergeInteractiveModelForAgent(existing, model, "")
}

// MergeInteractiveModelForAgent applies the selected model to the top-level
// config and to the effective default agent, whose explicit model would
// otherwise win over the top-level one.
func MergeInteractiveModelForAgent(existing, model, agent string) (string, error) {
	doc := map[string]json.RawMessage{}
	if strings.TrimSpace(existing) != "" {
		if err := json.Unmarshal([]byte(existing), &doc); err != nil || doc == nil {
			return "", errors.New("OPENCODE_CONFIG_CONTENT must be a JSON object")
		}
	}
	doc["model"], _ = json.Marshal(model)
	if strings.TrimSpace(agent) != "" {
		agents := map[string]json.RawMessage{}
		if raw, ok := doc["agent"]; ok {
			if json.Unmarshal(raw, &agents) != nil || agents == nil {
				return "", errors.New("OpenCode agent configuration must be an object")
			}
		}
		profile := map[string]json.RawMessage{}
		if raw, ok := agents[agent]; ok {
			if json.Unmarshal(raw, &profile) != nil || profile == nil {
				return "", errors.New("OpenCode selected agent configuration must be an object")
			}
		}
		profile["model"], _ = json.Marshal(model)
		agents[agent], _ = json.Marshal(profile)
		doc["agent"], _ = json.Marshal(agents)
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return "", errors.New("could not encode OpenCode configuration")
	}
	return string(encoded), nil
}

// bindOpenCodePaneSession gives a Web Console pane a native session it can be
// bound to by identity. OpenCode keeps every session in one shared store, so
// panes in the same directory are indistinguishable by directory and time; a
// subagent in one pane used to make the next pane ambiguous, and that pane then
// made every later one ambiguous too. Preselecting the session id and recording
// it in the pane's state removes the inference entirely.
//
// Outside a Web Console pane nothing changes. An operator-chosen `--session`
// is recorded as-is; `--continue` names no id up front, so it is left to the
// capture side's directory fallback. A binding that cannot be written leaves
// the launch unchanged rather than starting a session nobody can find.
func bindOpenCodePaneSession(args, environment []string, major int, now time.Time) []string {
	paneID := strings.TrimSpace(environmentValue(environment, webConsoleSessionIDEnv))
	stateRoot := strings.TrimSpace(environmentValue(environment, webConsoleStateRootEnv))
	if paneID == "" || stateRoot == "" {
		return args
	}
	selected, continuing := openCodeSessionSelection(args)
	if continuing {
		return args
	}
	binding := PaneBinding{ProviderMajor: major, BoundAt: now.UTC(), Source: PaneBindingSourceExplicit, NativeSessionID: selected}
	out := args
	if selected == "" {
		minted, err := NewSessionID(now, nil)
		if err != nil {
			return args
		}
		binding.NativeSessionID = minted
		binding.Source = PaneBindingSourceLauncher
		out = append(append([]string(nil), args...), "--session", minted)
	}
	if err := WritePaneBinding(stateRoot, paneID, binding); err != nil {
		return args
	}
	return out
}

// openCodeSessionSelection reports the session id the operator named, and
// whether they asked to continue the last session instead.
func openCodeSessionSelection(args []string) (selected string, continuing bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return selected, continuing
		case arg == "-c" || arg == "--continue":
			continuing = true
		case arg == "-s" || arg == "--session":
			if i+1 < len(args) {
				selected = strings.TrimSpace(args[i+1])
				i++
			}
		case strings.HasPrefix(arg, "--session="):
			selected = strings.TrimSpace(strings.TrimPrefix(arg, "--session="))
		case strings.HasPrefix(arg, "-s="):
			selected = strings.TrimSpace(strings.TrimPrefix(arg, "-s="))
		}
	}
	return selected, continuing
}

func interactiveOpenCode(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return true
		}
		if arg == "-h" || arg == "--help" || arg == "-v" || arg == "--version" {
			return false
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		_, subcommand := opencodeSubcommands[arg]
		return !subcommand
	}
	return true
}

func openCodeMajor(path string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return 1
	}
	if major, ok := ParseMajor(string(out)); ok {
		return major
	}
	return 1
}

func extractOpenCodeModel(args []string) (string, []string) {
	model := ""
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-m" || arg == "--model":
			if i+1 < len(args) {
				model = args[i+1]
				i++
			}
		case strings.HasPrefix(arg, "-m="):
			model = strings.TrimPrefix(arg, "-m=")
		case strings.HasPrefix(arg, "--model="):
			model = strings.TrimPrefix(arg, "--model=")
		default:
			out = append(out, arg)
		}
	}
	return strings.TrimSpace(model), out
}

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}
