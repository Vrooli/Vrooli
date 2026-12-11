import { useEffect, useState } from "react";

// The server resolves the scenario's externally reachable UI, including hosted
// deployments. Never guess a port, domain, or host from an ask ID.
export function decisionUrl(base: string, askId: string): string | undefined {
  try {
    const url = new URL(base);
    if (!askId || !["http:", "https:"].includes(url.protocol) || !url.hostname || url.username || url.password || url.search || url.hash) return undefined;
    url.pathname = `${url.pathname.replace(/\/+$/, "")}/asks/${encodeURIComponent(askId)}`;
    return url.toString();
  } catch { return undefined; }
}

export function useHubDecisionUrl(askId?: string) {
  const [state, setState] = useState<{ askId?: string; url?: string; status: "idle" | "loading" | "ready" | "error" }>({ status: "idle" });
  useEffect(() => {
    if (!askId) { setState({ status: "idle" }); return; }
    const controller = new AbortController();
    setState({ askId, status: "loading" });
    const pathname = window.location.pathname.replace(/\/drafts\/?$/, "/");
    const base = pathname.endsWith("/") ? pathname : `${pathname}/`;
    const endpoint = new URL(window.location.origin);
    endpoint.pathname = `${base}embedded/notification-hub/external-url`;
    void fetch(endpoint, { signal: controller.signal }).then(async (response) => {
      if (!response.ok) throw new Error("unavailable");
      const body: unknown = await response.json();
      if (!body || typeof body !== "object" || !("url" in body) || typeof body.url !== "string") throw new Error("invalid URL");
      const url = decisionUrl(body.url, askId);
      if (!url) throw new Error("invalid URL");
      if (!controller.signal.aborted) setState({ askId, url, status: "ready" });
    }).catch(() => { if (!controller.signal.aborted) setState({ askId, status: "error" }); });
    return () => controller.abort();
  }, [askId]);
  return state.askId === askId ? state : { status: askId ? "loading" as const : "idle" as const };
}
