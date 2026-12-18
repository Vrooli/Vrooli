import { useLayoutEffect, useRef } from "react";
import { bridgeId, localChromeRuntime, offerChromeRegistration, prepareBridge } from "./chromeBridge";

export function useChromeTabShare(id: string | undefined, name: string | undefined, open: (id: string) => void) {
  const onShared = useRef(open);
  useLayoutEffect(() => { onShared.current = open; }, [open]);
  const label = name?.trim().slice(0, 60) || id?.slice(0, 8);

  useLayoutEffect(() => {
    const runtime = localChromeRuntime();
    if (!id || !runtime?.connect) return;
    let stopped = false;
    let timer: number | undefined;
    let delay = 1000;
    let close: (() => void) | undefined;

    function retry() {
      if (stopped) return;
      timer = window.setTimeout(connect, delay);
      delay = Math.min(delay * 2, 30000);
    }

    function connect() {
      if (!runtime?.connect || !id || stopped) return;
      const controller = new AbortController();
      const { signal } = controller;
      try {
        const port = runtime.connect(bridgeId, { name: "vrooli-tab-share" });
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
        port.onMessage.addListener(async message => {
          if (signal.aborted || message?.id !== id) return;
          delay = 1000;
          if (message.type === "SHARED") {
            onShared.current(id);
            return;
          }
          const register = message.type === "REGISTER";
          if ((!register && message.type !== "PREPARE") || preparing) return;
          preparing = true;
          const result = await (register ? offerChromeRegistration(signal) : prepareBridge(id, signal, false)).catch(() => "failed");
          preparing = false;
          if (signal.aborted) return;
          try {
            port.postMessage({ type: register ? "REGISTERED" : "PREPARED", id, result: typeof result === "number" ? "ready" : result });
          } catch {
            close?.();
            retry();
          }
        });
        port.postMessage({ type: "READY", id, label });
      } catch {
        close?.();
        retry();
      }
    }

    connect();
    return () => {
      stopped = true;
      window.clearTimeout(timer);
      close?.();
    };
  }, [id, label]);
}
