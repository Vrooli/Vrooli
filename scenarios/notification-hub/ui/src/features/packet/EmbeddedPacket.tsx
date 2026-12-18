import { useEffect, useState } from "react";
import { useParams, useSearchParams } from "react-router-dom";
import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";
import { useSessionExpiryBoundary } from "../session/useSession";
import { applyEmbeddedLocale } from "../../i18n";
import { PacketPage } from "./PacketPage";

// A trusted, directly embedding window must reply before any owner UI mounts.
// A referrer, URL parameter or message from a nested document is insufficient.
export function EmbeddedPacket() {
  const { askId } = useParams();
  const [params] = useSearchParams();
  const revision = Number(params.get("revision") ?? NaN);
  const [host, setHost] = useState<{ origin: string; revision: number; askId: string }>();
  useEffect(() => {
    if (!askId || !Number.isSafeInteger(revision) || revision < 0 ||
        window.parent === window || window.parent !== window.top) return;
    const controller = new AbortController();
    const { signal } = controller;
    const url = buildApiUrl("/packet-host", { baseUrl: resolveApiBase({ appendSuffix: true }) });
    void fetch(url, { signal }).then(async response => {
      if (!response.ok) return;
      const origin = new URL(await response.text()).origin;
      if (signal.aborted || !/^https?:\/\//.test(origin)) return;
      const receive = (event: MessageEvent) => {
        if (event.source !== window.parent || event.origin !== origin ||
            event.data?.type !== "console.packet.mount" || event.data.askId !== askId ||
            event.data.revision !== revision) return;
        applyEmbeddedLocale(event.data.locale);
        setHost({ origin, revision, askId });
      };
      window.addEventListener("message", receive);
      signal.addEventListener("abort", () => window.removeEventListener("message", receive));
      window.parent.postMessage({ type: "hub.packet.connect", askId, revision }, origin);
    }).catch(() => { /* The host keeps the standalone link and text fallback. */ });
    return () => controller.abort();
  }, [askId, revision]);

  return host && host.askId === askId && host.revision === revision
    ? <PacketSurface host={host} /> : null;
}

function PacketSurface({ host }: { host: { origin: string; revision: number } }) {
  useSessionExpiryBoundary();
  return <main className="h-dvh px-[var(--page-gutter)] py-3" data-embedded-packet=""><PacketPage embedded={host} /></main>;
}
