import { useEffect, useRef, type ReactNode } from "react";
import type { PopoverState } from "../state/overlays";

/** A small floating menu at the position the overlay state chose; closes on an outside press. */
export function Popover({ pop, className, onClose, children }: { pop: PopoverState; className?: string; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const onDown = (e: PointerEvent) => {
      const target = e.target as Element | null;
      if (!ref.current || ref.current.contains(target)) return;
      // The opener toggles the popover itself.
      if (target?.closest("[data-pop-anchor]")) return;
      onClose();
    };
    document.addEventListener("pointerdown", onDown);
    return () => document.removeEventListener("pointerdown", onDown);
  }, [onClose]);
  return (
    <div ref={ref} className={`glass strong pop${className ? ` ${className}` : ""}`} style={{ left: pop.x, top: pop.y, ["--pop-y" as string]: `${pop.y}px` }} role="menu">
      {children}
    </div>
  );
}

/** One menu row: icon + label (+ optional trailing). */
export function MenuItem({ children, onSelect, className }: { children: ReactNode; onSelect: () => void; className?: string }) {
  return <button type="button" role="menuitem" className={`mi${className ? ` ${className}` : ""}`} onClick={onSelect}>{children}</button>;
}
