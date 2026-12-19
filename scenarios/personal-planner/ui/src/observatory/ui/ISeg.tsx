import { useLayoutEffect, useRef, type ReactNode } from "react";

/** Last thumb position per named control, so a remounted control slides from where it was. */
const lastPosition = new Map<string, readonly [number, number]>();

export type ISegOption<V extends string> = {
  value: V;
  content: ReactNode;
  label?: string;
  tip?: string;
  tipRight?: boolean;
};

/**
 * Segmented control with a sliding thumb. The thumb springs from the previous
 * choice to the new one, including across page changes (keyed by `name`).
 */
export function ISeg<V extends string>({ name, value, options, onChange, text, className, label, style, buttonStyle }: {
  name: string;
  value: V | null;
  options: ReadonlyArray<ISegOption<V>>;
  onChange: (v: V) => void;
  /** Text labels rather than icons (wider padding). */
  text?: boolean;
  className?: string;
  label: string;
  style?: React.CSSProperties;
  buttonStyle?: React.CSSProperties;
}) {
  const root = useRef<HTMLSpanElement>(null);
  const thumb = useRef<HTMLSpanElement>(null);

  useLayoutEffect(() => {
    const el = root.current;
    const th = thumb.current;
    if (!el || !th) return;
    const on = el.querySelector<HTMLButtonElement>("button.on");
    if (!on) {
      th.style.opacity = "0";
      return;
    }
    th.style.opacity = "1";
    const pos = [on.offsetLeft - 3, on.offsetWidth] as const;
    const prev = lastPosition.get(name);
    if (prev && (prev[0] !== pos[0] || prev[1] !== pos[1])) {
      th.style.transition = "none";
      th.style.width = `${prev[1]}px`;
      th.style.transform = `translateX(${prev[0]}px)`;
      th.getBoundingClientRect(); // commit the start position before sliding
      th.style.transition = "";
    }
    th.style.width = `${pos[1]}px`;
    th.style.transform = `translateX(${pos[0]}px)`;
    lastPosition.set(name, pos);
  });

  return (
    <span ref={root} className={`iseg${text ? " text" : ""}${className ? ` ${className}` : ""}`} role="radiogroup" aria-label={label} style={style}>
      <span className="thumb" ref={thumb} />
      {options.map((o) => (
        <button
          type="button"
          key={o.value}
          role="radio"
          aria-checked={value === o.value}
          aria-label={o.label}
          data-tip={o.tip}
          className={`${o.tip ? `tip${o.tipRight ? " tip-r" : ""} ` : ""}${value === o.value ? "on" : ""}`.trim()}
          style={buttonStyle}
          onClick={() => onChange(o.value)}
        >
          {o.content}
        </button>
      ))}
    </span>
  );
}
