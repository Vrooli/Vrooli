import { useEffect, useRef, useState } from "react";
import { fetchScenarioLink } from "../../api/notifications";
import { useActionQuery } from "../../lib/actionQueries";
import { logActionFailure } from "../../lib/errors";
import { requestPrivateBrowserLink } from "./PrivateBrowserLaunch";
import type { WorkspaceTargetSummary } from "./WorkspaceTargetPicker";

type Surface = Pick<WorkspaceTargetSummary, "id" | "kind" | "source">;

const localHosts = new Set(["localhost", "127.0.0.1", "[::1]"]);

/** The local Studio opens directly. Remote visitors use the protected tunnel.
 * Only the surface ID crosses this boundary. Never transfer a lease or account token. */
export function studioDestination(raw: string, target?: Surface): string | undefined {
  if (!raw || target?.source === "active-run") return;
  let url: URL;
  try { url = new URL(raw); } catch { return; }
  const local = localHosts.has(url.hostname);
  if (url.username || url.password || url.search || url.hash || url.pathname !== "/" ||
      (url.protocol !== "https:" && !(local && url.protocol === "http:")) ||
      (local && !localHosts.has(window.location.hostname)) || url.origin === window.location.origin) return;
  if (target) {
    if (!/^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,191}$/.test(target.id)) return;
    if (target.kind === "browser" && !/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(target.id)) return;
    url.pathname = "/devices/" + encodeURIComponent(target.id);
  } else {
    url.pathname = "/live";
  }
  return url.href;
}

export interface StudioLaunch {
  open: () => void;
  pending: boolean;
}

/** Discovery is cached independently of the frame stream. Private links are
 * created only after a deliberate click and never enter a query cache. */
export function useStudioLaunch(enabled: boolean, target: Surface | undefined, onFailure: () => void): StudioLaunch | undefined {
  const native = Boolean(window.desktop?.auth?.getLocalSessionToken);
  const [pending, setPending] = useState(false);
  const request = useRef<AbortController>();
  useEffect(() => {
    setPending(false);
    return () => {
      request.current?.abort();
      request.current = undefined;
    };
  }, [enabled, target?.id]);
  const destination = useActionQuery({
    queryKey: ["scenario-link", "device-control"],
    queryFn: () => fetchScenarioLink("device-control"),
    staleTime: 5 * 60_000,
    enabled: enabled && !native,
    retry: false,
    meta: { operation: "integrations.scenario_link.get", context: { scenario: "device-control" } },
  });
  const link = studioDestination(destination.data ?? "", target);
  if (!enabled || (!native && !link) || target?.source === "active-run") return;

  async function launch() {
    if (request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setPending(true);
    try {
      const url = native ? await requestPrivateBrowserLink("device-control", controller.signal) : link;
      if (!controller.signal.aborted && url) window.open(url, "_blank", "noopener,noreferrer");
    } catch (error) {
      if (!controller.signal.aborted) {
        logActionFailure("browser.private_launch.create", error);
        onFailure();
      }
    } finally {
      if (request.current === controller) request.current = undefined;
      if (!controller.signal.aborted) setPending(false);
    }
  }

  return { pending, open: () => { void launch(); } };
}
