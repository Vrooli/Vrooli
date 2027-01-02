import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { KeyboardEvent, PointerEvent, ReactNode } from "react";
import { Hand, Minus, Plus } from "lucide-react";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import {
  constrainDesktopView, desktopFrameBounds, desktopFrameSize, desktopPresetView,
  keepDesktopCursorVisible, mapViewportPoint, projectViewportPoint, zoomDesktopView,
  type DesktopFitMode, type DesktopPoint, type ViewportTransform,
} from "./desktopViewportGeometry";
import {
  DesktopTouchGesture, desktopDoubleTapMs, desktopLongPressMs, isDesktopDoubleTap,
  type DesktopInputMode, type DesktopTouchAction,
} from "./desktopTouchGesture";
import type { SurfaceSize } from "./remoteSurface";
import { isWorkspaceNavigationKey } from "./workspaceSurfaceContract";

export type { DesktopInputMode } from "./desktopTouchGesture";

type DesktopButton = "left" | "middle" | "right";
type DesktopPointer = DesktopPoint & { type: "pointer"; phase: "move" | "down" | "up"; button: DesktopButton };
type DesktopWheel = DesktopPoint & { type: "wheel"; deltaX: number; deltaY: number };
export type DesktopViewportInput = DesktopPointer | DesktopWheel;

interface RemoteSurfaceViewportProps {
  frame?: string;
  mediaStream?: MediaStream;
  frameSize?: SurfaceSize;
  viewportSize?: SurfaceSize;
  mode: DesktopInputMode;
  controller: boolean;
  interactionKey?: string;
  onInput?: (event: DesktopViewportInput) => void;
  onKeyInput?: (event: KeyboardEvent<HTMLDivElement>) => void;
  onReleaseInput?: () => void;
  onInteract?: (phase: "pointerdown" | "pointerup" | "wheel" | "keyboard") => void;
  className?: string;
  loupe?: boolean;
  renderTrackpad?: (trackpad: ReactNode) => ReactNode;
  children?: ReactNode;
}

type GestureOrigin = "screen" | "trackpad";
const defaultFrame = { width: 1920, height: 1080 };
const viewButtons: DesktopFitMode[] = ["fit", "fill", "actual"];
const viewButton = "grid min-h-8 min-w-8 place-items-center rounded px-2 text-xs font-medium hover:bg-white/15 focus-visible:outline focus-visible:outline-2 focus-visible:outline-sky-300 disabled:opacity-40";
const isSize = (size?: SurfaceSize): size is SurfaceSize =>
  Boolean(size && Number.isFinite(size.width) && Number.isFinite(size.height) && size.width > 0 && size.height > 0);
const buttonName = (button: number): DesktopButton => button === 2 ? "right" : button === 1 ? "middle" : "left";
const boundedPoint = ({ x, y }: DesktopPoint, display: SurfaceSize) => ({
  x: Math.max(0, Math.min(display.width - 1, x)), y: Math.max(0, Math.min(display.height - 1, y)),
});

