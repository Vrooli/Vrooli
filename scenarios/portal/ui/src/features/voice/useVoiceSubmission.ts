import { useCallback, useEffect, useRef, useState } from "react";

type Pending = { kind: keyof typeof commands; draft: string; scope: string; deadline: number };
const commands = {
  browser: { start: /^browser task[,:.!?]?\s+\S/i, confirm: /^run browser task[.!?]?$/i },
  chat: { start: /^ask portal[,:.!?]?\s+\S/i, confirm: /^send message[.!?]?$/i },
};

type Options = {
  kind: keyof typeof commands;
  scope: string;
  enabled: boolean;
  draft: string;
  read: () => string;
  stage: (draft: string) => void;
  submit: (draft: string) => Promise<void>;
};

// Only the next phrase after an explicit spoken task can confirm it.
// Typed drafts and arbitrary agent prompts never arm voice submission.
export function useVoiceSubmission({ kind, scope, enabled, draft, read, stage, submit }: Options) {
  const [pending, setPending] = useState<Pending>();
  const armed = useRef<Pending>();
  const cancel = useCallback(() => {
    armed.current = undefined;
    setPending(undefined);
  }, []);
  const ready = !!pending && pending.kind === kind && enabled && pending.scope === scope && pending.draft === draft;
  useEffect(() => {
    if (!pending) return;
    if (!ready) { cancel(); return; }
    const timer = window.setTimeout(cancel, Math.max(0, pending.deadline - Date.now()));
    const hide = () => { if (document.hidden) cancel(); };
    document.addEventListener("visibilitychange", hide);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", hide);
    };
  }, [pending, ready, cancel]);

  function receive(text: string, following: boolean) {
    const request = armed.current;
    if (request) {
      cancel();
      if (following && ready && request === pending && !document.hidden && Date.now() < request.deadline &&
          request.draft === read() && commands[kind].confirm.test(text.trim())) {
        return submit(request.draft).then(() => false);
      }
      return false;
    }
    if (following || !enabled || document.hidden || read() || !commands[kind].start.test(text)) return null;
    const next = { kind, draft: text, scope, deadline: Date.now() + 15_000 };
    armed.current = next;
    setPending(next);
    stage(text);
    return true;
  }
  return { ready, receive, cancel };
}
