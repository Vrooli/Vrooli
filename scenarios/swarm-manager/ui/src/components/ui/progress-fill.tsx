import { useId } from "react";
import { cn } from "../../lib/utils";

interface ProgressFillProps {
  value: number;
  className?: string;
  fillClassName?: string;
  gradientColors?: readonly [string, string];
}

/** Draws a percentage fill with an SVG geometry attribute instead of DOM styles. */
export function ProgressFill({ value, className, fillClassName, gradientColors }: ProgressFillProps) {
  const gradientId = useId();
  return (
    <svg
      aria-hidden="true"
      className={cn("block h-full w-full overflow-visible", className)}
      viewBox="0 0 100 1"
      preserveAspectRatio="none"
    >
      {gradientColors && (
        <defs>
          <linearGradient id={gradientId}>
            <stop className={gradientColors[0]} stopColor="currentColor" />
            <stop offset="1" className={gradientColors[1]} stopColor="currentColor" />
          </linearGradient>
        </defs>
      )}
      <rect
        className={cn("transition-[width]", fillClassName)}
        fill={gradientColors ? `url(#${gradientId})` : "currentColor"}
        width={value}
        height="1"
      />
    </svg>
  );
}
