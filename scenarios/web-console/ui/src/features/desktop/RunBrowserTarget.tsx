import { forwardRef, useCallback, useEffect, useRef, useState } from "react";
import { authenticatedRestFetch } from "../../api/client";
import { requireSuccessfulResponse } from "../../lib/errors";
import { BrowserHubPane, type BrowserHubPaneHandle, type BrowserHubPaneProps } from "./BrowserHubPane";
import type { BrowserPaneSession } from "./BrowserPane";

type PaneDiscovery = { sessions: Array<{ pane_handle: string; managed_extensions?: Record<string, string>; mode: string; can_control: boolean; controller?: boolean }>; run_finished?: boolean };
const validModes: ReadonlySet<string> = new Set(["managed", "installed", "user-attached", "remote"]);

/** The owner must attest to one active attachment before it can appear as a target. */
export async function discoverRunBrowser(sessionId: string, signal?: AbortSignal): Promise<BrowserPaneSession | undefined> {
  return (await lookupRunBrowser(sessionId, signal)).session;
}

async function lookupRunBrowser(sessionId: string, signal?: AbortSignal): Promise<{ session?: BrowserPaneSession; finished?: boolean }> {
  // Leave a margin before the two-minute pane alias expires.
  const refreshHandleAt = Date.now() + 110_000;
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
  // Only the verified current owner may restore a private step. A phone
  // cannot claim control using a cached alias or local storage.
  const controller = active.controller === true && active.can_control === true;
  return { session: {
    sessionId: active.pane_handle,
    refreshHandleAt,
    managedExtensions: active.managed_extensions,
    mode: mode as BrowserPaneSession["mode"],
    state: controller ? "controller" : "viewer",
    controller,
    association: { source: "agent-run", verified: true },
    capabilities: { observe: true, control: active.can_control === true, frames: true },
  } };
}

interface RunBrowserTargetProps {
  conversationId: string;
  initialSession: BrowserPaneSession;
  onSessionChange?: (session: BrowserPaneSession) => void;
  onDriverChange?: BrowserHubPaneProps["onDriverChange"];
  onClose: () => void;
  onCloseFailed: () => void;
  onUnavailable: (finished: boolean) => void;
}

export const RunBrowserTarget = forwardRef<BrowserHubPaneHandle, RunBrowserTargetProps>(function RunBrowserTarget({
  conversationId, initialSession, onSessionChange, onDriverChange, onClose, onCloseFailed, onUnavailable,
}, ref) {
  const [session, setSession] = useState(initialSession);
  const currentSession = useRef(session);
  const activeLookup = useRef<AbortController>();
  useEffect(() => () => activeLookup.current?.abort(), []);
  const revalidateOwner = useCallback(async (reason: "stream-lost" | "verify-only" | "owner-refused" | "poll") => {
    activeLookup.current?.abort();
    const lookup = new AbortController();
    activeLookup.current = lookup;
    const { session: next, finished } = await lookupRunBrowser(conversationId, lookup.signal);
    if (lookup.signal.aborted) return false;
    if (!next) {
      if (reason === "verify-only" || reason === "poll") return false;
      onUnavailable(Boolean(finished));
      return false;
    }
    if (reason === "verify-only") return true;
    if (reason === "stream-lost" || reason === "poll") {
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
    onDriverChange={onDriverChange} onControlReturned={returnToRun} onRevalidateOwner={revalidateOwner} />;
});
