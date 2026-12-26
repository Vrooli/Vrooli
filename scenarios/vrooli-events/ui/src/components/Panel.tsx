// DOC: docs/internal/COHERENCE-NOTES.md
import { cn } from "../lib/utils";
import type { ReactNode } from "react";

interface PanelProps {
  children: ReactNode;
  className?: string;
  /** Use "overlay" for darker backgrounds (e.g. event detail), default is "elevated". */
  variant?: "elevated" | "overlay";
}

export function Panel({ children, className, variant = "elevated" }: PanelProps) {
  return (
    <div
      className={cn(
        "rounded-xl border border-[var(--color-border)]",
        variant === "elevated" ? "bg-[var(--color-surface-raised)]" : "bg-[var(--color-overlay)]",
        "p-6",
        className,
      )}
    >
      {children}
    </div>
  );
}
