export type WorkspaceViewMode = "terminal" | "messages";

export type SidePage =
  | { kind: "new" }
  | { kind: "session"; sessionId: string }
  | { kind: "devices"; sessionId?: string };

export type SidePaneState =
  | SidePage
  | { kind: "files"; sessionId: string; path: string; source: string; maximized?: boolean }
  | { kind: "temp"; runId?: string }
  | { kind: "chooser" };

export type WorkspaceRoute =
  | { kind: "root" }
  | { kind: "session"; sessionId: string; view: WorkspaceViewMode }
  | { kind: "new" }
  | { kind: "archive"; sessionId?: string; full?: boolean }
  | { kind: "settings"; section?: string }
  | { kind: "attention"; filter?: string; itemId?: string }
  | { kind: "devices" }
  | { kind: "agents"; agentId?: string };

const LAST_ROUTE_KEY = "wc-last-route";

function safeDecode(value: string): string {
  try { return decodeURIComponent(value); } catch { return value; }
}

export function sessionPath(sessionId: string, view: WorkspaceViewMode = "terminal"): string {
  const base = `/sessions/${encodeURIComponent(sessionId)}`;
  return view === "messages" ? `${base}/messages` : base;
}

export function settingsPath(section?: string): string {
  return section ? `/settings/${encodeURIComponent(section)}` : "/settings";
}

export function archivePath(sessionId?: string): string {
  return sessionId ? `/archive/${encodeURIComponent(sessionId)}` : "/archive";
}

/** Manage agents, optionally on one agent. `search` keeps a caller's way back. */
export function agentsPath(agentId?: string, search = ""): string {
  const base = agentId ? `/agents/${encodeURIComponent(agentId)}` : "/agents";
  return `${base}${search}`;
}

export function attentionPath(filter?: string, itemId?: string): string {
  const params = new URLSearchParams();
  if (filter) params.set("filter", filter);
  const query = params.toString();
  const base = itemId ? `/attention/${encodeURIComponent(itemId)}` : "/attention";
  return query ? `${base}?${query}` : base;
}

export function parseWorkspaceRoute(pathname: string, search = ""): WorkspaceRoute {
  const queryIndex = pathname.indexOf("?");
  const inlineSearch = queryIndex >= 0 ? pathname.slice(queryIndex + 1) : undefined;
  const barePath = queryIndex >= 0 ? pathname.slice(0, queryIndex) : pathname;
  const queryString = inlineSearch ?? search;
  const path = barePath.replace(/\/+$/, "") || "/";
  if (path === "/") return { kind: "root" };
  if (path === "/new") return { kind: "new" };
  if (path === "/archive") {
    const params = new URLSearchParams(queryString);
    return params.get("full") === "1" ? { kind: "archive", full: true } : { kind: "archive" };
  }
  if (path === "/settings") return { kind: "settings" };
  if (path === "/attention") {
    const params = new URLSearchParams(queryString);
    return { kind: "attention", filter: params.get("filter") ?? undefined };
  }
  if (path === "/devices") return { kind: "devices" };
  if (path === "/agents" || path.startsWith("/agents/")) {
    const agentId = path.split("/")[2];
    return { kind: "agents", ...(agentId ? { agentId: safeDecode(agentId) } : {}) };
  }

  const segments = path.split("/").filter(Boolean).map(safeDecode);
  if (segments[0] === "sessions" && segments[1]) {
    return {
      kind: "session",
      sessionId: segments[1],
      view: segments[2] === "messages" ? "messages" : "terminal",
    };
  }
  if (segments[0] === "archive" && segments[1]) return { kind: "archive", sessionId: segments[1] };
  if (segments[0] === "settings" && segments[1]) return { kind: "settings", section: segments[1] };
  if (segments[0] === "attention" && segments[1]) {
    const params = new URLSearchParams(queryString);
    return { kind: "attention", filter: params.get("filter") ?? undefined, itemId: segments[1] };
  }
  return { kind: "root" };
}

export function isKnownWorkspacePath(path: string): boolean {
  const route = parseWorkspaceRoute(path);
  return route.kind !== "root" || path === "/";
}

export function loadLastWorkspaceRoute(): string | null {
  if (typeof window === "undefined") return null;
  try {
    const value = window.localStorage.getItem(LAST_ROUTE_KEY);
    return value && value.startsWith("/") && value !== "/" ? value : null;
  } catch {
    return null;
  }
}

export function saveLastWorkspaceRoute(path: string): void {
  if (typeof window === "undefined") return;
  if (!path || path === "/") return;
  try { window.localStorage.setItem(LAST_ROUTE_KEY, path); } catch { /* storage optional */ }
}

export function clearLastWorkspaceRoute(): void {
  if (typeof window === "undefined") return;
  try { window.localStorage.removeItem(LAST_ROUTE_KEY); } catch { /* storage optional */ }
}

export function parseSidePane(search: string): SidePaneState | null {
  const params = new URLSearchParams(search);
  const kind = params.get("pane");
  const sessionId = params.get("paneSession");
  if (kind === "new") return { kind };
  if (kind === "session" && sessionId) return { kind, sessionId };
  if (kind === "devices") return sessionId ? { kind, sessionId } : { kind };
  if (kind === "files") {
    const sessionId = params.get("fileSession") ?? "";
    const path = params.get("filePath") ?? "";
    if (!sessionId || !path) return null;
    return {
      kind: "files",
      sessionId,
      path,
      source: params.get("fileSource") ?? "cli",
      ...(params.get("paneMax") === "1" ? { maximized: true } : {}),
    };
  }
  if (kind === "temp") return { kind: "temp", ...(params.get("run") ? { runId: params.get("run") ?? undefined } : {}) };
  if (kind === "chooser") return { kind: "chooser" };
  return null;
}

export function withSidePane(search: string, pane: SidePaneState | null): string {
  const params = new URLSearchParams(search);
  for (const key of ["pane", "paneSession", "fileSession", "filePath", "fileSource", "paneMax", "run"]) params.delete(key);
  if (pane?.kind === "files") {
    params.set("pane", "files");
    params.set("fileSession", pane.sessionId);
    params.set("filePath", pane.path);
    params.set("fileSource", pane.source);
    if (pane.maximized) params.set("paneMax", "1");
  } else if (pane?.kind === "temp") {
    params.set("pane", "temp");
    if (pane.runId) params.set("run", pane.runId);
  } else if (pane) {
    params.set("pane", pane.kind);
    if ("sessionId" in pane && pane.sessionId) params.set("paneSession", pane.sessionId);
  }
  const query = params.toString();
  return query ? `?${query}` : "";
}
