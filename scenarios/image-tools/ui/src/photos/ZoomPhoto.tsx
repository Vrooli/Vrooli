import { useCallback, useEffect, useRef, useState, type PointerEvent } from "react";
import { Minus, Plus, RotateCcw } from "lucide-react";
import { useWords } from "../app/words";
import { IconButton } from "../app/controls";

import { center, distance, fit, zoomAround, canUseViewerKeys, type Point } from "./zoom";

export function ZoomPhoto({
  src,
  name,
  swipe,
  loaded,
}: {
  src: string;
  name: string;
  swipe: (delta: number) => void;
  loaded: (w: number, h: number) => void;
}) {
  const w = useWords();
  const photo = useRef<HTMLImageElement>(null);
  const box = useRef<HTMLDivElement>(null);
  const contacts = useRef(new Map<number, Point>());
  const tap = useRef<{ p: Point; t: number }>();
  const start = useRef<Point>();
  const [pos, move] = useState(fit);
  const [image, report] = useState<"opening" | "ready" | "unavailable">("opening");
  const [again, reload] = useState(0);
  const zoom = useCallback((factor: number, point = center, pan = center) => {
    const img = photo.current,
      frame = box.current;
    if (!img || !frame || !img.offsetWidth) return;
    const pixel = img.naturalWidth / img.offsetWidth;
    move((old) => {
      const wanted = factor === 0 ? (old.k === 1 ? Math.max(pixel, 2) : 1) : old.k * factor;
      const k = Math.max(1, Math.min(Math.max(8, pixel), wanted));
      if (k === 1) return fit;
      return zoomAround(
        old,
        k,
        point,
        pan,
        Math.max(0, (img.offsetWidth * k - frame.clientWidth) / 2),
        Math.max(0, (img.offsetHeight * k - frame.clientHeight) / 2),
      );
    });
  }, []);
  useEffect(() => {
    function wheel(e: WheelEvent) {
      if (!box.current || e.metaKey) return;
      e.preventDefault();
      const r = box.current.getBoundingClientRect();
      zoom(Math.exp(-e.deltaY * 0.0025), {
        x: e.clientX - r.left - r.width / 2,
        y: e.clientY - r.top - r.height / 2,
      });
    }
    function keys(e: KeyboardEvent) {
      if (!canUseViewerKeys(e)) return;
      if (["+", "=", "-", "0", "1"].includes(e.key)) {
        e.preventDefault();
        if (e.key === "0") move(fit);
        else if (e.key === "1" && photo.current) {
          const img = photo.current;
          move({ ...center, k: Math.max(1, img.naturalWidth / (img.offsetWidth || 1)) });
        } else zoom(e.key === "-" ? 0.8 : 1.25);
      }
    }
    const frame = box.current;
    frame?.addEventListener("wheel", wheel, { passive: false });
    window.addEventListener("keydown", keys);
    return () => {
      frame?.removeEventListener("wheel", wheel);
      window.removeEventListener("keydown", keys);
    };
  }, [zoom]);
  function relative(e: PointerEvent<HTMLDivElement>) {
    const rect = e.currentTarget.getBoundingClientRect();
    return { x: e.clientX - rect.x - rect.width / 2, y: e.clientY - rect.y - rect.height / 2 };
  }
  function down(e: PointerEvent<HTMLDivElement>) {
    if (e.button !== 0) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    const point = relative(e);
    start.current = contacts.current.size ? undefined : point;
    contacts.current.set(e.pointerId, point);
  }
  function drag(e: PointerEvent<HTMLDivElement>) {
    const points = contacts.current;
    const last = points.get(e.pointerId);
    if (!last) return;
    const now = relative(e);
    points.set(e.pointerId, now);
    const other = [...points].find(([id]) => id !== e.pointerId)?.[1];
    if (other) zoom(distance(now, other) / Math.max(1, distance(last, other)), other);
    else if (pos.k > 1) zoom(1, center, { x: now.x - last.x, y: now.y - last.y });
  }
  function up(e: PointerEvent<HTMLDivElement>) {
    if (!contacts.current.delete(e.pointerId) || !start.current) return;
    const point = relative(e),
      first = start.current;
    start.current = undefined;
    if (distance(point, first) < 10) {
      if (tap.current && Date.now() - tap.current.t < 330 && distance(tap.current.p, point) < 32) {
        tap.current = undefined;
        zoom(0, point);
      } else tap.current = { p: point, t: Date.now() };
    } else if (pos.k === 1 && Math.abs(point.x - first.x) > Math.max(48, Math.abs(point.y - first.y) * 1.4))
      swipe(point.x < first.x ? 1 : -1);
  }
  return (
    <>
      <div
        className="tz-zoom"
        ref={box}
        data-in={pos.k > 1}
        onPointerDown={down}
        onPointerMove={drag}
        onPointerUp={up}
        onPointerCancel={() => {
          contacts.current.clear();
          start.current = undefined;
        }}
      >
        {image === "opening" && (
          <span role="status" className="tz-media-wait">
            {w("Opening…")}
          </span>
        )}
        {image !== "unavailable" && (
          <img
            ref={photo}
            key={again}
            alt={name}
            draggable={false}
            src={src}
            style={{ transform: ["translate(", pos.x, "px,", pos.y, "px) scale(", pos.k, ")"].join("") }}
            onLoad={(e) => {
              const img = e.currentTarget;
              img.style.setProperty("--ratio", String(img.naturalWidth / img.naturalHeight));
              report("ready");
              loaded(img.naturalWidth, img.naturalHeight);
            }}
            onError={() => report("unavailable")}
          />
        )}
      </div>
      {image === "unavailable" && (
        <div className="tz-view-failed" role="alert">
          <p>{w("Couldn’t open this file. Check the drive and try again.")}</p>
          <button
            className="solid"
            onClick={() => {
              report("opening");
              reload(again + 1);
            }}
          >
            {w("Try again")}
          </button>
        </div>
      )}
      {pos.k > 1 && (
        <div className="tz-magnification">
          <IconButton label={w("Zoom out")} onClick={() => zoom(0.8)}>
            <Minus size={17} />
          </IconButton>
          <span>{Math.round(pos.k * 100)}%</span>
          <IconButton label={w("Zoom in")} onClick={() => zoom(1.25)}>
            <Plus size={17} />
          </IconButton>
          <IconButton label={w("Fit photo")} onClick={() => move(fit)}>
            <RotateCcw size={17} />
          </IconButton>
        </div>
      )}
    </>
  );
}
