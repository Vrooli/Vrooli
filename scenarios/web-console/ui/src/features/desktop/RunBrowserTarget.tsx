import { forwardRef, useCallback, useEffect, useRef, useState } from "react";
import { API_BASE_WITH_SUFFIX } from "../../api/client";
import { BrowserHubPane, type BrowserHubPaneHandle } from "./BrowserHubPane";
import type { BrowserPaneSession } from "./BrowserPane";
import { workspaceTargetHeaders } from "./workspaceTargetAPI";

type PaneDiscovery = { sessions: Array<{ pane_handle: string; mode: string; can_control: boolean }>; run_finished?: boolean };
const validModes: ReadonlySet<string> = new Set(["managed", "installed", "user-attached", "remote"]);

/** The owner must attest to one active attachment before it can appear as a target. */
export async function discoverRunBrowser(sessionId: string, signal?: AbortSignal): Promise<BrowserPaneSession | undefined> {
  try {
    return (await lookupRunBrowser(sessionId, signal)).session;
  } catch {
    return;
  }
}

async function lookupRunBrowser(sessionId: string, signal?: AbortSignal): Promise<{ session?: BrowserPaneSession; finished?: boolean }> {
  const headers = await workspaceTargetHeaders();
  headers.set("Content-Type", "application/json");
  const response = await fetch(`${API_BASE_WITH_SUFFIX}/browser/pane/sessions`, {
    method: "POST", cache: "no-store", credentials: "same-origin", headers, signal,
    body: JSON.stringify({ web_console_session_id: sessionId }),
  });
  if (response.status === 401 || response.status === 403) return {};
  if (!response.ok) throw new Error("The browser owner could not check this conversation.");
  const result = await response.json() as PaneDiscovery;
  if (!Array.isArray(result?.sessions)) throw new Error("The browser owner returned an invalid attachment.");
  if (result.run_finished) return { finished: true };
  if (result.sessions.length !== 1) return {};
  const active = result.sessions[0];
  if (!active || typeof active.pane_handle !== "string" || !/^[a-f0-9]{48}$/.test(active.pane_handle) ||
    !validModes.has(active.mode)) return {};
  return { session: {
    sessionId: active.pane_handle,
    mode: active.mode as BrowserPaneSession["mode"],
    state: "viewer",
    controller: false,
    association: { source: "agent-run", verified: true },
    capabilities: { observe: true, control: active.can_control === true, frames: true },
  } };
}

interface RunBrowserTargetProps {
  conversationId: string;
  initialSession: BrowserPaneSession;
  onClose: () => void;
  onCloseFailed: () => void;
  onUnavailable: (finished: boolean) => void;
}

export const RunBrowserTarget = forwardRef<BrowserHubPaneHandle, RunBrowserTargetProps>(function RunBrowserTarget({
  conversationId, initialSession, onClose, onCloseFailed, onUnavailable,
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
      return true;
    }
    // A refusal after reconnect is authoritative. Avoid spinning on fresh aliases.
    return false;
  }, [conversationId, onUnavailable]);

  const returnToRun = async () => {
    const headers = await workspaceTargetHeaders();
    headers.set("Content-Type", "application/json");
    const response = await fetch(`${API_BASE_WITH_SUFFIX}/browser/pane/return`, {
      method: "POST", cache: "no-store", credentials: "same-origin", headers,
      body: JSON.stringify({ pane_handle: currentSession.current.sessionId }),
    });
    if (!response.ok) throw new Error("Agent Manager has not confirmed return to the run.");
  };

  return <BrowserHubPane ref={ref} session={session} embedded onClose={onClose} onCloseFailed={onCloseFailed}
    onControlReturned={returnToRun} onRevalidateOwner={revalidateOwner} />;
});
