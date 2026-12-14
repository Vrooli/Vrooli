import { useState, useCallback, useRef, useEffect } from "react";
import { logActionFailure, type ErrorInfo } from "../lib/errors";
import { getWorkspaceLayout, updateWorkspacePane } from "../api/workspace";
import { roleFromDTO } from "./useRoleActions";
import { archiveSession, createSession, deleteSession, listSessions, newSessionIdempotencyKey, unarchiveSession, type SessionInfo, type BackendID, type PolicyMode, type AgentType, type AgentLaunchIntent } from "../api/sessions";
import type { TerminalTarget } from "../api/targets";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";
import { orderPanesByGroupBlocks } from "../lib/workspaceNavigation";
import { DEFAULT_COLS, DEFAULT_ROWS } from "../consts/config";
import type { TerminalPaneHandle } from "../components/TerminalPane";
import type { GateResult, InputIntent } from "../components/terminal/inputGate";
import type { InputSettlementCallback, InputSettledListener } from "./terminal/useStdinStream";
import { ttsPlaybackRegistry } from "../audio-integration";

/** How long an archived session can be restored from its undo notice. */
export const ARCHIVE_UNDO_WINDOW_MS = 8_000;

// DOC: docs/concepts/ARCHITECTURE.md#session-creation
// DOC: docs/internal/SEAMS.md#1b-session-orchestration
/**
 * ── STABLE CORE: Session lifecycle orchestration. ──
 * Owns pane state, session creation/deletion, pending-command
 * bookkeeping, and terminal ref management. The Workspace component
 * delegates all session logic here and focuses on layout only.
 *
 * Change axes that touch this hook:
 *   - Session creation parameters (cols/rows defaults, shell)
 *   - Session policy controls (P1-001)
 *   - Error semantics (new error codes from the API)
 *
 * [REQ:P0-001b] Independent Pane Session Lifecycle
 * [REQ:P0-006a] Terminal Launch Flow UI
 */

export interface PaneState {
  session: SessionInfo;
  supportsMessagesView: boolean;
  ephemeral?: boolean;
}

const scratchKey = (sessionId: string) => `web-console:scratch:${sessionId}`;

const DEEP_LINK_SESSION_PARAM = "session";

/**
 * Resolve a `?session=<id>` deep link against the operator's loaded sessions.
 * Returns the id only when it names a session they actually have, so a stale or
 * foreign id falls through to the normal default pane instead of a blank focus.
 * Session ids are bare UUIDs, matching the `/?session=<id>` links the hub and
 * agent-manager emit.
 */
export function resolveDeepLinkSession(search: string, sessionIds: readonly string[]): string {
  let requested = "";
  try {
    requested = new URLSearchParams(search).get(DEEP_LINK_SESSION_PARAM)?.trim() ?? "";
  } catch {
    return "";
  }
  return requested && sessionIds.includes(requested) ? requested : "";
}

/** Strip the consumed deep-link param from the address bar without a reload. */
function clearDeepLinkSessionParam(): void {
  try {
    const params = new URLSearchParams(window.location.search);
    if (!params.has(DEEP_LINK_SESSION_PARAM)) return;
    params.delete(DEEP_LINK_SESSION_PARAM);
    const query = params.toString();
    window.history.replaceState({}, "", `${window.location.pathname}${query ? `?${query}` : ""}${window.location.hash}`);
  } catch {
    // A history-API hiccup is harmless: the param just stays in the URL.
  }
}

// A pane with no saved name may use a session's explicit title. Older UI
// versions stored the selected target label in display_label, though, which
// turned every local session into "This machine" when layout data was late or
// unavailable. Target identity is shown by the target affordance; it is not a
// session title.
export function defaultPaneName(session: Pick<SessionInfo, "shell" | "display_label" | "target">): string {
  const label = session.display_label.trim();
  if (label && label !== session.target?.label && label !== "This machine" && label !== "Remote target") return label;
  // `"".split("/").pop()` is "", not undefined, so `??` alone would render an
  // empty pane name for a session with no shell recorded.
  return session.shell.split("/").pop() || "terminal";
}
function isScratchSession(sessionId: string): boolean {
  try { return sessionStorage.getItem(scratchKey(sessionId)) === "1"; } catch { return false; }
}

