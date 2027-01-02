import { API_BASE } from "./client";

export type WorkspaceSession = { workspace: string; email?: string; local?: boolean };

export async function getWorkspaceSession(): Promise<WorkspaceSession | null> {
  const url = new URL(`${API_BASE}/api/v1/access/status`, window.location.origin);
  if (url.origin !== window.location.origin) throw new Error("Workspace status unavailable");

  const controller = new AbortController();
  const timer = window.setTimeout(() => controller.abort(), 20_000);
  try {
    const response = await fetch(url, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: "{}",
      cache: "no-store",
      redirect: "error",
      signal: controller.signal,
    });
    if (!response.ok) throw new Error("Workspace status unavailable");
    const body: unknown = await response.json();
    if (typeof body !== "object" || body === null || !("session" in body)) throw new Error("Workspace status unavailable");
    const { session } = body;
    if (session === null) return null;
    if (typeof session !== "object" || !("workspace" in session) || typeof session.workspace !== "string" || !session.workspace) {
      throw new Error("Workspace status unavailable");
    }
    const email = "email" in session && typeof session.email === "string" ? session.email : undefined;
    const local = "mode" in body && body.mode === "personal_local";
    return { workspace: session.workspace, email, local };
  } finally {
    window.clearTimeout(timer);
  }
}
