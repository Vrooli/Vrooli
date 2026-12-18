import { useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { Size, Surface } from "../api/surfaces";
import { onOperatorChange, useOperatorScope } from "../app/operator";
import type { Quality, Timing } from "../app/preferences";
import { usePresenter } from "./usePresenter";
import { watchFrames, type BitmapCodec, type FrameMode } from "./frames";

interface ViewState {
  mode?: FrameMode;
  codec?: BitmapCodec;
  size?: Size;
  error?: unknown;
  needsSharing?: boolean;
}

export function useViewer(surface: Surface, quality: Quality, interval: Timing, paused = false) {
  const { id, capabilities, availability } = surface;
  const canvas = useRef<HTMLCanvasElement>(null);
  const [view, setView] = useState<ViewState>({});
  const [epoch, setEpoch] = useState(0);
  const painted = useRef<{ size: Size; revision?: string }>();
  const scope = useOperatorScope();
  const desktop = surface.kind === "desktop";
  const blocked =
    desktop &&
    (!scope || surface.can_observe === false || surface.lock_state === "locked" || surface.screen_state === "off");
  const desktopTurn = desktop ? JSON.stringify([surface.driver, surface.control_id]) : "";
  // An approved desktop turn is already being watched. Keep the signed
  // stream alive until takeover, visibility loss or revocation.
  const sharing = desktop && surface.driver === "agent";
  const portal = desktop && surface.desktop_portal === true && !sharing;
  const request = useRef<string>();
  const cadence = quality === "still" ? interval : (surface.snapshot_interval_ms ?? interval);
  const revisionRequired = (desktop && capabilities.includes("input")) || capabilities.includes("frame-revision");
  const counters = useRef({ bytes: 0, count: 0, fps: 0 });
  const reviewing = desktop && !!surface.pending_agent && capabilities.includes("request-turn");
  const supports = !sharing && !reviewing && capabilities.includes("frame");
  const jpeg = capabilities.includes("frame-stream");
  const avc = capabilities.includes("h264-stream");
  const modes = useMemo((): FrameMode[] => {
    if (paused || blocked || availability !== "ready") return [];
    if (quality === "still" && supports) return ["frame"];
    const available: FrameMode[] = [];
    if (avc && window.isSecureContext && typeof VideoDecoder !== "undefined") available.push("h264-stream");
    if (jpeg) available.push("frame-stream");
    if (supports) available.push("frame");
    return available;
  }, [availability, avc, blocked, jpeg, paused, quality, supports]);

  const presenter = usePresenter(view.size);

  const refresh = useCallback(() => {
    painted.current = undefined;
    setView({});
    setEpoch((n) => n + 1);
  }, []);

  // A user can request one desktop prompt for this exact target and control turn.
  // Reconciliation and transport refreshes may clear frames but never reopen a prompt.
  const requestScreen = useCallback(() => {
    if (portal) request.current = JSON.stringify([id, desktopTurn]);
    refresh();
  }, [desktopTurn, id, portal, refresh]);

  // An ownership change invalidates the prior display before new input can run.
  useLayoutEffect(() => {
    const allowed = request.current === JSON.stringify([id, desktopTurn]);
    request.current = undefined;
    if (portal && !allowed) {
      setView({ needsSharing: true });
      return;
    }
    setView({});
    const target = canvas.current;
    const ctx = target?.getContext("2d", { alpha: false });
    if (!target || !ctx || !modes.length) return;
    let previous: ViewState = {};
    let since = performance.now();
    let baseline = 0;
    counters.current = { bytes: 0, count: 0, fps: 0 };
    const reset = (error?: unknown) => {
      painted.current = undefined;
      previous = { error };
      setView(previous);
      ctx.clearRect(0, 0, target.width, target.height);
    };
    const stop = watchFrames(
      id,
      modes,
      {
        paint(mode, image, size, bytes, frameRevision, codec) {
          if (revisionRequired && !frameRevision) throw new Error("Missing frame revision.");
          const width = "displayWidth" in image ? image.displayWidth : image.width;
          const height = "displayHeight" in image ? image.displayHeight : image.height;
          if (target.width !== width) target.width = width;
          if (target.height !== height) target.height = height;
          ctx.drawImage(image, 0, 0);
          const stats = counters.current;
          stats.bytes += bytes;
          stats.count++;
          const now = performance.now();
          if (now - since > 1000) {
            stats.fps = Math.round(((stats.count - baseline) * 10000) / (now - since)) / 10;
            since = now;
            baseline = stats.count;
          }
          painted.current = { size, revision: frameRevision };
          if (
            previous.mode !== mode ||
            previous.codec !== codec ||
            previous.size?.width !== size.width ||
            previous.size.height !== size.height
          ) {
            previous = { mode, size, codec };
            setView(previous);
          }
        },
        stale: reset,
        paused() {
          reset();
          if (portal) setView({ needsSharing: true });
        },
      },
      { interval: cadence, portal, desktop },
    );
    const retire = () => {
      painted.current = undefined;
      stop();
      ctx.clearRect(0, 0, target.width, target.height);
    };
    // Invalidate the old pixels and input before React mounts a new workspace.
    const unsubscribe = revisionRequired ? onOperatorChange(retire) : undefined;
    return () => {
      unsubscribe?.();
      retire();
    };
  }, [id, modes, epoch, cadence, desktop, desktopTurn, revisionRequired, portal]);

  const observable = !blocked && (supports || jpeg || avc);
  const available = !paused && !blocked && availability === "ready";
  const ready = available && (!observable || !!view.mode);
  const driving =
    desktop && surface.driver === "human" && !!surface.control_id && surface.can_control !== false && revisionRequired;
  const canSend = useCallback(
    () =>
      available &&
      !document.hidden &&
      (desktop ? driving && !!painted.current?.revision : !observable || !!painted.current),
    [available, desktop, driving, observable],
  );
  return {
    canvas,
    ...presenter,
    view,
    counters,
    refresh,
    requestScreen,
    observable,
    ready,
    // A portal can be claimed before sharing so one chooser suffices.
    // Commands still need the current signed, painted frame.
    canAcquire: (sharing && !!scope) || ready || (available && portal && !!view.needsSharing),
    canSend,
    painted,
    supported: !!modes.length,
  };
}
export type Viewer = ReturnType<typeof useViewer>;