// Missing layout rows are common just after recovery. Only a recognized
// live harness provides evidence of message support on a new pane.
function supportsHarnessMessages(session: SessionInfo): boolean {
  return ["codex", "grok", "claude", "claude-code", "opencode"].includes(session.activity?.harness ?? "");
}

function supportsMessagesViewForCommand(command?: string): boolean {
  return agentTypeFromCommand(command) !== "none";
}

// agentTypeFromCommand classifies the launch command into the closed
// AgentType set persisted server-side. Used to populate the create-session
// payload so the recovery flow can later reattach the agent. Exported for unit
// coverage of the classification table.
export function agentTypeFromCommand(command?: string): AgentType {
  if (!command) return "none";
  const trimmed = command.trim().toLowerCase();
  const launcherMatch = trimmed.match(/vrooli-agent-launcher\s+--agent(?:=|\s+)(claude|claude-code|codex|opencode|grok)\b/);
  if (launcherMatch) {
    const runner = launcherMatch[1];
    if (runner === "claude" || runner === "claude-code") return "claude";
    if (runner === "codex") return "codex";
    if (runner === "opencode") return "opencode";
    if (runner === "grok") return "grok";
  }
  const governedLaunch = trimmed.match(/^vrooli\s+agent\s+launch\b(?:\s+--runner(?:=|\s+)(claude|claude-code|codex|opencode|grok))?/);
  if (governedLaunch) {
    const runner = governedLaunch[1];
    if (runner === "claude" || runner === "claude-code") return "claude";
    if (runner === "codex") return "codex";
    if (runner === "opencode") return "opencode";
    if (runner === "grok") return "grok";
    return "claude";
  }
  if (trimmed === "claude" || trimmed.startsWith("claude ")) return "claude";
  if (trimmed === "codex" || trimmed.startsWith("codex ")) return "codex";
  if (trimmed === "opencode" || trimmed.startsWith("opencode ")) return "opencode";
  if (trimmed === "grok" || trimmed.startsWith("grok ")) return "grok";
  return "none";
}

