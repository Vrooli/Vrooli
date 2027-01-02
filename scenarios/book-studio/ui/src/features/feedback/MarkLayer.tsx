import { useRef, useState, type PointerEvent } from "react";

import type { Mark, MarkPoint } from "../../api/studio";
import { markShape, shapeFromDrag, type DraftMark } from "./marks";

interface MarkLayerProps {
  /** Marks not sent yet that sit on this leaf, with their number in the message. */
  pending: readonly { mark: DraftMark; number: number }[];
  /** A saved mark the thread asked to see. */
  shown: Mark | null;
  marking: boolean;
  label: string;
  onDraw: (shape: ReturnType<typeof shapeFromDrag>) => void;
}

function percent(value: number): string { return `${String(value * 100)}%`; }

function Shape({ mark, tone, number }: { mark: Mark; tone: "pending" | "shown"; number?: number }) {
  const shape = markShape(mark);
  if (shape === "box" && mark.region) {
    return (
      <span className="mark-box" data-tone={tone} style={{ insetInlineStart: percent(mark.region.x), insetBlockStart: percent(mark.region.y), inlineSize: percent(mark.region.width), blockSize: percent(mark.region.height) }}>
        {number !== undefined && <span className="mark-number">{number}</span>}
      </span>
    );
  }
  if (shape === "pin" && mark.point) {
    return (
      <span className="mark-pin" data-tone={tone} style={{ insetInlineStart: percent(mark.point.x), insetBlockStart: percent(mark.point.y) }}>
        {number !== undefined && <span className="mark-number">{number}</span>}
      </span>
    );
  }
  return <span className="mark-whole" data-tone={tone}>{number !== undefined && <span className="mark-number">{number}</span>}</span>;
}

/**
 * Sits exactly over a page image. It always shows the marks that belong
 * there; in mark mode it also takes the pointer, so a drag draws a box and a
 * press drops a pin. Positions are fractions of the image, so a mark lands
 * on the same spot at any size.
 */
export function MarkLayer({ pending, shown, marking, label, onDraw }: MarkLayerProps) {
  const layer = useRef<HTMLDivElement>(null);
  const [drag, setDrag] = useState<{ start: MarkPoint; current: MarkPoint } | null>(null);

  function locate(event: PointerEvent<HTMLDivElement>): MarkPoint | null {
    const box = layer.current?.getBoundingClientRect();
    if (!box?.width || !box.height) return null;
    const point = { x: (event.clientX - box.left) / box.width, y: (event.clientY - box.top) / box.height };
    return Number.isFinite(point.x) && Number.isFinite(point.y) ? point : null;
  }

  function onPointerDown(event: PointerEvent<HTMLDivElement>) {
    if (!marking || (event.pointerType === "mouse" && event.button !== 0)) return;
    const point = locate(event);
    if (!point) return;
    event.preventDefault();
    // Capture keeps the drag alive when the pointer leaves the page; a browser without it still draws inside the page.
    if (typeof event.currentTarget.setPointerCapture === "function") event.currentTarget.setPointerCapture(event.pointerId);
    setDrag({ start: point, current: point });
  }
  function onPointerMove(event: PointerEvent<HTMLDivElement>) {
    if (!drag) return;
    const point = locate(event);
    if (point) setDrag({ start: drag.start, current: point });
  }
  function onPointerUp(event: PointerEvent<HTMLDivElement>) {
    if (!drag) return;
    const end = locate(event) ?? drag.current;
    setDrag(null);
    onDraw(shapeFromDrag(drag.start, end));
  }

  const live = drag ? shapeFromDrag(drag.start, drag.current) : null;

  return (
    <div
      ref={layer}
      className="mark-layer"
      data-marking={marking}
      role={marking ? "img" : undefined}
      aria-label={marking ? label : undefined}
      aria-hidden={marking ? undefined : true}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerUp}
      onPointerCancel={() => { setDrag(null); }}
    >
      {shown && <Shape mark={shown} tone="shown" />}
      {pending.map((item) => <Shape key={item.mark.key} mark={item.mark.mark} tone="pending" number={item.number} />)}
      {live && "region" in live && <Shape mark={{ type: "asset", region: live.region }} tone="pending" />}
    </div>
  );
}
