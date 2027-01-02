import { authenticatedRestFetch } from "./client";

type Listener = (sessionId?: string) => void;
const listeners = new Set<Listener>();

// Hub events carry invalidations only. Always get the current decision from
// the same-origin owner, including after a missed event or reconnection.
export function browserAccessChanged(sessionId?: string) {
  for (const listener of listeners) listener(sessionId);
}

export function watchBrowserAccess(listener: Listener) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

type Decision =
  | { action: "check" }
  | { action: "decline" | "resume" | "forget"; request_id: string }
  | { action: "approve"; request_id: string; host_id?: string };

export function browserAccess(sessionId: string, signal: AbortSignal, decision: Decision) {
  return authenticatedRestFetch("/api/v1/browser/hosts/access", {
    method: "POST", mode: "same-origin", signal, cache: "no-store", redirect: "error",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ web_console_session_id: sessionId, ...decision }),
  });
}
