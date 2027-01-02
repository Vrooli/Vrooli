import type { SessionInfo } from "../api/sessions";

// A pane with no saved name may use a session's explicit title. Older UI
// versions stored the selected target label in display_label, though, which
// turned every local session into "This machine" when layout data was late or
// unavailable. Target identity is shown by the target affordance; it is not a
// session title.
export function defaultPaneName(session: Pick<SessionInfo, "shell" | "display_label" | "target">): string {
  const label = (session.display_label ?? "").trim();
  if (label && label !== session.target?.label && label !== "This machine" && label !== "Remote target") return label;
  // `"".split("/").pop()` is "", not undefined, so `??` alone would render an
  // empty pane name for a session with no shell recorded.
  return session.shell.split("/").pop() || "terminal";
}
