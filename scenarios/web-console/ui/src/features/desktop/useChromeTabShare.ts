import { useLayoutEffect, useRef } from "react";
import { watchBrowserAccess } from "../../api/browserAccess";
import { bridgeId, localChromeRuntime } from "../../../../../device-control/extension-client/bridge";
import { offerChromeRegistration, prepareBridge } from "./chromeBridge";

export function useChromeTabShare(id: string | undefined, name: string | undefined, open: (id: string) => void) {
  const onShared = useRef(open);
  useLayoutEffect(() => { onShared.current = open; }, [open]);
  const label = name?.trim().slice(0, 60) || id?.slice(0, 8);

  useLayoutEffect(() => {
    if (!id) return;
    let stopped = false;
    let timer: number | undefined;
    let delay = 1000;
    let close: (() => void) | undefined;

    function retry() {
      close = undefined;
      if (stopped) return;
      timer = window.setTimeout(connect, delay);
      delay = Math.min(delay * 2, 30000);
    }

    function connect() {
      if (!id || stopped || close) return;
      const runtime = localChromeRuntime();
      if (!runtime?.connect) return;
      window.clearTimeout(timer);
      const controller = new AbortController();
      const { signal } = controller;
      try {
        const port = runtime.connect(bridgeId, { name: "vrooli-tab-share" });
        const unsubscribe = watchBrowserAccess(changed => {
          if (signal.aborted || (changed && changed !== id)) return;
          // This only wakes Chrome. Web Console and the worker must confirm a
          // new human decision on their private channel before any tab access.
          try { port.postMessage({ type: "CHECK_RETURN", id }); } catch { /* disconnected */ }
        });
        signal.addEventListener("abort", unsubscribe, { once: true });
        close = () => {
          if (signal.aborted) return;
          controller.abort();
          port.disconnect();
        };
        port.onDisconnect.addListener(() => {
          void runtime.lastError;
          if (signal.aborted) return;
          controller.abort();
          retry();
        });
        let preparing = false;
        const prepare = async (register: boolean) => {
          const result = await (register ? offerChromeRegistration(signal) : prepareBridge(id, signal, false)).catch(() => "failed");
          preparing = false;
          if (signal.aborted) return;
          try {
            port.postMessage({ type: register ? "REGISTERED" : "PREPARED", id, result: typeof result === "number" ? "ready" : result });
          } catch {
            close?.();
            retry();
          }
        };
        port.onMessage.addListener(message => {
          if (signal.aborted || message?.id !== id) return;
          delay = 1000;
          if (message.type === "SHARED") {
            onShared.current(id);
            return;
          }
          const register = message.type === "REGISTER";
          if ((!register && message.type !== "PREPARE") || preparing) return;
          preparing = true;
          void prepare(register);
        });
        port.postMessage({ type: "READY", id, label });
      } catch {
        close?.();
        retry();
      }
    }

    // Chrome exposes its runtime to already-open pages after installation.
    // On return, advertise this conversation without issuing any grant.
    const resume = () => { if (!document.hidden) connect(); };
    document.addEventListener("visibilitychange", resume);
    window.addEventListener("focus", resume);
    connect();
    return () => {
      stopped = true;
      document.removeEventListener("visibilitychange", resume);
      window.removeEventListener("focus", resume);
      window.clearTimeout(timer);
      close?.();
    };
  }, [id, label]);
}
