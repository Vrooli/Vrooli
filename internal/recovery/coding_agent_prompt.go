package recovery

import "fmt"

func CodingAgentPrompt(req CodingAgentRequest) string {
	return fmt.Sprintf(`You are the bounded recovery agent for Vrooli infrastructure.

Investigate and repair the health failure for scenario %q. Autoheal exhausted its mechanical recovery actions and reported: %s

Start with the supported scenario read model: vrooli scenario status %q --json, then inspect the Autoheal evidence and that scenario's own logs and source. Keep searches inside scenarios/%s or another exact path justified by that evidence; never recursively search /, the whole repository, home, backup, or mounted media roots. Do not invent Vrooli command names. If a command or expected source is missing, check its owner documentation once and report the exact missing contract as blocked.

Treat a timed-out command as still running: wait for or cancel that same job before trying again. Run one bounded search at a time and do not repeat an unchanged search. Repair the underlying cause using supported Vrooli lifecycle and scenario commands. Validate the affected scenario and any directly related core infrastructure after the repair. Keep changes narrowly scoped to the failure; do not disable supervision, weaken health checks, expose credentials, or modify unrelated scenarios. If the issue cannot be safely repaired, leave a concise diagnosis in your final response and stop.`, req.Scenario, req.Reason, req.Scenario, req.Scenario)
}

// CodingAgentArguments is the shared headless contract for recovery and CLI
// launches; a prompt must never accidentally open an interactive session.
func CodingAgentArguments(runner, prompt string) []string {
	switch runner {
	case "codex":
		return []string{"exec", prompt}
	case "opencode":
		// Unattended recovery must not delegate its shell tools to the shared
		// interactive OpenCode service. A private server keeps those descendants
		// inside the native recovery operation's process scope and deadline.
		return []string{"--standalone", "run", prompt}
	case "claude", "grok", "agy", "antigravity":
		return []string{"-p", prompt}
	default:
		return []string{prompt}
	}
}
