import { useLayoutEffect, useRef, useState, type PointerEvent } from "react";
import { GripVertical, Hand, Minus, Plus } from "lucide-react";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import { constrainDesktopView, zoomDesktopView, type DesktopPoint } from "./desktopViewportGeometry";

const fit = { x: 0, y: 0, scale: 1 };
const button = "grid size-10 place-items-center rounded-lg hover:bg-white/15 disabled:opacity-40 aria-pressed:bg-sky-600";
type Contact = PointerEvent<HTMLDivElement>;

// Transform the input element itself so its DOM bounds remain the source of truth for remote input.
export function useSurfaceZoom(key: string | undefined, cancelInput: () => void) {
  const { t } = useTranslation();
  const ref = useRef<HTMLDivElement>(null);
  const [view, setView] = useState(fit);
  const [position, setPosition] = useState({ x: 0, y: 0 });
  const [pan, setPan] = useState(false);
  const contacts = useRef(new Map<number, DesktopPoint>()).current;
  const local = useRef(false);
  const cancel = useRef(cancelInput);
  cancel.current = cancelInput;

  useLayoutEffect(() => {
    setView(fit);
    setPan(false);
    setPosition({ x: 0, y: 0 });
    contacts.clear();
    local.current = false;
    const node = ref.current;
    if (!node || !key) return;
    const wheel = (event: WheelEvent) => {
      if (!event.ctrlKey && !event.metaKey && !panRef.current) return;
      event.preventDefault();
      event.stopPropagation();
      cancel.current();
      const rect = node.getBoundingClientRect();
      if (!rect?.width || !rect.height) return;
      const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? rect.height : 1;
      const anchor = { x: event.clientX - rect.left, y: event.clientY - rect.top };
      setView(current => event.ctrlKey || event.metaKey
        ? zoomDesktopView(rect, rect, current, Math.exp(-event.deltaY * unit * .002), anchor)
        : constrainDesktopView(rect, rect, { ...current, x: current.x - event.deltaX * unit, y: current.y - event.deltaY * unit }));
    };
    node.addEventListener("wheel", wheel, { passive: false, capture: true });
    const resize = typeof ResizeObserver !== "undefined" ? new ResizeObserver(() => {
      const rect = node.getBoundingClientRect();
      setView(current => constrainDesktopView(rect, rect, current));
    }) : undefined;
    resize?.observe(node);
    return () => {
      resize?.disconnect();
      node.removeEventListener("wheel", wheel, true);
    };
  }, [key, contacts]);
  const panRef = useRef(pan);
  panRef.current = pan;

  const measure = () => {
    const [a = fit, b = a] = contacts.values();
    return { center: { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }, distance: Math.max(1, Math.hypot(a.x - b.x, a.y - b.y)) };
  };
  const pointer = (event: Contact) => {
    if (!key) return;
    const id = event.pointerId;
    const rect = event.currentTarget.getBoundingClientRect();
    const point = { x: event.clientX - rect.left, y: event.clientY - rect.top };
    if (event.type === "pointerdown") {
      if (event.target instanceof Element && event.target.closest("button, [data-surface-overlay]")) return;
      if (!pan && event.pointerType !== "touch") return;
      contacts.set(id, point);
      if (pan || contacts.size > 1) {
        local.current = true;
        cancel.current();
      }
      if (local.current || event.target === event.currentTarget) event.currentTarget.setPointerCapture?.(id);
    } else if (!contacts.has(id)) {
      if (pan && event.type === "pointermove" && !(event.target instanceof Element && event.target.closest("[data-surface-overlay]"))) event.stopPropagation();
      return;
    }
    if (local.current) {
      event.preventDefault();
      event.stopPropagation();
    }
    if (event.type === "pointermove") {
      const before = measure();
      contacts.set(id, point);
      const after = measure();
      if (local.current && rect.width && rect.height) {
        setView(current => zoomDesktopView(rect, rect, current, after.distance / before.distance, before.center, after.center));
      }
    } else if (event.type !== "pointerdown") {
      contacts.delete(id);
      if (!contacts.size) local.current = false;
    }
  };
  const zoom = (factor: number) => {
    const rect = ref.current?.getBoundingClientRect();
    if (!rect?.width || !rect.height) return;
    cancel.current();
    setView(current => zoomDesktopView(rect, rect, current, factor, { x: rect.width / 2, y: rect.height / 2 }));
  };
  return {
    handlers: { ref, onPointerDownCapture: pointer, onPointerMoveCapture: pointer, onPointerUpCapture: pointer,
      onPointerCancelCapture: pointer, onLostPointerCapture: pointer, style: { touchAction: key ? "none" : undefined } },
    transform: view.scale === 1 ? undefined : `translate(${view.x}px, ${view.y}px) scale(${view.scale})`,
    controls: key && <div role="group" aria-label={t(strings.desktopViewport.viewControls)}
      data-surface-overlay className="absolute z-10 flex items-center rounded-xl bg-black/80 p-0.5 text-white shadow-md"
      style={{ left: `calc(8px + ${position.x * 100}% - ${position.x * 16}px)`, top: `calc(8px + ${position.y * 100}% - ${position.y * 16}px)`,
        transform: `translate(${-position.x * 100}%, ${-position.y * 100}%)` }}>
      <span title="Drag zoom controls" className="grid h-10 w-8 cursor-grab touch-none select-none place-items-center active:cursor-grabbing"
        onPointerDown={event => event.currentTarget.setPointerCapture?.(event.pointerId)}
        onPointerMove={event => {
          const handle = event.currentTarget;
          const bar = handle.parentElement;
          const rect = ref.current?.getBoundingClientRect();
          if (!handle.hasPointerCapture?.(event.pointerId) || !bar || !rect) return;
          const ratio = (pixel: number, space: number) => Math.min(1, Math.max(0, (pixel - 8) / Math.max(1, space - 16)));
          setPosition({ x: ratio(event.clientX - rect.left - handle.offsetWidth / 2, rect.width - bar.offsetWidth),
            y: ratio(event.clientY - rect.top - bar.offsetHeight / 2, rect.height - bar.offsetHeight) });
        }}><GripVertical size={16} /></span>
      <button type="button" className={button} disabled={view.scale <= 1} aria-label={t(strings.liveScreenInspection.zoomOut)} onClick={() => zoom(1 / 1.5)}><Minus size={17} /></button>
      <button type="button" className="h-10 min-w-12 text-xs tabular-nums" aria-label={t(strings.desktopViewport.fit)} title={t(strings.desktopViewport.fit)}
        onClick={() => { cancel.current(); setView(fit); setPan(false); }}>{view.scale === 1 ? t(strings.desktopViewport.fit) : Math.round(view.scale * 100) + "%"}</button>
      <button type="button" className={button} disabled={view.scale >= 4} aria-label={t(strings.liveScreenInspection.zoomIn)} onClick={() => zoom(1.5)}><Plus size={17} /></button>
      <button type="button" className={button} aria-pressed={pan} aria-label={t(strings.liveScreenInspection.panLiveScreen)} title={t(strings.liveScreenInspection.panLiveScreen)}
        onClick={() => { if (!pan && view.scale === 1) zoom(1.5); else cancel.current(); setPan(!pan); }}><Hand size={17} /></button>
    </div>,
  };
}
