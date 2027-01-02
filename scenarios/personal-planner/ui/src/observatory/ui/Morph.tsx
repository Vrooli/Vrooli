import { replayClass } from "./anim";
import { useLayoutEffect, useRef, type CSSProperties } from "react";

/** Text that briefly springs when its value changes (live totals, slider readouts). */
export function Morph({ text, className, style, id }: { text: string; className?: string; style?: CSSProperties; id?: string }) {
  const ref = useRef<HTMLElement>(null);
  const previous = useRef(text);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || previous.current === text) return;
    previous.current = text;
    replayClass(el, "tick");
  }, [text]);
  return <b ref={ref} id={id} className={`morph${className ? ` ${className}` : ""}`} style={style}>{text}</b>;
}
