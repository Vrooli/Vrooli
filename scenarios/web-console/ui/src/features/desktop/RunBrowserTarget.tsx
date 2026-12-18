import { forwardRef, useCallback, useEffect, useRef, useState } from "react";
import { authenticatedRestFetch } from "../../api/client";
import { requireSuccessfulResponse } from "../../lib/errors";
import { BrowserHubPane, type BrowserHubPaneHandle } from "./BrowserHubPane";
import type { BrowserPaneSession } from "./BrowserPane";

type PaneDiscovery = { sessions: Array<{ pane_handle: string; mode: string; can_control: boolean }>; run_finished?: boolean };
const validModes: ReadonlySet<string> = new Set(["managed", "installed", "user-attached", "remote"]);

/** The owner must attest to one active attachment before it can appear as a target. */
export async function discoverRunBrowser(sessionId: string, signal?: AbortSignal): Promise<BrowserPaneSession | undefined> {
  return (await lookupRunBrowser(sessionId, signal)).session;
}

async function lookupRunBrowser(sessionId: string, signal?: AbortSignal): Promise<{ session?: BrowserPaneSession; finished?: boolean }> {
  const response = await authenticatedRestFetch("/api/v1/browser/pane/sessions", {
    method: "POST", headers: { "Content-Type": "application/json" }, signal,
    body: JSON.stringify({ web_console_session_id: sessionId }),
  });
  const result = await (await requireSuccessfulResponse(response, "The browser owner could not check this conversation.")).json() as PaneDiscovery;
  if (!Array.isArray(result?.sessions)) throw new Error("The browser owner returned an invalid attachment.");
  if (result.run_finished) return { finished: true };
  if (result.sessions.length !== 1) return {};
  const active = result.sessions[0];
  const mode = active?.mode === "user_attached" ? "user-attached" : active?.mode;
  if (!active || typeof active.pane_handle !== "string" || !/^[a-f0-9]{48}$/.test(active.pane_handle) ||
    !mode || !validModes.has(mode)) return {};
  return { session: {
    sessionId: active.pane_handle,
    mode: mode as BrowserPaneSession["mode"],
    state: "viewer",
    controller: false,
    association: { source: "agent-run", verified: true },
    capabilities: { observe: true, control: active.can_control === true, frames: true },
  } };
}

interface RunBrowserTargetProps {
  conversationId: string;
  initialSession: BrowserPaneSession;
  onSessionChange?: (session: BrowserPaneSession) => void;
  onClose: () => void;
  onCloseFailed: () => void;
  onUnavailable: (finished: boolean) => void;
}

export const RunBrowserTarget = forwardRef<BrowserHubPaneHandle, RunBrowserTargetProps>(function RunBrowserTarget({
  conversationId, initialSession, onSessionChange, onClose, onCloseFailed, onUnavailable,
}, ref) {
  const [session, setSession] = useState(initialSession);
  const currentSession = useRef(session);
  const activeLookup = useRef<AbortController>();
  useEffect(() => () => activeLookup.current?.abort(), []);
  const revalidateOwner = useCallback(async (reason: "stream-lost" | "owner-refused") => {
    const lookup = new AbortController();
    activeLookup.current = lookup;
    const { session: next, finished } = await lookupRunBrowser(conversationId, lookup.signal);
    if (lookup.signal.aborted) return false;
    if (!next) {
      onUnavailable(Boolean(finished));
      return false;
    }
    if (reason === "stream-lost") {
      currentSession.current = next;
      setSession(next);
      onSessionChange?.(next);
      return true;
    }
    // A refusal after reconnect is authoritative. Avoid spinning on fresh aliases.
    return false;
  }, [conversationId, onSessionChange, onUnavailable]);

  const returnToRun = async () => {
    const response = await authenticatedRestFetch("/api/v1/browser/pane/return", {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ pane_handle: currentSession.current.sessionId }),
    });
    await requireSuccessfulResponse(response, "Agent Manager has not confirmed return to the run.");
  };

  return <BrowserHubPane ref={ref} session={session} embedded fillWorkspace onClose={onClose} onCloseFailed={onCloseFailed}
    onControlReturned={returnToRun} onRevalidateOwner={revalidateOwner} />;
});