export function RemoteSurfaceViewport({
  frame, mediaStream, frameSize, viewportSize, mode, controller, interactionKey, onInput, onKeyInput, onReleaseInput, onInteract,
  className, loupe, renderTrackpad, children,
}: RemoteSurfaceViewportProps) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string) => string;
  const screenRef = useRef<HTMLDivElement>(null);
  const trackpadRef = useRef<HTMLDivElement>(null);
  const videoRef = useRef<HTMLVideoElement>(null);
  const imageRef = useRef<HTMLImageElement>(null);
  const loupeRef = useRef<HTMLCanvasElement>(null);
  const [screen, setScreen] = useState<SurfaceSize>({ width: 0, height: 0 });
  const [naturalSize, setNaturalSize] = useState<SurfaceSize>();
  const [viewState, setViewState] = useState<{ preset: DesktopFitMode; custom?: ViewportTransform }>({ preset: "fit" });
  const [pan, setPan] = useState(false);
  const [cursorPosition, setCursor] = useState<DesktopPoint>();
  const [tap, setTap] = useState<DesktopPoint>();
  const cursorRef = useRef<DesktopPoint>();
  const [gesture] = useState(() => new DesktopTouchGesture());
  const origin = useRef<GestureOrigin>();
  const longPress = useRef<ReturnType<typeof setTimeout>>();
  const settlePair = useRef<number>();
  const tapFeedback = useRef<ReturnType<typeof setTimeout>>();
  const pendingTap = useRef<{ point: DesktopPoint; target?: DesktopPoint; timer: ReturnType<typeof setTimeout> }>();
  const mouse = useRef<{ id: number; point: DesktopPoint; button?: DesktopButton; pan: boolean; interactionKey?: string }>();
  const pendingMove = useRef<{ event: DesktopPointer; frame: number }>();
  const inputRef = useRef({ controller, onInput, onReleaseInput, interactionKey });
  inputRef.current = { controller, onInput, onReleaseInput, interactionKey };

  const source = isSize(frameSize) ? frameSize : isSize(naturalSize) ? naturalSize : undefined;
  const display = isSize(viewportSize) ? viewportSize : source ?? defaultFrame;
  const framePixels = desktopFrameSize(source ?? display, display);
  const view = useRef<ViewportTransform>({ x: 0, y: 0, scale: 1 });
  if (isSize(screen)) {
    view.current = viewState.custom
      ? constrainDesktopView(screen, framePixels, viewState.custom)
      : desktopPresetView(screen, framePixels, viewState.preset);
  }
  const bounds = desktopFrameBounds(screen, framePixels, view.current);
  const displayCenter = { x: Math.floor(display.width / 2), y: Math.floor(display.height / 2) };
  const cursor = controller && (cursorPosition || mode === "trackpad")
    ? boundedPoint(cursorPosition ?? displayCenter, display)
    : undefined;
  const cursorOnScreen = cursor ? projectViewportPoint(cursor, bounds, display) : undefined;
  const tapOnScreen = controller && tap ? projectViewportPoint(tap, bounds, display) : undefined;

  const send = useCallback((event: DesktopViewportInput) => {
    if (inputRef.current.controller) inputRef.current.onInput?.(event);
  }, []);

  const cancelPendingPointerMove = useCallback(() => {
    const pending = pendingMove.current;
    if (pending) cancelAnimationFrame(pending.frame);
    pendingMove.current = undefined;
    return pending?.event;
  }, []);

  const movePointer = (point: DesktopPoint) => {
    cursorRef.current = point;
    setCursor(point);
    const event: DesktopPointer = { type: "pointer", phase: "move", button: "left", x: Math.round(point.x), y: Math.round(point.y) };
    if (pendingMove.current) {
      pendingMove.current.event = event;
      return;
    }
    pendingMove.current = { event, frame: requestAnimationFrame(() => {
      const latest = pendingMove.current?.event;
      pendingMove.current = undefined;
      if (latest) send(latest);
    }) };
  };

  const cancelTap = useCallback(() => {
    const pending = pendingTap.current;
    if (pending) clearTimeout(pending.timer);
    pendingTap.current = undefined;
    return pending?.target;
  }, []);

  const cancelGestures = useCallback(() => {
    clearTimeout(longPress.current);
    if (settlePair.current !== undefined) cancelAnimationFrame(settlePair.current);
    settlePair.current = undefined;
    cancelTap();
    cancelPendingPointerMove();
    gesture.cancel();
    origin.current = undefined;
    const held = mouse.current;
    mouse.current = undefined;
    if (held?.button && held.interactionKey === inputRef.current.interactionKey) {
      send({ type: "pointer", phase: "up", button: held.button, ...held.point });
    }
  }, [cancelPendingPointerMove, cancelTap, gesture, send]);

  const releaseInput = useCallback(() => {
    cancelGestures();
    inputRef.current.onReleaseInput?.();
  }, [cancelGestures]);

  useEffect(() => {
    const node = screenRef.current;
    if (!node) return;
    const measure = () => {
      const { width, height } = node.getBoundingClientRect();
      setScreen((previous) => previous.width === width && previous.height === height ? previous : { width, height });
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const resize = new ResizeObserver(measure);
    resize.observe(node);
    return () => resize.disconnect();
  }, []);

  useEffect(() => {
    if (videoRef.current) videoRef.current.srcObject = mediaStream ?? null;
  }, [frame, mediaStream]);

  useLayoutEffect(() => {
    cancelGestures();
    setTap(undefined);
  }, [mode, pan, controller, interactionKey, display.width, display.height, framePixels.height, cancelGestures]);

  useEffect(() => {
    const visibility = () => { if (document.visibilityState === "hidden") releaseInput(); };
    window.addEventListener("blur", releaseInput);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      window.removeEventListener("blur", releaseInput);
      document.removeEventListener("visibilitychange", visibility);
      clearTimeout(tapFeedback.current);
      releaseInput();
    };
  }, [releaseInput]);

  useEffect(() => {
    const canvas = loupeRef.current;
    if (!loupe || !canvas) return;
    const context = canvas.getContext("2d");
    if (!context) return;
    let id = 0;
    const paint = () => {
      const image = imageRef.current;
      const video = videoRef.current;
      const media = image ?? video;
      const width = image?.naturalWidth || video?.videoWidth || 0;
      const height = image?.naturalHeight || video?.videoHeight || 0;
      const point = cursorRef.current ?? { x: display.width / 2, y: display.height / 2 };
      if (media && width && height && (!video || video.readyState >= 2)) {
        const crop = Math.max(1, Math.round(64 * width / display.width));
        const x = Math.max(0, Math.min(width - crop, point.x * width / display.width - crop / 2));
        const y = Math.max(0, Math.min(height - crop, point.y * height / display.height - crop / 2));
        context.drawImage(media, x, y, Math.min(width, crop), Math.min(height, crop), 0, 0, canvas.width, canvas.height);
      }
      id = requestAnimationFrame(paint);
    };
    paint();
    return () => cancelAnimationFrame(id);
  }, [loupe, display.width, display.height]);

  const localPoint = (event: { clientX: number; clientY: number }): DesktopPoint => {
    const rect = screenRef.current!.getBoundingClientRect();
    return { x: event.clientX - rect.left, y: event.clientY - rect.top };
  };
  const mapPoint = (point: DesktopPoint, clamp = false) => {
    if (!isSize(screen) || !source && !isSize(viewportSize)) return undefined;
    return mapViewportPoint(point, screen, framePixels, view.current, display, clamp);
  };
  const cursorTarget = () => boundedPoint(cursorRef.current ?? displayCenter, display);
  const validInput = controller && Boolean(source || isSize(viewportSize));
  const readMediaSize = (width: number, height: number) => {
    setNaturalSize((previous) => previous?.width === width && previous.height === height ? previous : { width, height });
  };

  const applyView = (next: ViewportTransform) => {
    view.current = next;
    setViewState((state) => ({ ...state, custom: next }));
  };
  const zoom = (factor: number, anchor: DesktopPoint, destination = anchor) => {
    if (isSize(screen) && Number.isFinite(factor) && factor > 0) {
      applyView(zoomDesktopView(screen, framePixels, view.current, factor, anchor, destination));
    }
  };
  const center = { x: screen.width / 2, y: screen.height / 2 };
  const panBy = (delta: DesktopPoint) => applyView(constrainDesktopView(screen, framePixels, {
    scale: view.current.scale,
    x: view.current.x + delta.x,
    y: view.current.y + delta.y,
  }));
  const flash = (point: DesktopPoint) => {
    clearTimeout(tapFeedback.current);
    setTap(point);
    tapFeedback.current = setTimeout(() => setTap(undefined), 400);
  };
  const click = (point: DesktopPoint, button: DesktopButton) => {
    const move = cancelPendingPointerMove();
    if (move) send(move);
    const target = { x: Math.round(point.x), y: Math.round(point.y) };
    cursorRef.current = target;
    setCursor(target);
    send({ type: "pointer", phase: "down", button, ...target });
    send({ type: "pointer", phase: "up", button, ...target });
    flash(target);
  };
  const scroll = (point: DesktopPoint, deltaX: number, deltaY: number) => {
    if (!deltaX && !deltaY) return;
    const move = cancelPendingPointerMove();
    if (move) send(move);
    send({ type: "wheel", x: Math.round(point.x), y: Math.round(point.y), deltaX, deltaY });
  };

  const tapScreen = (point: DesktopPoint, target?: DesktopPoint) => {
    if (pendingTap.current && isDesktopDoubleTap(pendingTap.current.point, point)) {
      cancelTap();
      const fitScale = desktopPresetView(screen, framePixels, "fit").scale;
      const detailScale = Math.max(1, fitScale * 2);
      if (view.current.scale >= detailScale - .01) setViewState({ preset: "fit" });
      else zoom(detailScale / view.current.scale, point);
      return;
    }
    const earlier = cancelTap();
    if (earlier) click(earlier, "left");
    const timer = setTimeout(() => {
      pendingTap.current = undefined;
      if (target) click(target, "left");
    }, desktopDoubleTapMs);
    pendingTap.current = { point, target, timer };
  };

  useEffect(() => {
    const node = screenRef.current;
    if (!node) return;
    const trackpadNode = trackpadRef.current;
    const handleWheel = (event: globalThis.WheelEvent) => {
      onInteract?.("wheel");
      const point = localPoint(event);
      const fromTrackpad = event.currentTarget === trackpadNode;
      const multiplier = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? screen.height : 1;
      if (event.ctrlKey || event.metaKey) {
        event.preventDefault();
        cancelGestures();
        zoom(Math.exp(-event.deltaY * multiplier * .002), fromTrackpad ? cursorOnScreen ?? center : point);
      } else if (pan && !fromTrackpad) {
        event.preventDefault();
        panBy({ x: -event.deltaX * multiplier, y: -event.deltaY * multiplier });
      } else if (validInput) {
        const target = fromTrackpad ? cursorTarget() : mapPoint(point);
        if (!target) return;
        event.preventDefault();
        scroll(target, event.deltaX * multiplier, event.deltaY * multiplier);
      }
    };
    node.addEventListener("wheel", handleWheel, { passive: false });
    trackpadNode?.addEventListener("wheel", handleWheel, { passive: false });
    return () => {
      node.removeEventListener("wheel", handleWheel);
      trackpadNode?.removeEventListener("wheel", handleWheel);
    };
  });

  const handleTouch = (action: DesktopTouchAction, from: GestureOrigin) => {
    if (action.type === "zoom") {
      cancelTap();
      if (from === "screen") zoom(action.factor, action.anchor, action.destination);
      else zoom(action.factor, cursorOnScreen ?? center);
    } else if (action.type === "pan") {
      cancelTap();
      panBy(action.delta);
    } else if (action.type === "tap" && from === "screen") {
      const target = validInput && !pan
        ? mode === "trackpad" ? cursorTarget() : mapPoint(action.point)
        : undefined;
      tapScreen(action.point, target);
    } else if (validInput) {
      if (action.type === "pointer") {
        cancelTap();
        const current = cursorTarget();
        const scale = Math.max(.55, view.current.scale);
        const speed = Math.min(2.5, 1 + Math.hypot(action.delta.x, action.delta.y) / 24);
        const target = boundedPoint({
          x: current.x + action.delta.x * speed / scale,
          y: current.y + action.delta.y * speed / scale,
        }, display);
        movePointer(target);
        if (isSize(screen)) applyView(keepDesktopCursorVisible(screen, framePixels, display, view.current, target));
      } else if (action.type === "scroll") {
        cancelTap();
        const target = mode === "scroll" && from === "screen" ? mapPoint(action.point) : cursorTarget();
        if (target) scroll(target, -action.delta.x, -action.delta.y);
      } else if (action.type === "tap" || action.type === "rightClick") {
        const target = from === "trackpad" || mode === "trackpad" ? cursorTarget() : mapPoint(action.point);
        if (!target) return;
        cancelTap();
        click(target, action.type === "rightClick" ? "right" : "left");
      }
    }
  };

  const pointerDown = (event: PointerEvent<HTMLDivElement>, from: GestureOrigin) => {
    if (event.target instanceof Element && event.target.closest("button")) return;
    onInteract?.("pointerdown");
    if (gesture.count && origin.current !== from) return;
    if (event.currentTarget.tabIndex >= 0) event.currentTarget.focus({ preventScroll: true });
    const point = localPoint(event);
    const local = from === "screen" && (pan || !validInput);
    if (event.pointerType === "touch" || from === "trackpad") {
      if (mouse.current) return;
      clearTimeout(longPress.current);
      const inputMode = local ? "pan" : from === "trackpad" ? "trackpad" : mode;
      gesture.begin(event.pointerId, point, inputMode);
      origin.current = from;
      if (gesture.count > 1) cancelTap();
      if (gesture.count === 1 && validInput && inputMode !== "pan") {
        longPress.current = setTimeout(() => {
          const action = gesture.longPress();
          if (action) handleTouch(action, from);
        }, desktopLongPressMs);
      }
    } else {
      if (mouse.current || gesture.count || event.button > 2) return;
      const target = local ? undefined : mapPoint(point);
      if (!local && !target) return;
      cancelTap();
      const button = target ? buttonName(event.button) : undefined;
      mouse.current = { id: event.pointerId, point: target ?? point, button, pan: local, interactionKey };
      if (target && button) {
        cancelPendingPointerMove();
        cursorRef.current = target;
        setCursor(target);
        send({ type: "pointer", phase: "down", button, ...target });
        flash(target);
      }
    }
    event.currentTarget.setPointerCapture?.(event.pointerId);
  };

  const pointerMove = (event: PointerEvent<HTMLDivElement>, from: GestureOrigin) => {
    if (event.target instanceof Element && event.target.closest("button")) return;
    const point = localPoint(event);
    if (event.pointerType === "touch" || from === "trackpad") {
      if (origin.current !== from) return;
      const action = gesture.move(event.pointerId, point);
      if (action) {
        clearTimeout(longPress.current);
        handleTouch(action, from);
      } else if (gesture.awaitingPair && settlePair.current === undefined) {
        // Browsers emit separate pointer events for both contacts in one touch sample.
        settlePair.current = requestAnimationFrame(() => {
          settlePair.current = undefined;
          const anchored = gesture.settlePair();
          if (anchored) handleTouch(anchored, from);
        });
      }
      return;
    }
    const held = mouse.current;
    if (held?.id === event.pointerId && held.pan) {
      panBy({ x: point.x - held.point.x, y: point.y - held.point.y });
      held.point = point;
    } else if (validInput && !pan && (!held || held.id === event.pointerId)) {
      const target = mapPoint(point, Boolean(held));
      if (!target) return;
      if (held) held.point = target;
      movePointer(target);
    }
  };

  const pointerEnd = (event: PointerEvent<HTMLDivElement>, from: GestureOrigin) => {
    onInteract?.("pointerup");
    if (event.pointerType === "touch" || from === "trackpad") {
      if (origin.current !== from) return;
      clearTimeout(longPress.current);
      if (settlePair.current !== undefined) cancelAnimationFrame(settlePair.current);
      settlePair.current = undefined;
      const action = gesture.end(event.pointerId, localPoint(event));
      if (!gesture.count) origin.current = undefined;
      if (action) handleTouch(action, from);
    } else {
      const held = mouse.current;
      if (held?.id !== event.pointerId) return;
      mouse.current = undefined;
      if (!held.button) return;
      const target = mapPoint(localPoint(event), true) ?? held.point;
      const move = cancelPendingPointerMove();
      if (move) send(move);
      cursorRef.current = target;
      setCursor(target);
      send({ type: "pointer", phase: "up", button: held.button, ...target });
    }
  };

  const keyInput = (event: KeyboardEvent<HTMLDivElement>) => {
    onInteract?.("keyboard");
    if (event.key === "Escape") {
      if (event.type === "keydown") event.currentTarget.blur();
      return;
    }
    if (!controller || !onKeyInput || isWorkspaceNavigationKey(event)) return;
    event.preventDefault();
    event.stopPropagation();
    onKeyInput(event);
  };

  const inputHandlers = (from: GestureOrigin) => ({
    onPointerDown: (event: PointerEvent<HTMLDivElement>) => pointerDown(event, from),
    onPointerMove: (event: PointerEvent<HTMLDivElement>) => pointerMove(event, from),
    onPointerUp: (event: PointerEvent<HTMLDivElement>) => pointerEnd(event, from),
    onPointerCancel: cancelGestures,
    onLostPointerCapture: (event: PointerEvent<HTMLDivElement>) => {
      if (mouse.current?.id === event.pointerId || (gesture.has(event.pointerId) && origin.current === from)) cancelGestures();
    },
    onContextMenu: (event: React.MouseEvent<HTMLDivElement>) => event.preventDefault(),
    onKeyDown: keyInput,
    onKeyUp: keyInput,
    onBlur: releaseInput,
  });

  const trackpad = <div
    ref={trackpadRef}
    {...inputHandlers("trackpad")}
    className="grid min-h-20 select-none content-center justify-items-center rounded-xl border border-white/10 bg-white/[.035] px-4 py-3 text-center text-xs text-app-muted focus-visible:outline focus-visible:outline-2 focus-visible:outline-sky-300"
    aria-label="Desktop trackpad"
    role="group"
    tabIndex={controller ? 0 : -1}
    style={{ touchAction: "none" }}
  >
    <span className="font-medium text-app-text">{t(strings.desktopViewport.trackpad)}</span>
    <span>{t(strings.desktopViewport.trackpadInstructions)}</span>
  </div>;

  return <>
    <div className={`relative isolate min-h-0 min-w-0 overflow-hidden rounded-xl bg-black ${className ?? "aspect-video"}`}>
      <div
        ref={screenRef}
        {...inputHandlers("screen")}
        data-testid="remote-desktop-screen"
        aria-label="Remote desktop screen"
        role="group"
        tabIndex={controller ? 0 : -1}
        style={{ touchAction: "none" }}
        className={`absolute inset-0 overflow-hidden select-none outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-sky-300 ${pan ? "cursor-grab active:cursor-grabbing" : validInput ? "cursor-crosshair" : ""}`}
      >
        <div className="pointer-events-none absolute select-none" style={isSize(screen) ? bounds : { inset: 0 }}>
          {frame ? <img
            ref={imageRef}
            src={frame}
            alt={t(strings.desktopViewport.selectedDisplay)}
            draggable={false}
            className="h-full w-full object-contain"
            onLoad={({ currentTarget }) => readMediaSize(currentTarget.naturalWidth, currentTarget.naturalHeight)}
          /> : <video
            ref={videoRef}
            aria-label={t(strings.desktopViewport.selectedDisplay)}
            draggable={false}
            className="h-full w-full object-contain"
            onLoadedMetadata={({ currentTarget }) => readMediaSize(currentTarget.videoWidth, currentTarget.videoHeight)}
            onResize={({ currentTarget }) => readMediaSize(currentTarget.videoWidth, currentTarget.videoHeight)}
            playsInline
            autoPlay
            muted
          />}
        </div>
        {cursorOnScreen && <div aria-hidden="true" className="pointer-events-none absolute z-10 size-3 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-white bg-sky-500 shadow-[0_0_0_1px_#000]" style={{ left: cursorOnScreen.x, top: cursorOnScreen.y }} />}
        {tapOnScreen && <div aria-hidden="true" className="pointer-events-none absolute z-10 size-7 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-white shadow-[0_0_0_1px_#000]" style={{ left: tapOnScreen.x, top: tapOnScreen.y }} />}
      </div>
      {children}
      {loupe && <canvas aria-label={t(strings.desktopViewport.magnifiedArea)} role="img" width={128} height={128} ref={loupeRef} className="pointer-events-none absolute right-2 top-2 size-24 rounded-xl border border-white/70 bg-black shadow-md sm:size-32" />}
      <div role="group" aria-label={t(strings.desktopViewport.viewControls)} className="absolute bottom-2 left-2 z-10 flex items-center gap-px rounded-lg bg-black/75 p-0.5 text-white shadow-md backdrop-blur-sm">
        {viewButtons.map((preset) => <button key={preset} type="button" className={`${viewButton} aria-pressed:bg-white/20`} aria-pressed={!viewState.custom && viewState.preset === preset} onClick={() => { cancelGestures(); setViewState({ preset }); }}>{preset === "actual" ? "100%" : t(preset === "fit" ? strings.desktopViewport.fit : strings.desktopViewport.fill)}</button>)}
        <button type="button" aria-label={t(strings.liveScreenInspection.zoomOut)} className={viewButton} onClick={() => { cancelGestures(); zoom(1 / 1.3, center); }}><Minus aria-hidden="true" size={14} /></button>
        <span className="min-w-[3ch] px-0.5 text-center text-xs tabular-nums" aria-label={t(strings.desktopViewport.zoomLevel)}>{Math.round(view.current.scale * 100)}%</span>
        <button type="button" aria-label={t(strings.liveScreenInspection.zoomIn)} className={viewButton} onClick={() => { cancelGestures(); zoom(1.3, center); }}><Plus aria-hidden="true" size={14} /></button>
        <button type="button" aria-label={t(strings.desktopViewport.panView)} title={t(strings.desktopViewport.panView)} aria-pressed={pan} className={`${viewButton} aria-pressed:bg-white/20`} onClick={() => setPan((previous) => !previous)}><Hand aria-hidden="true" size={14} /></button>
      </div>
    </div>
    {renderTrackpad ? renderTrackpad(trackpad) : mode === "trackpad" && trackpad}
  </>;
}
