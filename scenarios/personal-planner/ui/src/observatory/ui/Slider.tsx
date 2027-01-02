import { replayClass } from "./anim";
import { useRef, useState, type KeyboardEvent, type PointerEvent } from "react";

export type SliderSpec = {
  min: number;
  max: number;
  step: number;
  /** Notches; landing on one bumps the thumb. */
  ticks?: readonly number[];
  /** Notches that show a label under the track. */
  labels?: readonly number[];
  tickLabel?: (v: number) => string;
  /** Bubble text above the thumb. */
  format: (v: number) => string;
  label: string;
};

/**
 * The Observatory slider: notched track, gradient fill, springy thumb, a value
 * bubble while dragging or focused, and arrow/Home/End keys. `onChange` fires
 * live; `onCommit` fires when a drag or key press ends.
 */
export function Slider({ spec, value, onChange, onCommit }: { spec: SliderSpec; value: number; onChange: (v: number) => void; onCommit?: (v: number) => void }) {
  const { min, max, step, ticks = [], labels = [], tickLabel, format, label } = spec;
  const el = useRef<HTMLDivElement>(null);
  const live = useRef(value);
  const [dragging, setDragging] = useState(false);
  // Notches light up only once the slider has been used, as in the approved design.
  const [touched, setTouched] = useState(false);
  const pct = ((value - min) / (max - min)) * 100;

  const set = (raw: number, force = false) => {
    const v = Math.max(min, Math.min(max, Math.round(raw / step) * step));
    if (v === live.current && !force) return;
    const was = live.current;
    live.current = v;
    setTouched(true);
    if (ticks.includes(v) && v !== was && el.current) {
      replayClass(el.current, "bump");
    }
    onChange(v);
  };
  const at = (e: PointerEvent) => {
    const r = el.current?.getBoundingClientRect();
    if (!r) return value;
    return min + Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)) * (max - min);
  };
  const onPointerDown = (e: PointerEvent<HTMLDivElement>) => {
    live.current = value;
    e.currentTarget.setPointerCapture(e.pointerId);
    setDragging(true);
    set(at(e));
  };
  const onPointerMove = (e: PointerEvent<HTMLDivElement>) => { if (dragging) set(at(e)); };
  const end = () => {
    if (!dragging) return;
    setDragging(false);
    onCommit?.(live.current);
  };
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    let v = value;
    if (e.key === "ArrowRight" || e.key === "ArrowUp") v += step;
    else if (e.key === "ArrowLeft" || e.key === "ArrowDown") v -= step;
    else if (e.key === "Home") v = min;
    else if (e.key === "End") v = max;
    else return;
    e.preventDefault();
    live.current = value;
    set(v, true);
    onCommit?.(live.current);
  };

  return (
    <div
      ref={el}
      className={`slider${dragging ? " drag" : ""}`}
      tabIndex={0}
      role="slider"
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuenow={value}
      aria-valuetext={format(value)}
      aria-label={label}
      style={{ ["--p" as string]: `${pct}%` }}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={end}
      onPointerCancel={end}
      onKeyDown={onKeyDown}
    >
      <div className="track"><div className="fill" /></div>
      <div className="ticks">
        {ticks.map((t) => {
          const tp = ((t - min) / (max - min)) * 100;
          return (
            <span key={t} style={{ display: "contents" }}>
              <i style={{ left: `${tp}%` }} className={touched && Math.abs(t - value) < step / 2 + 1e-9 ? "near" : undefined} />
              {labels.includes(t) ? <em style={{ left: `${tp}%` }}>{tickLabel ? tickLabel(t) : t}</em> : null}
            </span>
          );
        })}
      </div>
      <div className="thumb" />
      <div className="bub">{format(value)}</div>
    </div>
  );
}