export function useSessionManager() {
  const [panes, setPanes] = useState<PaneState[]>([]);
  const [isCreating, setIsCreating] = useState(false);
  const [createError, setCreateError] = useState<ErrorInfo | null>(null);
  // A close the server refused. Kept separate from createError so a stale
  // launch failure and a live close failure can never overwrite each other.
  const [closeError, setCloseError] = useState<ErrorInfo | null>(null);
  const [archiveUndoFailure, setArchiveUndoFailure] = useState<{ sessionId: string; error: ErrorInfo } | null>(null);
  const [hasSessionBaseline, setHasSessionBaseline] = useState(false);
  const [hydrationError, setHydrationError] = useState<ErrorInfo | null>(null);
  const [isHydrated, setIsHydrated] = useState(false);
  const terminalRefs = useRef<Map<string, TerminalPaneHandle>>(new Map());
  const archivedUndoRef = useRef<Map<string, PaneState>>(new Map());

  // Mirror panes/isHydrated into refs so the SSE-driven merge callbacks below
  // can stay identity-stable (empty deps — see the wiring in Workspace) while
  // still reading the freshest state. Reading state through the callback
  // closure would go stale; a ref does not.
  const panesRef = useRef(panes);
  panesRef.current = panes;
  const isHydratedRef = useRef(isHydrated);
  isHydratedRef.current = isHydrated;
  // Apply lifecycle deltas after the startup snapshot. An end event also
  // invalidates any earlier snapshot entry for the same session.
  const pendingExternalRef = useRef(new Map<string, PaneState>());
  const endedDuringStartup = useRef(new Set<string>());

  // Hydrate workspace panes from existing sessions so reload reconnects to
  // durable sessions instead of showing the empty-state landing screen.
  useEffect(() => {
    let canceled = false;

    const hydratePanes = async () => {
      try {
        const [sessionsResult, layoutResult] = await Promise.allSettled([
          listSessions(),
          getWorkspaceLayout(),
        ]);

        const layout = layoutResult.status === "fulfilled" ? layoutResult.value : null;

        if (canceled) return;

        if (layoutResult.status === "rejected") {
          logActionFailure("workspace.layout.load", layoutResult.reason, {}, { retrySafeWhenUnclassified: true });
        }
        // A layout cannot establish which sessions still exist. Never use a
        // failed listing to clear roles, activities, panes or pending links.
        if (sessionsResult.status === "rejected") {
          setHydrationError(logActionFailure("sessions.list", sessionsResult.reason, {}, { retrySafeWhenUnclassified: true }));
          return;
        }

        const sessions = sessionsResult.value.filter(s => !endedDuringStartup.current.has(s.id));
        const liveSupport = new Map(panesRef.current.map(pane => [pane.session.id, pane.supportsMessagesView]));
        for (const [id, pane] of pendingExternalRef.current) {
          if (pane.supportsMessagesView) liveSupport.set(id, true);
        }
        const supportsMessages = (session: SessionInfo) =>
          liveSupport.get(session.id) === true || supportsHarnessMessages(session);

        // Deep link: an operator opening a `?session=<id>` link (e.g. a
        // notification tap) should land focused on THAT session rather than the
        // stored/default active pane. Only honored when the session is actually
        // in their list; the param is consumed (stripped) once applied so a
        // later reload or pane switch isn't yanked back to it.
        const deepLinkSession = resolveDeepLinkSession(
          window.location.search,
          sessions.map((s) => s.id),
        );
        // Activity arrives by push afterwards; the list seeds what is true now.
        useSessionActivityStore.getState().hydrate(sessions);

        if (sessions.length > 0) {
          // Build a lookup of supports_messages_view from the backend layout
          const layoutSmv = new Map<string, boolean>();
          if (layout) {
            for (const p of layout.panes) {
              layoutSmv.set(p.session_id, p.supports_messages_view);
            }
          }
          const restored = sessions.map(session => ({
            session,
            supportsMessagesView: layoutSmv.get(session.id) === true || supportsMessages(session),
            ephemeral: isScratchSession(session.id),
          }));
          setPanes(prev => {
            if (!prev.length) return restored;
            const known = new Set(prev.map(p => p.session.id));
            return [...prev, ...restored.filter(p => !known.has(p.session.id))];
          });
        }

        // Sync workspace store from backend layout
        const store = useWorkspaceStore.getState();
        if (layout) {
          // Map backend panes to PaneMetadata
          const sessionSet = new Map(sessions.map(s => [s.id, supportsMessages(s)]));
          const paneMetadata = layout.panes
            .filter((p) => sessionSet.has(p.session_id))
            .map((p) => ({
              sessionId: p.session_id,
              name: p.name,
              headerColor: p.header_color,
              themeId: p.theme_id,
              fontSize: p.font_size,
              groupId: p.group_id,
              supportsMessagesView: p.supports_messages_view || sessionSet.get(p.session_id) === true,
              manuallyUnread: p.manually_unread,
            }));

          // Sessions without pane metadata get defaults
          const knownPanes = new Set(layout.panes.map((p) => p.session_id));
          for (const session of sessions) {
            if (!knownPanes.has(session.id)) {
              const newPane = {
                sessionId: session.id,
                name: defaultPaneName(session),
                headerColor: store.defaultHeaderColor,
                themeId: store.defaultThemeId,
                fontSize: store.defaultFontSize,
                groupId: null,
                supportsMessagesView: supportsMessages(session),
                manuallyUnread: false,
              };
              paneMetadata.push(newPane);
              // Persist new pane to backend (fire-and-forget)
              updateWorkspacePane(session.id, {
                name: newPane.name,
                header_color: newPane.headerColor,
                theme_id: newPane.themeId,
                font_size: newPane.fontSize,
                sort_order: paneMetadata.length - 1,
                supports_messages_view: newPane.supportsMessagesView,
              }).catch((error: unknown) => {
                logActionFailure("workspace.layout.pane.initialize", error, { session_id: session.id });
              });
            }
          }

          // Update store. The order is normalized on the way in: the backend
          // sorts by (sort_order, created_at) and ties are routine, so the
          // list it returns can interleave a group's members with panes that
          // are not in the group. Normalizing here means the very first paint
          // after a reload already satisfies the block invariant.
          if (store.panes.length === 0) useWorkspaceStore.setState({
            panes: orderPanesByGroupBlocks(paneMetadata),
            activePane: deepLinkSession || (sessionSet.has(layout.active_pane) ? layout.active_pane : null) || paneMetadata[0]?.sessionId || null,
            groups: layout.groups.map((g) => ({
              id: g.id,
              name: g.name,
              color: g.color,
              isCollapsed: g.is_collapsed,
            })),
          });

          // Roles are workspace layout too, and they ride along in this same
          // response. Nothing else in the client populates them, so without
          // this a waiting role vanished on reload while still sitting in the
          // database — it looked like the feature was never persisted.
          //
          // Written OUTSIDE the pane guard above: that guard exists so a
          // second hydration cannot clobber live pane state, and roles have
          // no competing source. Anything created locally while this request
          // was in flight is merged in rather than dropped.
          const liveSessions = new Set(sessions.map((s) => s.id));
          const hydratedRoles = layout.roles.map((dto) => {
            const role = roleFromDTO(dto);
            // A role pointing at a session that no longer exists comes back
            // WAITING. Rendering a placeholder is honest; rendering a role
            // attached to a dead session id is not, and a handoff aimed at it
            // would go nowhere. Local-only: the server owns the stored value,
            // and correcting it on every hydrate would turn a transient empty
            // session list into a write storm.
            return role.sessionId && !liveSessions.has(role.sessionId)
              ? { ...role, sessionId: null }
              : role;
          });
          const hydratedIds = new Set(hydratedRoles.map((role) => role.id));
          const localOnly = useWorkspaceStore.getState().roles.filter((role) => !hydratedIds.has(role.id));
          useWorkspaceStore.getState().setRoles([...hydratedRoles, ...localOnly]);
        } else if (sessions.length > 0 && store.panes.length === 0) {
          // Fallback: no layout from backend, build from sessions.
          useWorkspaceStore.setState({
            panes: sessions.map((s) => ({
              sessionId: s.id,
              name: defaultPaneName(s),
              headerColor: store.defaultHeaderColor,
              themeId: store.defaultThemeId,
              fontSize: store.defaultFontSize,
              groupId: null,
              supportsMessagesView: supportsMessages(s),
              manuallyUnread: false,
            })),
            activePane: deepLinkSession || sessions[0]?.id || null,
          });
        }

        setHasSessionBaseline(true);

        // Consume the deep link so a reload / manual pane switch isn't pulled
        // back to it. Done once, only when we actually applied it.
        if (deepLinkSession && (layout || (sessions.length > 0 && store.panes.length === 0))) {
          clearDeepLinkSessionParam();
        }
      } catch (err) {
        // Unexpected synchronous failure inside the hydration pipeline
        // (decoder bug, type mismatch, etc.). The per-call rejection paths
        // above already cover network failures; reaching this catch means
        // something is structurally wrong, so surface it.
        if (!canceled) {
          setHydrationError(logActionFailure("sessions.hydrate", err, {}, { retrySafeWhenUnclassified: true }));
        }
      } finally {
        if (!canceled) setIsHydrated(true);
      }
    };

    void hydratePanes();
    return () => {
      canceled = true;
    };
  }, []);

  const clearError = useCallback(() => {
    setCreateError(null);
  }, []);

  const clearHydrationError = useCallback(() => {
    setHydrationError(null);
  }, []);

  const clearCloseError = useCallback(() => {
    setCloseError(null);
  }, []);

  // Guard against concurrent creation requests (e.g., rapid double-click).
  // The `isCreating` state flag drives the UI (button disable), while
  // `createInFlight` prevents the handler itself from executing twice.
  const createInFlight = useRef(false);

  // [REQ:P0-006a] Terminal Launch Flow UI
  const launchSession = useCallback(async (opts?: {
    command?: string;
    backend?: BackendID;
    policy?: { mode: PolicyMode; duration?: string };
	 target?: TerminalTarget;
	workingDir?: string;
	businessAccountId?: string;
	agentLaunch?: AgentLaunchIntent;
	 tmuxMouseMode?: boolean;
    ephemeral?: boolean;
    /** Reused only when retrying the same pending create operation. */
    idempotencyKey?: string;
  }) => {
    const command = opts?.command;
    // Replay guard: if a creation is already in-flight, skip silently.
    if (createInFlight.current) return null;
    createInFlight.current = true;
    setIsCreating(true);
    setCreateError(null);
    try {
		const session = await createSession({
			cols: DEFAULT_COLS,
        rows: DEFAULT_ROWS,
        backend: opts?.backend,
        policy: opts?.policy,
        launch_command: command,
        // Execute the launch command server-side (paste into the fresh PTY) so
        // it runs exactly once. The client no longer types it after connect.
        execute_launch_command: Boolean(command),
        agent_type: agentTypeFromCommand(command),
			target_id: opts?.target && opts.target.kind !== "local" ? opts.target.id : undefined,
			working_dir: opts?.workingDir,
			business_account_id: opts?.businessAccountId,
			agent_launch: opts?.agentLaunch,
			tmux_mouse_mode: opts?.tmuxMouseMode ?? useWorkspaceStore.getState().tmuxMouseMode,
			owner: opts?.target && opts.target.kind !== "local" ? `target:${opts.target.id}` : undefined,
			idempotency_key: opts?.idempotencyKey ?? newSessionIdempotencyKey(),
		});
      if (opts?.ephemeral) {
        try { sessionStorage.setItem(scratchKey(session.id), "1"); } catch { /* storage is optional */ }
      }
      setPanes(prev => {
        // The server can publish session.created before the create RPC returns.
        const pane = { session, supportsMessagesView: supportsMessagesViewForCommand(command), ephemeral: opts?.ephemeral };
        const index = prev.findIndex(item => item.session.id === session.id);
        if (index < 0) return [...prev, pane];
        const next = prev.slice();
        next[index] = { ...pane, supportsMessagesView: pane.supportsMessagesView || Boolean(prev[index]?.supportsMessagesView) };
        return next;
      });
      return session;
    } catch (err) {
      setCreateError(logActionFailure("sessions.create", err));
      return null;
    } finally {
      createInFlight.current = false;
      setIsCreating(false);
    }
  }, []);

  const releasePaneLocally = useCallback((sessionId: string) => {
    setPanes((prev) => prev.filter((p) => p.session.id !== sessionId));
    terminalRefs.current.delete(sessionId);
    // Session-end is a genuine stop intent: tear down any TTS provider held for
    // this session in the playback registry, even if it was handed off (still
    // speaking) when its pane last unmounted, so ending a session stops its
    // audio rather than leaving an orphaned tail playing.
    ttsPlaybackRegistry.stop(sessionId);
  }, []);

  // A refused close used to be swallowed here: the caller saw only "failed",
  // and its caller returned without a word, so pressing Close did nothing
  // visible and left the operator with no way to tell a refusal from a
  // no-op. The reason the server gave is kept so the surface can say it.
  const removePane = useCallback(async (sessionId: string): Promise<"undoable" | "removed" | "failed"> => {
    const pane = panesRef.current.find((candidate) => candidate.session.id === sessionId);
    if (!pane) return "failed";
    try {
      await archiveSession(sessionId);
      setCloseError(null);
      releasePaneLocally(sessionId);
      archivedUndoRef.current.set(sessionId, pane);
      return "undoable";
    } catch (err) {
      // Archive uses the stable archive:<session> operation key, so a lost
      // response is safe to retry even when the transport could not classify
      // the failure. Other action callers keep the conservative default.
      setCloseError(logActionFailure("sessions.archive", err, { session_id: sessionId }, { retrySafeWhenUnclassified: true }));
      return "failed";
    }
  }, [releasePaneLocally]);

  const undoArchive = useCallback(async (sessionId: string): Promise<boolean> => {
    const pane = archivedUndoRef.current.get(sessionId);
    if (!pane) return false;
    try {
      await unarchiveSession(sessionId);
      setPanes((prev) => prev.some((candidate) => candidate.session.id === sessionId) ? prev : [...prev, pane]);
      archivedUndoRef.current.delete(sessionId);
      setArchiveUndoFailure((current) => current?.sessionId === sessionId ? null : current);
      return true;
    } catch (cause) {
      // Unarchive uses the stable unarchive:<session> operation key, so a lost
      // response remains safe to retry even when the transport is unclassified.
      setArchiveUndoFailure({
        sessionId,
        error: logActionFailure("sessions.unarchive", cause, { session_id: sessionId }, { retrySafeWhenUnclassified: true }),
      });
      return false;
    }
  }, []);

  const discardUndoArchive = useCallback((sessionId: string) => {
    archivedUndoRef.current.delete(sessionId);
    setArchiveUndoFailure((current) => current?.sessionId === sessionId ? null : current);
  }, []);

  const deletePanePermanently = useCallback(async (sessionId: string): Promise<ErrorInfo | null> => {
    try {
      await deleteSession(sessionId);
      discardUndoArchive(sessionId);
      releasePaneLocally(sessionId);
      return null;
    } catch (error) {
      return logActionFailure("sessions.delete", error, { session_id: sessionId });
    }
  }, [discardUndoArchive, releasePaneLocally]);

  const handleExit = useCallback((sessionId: string) => {
    console.log(`Session ${sessionId} exited`);
  }, []);

  // applyExternalMerge appends an externally created session as a pane. It is
  // idempotent by session id: a session already tracked — because THIS client
  // created it (launchSession appended it optimistically) or an earlier event
  // already merged it — is a no-op. That id-dedup is what keeps a UI-originated
  // create from being double-added when its own session.created echo arrives.
  // Appending (never replacing the array) leaves every other pane's live state
  // untouched, so a merge can't reset an active tab, unread badge, or scroll.
  const applyExternalMerge = useCallback((session: SessionInfo, supportsMessagesView: boolean) => {
    setPanes((prev) => {
      if (prev.some((p) => p.session.id === session.id)) return prev;
      return [...prev, { session, supportsMessagesView }];
    });
  }, []);

  // mergeExternalSession is the SSE entry point for an externally created
  // session (any origin). Before hydration completes it buffers, so it never
  // races the initial listSessions() baseline (see pendingExternalRef).
  const mergeExternalSession = useCallback(
    (session: SessionInfo, supportsMessagesView = false) => {
      if (!isHydratedRef.current) {
        endedDuringStartup.current.delete(session.id);
        pendingExternalRef.current.set(session.id, { session, supportsMessagesView });
        return;
      }
      applyExternalMerge(session, supportsMessagesView);
    },
    [applyExternalMerge],
  );

  // Flush buffered pre-hydration external creates once hydration lands. The
  // authoritative list is already in place, so applyExternalMerge's id-dedup
  // silently drops any that hydration already covered.
  useEffect(() => {
    if (!isHydrated) return;
    const pending = pendingExternalRef.current;
    endedDuringStartup.current.clear();
    for (const item of pending.values()) applyExternalMerge(item.session, item.supportsMessagesView);
    pending.clear();
  }, [isHydrated, applyExternalMerge]);

  // endExternalSession drops a session that was deleted/terminated elsewhere.
  // Delete and terminate are handled identically. The focused pane is spared:
  // yanking the terminal the user is actively looking at would destroy their
  // view mid-read, so we leave it in place (its terminal WebSocket has already
  // closed, showing a disconnected state) and let the user close it explicitly
  // — closing skips the confirm dialog because the now-gone session 404s. Every
  // other pane is removed and its local resources released. No deleteSession
  // call: the session is already gone server-side.
  const endExternalSession = useCallback((sessionId: string) => {
    if (!isHydratedRef.current) {
      pendingExternalRef.current.delete(sessionId);
      endedDuringStartup.current.add(sessionId);
    }
    if (useWorkspaceStore.getState().activePane === sessionId) return;
    setPanes(prev => prev.some(p => p.session.id === sessionId) ? prev.filter(p => p.session.id !== sessionId) : prev);
    terminalRefs.current.delete(sessionId);
    ttsPlaybackRegistry.stop(sessionId);
  }, []);

  const submitToActiveTerminal = useCallback(
    (data: string, intent: Exclude<InputIntent, "control">, targetId?: string): GateResult => {
      const target = targetId ?? panes[panes.length - 1]?.session.id;
      if (target) {
        const handle = terminalRefs.current.get(target);
        if (handle) {
          return handle.input.submit(data, intent);
        }
      }
      return { status: "rejected", reason: "disposed" };
    },
    [panes],
  );

  const subscribeActiveInputSettled = useCallback(
    (targetId: string | undefined, cb: InputSettledListener): () => void => {
      const target = targetId ?? panes[panes.length - 1]?.session.id;
      if (!target) return () => {};
      const handle = terminalRefs.current.get(target);
      if (!handle) return () => {};
      return handle.input.subscribeSettled(cb);
    },
    [panes],
  );

  const awaitActiveInputOffset = useCallback(
    (targetId: string | undefined, offset: number, cb: InputSettlementCallback): () => void => {
      const target = targetId ?? panes[panes.length - 1]?.session.id;
      if (!target) return () => {};
      const handle = terminalRefs.current.get(target);
      return handle?.input.awaitOffset(offset, cb) ?? (() => {});
    },
    [panes],
  );

  const subscribeActivePendingInput = useCallback(
    (targetId: string | undefined, cb: () => void): () => void => {
      const target = targetId ?? panes[panes.length - 1]?.session.id;
      if (!target) return () => {};
      const handle = terminalRefs.current.get(target);
      if (!handle) return () => {};
      return handle.pendingInput.subscribe(cb);
    },
    [panes],
  );

  const getActivePendingInputSnapshot = useCallback(
    (targetId?: string): readonly { data: string; addedAt: number; intent: "typing" | "bulk_text" | "named_key"; held?: boolean }[] => {
      const target = targetId ?? panes[panes.length - 1]?.session.id;
      if (!target) return [];
      const handle = terminalRefs.current.get(target);
      return handle?.pendingInput.snapshot() ?? [];
    },
    [panes],
  );

  const discardActivePendingInput = useCallback((index: number, targetId?: string): void => {
    const target = targetId ?? panes[panes.length - 1]?.session.id;
    if (target) terminalRefs.current.get(target)?.pendingInput.discard(index);
  }, [panes]);

  const discardAllActivePendingInput = useCallback((targetId?: string): void => {
    const target = targetId ?? panes[panes.length - 1]?.session.id;
    if (target) terminalRefs.current.get(target)?.pendingInput.discardAll();
  }, [panes]);

  const flushActivePendingInputNow = useCallback((targetId?: string): void => {
    const target = targetId ?? panes[panes.length - 1]?.session.id;
    if (target) terminalRefs.current.get(target)?.pendingInput.flushNow();
  }, [panes]);

  const copySelectionOnPane = useCallback(async (sessionId?: string): Promise<boolean> => {
    const target = sessionId ?? panes[panes.length - 1]?.session.id;
    return target ? (await terminalRefs.current.get(target)?.selection.copy()) ?? false : false;
  }, [panes]);

  const pasteFromClipboardOnPane = useCallback(async (sessionId?: string): Promise<boolean> => {
    const target = sessionId ?? panes[panes.length - 1]?.session.id;
    return target ? (await terminalRefs.current.get(target)?.selection.paste()) ?? false : false;
  }, [panes]);

  const scrollTerminalOnPane = useCallback((lines: number, sessionId?: string): void => {
    const target = sessionId ?? panes[panes.length - 1]?.session.id;
    if (target) terminalRefs.current.get(target)?.control.scroll(lines);
  }, [panes]);

  const focusActiveTerminal = useCallback(
    (targetId?: string) => {
      const target = targetId ?? panes[panes.length - 1]?.session.id;
      if (target) {
        terminalRefs.current.get(target)?.control.focus();
      }
    },
    [panes],
  );

  const registerTerminalRef = useCallback(
    (sessionId: string, handle: TerminalPaneHandle | null) => {
      if (handle) {
        terminalRefs.current.set(sessionId, handle);
      } else {
        terminalRefs.current.delete(sessionId);
      }
    },
    [],
  );

  const stopActiveTts = useCallback(
    (targetId?: string) => {
      const target = targetId ?? panes[panes.length - 1]?.session.id;
      if (target) {
        terminalRefs.current.get(target)?.playback.stop();
      }
    },
    [panes],
  );

  const speakTextOnPane = useCallback(
    (sessionId: string, text: string, paragraphs?: string[], opts?: { eventId?: string; version?: "active" | "original"; initiatedBy?: "auto" | "manual" }) => {
      return terminalRefs.current.get(sessionId)?.playback.speak(text, paragraphs, opts) ?? Promise.resolve(undefined);
    },
    [],
  );

  const pauseTtsOnPane = useCallback(
    (sessionId: string) => {
      terminalRefs.current.get(sessionId)?.playback.pause();
    },
    [],
  );

  const resumeTtsOnPane = useCallback(
    (sessionId: string) => {
      terminalRefs.current.get(sessionId)?.playback.resume();
    },
    [],
  );

  const seekTtsOnPane = useCallback(
    (sessionId: string, seconds: number) => {
      terminalRefs.current.get(sessionId)?.playback.seek(seconds);
    },
    [],
  );

  const setTtsPlaybackRateOnPane = useCallback(
    (sessionId: string, rate: number) => {
      terminalRefs.current.get(sessionId)?.playback.setPlaybackRate(rate);
    },
    [],
  );

  const setTtsVolumeOnPane = useCallback(
    (sessionId: string, level: number) => {
      terminalRefs.current.get(sessionId)?.playback.setVolume(level);
    },
    [],
  );

  const setTtsMutedOnPane = useCallback(
    (sessionId: string, next: boolean) => {
      terminalRefs.current.get(sessionId)?.playback.setMuted(next);
    },
    [],
  );

  return {
    panes,
    isHydrated,
    hasSessionBaseline,
    isCreating,
    createError,
    hydrationError,
    closeError,
    archiveUndoFailure,
    clearError,
    clearHydrationError,
    clearCloseError,
    launchSession,
    removePane,
    undoArchive,
    discardUndoArchive,
    deletePanePermanently,
    mergeExternalSession,
    endExternalSession,
    handleExit,
    submitToActiveTerminal,
    subscribeActiveInputSettled,
    awaitActiveInputOffset,
    subscribeActivePendingInput,
    getActivePendingInputSnapshot,
    discardActivePendingInput,
    discardAllActivePendingInput,
    flushActivePendingInputNow,
    copySelectionOnPane,
    pasteFromClipboardOnPane,
    scrollTerminalOnPane,
    focusActiveTerminal,
    registerTerminalRef,
    stopActiveTts,
    speakTextOnPane,
    pauseTtsOnPane,
    resumeTtsOnPane,
    seekTtsOnPane,
    setTtsPlaybackRateOnPane,
    setTtsVolumeOnPane,
    setTtsMutedOnPane,
  };
}
