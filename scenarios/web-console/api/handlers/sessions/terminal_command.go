package sessions

import (
	"context"
	"strconv"
	"strings"

	intsessions "web-console/internal/sessions"
	"web-console/session"
)

// The portable launch record uses a POSIX environment assignment for Claude.
// Move that setting into the pane environment for shells without this syntax.
// Never interpret general assignments or rewrite custom commands.
func prepareTerminalCommand(ctx context.Context, shell, command string) (context.Context, string) {
	if !intsessions.WindowsCommandShell(shell) {
		return ctx, command
	}
	const key = "CLAUDE_CODE_AUTO_COMPACT_WINDOW"
	assignment, rest, ok := strings.Cut(command, " ")
	value, matched := strings.CutPrefix(assignment, key+"=")
	limit, err := strconv.ParseUint(value, 10, 63)
	if !ok || !matched || err != nil || limit == 0 {
		return ctx, command
	}
	binary, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
	switch binary {
	case "claude", "claude-code", "vrooli", "vrooli-agent-launcher":
		return session.WithLocalLaunchEnvironment(ctx, func(string) map[string]string { return map[string]string{key: value} }), rest
	}
	return ctx, command
}

// ConPTY forwards keystrokes. Enter is CR, while LF can insert a new line
// into an interactive editor without submitting the command.
func terminalSubmission(shell, command string) string {
	if intsessions.WindowsCommandShell(shell) {
		return strings.TrimSuffix(command, "\n") + "\r"
	}
	return command
}

func (launch OpenCodeLaunch) withExecutable(ctx context.Context) context.Context {
	if launch.Executable == "" {
		return ctx
	}
	return session.WithLocalLaunchEnvironment(ctx, func(string) map[string]string {
		return map[string]string{"WC_OPENCODE_BINARY": launch.Executable}
	})
}

func (launch OpenCodeLaunch) forShell(shell, command string) string {
	if launch.Executable == "" {
		return command
	}
	return openCodeExecutableToken(shell) + strings.TrimPrefix(strings.TrimLeft(command, " \t"), "opencode")
}

// Keep filesystem paths out of terminal input. The pane's private launch
// environment supplies the selected binary even if PATH changes again.
func openCodeExecutableToken(shell string) string {
	if !intsessions.WindowsCommandShell(shell) {
		return `"$WC_OPENCODE_BINARY"`
	}
	name := strings.ToLower(shell[strings.LastIndexAny(shell, "/\\")+1:])
	if strings.TrimSuffix(name, ".exe") == "cmd" {
		return `"%WC_OPENCODE_BINARY%"`
	}
	return `& "$env:WC_OPENCODE_BINARY"`
}

// Expand transcript data only after the shell has parsed the command. cmd's
// percent expansion reparses metacharacters, so use PowerShell for that step.
func restartCommand(shell, command, agent string, launch OpenCodeLaunch) string {
	if agent == "opencode" {
		command += " --prompt"
	}
	if !intsessions.WindowsCommandShell(shell) {
		return `wc_restart_text="$WC_RESTART_SUMMARY"; unset WC_RESTART_SUMMARY; ` +
			launch.forShell(shell, command) + ` "$wc_restart_text"; unset wc_restart_text`
	}
	name := strings.ToLower(shell[strings.LastIndexAny(shell, "/\\")+1:])
	if launch.Executable != "" {
		command = `& $env:WC_OPENCODE_BINARY` + strings.TrimPrefix(command, "opencode")
	}
	ps := `& { $text = $env:WC_RESTART_SUMMARY; Remove-Item Env:WC_RESTART_SUMMARY; ` + command + ` $text }`
	if strings.TrimSuffix(name, ".exe") == "cmd" {
		return `powershell.exe -NoProfile -Command "` + ps + `" & set "WC_RESTART_SUMMARY="`
	}
	return ps
}
