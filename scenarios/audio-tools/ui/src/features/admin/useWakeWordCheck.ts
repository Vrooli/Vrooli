import { useLayoutEffect, useRef, useState } from "react";
import { createWakeWordEngine, PassiveListener, prepareWakeWordTemplate } from "@vrooli/audio-capture-browser";
import type { WakeWordSample } from "../../services/wakeWord";

export const CHECK_SECONDS = 8;
type CheckMode = "phrase" | "similar";
type CheckState = "idle" | "starting" | "listening" | "matched" | "missed" | "triggered" | "ignored" | "unheard" | "error";
type Stop = (result?: CheckState) => void;

/** Exercise Pan's actual command detector without starting a command or saving the test. */
export function useWakeWordCheck(samples: WakeWordSample[] | undefined, threshold: number) {
  const [state, setState] = useState<CheckState>("idle");
  const [mode, setMode] = useState<CheckMode>("phrase");
  const active = state === "starting" || state === "listening";
  const current = useRef<Stop | null>(null);

  useLayoutEffect(() => {
    setState("idle");
    return () => current.current?.();
  }, [samples]);

  const toggle = async (kind: CheckMode) => {
    if (current.current) return current.current("idle");
    if (!samples?.length) return;
    const similar = kind === "similar";
    setMode(kind);
    let listener: PassiveListener | undefined;
    let timer: ReturnType<typeof setTimeout>;
    const events = new AbortController();
    const finish: Stop = (next) => {
      if (current.current !== finish) return;
      current.current = null;
      events.abort();
      clearTimeout(timer);
      listener?.dispose("manual-stop");
      if (next) setState(next);
    };
    current.current = finish;
    setState("starting");
    // The microphone lease cannot cancel the earlier asynchronous sample decode.
    document.addEventListener("visibilitychange", () => {
      if (document.hidden) finish("idle");
    }, { signal: events.signal });
    window.addEventListener("pagehide", () => finish("idle"), { signal: events.signal });
    timer = setTimeout(() => finish("error"), 20_000);
    try {
      const engine = createWakeWordEngine();
      const template = await prepareWakeWordTemplate({ samples, threshold, label: "", updatedAt: "" }, engine);
      if (current.current !== finish) return;
      if (!template) return finish("error");
      listener = new PassiveListener({
        engine, template, captureCommand: true,
        onWakeWordDetected: () => finish(similar ? "triggered" : "matched"),
        onUnmatchedSpeech: () => { if (similar) finish("ignored"); },
        onError: () => finish("error"),
        onMicReleased: () => finish("error"),
      });
      await listener.start();
      if (current.current !== finish) return;
      clearTimeout(timer);
      setState("listening");
      timer = setTimeout(() => finish(similar ? "unheard" : "missed"), CHECK_SECONDS * 1_000);
    } catch {
      finish("error");
    }
  };
  return { active, state, mode, toggle };
}
