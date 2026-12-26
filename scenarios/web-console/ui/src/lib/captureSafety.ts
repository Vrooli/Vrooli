/**
 * Will this launch command produce a conversation transcript?
 *
 * Web Console records an agent's messages by reading the transcript that agent
 * writes to disk. For Codex and Grok, finding that transcript depends on the
 * process being started with a session-scoped home. Desktop creates that
 * home for recognized direct launches. Other machines may rely on PATH.
 * A saved shortcut can target either, so describe the command only. Actual
 * capture is confirmed by the running session's transcript reader.
 *
 * [REQ:P0-006b] Configurable Shortcut Entries
 */

export type CaptureVerdict =
  /** Routed through a launcher that always sets the session home. */
  | "governed"
  /** Depends on PATH resolution; capture may silently not happen. */
  | "path-dependent"
  /** Not an agent launch, so there is nothing to capture. */
  | "not-an-agent"
  /** An agent whose capture does not depend on the launch command at all. */
  | "independent"
  /** No command yet. */
  | "empty";

export interface CaptureAssessment {
  verdict: CaptureVerdict;
  /** The launcher form this command resolves through, when it names one. */
  via?: string;
}

/** Launchers that materialize a session-scoped agent home before exec. */
const GOVERNED_FORMS = [
  { pattern: /^vrooli-agent-launcher\s+--agent(?:=|\s+)([\w-]+)(?:\s|$)/, via: "vrooli-agent-launcher" },
  { pattern: /^vrooli\s+agent\s+launch\s+--runner(?:=|\s+)([\w-]+)(?:\s|$)/, via: "vrooli agent launch" },
];

/**
 * Agents whose transcript is found without a session-scoped home.
 *
 * Claude Code is identified out of band (a Stop hook plus process
 * attribution) and its transcript path is derivable from the working
 * directory, so how it is started does not decide whether it is captured.
 * OpenCode is read through its own local server API for the same reason.
 */
const HOME_INDEPENDENT_AGENTS = new Set(["claude", "opencode"]);

export function assessCapture(command: string, agentID: string | undefined): CaptureAssessment {
  const text = command.trim();
  if (!text) return { verdict: "empty" };
  if (!agentID) return { verdict: "not-an-agent" };

  for (const form of GOVERNED_FORMS) {
    const runner = form.pattern.exec(text)?.[1];
    if (runner === agentID || (agentID === "claude" && runner === "claude-code")) {
      return { verdict: "governed", via: form.via };
    }
  }
  if (HOME_INDEPENDENT_AGENTS.has(agentID)) return { verdict: "independent" };
  return { verdict: "path-dependent" };
}

/**
 * The governed rewrite of a command, so the editor can offer a fix rather than
 * only a warning. Returns null when there is nothing to rewrite.
 *
 * Arguments are carried across as `--arg=` so the launcher passes them to the
 * agent verbatim instead of parsing them as its own flags.
 */
export function governedRewrite(command: string, agentID: string | undefined): string | null {
  const text = command.trim();
  if (!text || !agentID) return null;
  if (assessCapture(text, agentID).verdict !== "path-dependent") return null;

  // Changing homes can strand a native resume. Never reinterpret shell
  // expressions, wrapper scripts, prompts or subcommands as runner flags.
  if (/[\r\n]/.test(text)) return null;
  const [binary, ...args] = text.split(/\s+/);
  if (binary !== agentID || (binary !== "codex" && binary !== "grok")) return null;
  if (args.some(arg => binary !== "codex" || !["--yolo", "--no-alt-screen"].includes(arg))) return null;
  return [`vrooli agent launch --runner ${agentID}`, ...args.map(arg => `--arg=${arg}`)].join(" ");
}
