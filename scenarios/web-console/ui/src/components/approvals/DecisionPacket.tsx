import { useEffect, useRef, useState, type ReactNode } from "react";
import { getCurrentLocale, i18n, useTranslation } from "../../i18n";
import { Button } from "@vrooli/react-component-library/Button/2";
import { createPortal } from "react-dom";
import { strings } from "../../consts/strings";
import { packetUrl, useNotificationHubLink } from "../../hooks/useNotificationHubLink";

interface Props {
  id: string;
  revision: number;
  actions: HTMLElement | null;
  children: ReactNode;
}

// Hub owns the entire packet, including the inner opaque-origin explainer,
// attachments and human submission. Never interpret answer data here.
export function DecisionPacket({ id, revision, actions, children }: Props) {
  const { t } = useTranslation();
  const hub = useNotificationHubLink(true);
  const src = packetUrl(hub.data, id, revision);
  const frame = useRef<HTMLIFrameElement>(null);
  const [mode, setMode] = useState<"loading" | "packet" | "text" | "failed">("loading");
  useEffect(() => {
    if (!src) return;
    const origin = new URL(src).origin;
    const timeout = window.setTimeout(() => setMode("failed"), 10000);
    const mount = () => frame.current?.contentWindow?.postMessage({
      type: "console.packet.mount", askId: id, revision, locale: getCurrentLocale(),
    }, origin);
    const receive = (event: MessageEvent) => {
      const child = frame.current?.contentWindow;
      if (!child || child !== event.source || event.origin !== origin ||
          event.data?.askId !== id || event.data.revision !== revision) return;
      switch (event.data.type) {
        case "hub.packet.connect":
          i18n.off("languageChanged", mount);
          i18n.on("languageChanged", mount);
          mount();
          break;
        case "hub.packet.ready":
          window.clearTimeout(timeout);
          setMode(current => current === "loading" ? "packet" : current);
          break;
        case "hub.packet.unavailable":
          window.clearTimeout(timeout);
          setMode("failed");
      }
    };
    window.addEventListener("message", receive);
    return () => {
      window.clearTimeout(timeout);
      i18n.off("languageChanged", mount);
      window.removeEventListener("message", receive);
    };
  }, [src, id, revision]);

  if (!src || mode === "failed") return <>{children}</>;
  const visible = mode === "packet";
  return (
    <>
      {actions && mode !== "loading" && createPortal(<Button variant="ghost" size="sm" onClick={() => setMode(visible ? "text" : "packet")}>
        {t(visible ? strings.approvals.textView : strings.approvals.packetView)}
      </Button>, actions)}
      <iframe
        ref={frame}
        hidden={!visible}
        title={t(strings.approvals.packetView)}
        src={src}
        width="100%"
        style={{ height: "var(--rcl-collection-viewport-height, 100cqh)", border: 0, verticalAlign: "top" }}
        referrerPolicy="no-referrer"
      />
      {!visible && <div onFocusCapture={() => { if (mode === "loading") setMode("failed"); }}
        onPointerDownCapture={() => { if (mode === "loading") setMode("failed"); }}>{children}</div>}
    </>
  );
}
