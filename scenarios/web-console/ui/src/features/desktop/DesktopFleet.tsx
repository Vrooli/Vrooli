import { useEffect, useLayoutEffect, useState } from "react";
import { authenticatedLocalFetch } from "../../api/client";
import "./DesktopFleet.css";
import FleetPanel from "../../components/fleet/FleetPanel";

// Reuse the linked machine owner. Only the expected Device Control origin
// can reveal the panel when embedded. Messages carry no frames or grants.
export default function DesktopFleet() {
  const [ready, setReady] = useState(window.parent === window);
  useEffect(() => {
    if (ready || window.parent !== window.top) return;
    const controller = new AbortController();
    let expected: string | undefined;
    const show = (event: MessageEvent) => {
      if (event.source === window.parent && event.origin === expected && event.data === "vrooli.desktop.show")
        setReady(true);
    };
    window.addEventListener("message", show);
    void (async () => {
      const response = await authenticatedLocalFetch("/api/v1/desktop-bridge/parent", {
        signal: controller.signal,
      });
      if (!response.ok) return;
      const peer = new URL(((await response.json()) as { origin: string }).origin);
      if (peer.hostname === "localhost" && window.location.hostname === "127.0.0.1") peer.hostname = "127.0.0.1";
      if (peer.protocol !== location.protocol || peer.origin === location.origin || controller.signal.aborted)
        return;
      if (
        peer.protocol === "http:" &&
        (peer.hostname !== location.hostname || !["127.0.0.1", "localhost"].includes(peer.hostname))
      )
        return;
      if (peer.protocol !== "http:" && peer.protocol !== "https:") return;
      if (peer.protocol === "https:") {
        const domain = location.hostname.split(".");
        domain[0] = "device-control";
        if (domain.length < 3 || domain.join(".") !== peer.hostname || peer.port) return;
      }
      expected = peer.origin;
      window.parent.postMessage("vrooli.desktop.ready", expected);
    })().catch(() => undefined);
    return () => {
      controller.abort();
      window.removeEventListener("message", show);
    };
  }, [ready]);

  useLayoutEffect(() => {
    if (!ready || window.parent === window) return;
    const root = document.documentElement;
    const previous = root.dataset.resolvedTheme;
    root.dataset.resolvedTheme = "light";
    return () => {
      if (previous === undefined) delete root.dataset.resolvedTheme;
      else root.dataset.resolvedTheme = previous;
    };
  }, [ready]);

  if (!ready) return null;
  // A deep link selects the registered machine and shows its readiness.
  // FleetPanel still requires a separate action to start a viewer.
  const node = new URLSearchParams(location.hash.slice(1)).get("node");
  const selected = node && /^[a-zA-Z0-9_-]{1,128}$/.test(node) ? "bridge-node:" + node : undefined;
  return (
    <main className="h-dvh overflow-hidden bg-wc-bg text-wc-text">
      <FleetPanel open desktopFirst initialDesktopMachineId={selected} link={location.hash === "#link"} />
    </main>
  );
}
