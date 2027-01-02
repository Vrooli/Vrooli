import { useLayoutEffect, useRef, type ReactNode } from "react";
import type { Shape } from "./listingTypes";

export function Frame({
  shape,
  children,
  poster = false,
}: {
  shape: Shape;
  children: ReactNode;
  poster?: boolean;
}) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    const node = ref.current;
    if (!node) return;
    function fit() {
      if (node?.clientWidth && node.firstElementChild instanceof HTMLElement)
        node.firstElementChild.style.transform =
          "scale(" +
          String(node.clientWidth / (shape === "tall" ? 300 : 640)) +
          ")";
    }
    fit();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(fit);
    observer.observe(node);
    return () => observer.disconnect();
  }, [shape, children]);
  return (
    <span className={"fr " + shape + (poster ? " pst" : "")}>
      <span className="scr" ref={ref}>
        {children}
      </span>
    </span>
  );
}
