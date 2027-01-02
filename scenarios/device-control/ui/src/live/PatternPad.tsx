import { useRef, type PointerEvent } from "react";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { at, dots, extend } from "./pattern";

// Draw with one stroke, or press dots in order from the keyboard. The value is
// the dots visited, numbered 1 to 9 from the top left.
export function PatternPad({ value, change }: { value: string; change: (next: string) => void }) {
  const { t } = useTranslation();
  const drawing = useRef(false);
  const latest = useRef(value);
  latest.current = value;
  const add = (dot: number) => {
    const next = extend(latest.current, dot);
    if (next !== latest.current) change((latest.current = next));
  };
  const under = (event: PointerEvent) => {
    const el = document.elementFromPoint(event.clientX, event.clientY)?.closest<HTMLElement>("[data-dot]");
    return el ? Number(el.dataset.dot) : 0;
  };
  return (
    <div className="pattern stack">
      <div
        className="pattern-grid"
        onPointerDown={(event) => {
          const dot = under(event);
          if (!dot) return;
          drawing.current = true;
          change((latest.current = String(dot)));
        }}
        onPointerMove={(event) => {
          const dot = drawing.current ? under(event) : 0;
          if (dot) add(dot);
        }}
        onPointerUp={() => (drawing.current = false)}
        onPointerCancel={() => (drawing.current = false)}
      >
        <svg viewBox="0 0 120 120" aria-hidden>
          <polyline points={Array.from(value, (dot) => at(Number(dot))).map((p) => `${p.x},${p.y}`).join(" ")} />
        </svg>
        {dots.map((dot) => (
          <button
            type="button"
            key={dot}
            data-dot={dot}
            aria-label={t(strings.unlock.dot, { n: dot })}
            aria-pressed={value.includes(String(dot))}
            // A pointer draws through the grid. Only a keyboard press arrives here.
            onClick={(event) => event.detail === 0 && add(dot)}
          />
        ))}
      </div>
      <div className="row">
        <small className="grow" role="status">
          {value && t(strings.unlock.drawn, { count: value.length })}
        </small>
        <button type="button" className="ghost" disabled={!value} onClick={() => change("")}>
          {t(strings.unlock.clear)}
        </button>
      </div>
    </div>
  );
}
