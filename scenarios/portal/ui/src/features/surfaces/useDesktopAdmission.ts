import { equals } from "@bufbuild/protobuf";
import { SurfaceRefSchema } from "@vrooli/proto-types/common/v1/surface_pb";
import { useCallback, useEffect, useRef, useState } from "react";
import { listSurfaces, SurfaceKind } from "../../api/surfaces";
import { useDesktopSession } from "./useDesktopSession";

export function desktopAdmissionCommand(input: string) {
  const match = /^(start|confirm|stop)\s+desktop\s+control[.!?]?$/i.exec(input.trim());
  return match?.[1]?.toLowerCase();
}

// A catalog entry is a destination, never an admission. The same owner that
// handles the panel must authorize each new session and retain cleanup state.
async function destination(signal: AbortSignal) {
  const { surfaces, sources } = await listSurfaces(signal);
  const provider = sources.find(source => source.ownerScenario === "device-control");
  if (provider && provider.state !== "ready") return;
  const desktops = surfaces.filter(surface => surface.kind === SurfaceKind.DESKTOP);
  const surface = desktops[0];
  const ref = surface?.ref;
  const host = ref?.target?.hostNodeId;
  if (desktops.length !== 1 || !surface?.desktopSessionId || !surface.displayLabel ||
      ref?.ownerScenario !== "device-control" || ref.target?.ownerScenario !== "vrooli-bridge" ||
      !host || ref.target.resourceId !== host || !ref.surfaceId) return;
  return { host, label: surface.displayLabel, ref, session: surface.desktopSessionId };
}

type Request = NonNullable<Awaited<ReturnType<typeof destination>>> & {
  speech: boolean;
  deadline: number;
};

export function useDesktopAdmission(scope: string, available: boolean) {
  const { store, account, active } = useDesktopSession();
  const [request, setRequest] = useState<Request>();
  const current = useRef<Request>();
  const lookup = useRef<AbortController>();
  const cancel = useCallback(() => {
    lookup.current?.abort();
    lookup.current = undefined;
    current.current = undefined;
    setRequest(undefined);
  }, []);
  useEffect(() => {
    const hide = () => { if (document.hidden) cancel(); };
    document.addEventListener("visibilitychange", hide);
    return () => {
      document.removeEventListener("visibilitychange", hide);
      cancel();
    };
  }, [scope, account, available, active, cancel]);
  useEffect(() => {
    if (!request) return;
    const timer = setTimeout(cancel, Math.max(0, request.deadline - Date.now()));
    return () => clearTimeout(timer);
  }, [request, cancel]);

  async function route(input: string, speech: boolean, following = false) {
    const command = desktopAdmissionCommand(input);
    const pending = current.current;
    cancel();
    if (command === "stop") return await store.stop() ? "stopped" : "failed";
    if (!available || !command || document.hidden) return "failed";
    const signedIn = account && account.expires > Date.now() && !store.getSnapshot().needsAuthentication;
    if (!signedIn && command !== "start") return "signin";
    const controller = new AbortController();
    lookup.current = controller;
    const visible = () => !controller.signal.aborted && !document.hidden;
    const valid = () => {
      const state = store.getSnapshot();
      return visible() && !!account && account === state.account &&
        account.expires > Date.now() && !state.active && !state.opening && !state.uncertain &&
        !state.needsAuthentication && !state.recoveryRequired;
    };
    if (signedIn && !valid()) return "failed";
    try {
      if (command === "start") {
        const target = await destination(controller.signal);
        if (!visible()) return "failed";
        if (!target) return "unavailable";
        if (!signedIn) return "signin";
        if (store.getSnapshot().desktopCheckDeferred && !await store.recover()) return "failed";
        if (!valid()) return "failed";
        current.current = { ...target, speech, deadline: Date.now() + 15_000 };
        setRequest(current.current);
        return "confirm";
      }
      if (!pending || pending !== request || pending.speech !== speech || (speech && !following) ||
          pending.deadline <= Date.now()) return "failed";
      const target = await destination(controller.signal);
      if (!valid() || pending.deadline <= Date.now() || !target || target.session !== pending.session ||
          target.label !== pending.label || !equals(SurfaceRefSchema, target.ref, pending.ref)) return "failed";
      const opened = await store.open(target.ref, true);
      if (store.getSnapshot().active !== opened || !store.canObserve(opened.ref)) return "failed";
      if (!opened.control || opened.ref.desktopSessionId !== target.session || opened.expires <= Date.now()) {
        await store.stop();
        return "failed";
      }
      return "opened";
    } catch {
      return "failed";
    }
  }
  return { request, route, cancel, controlling: !!active?.control };
}
