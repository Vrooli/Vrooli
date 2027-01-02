import { useCallback, useRef, useState } from "react";
import { composerRequest, type ComposerTarget } from "./composerTarget";

export function useComposerTarget() {
  const current = useRef<ComposerTarget | null>(null);
  const [ready, setReady] = useState(false);
  const [focused, setFocused] = useState(false);
  const [pending, setPending] = useState(false);
  const bind = useCallback((target: ComposerTarget | null) => {
    current.current = target;
    setReady(!!target);
    setFocused(false);
    setPending(false);
  }, []);
  const route = useCallback(async (text: string, speech: boolean) => {
    const target = current.current;
    const request = composerRequest(text, !!target?.focused, speech);
    if (!request) return "unhandled";
    if (!target) return "failed";
    setPending(true);
    const confirmed = await target.perform(request, speech ? "speech" : "typed");
    if (target !== current.current) return "changed";
    setFocused(target.focused);
    setPending(false);
    return confirmed ? request.action : "failed";
  }, []);
  return { bind, route, focused, pending, ready };
}
