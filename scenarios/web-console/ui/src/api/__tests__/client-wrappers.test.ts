import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import * as ai from "../ai";
import * as auth from "../../lib/auth";
import { API_BASE } from "../client";
import * as capabilities from "../capabilities";
import * as conversation from "../conversation";
import * as filePreview from "../filePreview";
import * as sessions from "../sessions";
import * as settings from "../settings";
import * as targets from "../targets";
import * as workspace from "../workspace";
import { ArchiveRestoreState, SessionOrigin } from "@vrooli/proto-types/web-console/v1/sessions/sessions_pb";
import { CatalogState } from "@vrooli/proto-types/web-console/v1/targets/targets_pb";
import { EntryType, PreviewKind } from "@vrooli/proto-types/web-console/v1/file_preview/file_preview_pb";

describe("Connect client wrappers", () => {
  beforeEach(() => vi.restoreAllMocks());
  afterEach(() => vi.unstubAllGlobals());

  it("requests only counts for badges and supports older recovery servers", async () => {
    const { signal } = new AbortController();
    const archive = vi.spyOn(sessions.sessionsClient, "listArchived").mockResolvedValue({ total: 153, sessions: [] } as never);
    const interrupted = vi.spyOn(sessions.sessionsClient, "listRecoverable")
      .mockResolvedValueOnce({ total: 28, sessions: [] } as never)
      .mockResolvedValueOnce({ total: 0, sessions: [{ id: "legacy" }] } as never);
    expect(await sessions.countArchivedSessions(signal)).toBe(153);
    expect(await sessions.countRecoverableSessions(signal)).toBe(28);
    expect(archive).toHaveBeenCalledWith({ countOnly: true }, { signal });
    expect(interrupted).toHaveBeenCalledWith({ countOnly: true }, { signal });
    expect(await sessions.countRecoverableSessions()).toBe(1);
  });

  it("keeps anonymous command generation available without secure-context APIs", async () => {
    vi.stubGlobal("crypto", { getRandomValues: crypto.getRandomValues.bind(crypto) });
    vi.spyOn(auth, "getAccessToken").mockResolvedValue(null);
    const send = vi.fn(async (_url: RequestInfo | URL, _init?: RequestInit) =>
      Response.json({ command: "ls", provider: "local" }));
    vi.stubGlobal("fetch", send);
    await expect(ai.generateAICommand("list")).resolves.toMatchObject({ provider: "local" });
    const headers = new Headers(send.mock.calls[0]![1]?.headers);
    expect(headers.get("X-Idempotency-Key")).toHaveLength(36);
    expect(headers.has("X-Vrooli-AI-Source")).toBe(false);
  });

  it("explains unavailable retry protection before sending scoped requests", async () => {
    vi.stubGlobal("crypto", { getRandomValues: crypto.getRandomValues.bind(crypto) });
    vi.spyOn(auth, "getAccessToken").mockResolvedValue("synthetic");
    const send = vi.fn();
    vi.stubGlobal("fetch", send);
    const suggest = vi.spyOn(ai.aiClient, "suggest");
    await expect(ai.generateAICommand("list")).rejects.toThrow(/HTTPS or localhost/);
    await expect(ai.generateAISuggestions("list")).rejects.toThrow(/HTTPS or localhost/);
    expect(send).not.toHaveBeenCalled();
    expect(suggest).not.toHaveBeenCalled();
  });

  it("maps AI generation, suggestions, config and health", async () => {
    vi.spyOn(auth, "getAccessToken").mockResolvedValue(null);
    const endpoint = new URL("/api/v1/ai/generate", API_BASE).href;
    const fetch = vi.fn(async (url: RequestInfo | URL) => String(url) === endpoint
      ? Response.json({ command: "ls", provider: "local" })
      : new Response(null, { status: 401 }));
    vi.stubGlobal("fetch", fetch);
    vi.spyOn(ai.aiClient, "suggest").mockResolvedValue({ commands: ["pwd"], provider: "local" } as never);
    vi.spyOn(ai.aiClient, "getConfig").mockResolvedValue({ providers: [{ name: "local", enabled: true, priority: 1, timeoutSec: 5, maxRetries: 2 }], health: [{ name: "local", available: true, lastCheck: "", lastLatency: "", errorCount: 1n, successCount: 2n, errorRate: .1 }] } as never);
    vi.spyOn(ai.aiClient, "updateConfig").mockResolvedValue({ providers: [{ name: "local", enabled: false, priority: 2, timeoutSec: 8, maxRetries: 1 }], health: [] } as never);
    vi.spyOn(ai.aiClient, "getHealth").mockResolvedValue({ health: [{ name: "local", available: false, lastCheck: "now", lastLatency: "1ms", errorCount: 2n, successCount: 0n, errorRate: 1 }] } as never);
    await expect(ai.generateAICommand("list", undefined)).resolves.toEqual({ command: "ls", provider: "local" });
    expect(fetch).toHaveBeenCalledWith(endpoint, expect.objectContaining({ method: "POST" }));
    await expect(ai.generateAISuggestions("where", "ctx")).resolves.toEqual({ commands: ["pwd"], provider: "local" });
    await expect(ai.getAIConfig()).resolves.toMatchObject({ providers: [{ timeout_sec: 5, max_retries: 2 }], health: [{ error_count: 1, last_check: undefined }] });
    await ai.updateAIConfig({ name: "local", enabled: false, priority: 2, timeout_sec: 8, max_retries: 1 });
    await expect(ai.getAIHealth()).resolves.toEqual([{ name: "local", available: false, last_check: "now", last_latency: "1ms", error_count: 2, success_count: 0, error_rate: 1 }]);
  });

  it("maps settings and conversation wrappers, including bigint cursors", async () => {
    vi.spyOn(settings.settingsClient, "getSessionDefaults").mockResolvedValue({ defaults: { defaultBackend: "standard", defaultPolicy: { mode: "preset", duration: "1h" } } } as never);
    vi.spyOn(settings.settingsClient, "updateSessionDefaults").mockResolvedValue({ defaults: undefined } as never);
    await expect(settings.getSessionDefaults()).resolves.toEqual({ default_backend: "standard", default_policy: { mode: "preset", duration: "1h" } });
    await expect(settings.updateSessionDefaults({ default_backend: "tmux", default_policy: { mode: "never" } })).resolves.toEqual({ default_backend: "", default_policy: { mode: "never", duration: "" } });

    const event = { id: "e1", sessionId: "s1", source: "agent", role: "assistant", text: "hi", speechParagraphs: ["hi"], originalSpeechParagraphs: [], summarized: false, createdAt: "ingested", occurredAt: "source-time", sequence: 2n, deliveryState: "complete", ttsState: "none", consumptionState: "new" };
    vi.spyOn(conversation.conversationClient, "get").mockResolvedValue({ sessionId: "s1", events: [event], cursor: { lastSeenSequence: 1n, lastListenedSequence: 0n }, hasMore: true, oldestSequence: 1n, newestSequence: 2n, totalCount: 2n } as never);
    vi.spyOn(conversation.conversationClient, "updateCursor").mockResolvedValue({ cursor: { lastSeenSequence: 2n, lastListenedSequence: 1n } } as never);
    const search = vi.spyOn(conversation.conversationClient, "search").mockResolvedValue({ matches: [{ eventId: "e1", sequence: 2n, excerpt: "hi", ranges: [{ start: 0, end: 2 }], role: "user", createdAt: "now" }], truncated: false, totalMatches: 1n, error: "", hasMore: false, nextAfterSequence: 0n } as never);
    vi.spyOn(conversation.conversationClient, "searchArchived").mockResolvedValue({ matches: [], truncated: false, totalMatches: 0n, distinctSessions: 0n } as never);
    vi.spyOn(conversation.conversationClient, "getRange").mockResolvedValue({ sessionId: "s1", events: [], cursor: undefined } as never);
    vi.spyOn(conversation.conversationClient, "resolveEvents").mockResolvedValue({ events: [event], missingEventIds: ["gone"] } as never);
    vi.spyOn(conversation.conversationClient, "summarizeEvent").mockResolvedValue({ summarized: true, speechParagraphs: ["short"], error: "" } as never);
    await expect(conversation.getConversationSession("s1", { sinceSequence: 1, beforeSequence: 3 })).resolves.toMatchObject({ events: [{ sequence: 2, originalSpeechParagraphs: undefined, createdAt: "ingested", occurredAt: "source-time" }], cursor: { lastSeenSequence: 1 } });
    await expect(conversation.updateConversationCursor("s1", { lastSeenSequence: 2 })).resolves.toEqual({ lastSeenSequence: 2, lastListenedSequence: 1 });
    await expect(conversation.searchConversation("s1", "hi")).resolves.toEqual({ matches: [{ eventId: "e1", sequence: 2, excerpt: "hi", ranges: [{ start: 0, end: 2 }], role: "user", createdAt: "now" }], truncated: false, totalMatches: 1, hasMore: false, nextAfterSequence: 0 });
    search.mockResolvedValueOnce({ matches: [], truncated: true, totalMatches: 0n, error: "", hasMore: true, nextAfterSequence: 10n } as never);
    await expect(conversation.searchConversation("s1", "hi", { afterSequence: 5 })).resolves.toMatchObject({ hasMore: true, nextAfterSequence: 10 });
    expect(search).toHaveBeenLastCalledWith(expect.objectContaining({ afterSequence: 5n }));
    await expect(conversation.resolveConversationEvents("s1", ["e1", "gone"])).resolves.toMatchObject({ events: [{ id: "e1", sequence: 2 }], missingEventIds: ["gone"] });
    await expect(conversation.searchArchivedConversations("x")).resolves.toMatchObject({ totalMatches: 0 });
    await expect(conversation.getConversationRange("s1", 1, 2)).resolves.toMatchObject({ sessionId: "s1", cursor: { lastSeenSequence: 0 } });
    await expect(conversation.summarizeEvent("s1", "e1")).resolves.toEqual({ summarized: true, speechParagraphs: ["short"], error: undefined });
  });

  it("walks conversation pages by returned cursors across sequence gaps", async () => {
    const event = (id: string, sequence: bigint) => ({ id, sessionId: "s1", source: "agent", role: "assistant", text: id, speechParagraphs: [], originalSpeechParagraphs: [], summarized: false, createdAt: "now", sequence, deliveryState: "", ttsState: "", consumptionState: "" });
    const get = vi.spyOn(conversation.conversationClient, "get").mockResolvedValueOnce({
      sessionId: "s1", events: [event("e8", 8n), event("e10", 10n)], cursor: undefined, hasMore: true, oldestSequence: 8n,
    } as never).mockResolvedValueOnce({
      sessionId: "s1", events: [event("e2", 2n), event("e5", 5n)], cursor: undefined, hasMore: false, oldestSequence: 2n,
    } as never);
    await expect(conversation.getAllConversationEvents("s1")).resolves.toMatchObject([
      { id: "e2", sequence: 2 }, { id: "e5", sequence: 5 }, { id: "e8", sequence: 8 }, { id: "e10", sequence: 10 },
    ]);
    expect(get).toHaveBeenNthCalledWith(2, expect.objectContaining({ beforeSequence: 8n }), { timeoutMs: 30_000 });
  });

  it("reads ranges larger than the API event cap as ordered bounded calls", async () => {
    const event = (id: string, sequence: bigint) => ({ id, sessionId: "s1", source: "agent", role: "assistant", text: id, speechParagraphs: [], originalSpeechParagraphs: [], summarized: false, createdAt: "now", sequence, deliveryState: "", ttsState: "", consumptionState: "" });
    const getRange = vi.spyOn(conversation.conversationClient, "getRange")
      .mockResolvedValueOnce({ sessionId: "s1", events: [event("first", 1n)], cursor: undefined } as never)
      .mockResolvedValueOnce({ sessionId: "s1", events: [event("last", 5002n)], cursor: undefined } as never);

    await expect(conversation.getConversationRange("s1", 1, 5002)).resolves.toMatchObject({
      sessionId: "s1",
      events: [{ id: "first", sequence: 1 }, { id: "last", sequence: 5002 }],
    });
    expect(getRange).toHaveBeenNthCalledWith(1, { sessionId: "s1", fromSequence: 1n, toSequence: 5000n }, { timeoutMs: 30_000 });
    expect(getRange).toHaveBeenNthCalledWith(2, { sessionId: "s1", fromSequence: 5001n, toSequence: 5002n }, { timeoutMs: 30_000 });
  });

  it("maps workspace requests and responses", async () => {
    vi.spyOn(workspace.workspaceClient, "getLayout").mockResolvedValue({ activePane: "s1", panes: [{ sessionId: "s1", name: "main", headerColor: "red", themeId: "dark", fontSize: 14, sortOrder: 1, groupId: "", supportsMessagesView: true, manuallyUnread: false }], groups: [{ id: "g1", name: "G", color: "blue", sortOrder: 0, isCollapsed: false }], roles: [{ id: "r1", groupId: "g1", label: "Implementer", command: "codex --yolo", workingDir: "", incomingPrompt: "Do {{payload}}", backend: "", targetId: "", sessionId: "", sortOrder: 0 }] } as never);
    vi.spyOn(workspace.workspaceClient, "saveLayout").mockResolvedValue({} as never);
    vi.spyOn(workspace.workspaceClient, "updatePane").mockResolvedValue({ pane: { sessionId: "s1", name: "new", headerColor: "red", themeId: "dark", fontSize: 16, sortOrder: 2, groupId: "g1", supportsMessagesView: true, manuallyUnread: true } } as never);
    vi.spyOn(workspace.workspaceClient, "deletePane").mockResolvedValue({} as never);
    vi.spyOn(workspace.workspaceClient, "createGroup").mockResolvedValue({ group: { id: "g1", name: "G", color: "blue", sortOrder: 0, isCollapsed: false } } as never);
    vi.spyOn(workspace.workspaceClient, "updateGroup").mockResolvedValue({ group: { id: "g1", name: "G2", color: "green", sortOrder: 1, isCollapsed: true } } as never);
    vi.spyOn(workspace.workspaceClient, "deleteGroup").mockResolvedValue({} as never);
    // Roles ride along in the same response, and a waiting role's empty wire
    // session id decodes to null so no caller can mistake "" for a session.
    await expect(workspace.getWorkspaceLayout()).resolves.toMatchObject({
      active_pane: "s1",
      panes: [{ group_id: null }],
      groups: [{ id: "g1" }],
      roles: [{ id: "r1", group_id: "g1", session_id: null }],
    });
    await workspace.saveWorkspaceLayout({ active_pane: null, pane_order: ["s1"] });
    await expect(workspace.updateWorkspacePane("s1", { name: "new", group_id: null, manually_unread: true })).resolves.toMatchObject({ name: "new", group_id: "g1" });
    await workspace.deleteWorkspacePane("s1");
    await expect(workspace.createTabGroup({ name: "G", color: "blue" })).resolves.toMatchObject({ id: "g1" });
    await expect(workspace.updateTabGroup("g1", { name: "G2", is_collapsed: true })).resolves.toMatchObject({ name: "G2", is_collapsed: true });
    await workspace.deleteTabGroup("g1");
  });

  it("caches capability liveness and decodes actions", async () => {
    capabilities._resetCapabilitiesCache();
    const response = { capabilities: [{ id: "audio", name: "Audio", description: "", dependencyKind: "scenario", dependencySlug: "audio-tools", features: ["stt"], status: "available", message: "ok", checkedAt: "now", reasonCode: "", actionKind: "", actionLabel: "", operatorCommand: "" }], timestamp: "now", sessionBackends: [{ id: "standard", displayName: "Standard", description: "", survivesRestart: false, available: true, reason: "" }], defaultBackend: "standard" };
    vi.spyOn(capabilities.capabilitiesClient, "get").mockResolvedValue(response as never);
    const live = vi.spyOn(capabilities.capabilitiesClient, "liveness").mockResolvedValue(response as never);
    await expect(capabilities.fetchCapabilities()).resolves.toMatchObject({ capabilities: [{ id: "audio" }] });
    await expect(capabilities.fetchCapabilitiesLivenessCached()).resolves.toMatchObject({ timestamp: "now" });
    expect(live).toHaveBeenCalledTimes(1);
    expect(capabilities.getCapabilitiesLivenessSnapshot()).toBeNull();
    await expect(capabilities.refreshCapabilitiesLiveness()).resolves.toMatchObject({ timestamp: "now" });
    expect(capabilities.getCapabilitiesLivenessSnapshot()).toMatchObject({ timestamp: "now" });
    vi.spyOn(capabilities.capabilitiesClient, "runAction").mockResolvedValue({ success: true, status: "ok", message: "done", capabilityId: "audio", actionKind: "start", capabilities: response.capabilities, timestamp: "now" } as never);
    await expect(capabilities.runCapabilityAction("audio", "start")).resolves.toMatchObject({ success: true, capabilityId: "audio" });
  });

  it("decodes session origins and builds websocket URLs", () => {
    expect(sessions.originName(SessionOrigin.UI)).toBe("ui");
    expect(sessions.originName(SessionOrigin.PROGRAMMATIC)).toBe("programmatic");
    expect(sessions.originName(SessionOrigin.REMOTE)).toBe("remote");
    expect(sessions.originName(undefined)).toBe("unspecified");
    expect(sessions.coerceOriginName("ui")).toBe("ui");
    expect(sessions.coerceOriginName("programmatic")).toBe("programmatic");
    expect(sessions.coerceOriginName("remote")).toBe("remote");
    expect(sessions.coerceOriginName("other")).toBe("unspecified");
    expect(sessions.decodeSession(undefined)).toMatchObject({ backend: "standard", origin: "unspecified", policy: { mode: "never" } });
    expect(sessions.decodeSession({ id: "full", shell: "sh", createdAt: "now", cols: 80, rows: 24, backend: "persistent", survivesRestart: true, policy: { mode: "custom", duration: "1h" }, recovered: true, origin: SessionOrigin.UI, owner: "o", displayLabel: "label", trackingDegraded: true, target: { id: "t", kind: "ssh", label: "remote", os: "linux", arch: "amd64", nodeId: "n", revision: "r", status: "online", online: true, dispatchable: true, readiness: [], failureRung: "", state: 0, recoveryAction: "", survivesRestart: true } } as never)).toMatchObject({ origin: "ui", recovered: true, tracking_degraded: true, target: { id: "t" } });
    expect(sessions.buildSessionWsUrl("s1", { id: "d", label: "phone" })).toContain("deviceId=d");
    expect(sessions.buildSessionWsUrl("s1")).toContain("/sessions/s1/ws");
  });

  it("covers session request defaults, empty optional projections, and URL protocol branches", async () => {
    const create = vi.spyOn(sessions.sessionsClient, "create").mockResolvedValue({ session: { id: "s", shell: "", cols: 0, rows: 0, createdAt: "", backend: "", survivesRestart: false, policy: undefined } } as never);
    await sessions.createSession();
    expect(create.mock.calls[0]?.[0]).toMatchObject({ shell: "", cols: 0, rows: 0, backend: "", executeLaunchCommand: false, origin: SessionOrigin.UI });
    await sessions.createSession({ agent_type: "opencode", business_account_id: "acct-selected" });
    expect(create.mock.calls[1]?.[0]).toMatchObject({ agentType: "opencode", businessAccountId: "acct-selected" });
    vi.spyOn(sessions.sessionsClient, "getArchiveRetention").mockResolvedValue({ policy: undefined, stats: undefined } as never);
    await expect(sessions.getArchiveRetention()).resolves.toEqual({ policy: { message_less_age_days: 0, agent_home_age_days: 0, max_bytes: 0 }, stats: { entry_count: 0, message_count: 0, transcript_bytes: 0, agent_home_bytes: 0, total_bytes: 0 } });
    vi.spyOn(sessions.sessionsClient, "recover").mockResolvedValue({ oldSessionId: "", newSessionId: "", agentType: "", commandSent: "", codexHomeCopied: false } as never);
    await expect(sessions.recoverSession("s")).resolves.toEqual({ old_session_id: "", new_session_id: "", agent_type: undefined, command_sent: undefined, codex_home_copied: false });
    vi.spyOn(sessions.sessionsClient, "reopen").mockResolvedValue({ oldSessionId: "", newSessionId: "", agentType: "", commandSent: "", codexHomeCopied: false } as never);
    await expect(sessions.reopenSession("s", "k")).resolves.toMatchObject({ agent_type: undefined, command_sent: undefined });
    vi.spyOn(sessions.sessionsClient, "getPolicy").mockResolvedValue({ policy: undefined } as never);
    await expect(sessions.getSessionPolicy("s")).resolves.toEqual({ session_id: "", policy: { mode: "never" } });
    expect(sessions.buildSessionWsUrl("s", undefined)).toContain("/sessions/s/ws");
  });

  it("covers session lifecycle wrappers and recovery projections", async () => {
    const session = { id: "s1", shell: "/bin/sh", createdAt: "now", cols: 80, rows: 24, backend: "persistent", survivesRestart: true, policy: { mode: "preset", duration: "1h" }, recovered: true, owner: "owner", displayLabel: "label" };
    vi.spyOn(sessions.sessionsClient, "create").mockResolvedValue({ session } as never);
    vi.spyOn(sessions.sessionsClient, "list").mockResolvedValue({ sessions: [session], recovery: { inProgress: true, total: 2, recovered: 1, awaitingRecovery: 1, adopted: 0 } } as never);
    vi.spyOn(sessions.sessionsClient, "get").mockResolvedValue({ session } as never);
    vi.spyOn(sessions.sessionsClient, "delete").mockResolvedValue({} as never);
    vi.spyOn(sessions.sessionsClient, "archive").mockResolvedValue({} as never);
    vi.spyOn(sessions.sessionsClient, "unarchive").mockResolvedValue({} as never);
    vi.spyOn(sessions.sessionsClient, "listArchived").mockResolvedValue({ sessions: [{ id: "a", archivedAt: "a", createdAt: "c", agentType: "codex", agentSessionId: "as", cwd: "/tmp", paneName: "", headerColor: "", groupName: "", messageCount: 2n, restoreState: ArchiveRestoreState.REOPENABLE, restoreStateReason: "", awaitingRecovery: true }], total: 1 } as never);
    vi.spyOn(sessions.sessionsClient, "getArchiveRetention").mockResolvedValue({ policy: { messageLessAgeDays: 3, agentHomeAgeDays: 4, maxBytes: 5n }, stats: { entryCount: 1n, messageCount: 2n, transcriptBytes: 3n, agentHomeBytes: 4n, totalBytes: 7n } } as never);
    vi.spyOn(sessions.sessionsClient, "pruneArchive").mockResolvedValue({ dryRun: true, actions: [{ sessionId: "a", kind: "transcript", bytes: 2048n, applied: false }], reclaimedBytes: 2048n } as never);
    vi.spyOn(sessions.sessionsClient, "listRecoverable").mockResolvedValue({ sessions: [{ id: "r", backend: "persistent", shell: "/bin/sh", cols: 80, rows: 24, createdAt: "c", orphanedAt: "o", lastActivityAt: "l", agentType: "codex", agentSessionId: "a", launchCommand: "run", cwd: "/tmp", lastRolloutPath: "p", recoverable: true, notRecoverableReason: "", paneName: "p", headerColor: "red", groupName: "g" }] } as never);
    vi.spyOn(sessions.sessionsClient, "recover").mockResolvedValue({ oldSessionId: "r", newSessionId: "s2", agentType: "codex", commandSent: "run", codexHomeCopied: true } as never);
    vi.spyOn(sessions.sessionsClient, "reopen").mockResolvedValue({ oldSessionId: "a", newSessionId: "s3", agentType: "codex", commandSent: "run", codexHomeCopied: false } as never);
    vi.spyOn(sessions.sessionsClient, "dismissRecoverable").mockResolvedValue({} as never);
    vi.spyOn(sessions.sessionsClient, "getPolicy").mockResolvedValue({ policy: { sessionId: "s1", policy: { mode: "preset", duration: "1h" }, expiresAt: "later", ttlSeconds: 10, hasExpiry: true } } as never);
    vi.spyOn(sessions.sessionsClient, "updatePolicy").mockResolvedValue({ policy: { sessionId: "s1", policy: { mode: "never", duration: "" }, expiresAt: "", ttlSeconds: 0, hasExpiry: false } } as never);

    await expect(sessions.createSession({ backend: "persistent", policy: { mode: "preset", duration: "1h" }, idempotency_key: "k" })).resolves.toMatchObject({ id: "s1", recovered: true });
    await expect(sessions.listSessionsWithRecovery()).resolves.toMatchObject({ sessions: [{ id: "s1" }], recovery: { in_progress: true, recovered: 1 } });
    await expect(sessions.listSessions()).resolves.toHaveLength(1);
    await expect(sessions.getSession("s1")).resolves.toMatchObject({ shell: "/bin/sh" });
    await sessions.deleteSession("s1");
    await sessions.archiveSession("s1");
    await sessions.archiveSession("remote:r");
    await sessions.unarchiveSession("s1");
    await sessions.unarchiveSession("remote:r");
    await expect(sessions.listArchivedSessions()).resolves.toMatchObject({ sessions: [{ pane_name: "", restore_state: "reopenable" }] });
    await expect(sessions.getArchiveRetention()).resolves.toMatchObject({ policy: { max_bytes: 5 }, stats: { total_bytes: 7 } });
    await expect(sessions.pruneArchive(false)).resolves.toMatchObject({ dry_run: true, reclaimed_bytes: 2048, actions: [{ session_id: "a", kind: "transcript" }] });
    await expect(sessions.listRecoverableSessions()).resolves.toMatchObject([{ id: "r", recoverable: true }]);
    await expect(sessions.recoverSession("r", "k")).resolves.toEqual({ old_session_id: "r", new_session_id: "s2", agent_type: "codex", command_sent: "run", codex_home_copied: true });
    await expect(sessions.reopenSession("a", "k")).resolves.toMatchObject({ new_session_id: "s3" });
    await sessions.dismissRecoverableSession("r");
    await expect(sessions.getSessionPolicy("s1")).resolves.toMatchObject({ expires_at: "later", ttl_seconds: 10 });
    await expect(sessions.updateSessionPolicy("s1", { mode: "never" })).resolves.toMatchObject({ policy: { mode: "never" } });

    vi.spyOn(sessions.sessionsClient, "list").mockResolvedValueOnce({ sessions: [], recovery: undefined } as never);
    await expect(sessions.listSessionsWithRecovery()).resolves.toMatchObject({ sessions: [], recovery: { in_progress: false, total: 0, adopted: 0 } });
    vi.spyOn(sessions.sessionsClient, "listRecoverable").mockResolvedValueOnce({ sessions: [{ id: "empty", liveSessionId: "live", backend: "", shell: "", cols: 0, rows: 0, createdAt: "", orphanedAt: "", lastActivityAt: "", agentType: "", agentSessionId: "", launchCommand: "", cwd: "", lastRolloutPath: "", recoverable: false, notRecoverableReason: "", paneName: "", headerColor: "", groupName: "" }] } as never);
    await expect(sessions.listRecoverableSessions()).resolves.toEqual([{ id: "empty", live_session_id: "live", recoverable: false }]);
    vi.spyOn(sessions.sessionsClient, "getPolicy").mockResolvedValueOnce({ policy: { sessionId: "s1", hasExpiry: false } } as never);
    await expect(sessions.getSessionPolicy("s1")).resolves.toEqual({ session_id: "s1", policy: { mode: "never" } });
    vi.spyOn(sessions.sessionsClient, "listArchived").mockResolvedValueOnce({ sessions: [
      { id: "r", liveSessionId: "live", archivedAt: "", createdAt: "", agentType: "", agentSessionId: "", cwd: "", paneName: "", headerColor: "", groupName: "", messageCount: 0n, restoreState: ArchiveRestoreState.READ_ONLY, restoreStateReason: "reason", awaitingRecovery: false },
      { id: "n", archivedAt: "", createdAt: "", agentType: "", agentSessionId: "", cwd: "", paneName: "", headerColor: "", groupName: "", messageCount: 0n, restoreState: ArchiveRestoreState.NOTHING_TO_RESTORE, restoreStateReason: "", awaitingRecovery: false },
    ], total: 2 } as never);
    await expect(sessions.listArchivedSessions()).resolves.toMatchObject({ sessions: [{ restore_state: "read_only", live_session_id: "live" }, { restore_state: "nothing_to_restore" }] });
  });

  it("decodes target catalogs and file preview pages", async () => {
    const target = { id: "t", kind: "ssh", label: "Remote", os: "linux", arch: "amd64", nodeId: "n", revision: "r", status: "online", online: true, lastSeenAt: { seconds: 2n, nanos: 0 }, dispatchable: false, readiness: [{ key: "ssh", label: "SSH", passed: true, detail: "ok" }], operationReadiness: [{ operation: "headless_execution", ready: false, state: "missing", reasonCode: "device_disconnected", detail: "device host is disconnected", recoveryAction: "Reconnect the device host", source: "target_projection" }], failureRung: "credential", state: 99, recoveryAction: "fix", survivesRestart: true };
    vi.spyOn(targets.targetCatalogClient, "list").mockResolvedValue({ state: CatalogState.READY, targets: [target], message: "ok", recoveryAction: "" } as never);
    vi.spyOn(targets.targetCatalogClient, "get").mockResolvedValue({ target } as never);
    await expect(targets.listTargetCatalog()).resolves.toMatchObject({ status: "ready", targets: [{ kind: "ssh", state: "unconfigured", last_seen_at: "1970-01-01T00:00:02.000Z", operation_readiness: [{ operation: "headless_execution", reason_code: "device_disconnected", detail: "device host is disconnected" }] }] });
    await expect(targets.getTarget("t")).resolves.toMatchObject({ id: "t", available: false, operation_readiness: [{ recovery_action: "Reconnect the device host" }] });
    expect(targets.decodeTarget({ ...target, kind: "unknown", dispatchable: true, state: 0, lastSeenAt: undefined } as never)).toMatchObject({ kind: "bridge-node", state: "dispatchable" });

    vi.spyOn(filePreview.filePreviewClient, "resolve").mockResolvedValue({ previewId: "p", inputPath: "x", resolvedPath: "/x", basename: "x", hasLine: true, line: 4, resolutionBasis: "path", previewKind: PreviewKind.MARKDOWN, mimeType: "text/markdown", sizeBytes: 3n, canPreview: true, canDownload: true, supportsRange: false, textContentAvailable: true, listingAvailable: false, blobUrl: "/blob", expiresUnixNano: 2_000_000_000n, warnings: [], candidates: [], searchBases: [], unresolved: false } as never);
    vi.spyOn(filePreview.filePreviewClient, "listDirectory").mockResolvedValue({ resolvedPath: "/x", parentPath: "/", entries: [{ name: "a", entryType: EntryType.FILE, previewKind: PreviewKind.TEXT, sizeBytes: 2n, mtimeUnixNano: 3_000_000n, canPreview: true, symlinkTarget: "", symlinkBroken: false, mode: "644", childCount: -1n }], totalEntries: 1, truncated: false, nextPageToken: "", effectiveSort: 1, warnings: [] } as never);
    vi.spyOn(filePreview.filePreviewClient, "getTextContent").mockResolvedValue({ resolvedPath: "/x", previewKind: PreviewKind.TEXT, mimeType: "text/plain", content: "hi", truncated: false, hasLine: false, line: 0 } as never);
    const source = filePreview.createSessionPreviewSource("s");
    await expect(source.resolve("x", { context: "cli" })).resolves.toMatchObject({ outcome: "resolved", model: { kind: "markdown", line: 4, blobHref: expect.stringContaining("/blob"), runtimeHref: expect.stringContaining("/runtime/") } });
    await expect(source.listDirectory({ previewId: "p" } as never, { sort: "name", showHidden: false })).resolves.toMatchObject({ entries: [{ entryType: "file", kind: "text", childCount: null }] });
    await expect(source.readText({ previewId: "p" } as never)).resolves.toEqual({ resolvedPath: "/x", kind: "text", mimeType: "text/plain", content: "hi", truncated: false, line: undefined });
  });

  it("covers empty and unknown decoder branches for capabilities, targets, and previews", async () => {
    capabilities._resetCapabilitiesCache();
    vi.spyOn(capabilities.capabilitiesClient, "get").mockResolvedValue({
      capabilities: [{ id: "future", name: "Future", description: "", dependencyKind: "", dependencySlug: "", features: undefined, status: "future", message: "", checkedAt: "", reasonCode: "", actionKind: "", actionLabel: "", operatorCommand: "" }],
      timestamp: "now",
      sessionBackends: [],
      defaultBackend: "",
    } as never);
    await expect(capabilities.fetchCapabilities()).resolves.toEqual({
      capabilities: [{ id: "future", name: "Future", description: "", dependencyKind: "", dependencySlug: "", features: [], status: "unknown" }],
      timestamp: "now",
    });

    vi.spyOn(targets.targetCatalogClient, "list").mockResolvedValue({ state: CatalogState.UNCONFIGURED, targets: [], message: "", recoveryAction: "" } as never);
    await expect(targets.listTargetCatalog()).resolves.toEqual({ status: "unconfigured", targets: [] });
    expect(targets.decodeTarget({ id: "offline", kind: "", label: "", os: "", arch: "", nodeId: "", revision: "", status: "", online: false, lastSeenAt: { seconds: 0n, nanos: 0 }, dispatchable: false, readiness: [], failureRung: "", state: 2, recoveryAction: "", survivesRestart: false } as never)).toMatchObject({ kind: "bridge-node", label: "offline", last_seen_at: undefined, state: "offline" });
    expect(targets.decodeTarget({ id: "update", kind: "attached", label: "u", dispatchable: false, readiness: [], failureRung: "", state: 3 } as never)).toMatchObject({ kind: "attached", state: "needs-update" });
    expect(targets.decodeTarget({ id: "bad", kind: "ssh", label: "b", dispatchable: false, readiness: [], failureRung: "transport", state: 99 } as never)).toMatchObject({ state: "unavailable" });

    expect(filePreview.previewBlobHref("blob")).toMatch(/\/blob$/);
    vi.spyOn(filePreview.filePreviewClient, "resolve").mockResolvedValue({ previewId: "p", inputPath: "x", resolvedPath: "/x", basename: "x", hasLine: false, line: 0, resolutionBasis: "", previewKind: 999, mimeType: "", sizeBytes: 0n, canPreview: false, canDownload: false, supportsRange: false, textContentAvailable: false, listingAvailable: false, blobUrl: "", expiresUnixNano: 0n, warnings: undefined, candidates: [], searchBases: [], unresolved: false } as never);
    const emptySource = filePreview.createSessionPreviewSource("s");
    await expect(emptySource.resolve("x")).resolves.toMatchObject({ outcome: "resolved", model: { kind: "unsupported", line: undefined, blobHref: "" } });
    vi.spyOn(filePreview.filePreviewClient, "listDirectory").mockResolvedValue({ resolvedPath: "/", parentPath: "", entries: [{ name: "unknown", entryType: 999, previewKind: 0, sizeBytes: 0n, mtimeUnixNano: 0n, canPreview: false, symlinkTarget: "", symlinkBroken: false, mode: "", childCount: 0n }], totalEntries: 1, truncated: true, nextPageToken: "next", effectiveSort: 999, warnings: undefined } as never);
    await expect(emptySource.listDirectory({ previewId: "p" } as never, { sort: "mtime_desc", showHidden: true })).resolves.toMatchObject({ effectiveSort: "dirs_first_name", entries: [{ entryType: "other", kind: null, childCount: 0 }], warnings: [] });
  });

  it("sets every workspace update presence bit and fails closed on missing responses", async () => {
    const pane = { sessionId: "s", name: "n", headerColor: "h", themeId: "t", fontSize: 14, sortOrder: 1, groupId: "g", supportsMessagesView: true, manuallyUnread: true };
    const updatePane = vi.spyOn(workspace.workspaceClient, "updatePane").mockResolvedValue({ pane } as never);
    await expect(workspace.updateWorkspacePane("s", { name: "n", header_color: "h", theme_id: "t", font_size: 14, sort_order: 1, group_id: null, supports_messages_view: true, manually_unread: true })).resolves.toMatchObject({ group_id: "g" });
    expect(updatePane.mock.calls[0]?.[0]).toMatchObject({ hasName: true, hasHeaderColor: true, hasThemeId: true, hasFontSize: true, hasSortOrder: true, hasGroupId: true, hasSupportsMessagesView: true, hasManuallyUnread: true });
    vi.spyOn(workspace.workspaceClient, "updatePane").mockResolvedValue({ pane: undefined } as never);
    await expect(workspace.updateWorkspacePane("s", {})).rejects.toThrow("missing pane");
    vi.spyOn(workspace.workspaceClient, "createGroup").mockResolvedValue({ group: undefined } as never);
    await expect(workspace.createTabGroup({ name: "x", color: "y" })).rejects.toThrow("missing group");
    vi.spyOn(workspace.workspaceClient, "updateGroup").mockResolvedValue({ group: undefined } as never);
    await expect(workspace.updateTabGroup("g", { name: "n", color: "c", is_collapsed: true })).rejects.toThrow("missing group");
  });
});
